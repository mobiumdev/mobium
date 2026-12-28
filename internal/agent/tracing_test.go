package agent

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/trace"
	"github.com/mobiumdev/mobium/internal/uitree"
)

func traceOf(t *testing.T, st *sessionTrace) string {
	t.Helper()
	raw, err := st.rec.Zip()
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	for _, f := range zr.File {
		if f.Name == "trace.trace" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			return string(b)
		}
	}
	t.Fatal("no trace.trace")
	return ""
}

// A call is traced on the device it names, or the one device with a trace
// running; with two and none named, it is not guessed.
func TestACallIsTracedOnItsDevice(t *testing.T) {
	h := NewHandlers()
	a := &session{dev: &device.Device{Serial: "A"}, trace: &sessionTrace{rec: trace.New(trace.Options{})}}
	b := &session{dev: &device.Device{Serial: "B"}}
	h.sessions["a"], h.sessions["b"] = a, b
	if got := h.tracedSession(map[string]interface{}{}); got != a {
		t.Error("the one traced device was not picked")
	}
	if got := h.tracedSession(map[string]interface{}{"device": "B"}); got != nil {
		t.Error("a call on an untraced device was traced")
	}
	b.trace = &sessionTrace{rec: trace.New(trace.Options{})}
	if got := h.tracedSession(map[string]interface{}{}); got != nil {
		t.Error("two traced devices and none named: guessed one")
	}
	if got := h.tracedSession(map[string]interface{}{"device": "B"}); got != b {
		t.Error("the named device was not picked")
	}
}

// Typed text is not among a call's arguments in a trace, only its length
// (a password is nowhere in it: its result does not echo it); a tap's point does,
// typing's absent point does not, and a failure is recorded as one.
func TestATraceKeepsNoTypedText(t *testing.T) {
	st := &sessionTrace{rec: trace.New(trace.Options{})}
	s := &session{dev: fakeDevice(), driver: &fakeDriver{}, trace: st}
	h := NewHandlers()

	id := traceBefore(st, "app_fill", map[string]interface{}{"target": "testid=password", "text": "Sup3rSecret!"}, nil)
	h.traceAfter(s, st, id, true, Result("filled", EntryView{Action: "fill", Target: "testid=password"}), nil)
	id = traceBefore(st, "app_tap", map[string]interface{}{"target": "@e3"}, nil)
	h.traceAfter(s, st, id, true, Result("tapped", ActionView{Action: "tap", X: 540, Y: 1200}), nil)
	id = traceBefore(st, "app_tap", map[string]interface{}{"x": 0, "y": 0}, nil)
	h.traceAfter(s, st, id, true, Result("tapped", ActionView{Action: "tap"}), nil)
	id = traceBefore(st, "app_tap", map[string]interface{}{"target": "@e9"}, nil)
	h.traceAfter(s, st, id, true, nil, errors.New("no element matches @e9"))

	out := traceOf(t, st)
	if strings.Contains(out, "Sup3rSecret") {
		t.Fatal("the typed text is in the trace")
	}
	// The record format's names, which player.vibium.dev reads to say what a step
	// typed into: the element, and the text as a dot a character.
	for _, want := range []string{`"selector":"testid=password"`, `"value":"••••••••••••"`, `"selector":"@e3"`} {
		if !strings.Contains(out, want) {
			t.Errorf("the trace has no %s", want)
		}
	}
	for _, want := range []string{`"(12 characters, not recorded)"`, `"title":"fill testid=password"`,
		`"point":{"x":540,"y":1200}`, `"point":{"x":0,"y":0}`, `"message":"no element matches @e9"`} {
		if !strings.Contains(out, want) {
			t.Errorf("the trace has no %s", want)
		}
	}
	if strings.Count(out, `"type":"input"`) != 2 {
		t.Errorf("want two input events, the taps':\n%s", out)
	}
}

// Every tool that types has its text left out.
func TestNoTypingToolIsTracedWithItsText(t *testing.T) {
	st := &sessionTrace{rec: trace.New(trace.Options{})}
	for _, tool := range []string{"app_type", "app_fill", "app_alert", "app_keyboard"} {
		st.rec.After(traceBefore(st, tool, map[string]interface{}{"text": "Sup3rSecret!"}, nil), nil, "")
	}
	typed := map[string]interface{}{"target": "css=#pw", "text": "Sup3rSecret!"}
	batch := map[string]interface{}{"steps": []interface{}{
		map[string]interface{}{"name": "app_fill", "arguments": typed},
		map[string]interface{}{"name": "app_tap", "arguments": map[string]interface{}{"target": "css=#go"}},
		map[string]interface{}{"name": "app_fill", "args": typed},
		map[string]interface{}{"name": "app_fill", "arguments": "Sup3rSecret!"},
		map[string]interface{}{"name": "fill", "arguments": typed},
		map[string]interface{}{"name": "app_fill", "arguments": map[string]interface{}{"value": "Sup3rSecret!", "text": 7777777}},
	}}
	st.rec.After(traceBefore(st, "app_batch", batch, nil), nil, "")
	for tool, args := range map[string]map[string]interface{}{
		"fill": typed, "app_input": {"name": "Sup3rSecret!", "target": "Sup3rSecret!"}, "app_tap": typed,
		"app_batch": {"actions": batch["steps"]}, "app_clipboard": {"action": "set", "text": "Sup3rSecret"},
	} {
		st.rec.After(traceBefore(st, tool, args, nil), nil, "")
	}
	out := traceOf(t, st)
	if strings.Contains(out, "Sup3rSecret") || strings.Contains(out, "7777777") || strings.Count(out, "(12 characters, not recorded)") != 5 || !strings.Contains(out, "css=#go") {
		t.Errorf("want the typing calls and a batch, and no text:\n%s", out)
	}
	if typed["text"] != "Sup3rSecret!" {
		t.Error("the call itself lost its text")
	}
}

// A call whose _meta marks it untraced stays out of a trace running on its
// device: mobium test's own screenshots and maps, taken for its report, are
// the runner looking, not the test acting. Any other call is recorded.
func TestAnUntracedCallStaysOutOfTheTrace(t *testing.T) {
	h := NewHandlers()
	st := &sessionTrace{rec: trace.New(trace.Options{})}
	h.sessions["a"] = &session{dev: &device.Device{Serial: "A"}, trace: st}
	_, _ = h.CallMeta("app_no_such_tool", map[string]interface{}{"device": "A"}, map[string]interface{}{MetaUntraced: true})
	if n := st.rec.Calls(); n != 0 {
		t.Fatalf("an untraced call was recorded: %d calls", n)
	}
	_, _ = h.Call("app_no_such_tool", map[string]interface{}{"device": "A"})
	if n := st.rec.Calls(); n != 1 {
		t.Errorf("an ordinary call was not recorded: %d calls", n)
	}
}

// What an expect asserts reaches the trace beside the read's arguments, as
// "assertion": without it an expect was a bare read there, and a test made
// from the trace checked nothing.
func TestAnExpectsAssertionIsTraced(t *testing.T) {
	h := NewHandlers()
	st := &sessionTrace{rec: trace.New(trace.Options{})}
	h.sessions["a"] = &session{dev: &device.Device{Serial: "A"}, trace: st}
	assertion := map[string]interface{}{"field": "state", "equals": "foreground", "attempt": 1}
	_, _ = h.CallMeta("app_no_such_tool", map[string]interface{}{"device": "A", "app": "x"},
		map[string]interface{}{MetaExpect: assertion})
	_, _ = h.Call("app_no_such_tool", map[string]interface{}{"device": "A"})
	out := traceOf(t, st)
	if !strings.Contains(out, `"assertion":{"attempt":1,"equals":"foreground","field":"state"}`) {
		t.Errorf("the trace has no assertion:\n%s", out)
	}
	if n := strings.Count(out, `"assertion"`); n != 1 {
		t.Errorf("%d calls carry an assertion, want the expect's one", n)
	}
}

// In a page's context a field of the page is drawn over a step without its
// text, and everything else as it reads (CHALLENGES 512).
func TestATracesMapLeavesOutAPagesFields(t *testing.T) {
	tree, err := uitree.ParseAndroid([]byte(`<hierarchy rotation="0"><node class="android.widget.FrameLayout" package="a" bounds="[0,0][1080,2400]">
<node class="android.widget.EditText" package="a" text="address" clickable="true" enabled="true" bounds="[0,0][1080,200]"/>
<node class="android.webkit.WebView" package="a" bounds="[0,200][1080,2400]">
<node class="android.widget.EditText" package="a" text="hunter2" clickable="true" enabled="true" bounds="[0,300][500,400]"/>
<node class="android.widget.Button" package="a" text="Sign in" clickable="true" enabled="true" bounds="[0,500][500,600]"/>
</node></node></hierarchy>`))
	if err != nil {
		t.Fatal(err)
	}
	for inPage, want := range map[bool]string{false: "address|hunter2|Sign in", true: "address|a field of the page|Sign in"} {
		var labels []string
		for _, b := range traceBoxes(tree, inPage) {
			labels = append(labels, b.Label)
		}
		if got := strings.Join(labels, "|"); got != want {
			t.Errorf("in a page's context %v: %s, want %s", inPage, got, want)
		}
	}
}

// traceWindow is a desktop's: a 400x200 picture of a window, which is at the
// next of its places each time. With none left the picture is refused.
type traceWindow struct {
	*fakeDriver
	places []PointView
}

func (d *traceWindow) WindowShot(context.Context) ([]byte, int, int, error) {
	if len(d.places) == 0 {
		return nil, 0, 0, errors.New("no window")
	}
	at := d.places[0]
	d.places = d.places[1:]
	var buf bytes.Buffer
	err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 400, 200)))
	return buf.Bytes(), at.X, at.Y, err
}

// A desktop's picture is a window, so a step's outlines and its tap's dot are
// counted from the window's corner (CHALLENGES 541): the outlines in their
// own picture, the dot in the one before the tap, which it is drawn on. The
// screen's 350, 235 is tapped after reads calls, and the window is at places.
func TestADesktopsTraceIsDrawnOnItsWindow(t *testing.T) {
	tree, err := uitree.ParseAndroid([]byte(`<hierarchy rotation="0"><node class="android.widget.Button" package="a" text="Save" clickable="true" enabled="true" bounds="[300,210][400,260]"/></hierarchy>`))
	if err != nil {
		t.Fatal(err)
	}
	a, b := PointView{200, 160}, PointView{100, 110}
	const inA, inB = "left:25.000%;top:25.000%;width:25.000%;height:25.000%", "left:50.000%;top:50.000%;width:25.000%;height:25.000%"
	for name, c := range map[string]struct {
		reads    int
		places   []PointView
		noShots  bool
		dot, box string // box is the last picture's outline
	}{
		"after a read":             {1, []PointView{a, a}, false, `{"x":150,"y":75}`, inA},
		"the tap moves the window": {1, []PointView{a, b}, false, `{"x":150,"y":75}`, inB},
		"moved between two reads":  {2, []PointView{a, b, b}, false, `{"x":250,"y":125}`, inB},
		"first call, one picture":  {0, []PointView{b, a}, false, `{"x":250,"y":125}`, inB},
		"first call, none":         {0, nil, false, "", ""},
		"a trace without pictures": {1, []PointView{a, a}, true, `{"x":350,"y":235}`, ""},
	} {
		st := &sessionTrace{rec: trace.New(trace.Options{}), screenshots: !c.noShots, maps: true}
		s := &session{dev: fakeDevice(), trace: st,
			driver: &traceWindow{&fakeDriver{screens: []*uitree.Tree{tree}}, c.places}}
		h := NewHandlers()
		for i := 0; i < c.reads; i++ {
			id := traceBefore(st, "app_map", map[string]interface{}{}, nil)
			h.traceAfter(s, st, id, false, TextResult("Save"), nil)
		}
		id := traceBefore(st, "app_tap", map[string]interface{}{"target": "Save"}, nil)
		h.traceAfter(s, st, id, false, Result("tapped", ActionView{Action: "tap", X: 350, Y: 235}), nil)
		out := traceOf(t, st)
		if c.dot == "" && strings.Contains(out, `"type":"input"`) {
			t.Errorf("%s: a dot with no picture to place it on", name)
		}
		if c.dot != "" && !strings.Contains(out, `"point":`+c.dot) {
			t.Errorf("%s: the dot is not at %s", name, c.dot)
		}
		if i := strings.LastIndex(out, "left:"); c.box != "" && (i < 0 || !strings.HasPrefix(out[i:], c.box)) {
			t.Errorf("%s: the last outline is not at %s", name, c.box)
		}
	}
}
