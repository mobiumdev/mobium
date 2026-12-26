package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"io"
	"os"
	"time"
)

// Server speaks MCP over stdio. It shares its Handlers with nothing else, so
// an editor's MCP client gets its own tool state without contending with the
// CLI's daemon.
type Server struct {
	reader   *bufio.Reader
	writer   io.Writer
	handlers *Handlers
	version  string

	// busy holds one slot while a request is handled, and is taken by Close
	// so teardown never runs under an in-flight call. A channel rather than a
	// mutex so Close can bound its wait.
	busy chan struct{}
}

// NewServer creates an MCP server reading stdin and writing stdout.
func NewServer(version string) *Server {
	return &Server{
		reader:   bufio.NewReader(os.Stdin),
		writer:   os.Stdout,
		handlers: NewHandlers(),
		version:  version,
		busy:     make(chan struct{}, 1),
	}
}

// SetDefaultDevice pins tool calls that do not name a device.
func (s *Server) SetDefaultDevice(serial string) { s.handlers.SetDefaultDevice(serial) }

// Run reads requests until stdin closes.
func (s *Server) Run() error {
	for {
		// bufio.Reader grows as needed. A Scanner would fail with "token too
		// long" on a large request, and raising its cap only moves the wall.
		line, err := s.reader.ReadBytes('\n')
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("read error: %w", err)
		}
		if len(line) <= 1 {
			continue
		}

		s.busy <- struct{}{}
		resp := s.handleRequest(line)
		<-s.busy

		if resp != nil {
			if err := s.writeResponse(resp); err != nil {
				return fmt.Errorf("write error: %w", err)
			}
		}
	}
}

// handleRequest parses and routes one JSON-RPC message, returning nil for a
// notification.
func (s *Server) handleRequest(data []byte) *Response {
	var req Request
	if err := json.Unmarshal(data, &req); err != nil {
		return &Response{JSONRPC: "2.0", Error: &Error{
			Code: ParseError, Message: "Parse error", Data: err.Error(),
		}}
	}
	if req.JSONRPC != "2.0" {
		return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{
			Code: InvalidRequest, Message: "Invalid Request", Data: "jsonrpc must be '2.0'",
		}}
	}

	// This process runs where its host started it, so a relative path means
	// here, and the answer names it in full. CHALLENGES 286.
	if req.Method == "tools/call" {
		req.Params = absoluteCallParams(req.Params)
	}
	result, rpcErr := Route(req, s.handlers, s.version, nil)

	// Notifications get no response, even on error.
	if req.ID == nil {
		return nil
	}
	if rpcErr != nil {
		return &Response{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
	}
	return &Response{JSONRPC: "2.0", ID: req.ID, Result: result}
}

func (s *Server) writeResponse(resp *Response) error {
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(s.writer, "%s\n", data)
	return err
}

// closeGrace bounds how long Close waits for an in-flight request.
const closeGrace = 2 * time.Second

// Close releases handler resources, waiting briefly for an in-flight call.
func (s *Server) Close() {
	select {
	case s.busy <- struct{}{}:
		defer func() { <-s.busy }()
	case <-time.After(closeGrace):
	}
	s.handlers.Close()
}

// Route dispatches one JSON-RPC method against a set of handlers.
//
// The MCP server and the daemon share this so the two front doors cannot
// answer initialize, tools/list or tools/call differently. extra handles
// methods only one of them serves (the daemon's daemon/status and
// daemon/shutdown); it may be nil.
func Route(req Request, h *Handlers, version string,
	extra func(Request) (interface{}, *Error, bool)) (interface{}, *Error) {

	if extra != nil {
		if result, err, handled := extra(req); handled {
			return result, err
		}
	}

	switch req.Method {
	case "initialize":
		return InitializeResult{
			ProtocolVersion: ProtocolVersion,
			Capabilities:    ServerCapabilities{Tools: &ToolsCapability{}},
			ServerInfo:      ServerInfo{Name: "mobium", Version: version},
			Instructions:    Instructions,
		}, nil
	case "initialized", "notifications/initialized":
		return nil, nil
	case "tools/list":
		return ToolsListResult{Tools: ToolsFor(h.Policy())}, nil
	case "tools/call":
		return CallTool(req.Params, h)
	default:
		return nil, &Error{Code: MethodNotFound, Message: "Method not found", Data: req.Method}
	}
}

// CallTool executes a tools/call request.
//
// A tool that fails returns a result with isError set, not a JSON-RPC error:
// the call itself succeeded, and the agent needs to read why the tool did not.
// A protocol-level error is reserved for a malformed request.
func CallTool(params json.RawMessage, h *Handlers) (interface{}, *Error) {
	var p ToolsCallParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &Error{Code: InvalidParams, Message: "Invalid params", Data: err.Error()}
	}
	if Stateless(p.Name) {
		// It goes round permitCall, which holds every other tool to the policy.
		if limits := h.limits.Load(); limits != nil {
			if err := limits.permitTool(p.Name); err != nil {
				return ErrorResult(err), nil
			}
		}
		res, err := h.callStateless(p.Name, p.Arguments, nil)
		if err != nil {
			return ErrorResult(err), nil
		}
		return res, nil
	}
	result, err := h.CallMeta(p.Name, p.Arguments, p.Meta)
	if err != nil {
		return ErrorResult(err), nil
	}
	if h.marksDeviceText() {
		result = markDeviceText(p.Name, result)
	}
	return result, nil
}

// CallStateless is CallTool for a stateless tool, reporting progress to
// notify on the caller's own connection: the daemon's callback for every
// other call belongs to whichever request holds the lock.
func CallStateless(params json.RawMessage, h *Handlers, notify func(string)) (interface{}, *Error) {
	var p ToolsCallParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &Error{Code: InvalidParams, Message: "Invalid params", Data: err.Error()}
	}
	res, err := h.callStateless(p.Name, p.Arguments, notify)
	if err != nil {
		return ErrorResult(err), nil
	}
	return res, nil
}

// ErrorResult is a failed tool call as a result, the one way every front
// door reports it. The text is the message and, when the message does not
// say it, the remedy (mobiumerr.Text): an agent is handed a failed call's
// text alone. The structured half carries the code, the remedy and
// whether a retry can help, for callers that act on the failure rather than
// read it. The codes are in docs/guides/cli.md.
//
// Shared because a second copy of it went wrong: `mobium pipe`, which every
// client spawns, built its own result without the structured half, so every
// client received every failure as an unclassified error and none of their
// exception types was ever raised against a real daemon (CHALLENGES 91).
func ErrorResult(err error) ToolsCallResult {
	return ToolsCallResult{
		Content:           []Content{{Type: "text", Text: mobiumerr.Text(err)}},
		StructuredContent: mobiumerr.PayloadOf(err),
		IsError:           true,
	}
}

// SetBackend chooses the Android driver implementation.
func (s *Server) SetBackend(b Backend) { s.handlers.SetBackend(b) }

// SetPolicy narrows what the server's agent may do (policy.go).
func (s *Server) SetPolicy(p Policy) { s.handlers.SetPolicy(p) }

// SetMarkDeviceText adds device_text to answers carrying the app's own words
// (provenance.go).
func (s *Server) SetMarkDeviceText(on bool) { s.handlers.SetMarkDeviceText(on) }

// SetProgress installs a callback for slow one-time setup.
func (s *Server) SetProgress(fn func(string)) { s.handlers.SetProgress(fn) }

// absoluteCallParams is a tools/call's params with its path arguments made
// absolute, and an agent's return_data on app_source dropped; anything it
// cannot read goes on unchanged, for Route to refuse.
func absoluteCallParams(raw json.RawMessage) json.RawMessage {
	var p ToolsCallParams
	if json.Unmarshal(raw, &p) != nil || p.Arguments == nil {
		return raw
	}
	AbsolutePaths(p.Name, p.Arguments)
	dropSourceReturnData(p.Name, p.Arguments)
	out, err := json.Marshal(p)
	if err != nil {
		return raw
	}
	return out
}

// dropSourceReturnData removes return_data from an app_source call, the
// steps of an app_batch included. It is how the CLI and pipe save a source;
// from an agent it would lift the cap on one answer. CHALLENGES 490.
func dropSourceReturnData(tool string, args map[string]interface{}) {
	if tool == "app_source" {
		delete(args, "return_data")
		return
	}
	if tool != "app_batch" {
		return
	}
	steps, _ := args["steps"].([]interface{})
	for _, item := range steps {
		step, _ := item.(map[string]interface{})
		name, _ := step["name"].(string)
		if stepArgs, _ := step["arguments"].(map[string]interface{}); stepArgs != nil {
			dropSourceReturnData(name, stepArgs)
		}
	}
}
