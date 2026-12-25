package webview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"strings"
	"sync"
	"time"
)

// IOSSession is an attached Remote Web Inspector connection to one page.
//
// Everything above it is shared with Android: Map and Text are the same
// scripts run through Evaluate, and the coordinate mapping is the same Frame.
// Only the transport and the wrapping differ, which is the whole argument for
// where the seam was put.
type IOSSession struct {
	in   *inspector
	app  string
	page any

	mu       sync.Mutex
	nextID   int
	targetID string
	// pageOn is set once Page is enabled: WebKit refuses a second
	// Page.enable, "Page domain already enabled".
	pageOn bool
	// errorsOn and uncaught are watchErrors': its listener is running, and
	// the errors it has collected that no read has used yet.
	errorsOn bool
	uncaught []string
	// atLoadScript is what runAtLoad registered, for the page's next target.
	atLoadScript string
	// coming is the targets the page is moving to, not yet its own.
	coming map[string]*turnedOn
	// done is closed when the session is, and ends followTarget.
	done chan struct{}
}

// AttachIOS opens a page for evaluation.
//
// The `Socket` field of the context carries the application and page
// identifiers learned during discovery, because they are meaningless outside
// the connection that learned them and there is nowhere better to put them.
// AttachIOS opens a page for evaluation, over an inspector connection that is
// already open.
//
// The connection is passed in rather than dialled here because webinspectord
// answers only the first connection promptly — every later one waits a
// measured 10.2 seconds before its first byte. One connection per device
// session, reused, is the difference between an instant context switch and a
// ten-second one.
//
// The `Socket` field of the context carries the application and page
// identifiers learned during discovery, because they are meaningless outside
// the connection that learned them and there is nowhere better to put them.
func AttachIOS(ctx context.Context, insp *Inspector, c Context) (*IOSSession, error) {
	app, pageRef, ok := strings.Cut(c.Socket, "/")
	if !ok {
		return nil, mobiumerr.New(mobiumerr.NoSuchContext, "context %s carries no page identifier; run app_contexts again", c.ID)
	}

	// The page identifier is a number on the wire. It arrived as one and has
	// to go back as one: sending the string form is accepted and then simply
	// never answers, which is a long way to find a type error. So the live
	// value is looked up rather than parsed out of the context id.
	pages, err := insp.Pages(ctx)
	if err != nil {
		return nil, err
	}
	var page any
	for _, p := range pages {
		if p.App == app && fmt.Sprintf("%v", p.Page) == pageRef {
			page = p.Page
			break
		}
	}
	if page == nil {
		return nil, mobiumerr.New(mobiumerr.NoSuchContext, "page %s is no longer open — run app_contexts again", c.ID)
	}

	s := &IOSSession{in: insp.in, app: app, page: page}
	if err := s.setup(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// setup opens the data channel and waits for the target WebKit will route
// messages through.
func (s *IOSSession) setup(ctx context.Context) error {
	msgs, unsubscribe := s.in.subscribe()
	following := false
	defer func() {
		if !following {
			unsubscribe()
		}
	}()

	if err := s.in.send("_rpc_forwardSocketSetup:", map[string]any{
		"WIRConnectionIdentifierKey":  s.in.id,
		"WIRApplicationIdentifierKey": s.app,
		"WIRPageIdentifierKey":        s.page,
		"WIRSenderKey":                s.in.id,
		"WIRAutomaticallyPause":       false,
	}); err != nil {
		return err
	}

	deadline := time.After(rwiSetupTimeout)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return mobiumerr.New(mobiumerr.NoSuchContext, "the page never announced a target to talk to. WebKit is "+
				"multi-target and every command goes through one, so without it nothing can "+
				"be evaluated.\n\nA page's target is announced to one debugger at a time, and "+
				"only once per connection. The usual causes, in order of likelihood: another "+
				"debugger already has this page — Safari's own Web Inspector, or a mobium "+
				"daemon still switched into it (`mobium daemon stop`); or the page was "+
				"attached to earlier on this connection and detached uncleanly.")
		case msg, ok := <-msgs:
			if !ok {
				return s.in.failure("opening the page")
			}
			body := socketData(msg)
			if body == nil {
				continue
			}
			ev, ok := targetEventOf(body)
			if !ok || ev.Method != "Target.targetCreated" {
				continue
			}
			id := ev.Params.TargetInfo.ID
			if ev.provisional() {
				s.expect(id)
				continue
			}
			if id == "" || ev.Params.TargetInfo.Type == "frame" {
				continue
			}
			s.mu.Lock()
			s.targetID = id
			s.done = make(chan struct{})
			done := s.done
			s.mu.Unlock()
			// The same channel, so no event falls between the two.
			following = true
			go s.followTarget(msgs, unsubscribe, done)
			return nil
		}
	}
}

// socketData pulls the JSON payload out of an _rpc_applicationSentData:
// message, which is where everything CDP-shaped lives.
func socketData(msg rwiMessage) map[string]any {
	if msg.Selector != "_rpc_applicationSentData:" {
		return nil
	}
	raw, _ := msg.Argument["WIRMessageDataKey"].([]byte)
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

// call sends one inspector command and waits for its reply.
//
// Both halves are wrapped. The command goes inside Target.sendMessageToTarget
// and the reply comes back inside Target.dispatchMessageFromTarget — sending
// it unwrapped answers "'Runtime' domain was not found", which reads like a
// missing feature rather than a missing envelope and is the single most
// misleading error in this protocol.
//
// A command WebKit refused because its target was gone never ran, so it is
// sent again to the target the page has now, unless it names something of the
// page that left. One that was delivered may have run, so it is not sent
// again: the page left before answering, and that is the answer.
func (s *IOSSession) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	for {
		s.mu.Lock()
		target := s.targetID
		s.mu.Unlock()
		if target == "" {
			return nil, mobiumerr.New(mobiumerr.NoSuchContext, "this page has no target; it was closed or never finished opening")
		}
		result, err := s.callOn(ctx, target, method, params)
		if !errors.Is(err, errTargetMissing) {
			return result, err
		}
		if err := s.nextTarget(ctx, target); err != nil {
			return nil, err
		}
		if ofOnePage(params) {
			return nil, errMoved(method)
		}
	}
}

// errTargetMissing is callOn's answer when WebKit no longer had the target.
var errTargetMissing = mobiumerr.New(mobiumerr.NoSuchContext, "the inspector's target is gone")

func (s *IOSSession) newID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	return s.nextID
}

// outerID is the envelope's id for the command inside it with id inner.
func outerID(inner int) int { return inner + 100000 }

// sendTo sends one command to target, without waiting for its reply.
func (s *IOSSession) sendTo(target string, inner int, method string, params map[string]any) error {
	command, err := json.Marshal(map[string]any{"id": inner, "method": method, "params": params})
	if err != nil {
		return err
	}
	envelope, err := json.Marshal(map[string]any{
		"id": outerID(inner), "method": "Target.sendMessageToTarget",
		"params": map[string]any{"targetId": target, "message": string(command)},
	})
	if err != nil {
		return err
	}
	return s.in.send("_rpc_forwardSocketData:", map[string]any{
		"WIRConnectionIdentifierKey":  s.in.id,
		"WIRApplicationIdentifierKey": s.app,
		"WIRPageIdentifierKey":        s.page,
		"WIRSenderKey":                s.in.id,
		"WIRSocketDataKey":            envelope,
	})
}

func (s *IOSSession) callOn(ctx context.Context, target, method string, params map[string]any) (json.RawMessage, error) {
	// Subscribe before sending: the reply can arrive before Write returns.
	msgs, unsubscribe := s.in.subscribe()
	defer unsubscribe()

	inner := s.newID()
	if err := s.sendTo(target, inner, method, params); err != nil {
		return nil, err
	}

	delivered, left := false, false
	timeout := time.After(rwiTimeout)
	for {
		select {
		case <-ctx.Done():
			return nil, mobiumerr.New(mobiumerr.Timeout, "%s did not answer in time: %w", method, ctx.Err())
		case <-timeout:
			return nil, mobiumerr.New(mobiumerr.Timeout, "%s did not answer within %s", method, rwiTimeout)
		case msg, ok := <-msgs:
			if !ok {
				return nil, s.in.failure("waiting for " + method)
			}
			body := socketData(msg)
			if body == nil {
				continue
			}
			// WebKit answers the envelope as it passes the command on, or
			// refuses it. The target's end can be read before either, from
			// before the command was sent, and says nothing of it alone.
			if id, ok := body["id"].(float64); ok && int(id) == outerID(inner) {
				if body["error"] != nil {
					return nil, refusedEnvelope(method, body["error"])
				}
				delivered = true
			}
			if ev, ok := targetEventOf(body); ok && ev.gone(target) {
				left = true
			}
			if delivered && left {
				return nil, errMoved(method)
			}
			if body["method"] != "Target.dispatchMessageFromTarget" {
				continue
			}
			params, _ := body["params"].(map[string]any)
			text, _ := params["message"].(string)
			var reply struct {
				ID     float64         `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal([]byte(text), &reply) != nil || int(reply.ID) != inner {
				continue
			}
			if reply.Error != nil {
				return nil, mobiumerr.New(mobiumerr.DeviceServer, "%s: %s", method, reply.Error.Message)
			}
			return reply.Result, nil
		}
	}
}

// refusedEnvelope reads WebKit's refusal to pass a command on.
func refusedEnvelope(method string, refusal any) error {
	e, _ := refusal.(map[string]any)
	text, _ := e["message"].(string)
	if strings.Contains(text, "Missing target") {
		return errTargetMissing
	}
	return mobiumerr.New(mobiumerr.DeviceServer, "%s: %s", method, text)
}

// evalGroup is the object group Evaluate's handles are kept in, released
// once each call has its value.
const evalGroup = "mobium-eval"

// iosEvalResult is a Runtime.evaluate, awaitPromise or callFunctionOn reply.
type iosEvalResult struct {
	Result struct {
		Type        string          `json:"type"`
		Value       json.RawMessage `json:"value"`
		Description string          `json:"description"`
		ObjectID    string          `json:"objectId"`
		ClassName   string          `json:"className"`
	} `json:"result"`
	// WebKit reports a thrown exception inside a successful reply, the
	// same trap CDP has: no error field is not evidence the script ran.
	WasThrown bool `json:"wasThrown"`
}

// Evaluate runs an expression in the page and returns its value as a string.
//
// A promise is awaited, as it is over CDP. WebKit's Runtime.evaluate has no
// awaitPromise parameter and ignores one sent, so it answered `{}` for every
// async expression — the promise itself, by value. So the expression is
// evaluated to a handle, a promise is awaited with Runtime.awaitPromise, and
// any other object is read back by value. CHALLENGES 201.
func (s *IOSSession) Evaluate(ctx context.Context, expression string) (string, error) {
	return s.evaluateIn(ctx, 0, expression)
}

// evaluateIn is Evaluate in one frame's execution context; 0 is the page's.
func (s *IOSSession) evaluateIn(ctx context.Context, contextID int, expression string) (string, error) {
	params := map[string]any{
		"expression":  expression,
		"objectGroup": evalGroup,
	}
	if contextID != 0 {
		params["contextId"] = contextID
	}
	r, err := s.evalCall(ctx, "Runtime.evaluate", params)
	if err != nil {
		return "", err
	}
	if id := r.Result.ObjectID; id != "" && !r.WasThrown {
		defer func() {
			_, _ = s.call(ctx, "Runtime.releaseObjectGroup", map[string]any{"objectGroup": evalGroup})
		}()
		if r.Result.ClassName == "Promise" {
			r, err = s.evalCall(ctx, "Runtime.awaitPromise", map[string]any{
				"promiseObjectId": id,
				"returnByValue":   true,
			})
		} else {
			r, err = s.evalCall(ctx, "Runtime.callFunctionOn", map[string]any{
				"objectId":            id,
				"functionDeclaration": "function() { return this; }",
				"returnByValue":       true,
			})
		}
		if err != nil {
			return "", err
		}
	}
	if r.WasThrown {
		msg := r.Result.Description
		if msg == "" {
			msg = string(r.Result.Value)
		}
		return "", mobiumerr.New(mobiumerr.DeviceServer, "page script failed: %s", firstLine(msg))
	}
	if r.Result.Type == "string" {
		var str string
		if json.Unmarshal(r.Result.Value, &str) == nil {
			return str, nil
		}
	}
	return string(r.Result.Value), nil
}

func (s *IOSSession) evalCall(ctx context.Context, method string, params map[string]any) (*iosEvalResult, error) {
	raw, err := s.call(ctx, method, params)
	if err != nil {
		return nil, err
	}
	var r iosEvalResult
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// LayoutMetrics reads the page's visual viewport.
//
// iOS has no Page.getLayoutMetrics, and it does not need one: `innerWidth` and
// `innerHeight` *are* the visual viewport, so the distinction that produced
// defect 6 on Android cannot be got wrong here. Asking the page directly is
// both simpler and more correct.
func (s *IOSSession) LayoutMetrics(ctx context.Context) (*Metrics, error) {
	raw, err := s.Evaluate(ctx, `JSON.stringify([window.innerWidth, window.innerHeight,
		window.visualViewport && visualViewport.scale > 1.01 ? visualViewport.pageLeft - scrollX : 0,
		window.visualViewport && visualViewport.scale > 1.01 ? visualViewport.pageTop - scrollY : 0])`)
	if err != nil {
		return nil, err
	}
	var wh []float64
	if err := json.Unmarshal([]byte(raw), &wh); err != nil || len(wh) != 4 {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "the page reported its viewport as %q", raw)
	}
	if wh[0] <= 0 {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "the page reported a zero-width viewport")
	}
	return &Metrics{CSSWidth: wh[0], CSSHeight: wh[1], OffsetX: wh[2], OffsetY: wh[3]}, nil
}

// Map returns the page's actionable elements.
func (s *IOSSession) Map(ctx context.Context) ([]Element, error) {
	els, _, err := mapAll(ctx, s)
	return els, err
}

// Text returns the page's visible text.
func (s *IOSSession) Text(ctx context.Context) (string, error) { return pageText(ctx, s) }

// Healthy reports whether the page still answers.
func (s *IOSSession) Healthy(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := s.Evaluate(ctx, "1")
	return err == nil
}

// Close detaches from the page.
//
// `_rpc_forwardDidClose:` matters and is easy to skip, because nothing
// complains if you do — until the next attach. Target.targetCreated is
// announced once per page per connection, so a page left open on a held
// connection cannot be attached to again: the second setup is accepted and
// simply never announces a target, and the failure reads as "the page never
// announced a target" on a page that is plainly there. Saying goodbye is what
// makes the next hello work.
//
// The inspector connection itself is deliberately left open — it is shared
// with the session that owns it, and dropping it would cost ten seconds the
// next time anything needed it. The session closes that.
func (s *IOSSession) Close() error {
	err := s.in.send("_rpc_forwardDidClose:", map[string]any{
		"WIRConnectionIdentifierKey":  s.in.id,
		"WIRApplicationIdentifierKey": s.app,
		"WIRPageIdentifierKey":        s.page,
		"WIRSenderKey":                s.in.id,
	})
	s.mu.Lock()
	s.targetID = ""
	if s.done != nil {
		close(s.done)
		s.done = nil
	}
	s.mu.Unlock()
	return err
}
