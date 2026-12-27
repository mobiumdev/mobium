package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/jpeg"
	_ "image/png" // screenshots arrive as PNG
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/trace"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// app_trace: a session recorded as Vibium records one, into a zip in
// Vibium's record format, which player.vibium.dev opens. See internal/trace for
// the format. The recording itself happens in Call, which every front door
// goes through: while a device has a trace running, each call on it is a
// before/after pair, and after it the screen is kept with its map.

// Version is this binary's version, set by main, for a trace's header.
var Version = "dev"

// traceCapture bounds, after each call, the wait for the screen to settle,
// and separately the screenshot and map taken then, so a device that stops
// answering does not hold the call's answer for long.
const traceCapture = 10 * time.Second

// sessionTrace is a trace in progress on one device.
type sessionTrace struct {
	rec         *trace.Recorder
	screenshots bool
	maps        bool
	started     time.Time
	// window is where the last picture's window was, on a desktop.
	window *PointView
}

// TraceView is the result of app_trace.
type TraceView struct {
	Device  string `json:"device"`
	Tracing bool   `json:"tracing"`
	Calls   int    `json:"calls"`
	Elapsed string `json:"elapsed,omitempty"`
	Path    string `json:"path,omitempty"`
	Bytes   int    `json:"bytes,omitempty"`
	// Data is the zip, base64, on stop without a path — for a daemon on
	// another machine; the CLI and pipe ask for it and save it themselves.
	Data string `json:"data,omitempty"`
}

func (h *Handlers) traceTool(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	view := TraceView{Device: s.dev.Serial}
	switch action := stringArg(args, "action"); action {
	case "", "status":
		if s.trace == nil {
			if lost := lostNote(traceNoteKind, "trace", s.dev.Serial); lost != "" {
				return Result("not tracing — "+lost, view), nil
			}
			return Result("not tracing", view), nil
		}
		view.Tracing, view.Calls = true, s.trace.rec.Calls()
		view.Elapsed = time.Since(s.trace.started).Round(time.Millisecond).String()
		return Result(fmt.Sprintf("tracing for %s, %d calls so far", view.Elapsed, view.Calls), view), nil

	case "start":
		if s.trace != nil {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "a trace is already running on %s — stop it first "+
				"(app_trace with stop)", s.dev.Serial)
		}
		t := &sessionTrace{screenshots: true, maps: true, started: time.Now()}
		if v, ok := args["screenshots"].(bool); ok {
			t.screenshots = v
		}
		if v, ok := args["maps"].(bool); ok {
			t.maps = v
		}
		t.rec = trace.New(trace.Options{Name: stringArg(args, "name"), Device: s.dev.Serial,
			Platform: platformOf(s), Version: Version})
		s.trace = t
		writeNote(traceNoteKind, s.dev.Serial, audioNote{PID: os.Getpid(), Started: t.started})
		view.Tracing = true
		return Result("tracing: every call on "+s.dev.Serial+" is recorded until app_trace stop", view), nil

	case "stop":
		if s.trace == nil {
			if lost := lostNote(traceNoteKind, "trace", s.dev.Serial); lost != "" {
				removeNote(traceNoteKind, s.dev.Serial)
				return nil, mobiumerr.New(mobiumerr.Internal, "%s", lost).WithRemedy("a trace lives in the daemon " +
					"that started it: start a new one, and stop it before the session or the daemon ends")
			}
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "no trace is running on %s — start one with "+
				"app_trace start", s.dev.Serial)
		}
		path := stringArg(args, "path")
		if path == "" && !boolArg(args, "return_data") {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "app_trace stop needs a path to save the trace to, "+
				"a .zip")
		}
		t := s.trace
		s.trace = nil
		removeNote(traceNoteKind, s.dev.Serial)
		raw, err := t.rec.Zip()
		if err != nil {
			return nil, mobiumerr.New(mobiumerr.DeviceServer, "writing the trace: %w", err)
		}
		view.Calls, view.Bytes = t.rec.Calls(), len(raw)
		if path == "" {
			view.Data = base64.StdEncoding.EncodeToString(raw)
			return Result(fmt.Sprintf("trace of %d calls (%d bytes, in this answer)", view.Calls, view.Bytes), view), nil
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(abs, raw, 0o600); err != nil {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "cannot write the trace to %s: %w", abs, err)
		}
		view.Path = abs
		return Result(TraceSavedMessage(abs, view), view), nil
	default:
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "action must be start, stop or omitted, got %q", action)
	}
}

// TraceSavedMessage is app_trace stop's answer once the zip is saved, the
// same whether the daemon saved it or a remote caller did.
func TraceSavedMessage(path string, v TraceView) string {
	return fmt.Sprintf("saved a trace of %d calls to %s (%d bytes) — open it at https://player.vibium.dev", v.Calls, path, v.Bytes)
}

func platformOf(s *session) string {
	switch s.backend {
	case BackendWDA:
		return "ios"
	case BackendMac:
		return "macos"
	case BackendWindows:
		return "windows"
	}
	return "android"
}

// tracedSession is the session a call is recorded on: the device it names,
// or the one the daemon is pinned to, or — when it names none — the one
// device with a trace running. None when that is ambiguous.
func (h *Handlers) tracedSession(args map[string]interface{}) *session {
	serial := stringArg(args, "device")
	if serial == "" {
		serial = h.defaultDevice
	}
	var found *session
	for _, s := range h.sessions {
		if s.trace == nil || (serial != "" && s.dev.Serial != serial) {
			continue
		}
		if found != nil && found != s {
			return nil
		}
		found = s
	}
	return found
}

// traceBefore opens a call in the trace. The typed text is left out of the
// call's arguments, which cannot tell whether the field was a password
// (CHALLENGES 43); its length is kept. A password is left out everywhere —
// its result says "not echoed" and map redacts it — but other typed text is
// in the call's result and the screen after it, so the help says a password
// is not recorded, not typed text.
//
// assertion, when not nil, is what an expect asserts of this read
// (MetaExpect). It is kept beside the arguments, never among them: a tool's
// own argument may be called expect (app_audio's is).
func traceBefore(t *sessionTrace, name string, args map[string]interface{}, assertion interface{}) string {
	params := untyped(name, args)
	if assertion != nil {
		params["assertion"] = assertion
	}
	// The record format's name for the element acted on, which player.vibium.dev
	// reads — without it a fill showed as `Type "" into field`.
	if target, ok := params["target"].(string); ok && target != "" {
		params["selector"] = target
	}
	title := strings.TrimPrefix(name, "app_")
	for _, k := range []string{"target", "action", "app", "url", "key", "name"} {
		if v, ok := params[k].(string); ok && v != "" {
			title += " " + v
			break
		}
	}
	return t.rec.Before(name, title, params)
}

// schemaOf is a tool's input schema, or nil.
func schemaOf(name string) map[string]interface{} {
	for _, t := range GetToolSchemas() {
		if t.Name == name {
			return t.InputSchema
		}
	}
	return nil
}

// Untyped is a call's arguments as they may be shown: without the text it types.
func Untyped(name string, args map[string]interface{}) map[string]interface{} {
	return untyped(name, args)
}

// untyped is a copy of a call's arguments without the text it types, a batch's
// steps included, and without what its tool does not take, which may be that
// text under another name (CHALLENGES 513).
func untyped(name string, args map[string]interface{}) map[string]interface{} {
	params := map[string]interface{}{}
	takes, _ := schemaOf(name)["properties"].(map[string]interface{})
	for k, v := range args {
		if params[k] = v; takes[k] == nil {
			params[k] = "(not an argument, not recorded)"
		}
	}
	switch name {
	case "app_type", "app_fill", "app_alert", "app_keyboard", "app_clipboard":
		if text, ok := params["text"].(string); ok {
			n := len([]rune(text))
			params["text"] = fmt.Sprintf("(%d characters, not recorded)", n)
			// The record format's name for typed text, which player.vibium.dev
			// shows as "Type "…" into <selector>": a dot a character,
			// so it reads as masked and says how much was typed.
			params["value"] = strings.Repeat("•", min(n, 20))
		} else if params["text"] != nil {
			params["text"] = "(not text, not recorded)"
		}
	case "app_batch":
		raw, _ := params["steps"].([]interface{})
		steps := make([]interface{}, 0, len(raw))
		for _, r := range raw {
			step, _ := r.(map[string]interface{})
			tool, named := step["name"].(string)
			given, ok := step["arguments"].(map[string]interface{})
			if !named || schemaOf(tool) == nil || !ok && step["arguments"] != nil || len(step) > 2 {
				steps = append(steps, "(not a step, not recorded)")
				continue
			}
			kept := map[string]interface{}{"name": tool}
			if ok {
				kept["arguments"] = untyped(tool, given)
			}
			steps = append(steps, kept)
		}
		params["steps"] = steps
	}
	return params
}

// traceSettle bounds the wait for the screen to stop changing after an
// action, before its frame is kept, and traceSettlePause is between reads.
var traceSettle, traceSettlePause = 2 * time.Second, 300 * time.Millisecond

// traceAfter closes a call and keeps the screen as it is after it. After an
// action that is the screen once it has stopped changing: a launch returns
// before the app has drawn, and its frame was blank — which both viewers
// show at the next step, the screen it acted on. Read-only calls change
// nothing, and are kept at once.
func (h *Handlers) traceAfter(s *session, t *sessionTrace, id string, settle bool, res *ToolsCallResult, err error) {
	result := ""
	if res != nil && len(res.Content) > 0 {
		result = res.Content[0].Text
	}
	if res != nil && res.StructuredContent != nil {
		var at struct {
			Action string `json:"action"`
			X, Y   *int
		}
		if raw, merr := json.Marshal(res.StructuredContent); merr == nil && json.Unmarshal(raw, &at) == nil &&
			at.Action != "" && at.X != nil && at.Y != nil && (*at.X != 0 || *at.Y != 0) {
			// Only a point the action touched: typing reports none, and a
			// dot at the corner would say it tapped there.
			// On a desktop the picture is a window, and the point is counted
			// from its corner, as the boxes are (CHALLENGES 541): the last
			// picture's, which the action found and the viewers draw it on.
			// A trace's first call has none, and waits for its own; with no
			// picture there is nothing to place it on.
			_, desktop := s.driver.(mobiumdriver.WindowShooter)
			switch {
			case !desktop || !t.screenshots:
				t.rec.Input(id, *at.X, *at.Y, nil)
			case t.window != nil:
				t.rec.Input(id, *at.X-t.window.X, *at.Y-t.window.Y, nil)
			default:
				defer func() {
					if t.window != nil {
						t.rec.Input(id, *at.X-t.window.X, *at.Y-t.window.Y, nil)
					}
				}()
			}
		}
	}
	t.rec.After(id, err, result)
	if !t.screenshots {
		return
	}
	// A phone's home screen is its owner's, and is not recorded (CHALLENGES
	// 465).
	if hs, ok := s.driver.(mobiumdriver.PhoneHomeScreen); ok {
		hctx, hcancel := context.WithTimeout(context.Background(), traceCapture)
		home, herr := hs.OnPhoneHomeScreen(hctx)
		hcancel()
		if herr == nil && home {
			t.rec.LeftOut(id, "the phone's home screen is not recorded")
			return
		}
	}
	var settled *uitree.Tree
	if settle && err == nil {
		sctx, scancel := context.WithTimeout(context.Background(), traceCapture)
		settled = settledTree(sctx, s)
		scancel()
	}
	// The capture's own budget, after the settle's: one read of the iPhone
	// 15 Plus's home screen takes 6.4s, two of them outlasted a budget the
	// two shared, and the screenshot after them failed — every trace on the
	// phone began with a call that had no frame. CHALLENGES 270.
	ctx, cancel := context.WithTimeout(context.Background(), traceCapture)
	defer cancel()
	png, at, serr := pictureOf(ctx, s.driver)
	if serr != nil || len(png) == 0 {
		return
	}
	img, derr := uitree.DecodeShot(png)
	if derr != nil {
		return
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70}) != nil {
		return
	}
	var boxes []trace.Box
	if t.maps {
		tree, terr := settled, error(nil)
		if tree == nil {
			tree, terr = s.driver.Snapshot(ctx)
		}
		if terr == nil {
			boxes = traceBoxes(tree, s.web != nil)
		}
	}
	if at != nil {
		t.window = at
		for i := range boxes {
			boxes[i].X1, boxes[i].X2 = boxes[i].X1-at.X, boxes[i].X2-at.X
			boxes[i].Y1, boxes[i].Y2 = boxes[i].Y1-at.Y, boxes[i].Y2-at.Y
		}
	}
	b := img.Bounds()
	t.rec.Frame(id, buf.Bytes(), b.Dx(), b.Dy(), boxes)
}

// traceBoxes is the map drawn over a step's screenshot. In a page's context
// a field of the page is drawn without its text: the platform does not mark
// a password the page has shown, or one it draws as dots, as the page's own
// map knows them (CHALLENGES 512).
func traceBoxes(tree *uitree.Tree, inPage bool) []trace.Box {
	var pages []uitree.Rect
	if inPage {
		tree.Walk(func(n *uitree.Node) bool {
			if strings.HasSuffix(n.ShortClass(), webviewClass) {
				pages = append(pages, n.Bounds)
			}
			return true
		})
	}
	var boxes []trace.Box
	for _, e := range tree.Map() {
		label := e.Label
		for _, p := range pages {
			if e.Role == "input" && overlap(p, e.Bounds) > 0 {
				label = "a field of the page"
			}
		}
		boxes = append(boxes, trace.Box{Ref: e.Ref, Label: label, Role: e.Role,
			X1: e.Bounds.X1, Y1: e.Bounds.Y1, X2: e.Bounds.X2, Y2: e.Bounds.Y2})
	}
	return boxes
}

// settledTree reads the screen until two reads a pause apart map the same,
// or traceSettle has passed, and returns the last read: what mobium test's
// settledMap does for its own report. A screen with a clock never agrees,
// and its last read is as good as any.
func settledTree(ctx context.Context, s *session) *uitree.Tree {
	key := func(t *uitree.Tree) string {
		var b strings.Builder
		for _, e := range t.Map() {
			fmt.Fprintf(&b, "%s|%s|%v\n", e.Line(), e.Bounds, e.Checked)
		}
		return b.String()
	}
	last, err := s.driver.Snapshot(ctx)
	if err != nil {
		return nil
	}
	end := time.Now().Add(traceSettle)
	for time.Now().Before(end) {
		select {
		case <-ctx.Done():
			return last
		case <-time.After(traceSettlePause):
		}
		now, err := s.driver.Snapshot(ctx)
		if err != nil {
			return last
		}
		if key(now) == key(last) {
			return now
		}
		last = now
	}
	return last
}
