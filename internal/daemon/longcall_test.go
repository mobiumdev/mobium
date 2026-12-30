package daemon

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/paths"
)

func shrink(t *testing.T, v *time.Duration, to time.Duration) {
	t.Helper()
	was := *v
	*v = to
	t.Cleanup(func() { *v = was })
}

// runDaemon is startDaemon for a test that needs the daemon itself.
func runDaemon(t *testing.T) (*Daemon, <-chan error) {
	t.Helper()
	t.Setenv("MOBIUM_HOME", shortTempDir(t))
	t.Setenv("MOBIUM_SESSION", "")
	d := New(Options{Version: "test"})
	ended := make(chan error, 1)
	go func() { ended <- d.Run(context.Background()) }()
	for i := 0; i < 500; i++ {
		if _, err := Status(); err == nil {
			return d, ended
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("daemon never came up")
	return nil, nil
}

// CHALLENGES 559.
func TestACallMayOutlastTheReadTimeout(t *testing.T) {
	shrink(t, &workingEvery, 50*time.Millisecond)
	d, ended := runDaemon(t)
	shrink(t, &readTimeout, 400*time.Millisecond)

	d.mu.Lock()
	time.AfterFunc(1200*time.Millisecond, d.mu.Unlock)
	start := time.Now()
	var said []string
	OnProgress = func(m string) { said = append(said, m) }
	defer func() { OnProgress = nil }()
	_, err := Call("app_nope", nil)
	if len(said) != 1 || !strings.Contains(said[0], "still running") {
		t.Errorf("said %q, want one note that the call still runs", said)
	}
	var toolErr *ToolError
	if !errors.As(err, &toolErr) {
		t.Errorf("got %T: %v, want the daemon's own answer", err, err)
	}
	if took := time.Since(start); took < time.Second {
		t.Errorf("answered in %s, so nothing was slow", took)
	}
	d.Shutdown()
	<-ended
}

func TestStatusAndStopDoNotWaitForACall(t *testing.T) {
	shrink(t, &callGrace, 50*time.Millisecond)
	d, ended := runDaemon(t)

	d.mu.Lock()
	answered := make(chan error, 1)
	go func() {
		_, err := Status()
		if err == nil {
			_, err = sendRequest("daemon/shutdown", nil)
		}
		answered <- err
	}()
	select {
	case err := <-answered:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("status and shutdown waited for the call in progress")
	}
	d.mu.Unlock()
	<-ended
}

func TestAShutdownCancelsACallThatRunsOn(t *testing.T) {
	shrink(t, &callGrace, 50*time.Millisecond)
	d, ended := runDaemon(t)
	started, canceled := make(chan struct{}), make(chan struct{})
	d.onCall = func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(canceled)
	}
	go func() { _, _ = Call("app_nope", nil) }()
	<-started

	go d.Shutdown()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("the call was left running")
	}
	<-ended
}

func TestACallLongerThanTheIdleTimeoutDoesNotEndTheDaemon(t *testing.T) {
	d, ended := runDaemon(t)
	d.idleTimeout = time.Second
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.watchIdle(ctx)
	d.onCall = func(context.Context) { time.Sleep(2500 * time.Millisecond) }
	_, _ = Call("app_nope", nil)
	d.onCall = nil
	time.Sleep(300 * time.Millisecond)
	if _, err := Status(); err != nil {
		t.Errorf("the daemon ended with the call: %v", err)
	}
	d.Shutdown()
	<-ended
}

func TestADaemonAtWorkSaysSoInTime(t *testing.T) {
	if workingEvery*3 > readTimeout {
		t.Errorf("a word every %s is too seldom for a client that waits %s", workingEvery, readTimeout)
	}
}

// A caller that takes the error for a daemon that is down starts one and sends
// the request again, and a tap lands twice.
func TestARequestThatWasSentIsNotSentAgain(t *testing.T) {
	for name, answer := range map[string]func(net.Conn){
		"silent": func(net.Conn) { time.Sleep(600 * time.Millisecond) },
		"gone":   func(net.Conn) {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MOBIUM_HOME", shortTempDir(t))
			t.Setenv("MOBIUM_SESSION", "")
			shrink(t, &readTimeout, 200*time.Millisecond)
			if err := paths.EnsureDaemonDir(); err != nil {
				t.Fatal(err)
			}
			path, err := paths.SocketPath()
			if err != nil {
				t.Fatal(err)
			}
			l, err := listen(path)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			go func() {
				c, err := l.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				_, _ = bufio.NewReader(c).ReadString('\n')
				answer(c)
			}()
			_, err = Call("app_tap", nil)
			if err == nil || IsConnectionError(err) || !strings.Contains(err.Error(), "may have done what was asked") {
				t.Errorf("got %T: %v", err, err)
			}
		})
	}
}
