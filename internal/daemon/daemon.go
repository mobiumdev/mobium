// Package daemon keeps mobium's tool layer alive between CLI invocations.
//
// Today it holds the @ref table and the selected device, which a per-command
// process cannot. It exists now rather than later because the UiAutomator2 and
// WebDriverAgent sessions of steps 3 and 4 must be long-lived, and this is
// where they will live.
//
// The daemon and its line-delimited JSON protocol are adapted from Vibium's
// (Apache-2.0); see THIRD_PARTY_NOTICES.md.
package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mobiumdev/mobium/internal/agent"
	"github.com/mobiumdev/mobium/internal/paths"
)

// Daemon serves the tool layer over a Unix socket, or a named pipe on Windows.
type Daemon struct {
	listener     net.Listener
	handlers     *agent.Handlers
	mu           sync.Mutex     // serializes handler access
	wg           sync.WaitGroup // tracks in-flight connections
	version      string
	startTime    time.Time
	activityMu   sync.Mutex // not mu, which a call holds until it ends
	lastActivity time.Time
	running      atomic.Int32 // connections being served
	idleTimeout  time.Duration
	socketPath   string
	shutdownOnce sync.Once
	done         chan struct{}
	shutdownDone chan struct{}

	// calls is the parent of every call's context; cancelCalls ends them.
	calls       context.Context
	cancelCalls context.CancelFunc

	// closeHandlers ends every device session. A field so a test can make it
	// hang the way a stuck tool call makes the real one hang.
	closeHandlers func()
	// onCall, when a test sets it, runs before a call's work.
	onCall func(context.Context)
}

// closeTimeout bounds closing the device sessions at shutdown. A var so
// tests can shrink it. Closing is usually a second or two — stopping an
// instrumentation, deleting a WebDriverAgent session — but putting a real
// iPhone's accessibility settings back goes through its Settings app, about
// ten seconds a page, and at 20s the stop ran out after two of six and left
// four of a person's settings changed (CHALLENGES 160). Running out is the
// worse harm, so it is generous.
var closeTimeout = 75 * time.Second

// Options configures a Daemon.
type Options struct {
	Version     string
	IdleTimeout time.Duration
}

// New creates a Daemon.
func New(opts Options) *Daemon {
	d := &Daemon{
		handlers:     agent.NewHandlers(),
		version:      opts.Version,
		idleTimeout:  opts.IdleTimeout,
		startTime:    time.Now(),
		lastActivity: time.Now(),
		done:         make(chan struct{}),
		shutdownDone: make(chan struct{}),
	}
	d.calls, d.cancelCalls = context.WithCancel(context.Background())
	d.closeHandlers = d.handlers.Close
	return d
}

// Run listens until the context is canceled or the daemon is shut down.
func (d *Daemon) Run(ctx context.Context) error {
	socketPath, err := paths.SocketPath()
	if err != nil {
		return err
	}
	d.socketPath = socketPath

	if err := paths.EnsureDaemonDir(); err != nil {
		return err
	}
	listener, err := listen(socketPath)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", socketPath, err)
	}
	d.listener = listener

	if err := WritePID(); err != nil {
		listener.Close()
		return err
	}

	if d.idleTimeout > 0 {
		go d.watchIdle(ctx)
	}
	go func() {
		<-ctx.Done()
		d.Shutdown()
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-d.done:
				<-d.shutdownDone
				return nil
			default:
				continue
			}
		}
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			d.handleConnection(conn)
		}()
	}
}

// Shutdown stops the daemon and cleans up its socket and PID file.
func (d *Daemon) Shutdown() {
	d.shutdownOnce.Do(func() {
		defer close(d.shutdownDone)
		close(d.done)

		if d.listener != nil {
			d.listener.Close()
		}

		// Let in-flight calls finish before tearing down handler state.
		waitDone := make(chan struct{})
		go func() { d.wg.Wait(); close(waitDone) }()
		select {
		case <-waitDone:
		case <-time.After(callGrace):
			d.cancelCalls()
		}

		// Bounded, because a tool call that never returns holds the lock
		// Close needs. Unbounded, a stuck call made SIGTERM and `daemon stop`
		// hang for good — with the socket already gone, since closing the
		// listener unlinks it, so the daemon looked dead to every client
		// while its PID file said otherwise and refused a replacement.
		// Exiting with a session still open is the lesser harm, and it is
		// said, not hidden: SHUTDOWN.md says how to clear what it leaves.
		closed := make(chan struct{})
		go func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.closeHandlers()
			close(closed)
		}()
		select {
		case <-closed:
		case <-time.After(closeTimeout):
			fmt.Fprintf(os.Stderr, "mobium daemon: a tool call is still running after %s, so its device "+
				"session was left open — see docs/SHUTDOWN.md to clear what it left on the device\n", closeTimeout)
		}

		if d.socketPath != "" {
			removeSocket(d.socketPath)
		}
		if err := RemovePID(); err != nil {
			// Said, because a PID file left behind names a daemon that is
			// gone, and whoever is waiting for it to go waits out the grace.
			fmt.Fprintf(os.Stderr, "mobium daemon: could not remove the PID file: %v\n", err)
		}
	})
}

func (d *Daemon) touchActivity() {
	d.activityMu.Lock()
	d.lastActivity = time.Now()
	d.activityMu.Unlock()
}

// watchIdle shuts the daemon down once nothing has used it for idleTimeout.
func (d *Daemon) watchIdle(ctx context.Context) {
	tick := d.idleTimeout / 4
	if tick > time.Minute {
		tick = time.Minute
	}
	if tick < time.Second {
		tick = time.Second
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			// A recording in progress is use, though no call comes. This
			// waits for a call in progress too, which is no idleness either.
			if d.handlers.Recording() || d.running.Load() > 0 {
				d.touchActivity()
			}
			d.activityMu.Lock()
			idle := time.Since(d.lastActivity)
			d.activityMu.Unlock()
			if idle >= d.idleTimeout {
				d.Shutdown()
				return
			}
		case <-d.done:
			return
		case <-ctx.Done():
			return
		}
	}
}

// progressMethod is the notification the daemon writes while a tool call does
// slow one-time work — downloading and installing the UiAutomator2 server.
//
// It serves two purposes, both learned from vibium: the client can tell the
// user why the command is taking a minute, and it can extend its read deadline
// so a legitimately slow install is not cut off as a wedged daemon.
const progressMethod = "mobium/progress"

// workingMethod is the notification the daemon writes while a call runs, so
// that a client can tell a long call from a daemon that has stopped.
const workingMethod = "mobium/working"

// callGrace is how long a shutdown lets the calls in progress run on before it
// cancels them. A var so tests can shrink it.
var callGrace = 10 * time.Second

// workingEvery is a var so tests can shrink it.
var workingEvery = 15 * time.Second

// connReadTimeout bounds how long a client may take to send its request.
const connReadTimeout = 60 * time.Second

// connWriteTimeout bounds one response write.
const connWriteTimeout = 60 * time.Second

// handleConnection serves one request/response exchange.
func (d *Daemon) handleConnection(conn net.Conn) {
	defer conn.Close()
	d.touchActivity()
	d.running.Add(1)
	defer func() { d.touchActivity(); d.running.Add(-1) }()

	conn.SetReadDeadline(time.Now().Add(connReadTimeout))
	// bufio.Reader grows as needed; a Scanner would cap the request size.
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return
	}

	// Notifications go out on this connection ahead of the response, from the
	// call and from the ticker below: one write at a time, and none after it.
	var writes sync.Mutex
	send := func(line []byte, limit time.Duration) {
		writes.Lock()
		defer writes.Unlock()
		conn.SetWriteDeadline(time.Now().Add(limit))
		fmt.Fprintf(conn, "%s\n", line)
	}
	notify := func(msg string) {
		payload, err := json.Marshal(map[string]interface{}{
			"jsonrpc": "2.0",
			"method":  progressMethod,
			"params":  map[string]string{"message": msg},
		})
		if err != nil {
			return
		}
		send(payload, 5*time.Second)
	}

	// A client sends one line and then only reads, so a read here returns
	// when it goes away — Ctrl-C, a killed script — and the call it asked for
	// is canceled. Unwatched, an interrupted `mobium wait` held the daemon
	// until its timeout: everything else waited behind it, and on Windows,
	// where a named pipe takes a write only when it is read, the next command
	// failed with "write request: i/o timeout" (CHALLENGES 375).
	callCtx, cancelCall := watchClient(d.calls, conn)
	defer cancelCall()

	stopWorking := every(workingEvery, func() {
		send([]byte(`{"jsonrpc":"2.0","method":"`+workingMethod+`"}`), 5*time.Second)
	})
	resp := d.handleRequest(callCtx, line, notify)
	stopWorking()
	if resp == nil {
		return
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return
	}
	send(data, connWriteTimeout)
}

// every calls fn at each interval until the returned stop, which waits for a
// call of fn in progress.
func every(interval time.Duration, fn func()) (stop func()) {
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				fn()
			case <-done:
				return
			}
		}
	}()
	return func() { close(done); <-ended }
}

// watchClient returns a context canceled with parent, or when the client on
// conn goes away.
// It reads conn to find out, so it is called only once the request is read.
func watchClient(parent context.Context, conn net.Conn) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	conn.SetReadDeadline(time.Time{})
	go func() {
		var b [1]byte
		conn.Read(b[:])
		cancel()
	}()
	return ctx, cancel
}

func (d *Daemon) handleRequest(callCtx context.Context, data []byte, notify func(string)) *agent.Response {
	var req agent.Request
	if err := json.Unmarshal(data, &req); err != nil {
		return &agent.Response{JSONRPC: "2.0", Error: &agent.Error{
			Code: agent.ParseError, Message: "Parse error", Data: err.Error(),
		}}
	}
	if req.JSONRPC != "2.0" {
		return &agent.Response{JSONRPC: "2.0", ID: req.ID, Error: &agent.Error{
			Code: agent.InvalidRequest, Message: "Invalid Request", Data: "jsonrpc must be '2.0'",
		}}
	}

	// A tool that touches no handler state — a check, a read of a recording —
	// runs beside the rest: a check thinks for minutes, and every device
	// call would wait behind it. Its progress keeps the client's read open.
	if agent.StatelessRequest(req) {
		result, rpcErr := agent.CallStateless(req.Params, d.handlers, notify)
		if req.ID == nil {
			return nil
		}
		if rpcErr != nil {
			return &agent.Response{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
		}
		return &agent.Response{JSONRPC: "2.0", ID: req.ID, Result: result}
	}

	// Status and shutdown touch no handler either, and shutdown is how a stuck
	// call is ended: behind the lock it would wait for that call.
	if result, rpcErr, ok := d.daemonMethods(req); ok && req.ID != nil {
		return &agent.Response{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}
	}

	// The handlers are not safe for concurrent use, and two CLI commands can
	// arrive at once. The progress callback targets this request's
	// connection, so it is installed and cleared under the same lock.
	d.mu.Lock()
	if d.onCall != nil {
		d.onCall(callCtx)
	}
	d.handlers.SetProgress(notify)
	d.handlers.SetCallParent(callCtx)
	result, rpcErr := agent.Route(req, d.handlers, d.version, d.daemonMethods)
	d.handlers.SetCallParent(context.Background())
	d.handlers.SetProgress(nil)
	d.mu.Unlock()

	if req.ID == nil {
		return nil
	}
	if rpcErr != nil {
		return &agent.Response{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
	}
	return &agent.Response{JSONRPC: "2.0", ID: req.ID, Result: result}
}

// daemonMethods serves the methods only the daemon has; everything else falls
// through to the shared MCP routing.
func (d *Daemon) daemonMethods(req agent.Request) (interface{}, *agent.Error, bool) {
	switch req.Method {
	case "daemon/status":
		return StatusResult{
			Version:   d.version,
			PID:       os.Getpid(),
			Uptime:    time.Since(d.startTime).Truncate(time.Second).String(),
			Socket:    d.socketPath,
			StartTime: d.startTime.Format(time.RFC3339),
			Session:   paths.SessionName(),
		}, nil, true
	case "daemon/shutdown":
		// Asynchronous so this response is written before the socket closes.
		go d.Shutdown()
		return map[string]string{"status": "shutting down"}, nil, true
	}
	return nil, nil, false
}

// StatusResult is returned by daemon/status.
type StatusResult struct {
	Version   string `json:"version"`
	PID       int    `json:"pid"`
	Uptime    string `json:"uptime"`
	Socket    string `json:"socket"`
	StartTime string `json:"startTime"`
	Session   string `json:"session"`
}

// DropLogStreams drops every phone session's log stream (SIGUSR1).
func (d *Daemon) DropLogStreams() int {
	return d.handlers.DropLogStreams()
}
