package webview

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// fakeEval stands in for a page, recording what was evaluated and replying
// with whatever the test wants.
type fakeEval struct {
	scripts []string
	replies []string
	err     error
}

func (f *fakeEval) Evaluate(_ context.Context, script string) (string, error) {
	f.scripts = append(f.scripts, script)
	if f.err != nil {
		return "", f.err
	}
	if len(f.replies) == 0 {
		return "", nil
	}
	r := f.replies[0]
	f.replies = f.replies[1:]
	return r, nil
}

// TestInstallScriptDoesNotClobber guards the two decisions that separate this
// from the recipe everyone publishes.
func TestInstallScriptDoesNotClobber(t *testing.T) {
	f := &fakeEval{replies: []string{"installed"}}
	if err := InstallConsole(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	script := f.scripts[0]

	// The original console methods must still be called, or the browser's own
	// devtools go quiet and anyone debugging by hand loses their logs.
	if !strings.Contains(script, "original.apply(console, arguments)") {
		t.Error("the shim swallows console output instead of passing it on")
	}
	// window.onerror is the page's: one set here is replaced by the page's own
	// assignment, and one set after it would replace the page's.
	if strings.Contains(script, "window.onerror") {
		t.Error("the shim touches window.onerror, which is the page's")
	}
	if !strings.Contains(script, `window.addEventListener("error"`) {
		t.Error("the shim does not listen for uncaught errors")
	}
	// Installing twice must not wrap the console twice, or every message
	// would be recorded once per installation.
	if !strings.Contains(script, `if (window.__mobiumConsole) { return "already"; }`) {
		t.Error("the shim is not idempotent")
	}
	// The buffer lives in the page under test; unbounded growth would be this
	// tool changing the thing it is measuring.
	if !strings.Contains(script, "buf.shift()") {
		t.Error("the buffer is unbounded")
	}
	if strings.Contains(script, "__LIMIT__") {
		t.Error("the buffer limit was not substituted")
	}
}

// TestConsoleFiltersInThePage: filtering after the drain would be shorter and
// would quietly destroy the entries at other levels — asking for errors would
// throw away the warnings and nothing would say so.
func TestConsoleFiltersInThePage(t *testing.T) {
	f := &fakeEval{replies: []string{`[{"level":"error","text":"boom","time":1}]`}}
	got, err := Console(context.Background(), f, "error")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Text != "boom" {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(f.scripts[0], `const want = "error"`) {
		t.Error("the level was not passed into the page")
	}
	if !strings.Contains(f.scripts[0], "for (const e of keep) { buf.push(e); }") {
		t.Error("entries at other levels are not put back")
	}
}

// TestConsoleReinstallsAfterNavigation: a navigation replaces the document,
// taking the buffer and the wrapped console with it. Without reinstalling,
// logs would stop after the first link was followed, silently.
func TestConsoleReinstallsAfterNavigation(t *testing.T) {
	f := &fakeEval{replies: []string{"null", "installed"}}
	got, err := Console(context.Background(), f, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("reported %d entries from a page that had none captured", len(got))
	}
	if len(f.scripts) != 2 {
		t.Fatalf("made %d calls, want a drain then an install", len(f.scripts))
	}
	if !strings.Contains(f.scripts[1], "__mobiumConsole = buf") {
		t.Error("the second call was not an install")
	}
}

func TestConsoleSurfacesABrokenBuffer(t *testing.T) {
	f := &fakeEval{replies: []string{"not json at all"}}
	if _, err := Console(context.Background(), f, ""); err == nil {
		t.Error("accepted a console buffer that is not JSON")
	}
	f = &fakeEval{err: errors.New("page is gone")}
	if _, err := Console(context.Background(), f, ""); err == nil {
		t.Error("swallowed an evaluate failure")
	}
}

// TestConsoleRunsAtEveryLoad: Chrome takes the capture as a script for every
// new document, and only once its Page domain is enabled — the script was
// accepted without it and never ran (CHALLENGES 427). The script is the
// capture itself, so a page's load-time output is buffered before the
// page's own scripts run.
func TestConsoleRunsAtEveryLoad(t *testing.T) {
	up := websocket.Upgrader{}
	var methods []string
	var source string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			var m struct {
				ID     int                    `json:"id"`
				Method string                 `json:"method"`
				Params map[string]interface{} `json:"params"`
			}
			if err := c.ReadJSON(&m); err != nil {
				return
			}
			methods = append(methods, m.Method)
			if s, ok := m.Params["source"].(string); ok {
				source = s
			}
			_ = c.WriteJSON(map[string]interface{}{"method": "Page.frameNavigated"}) // an event first
			_ = c.WriteJSON(map[string]interface{}{"id": m.ID, "result": map[string]interface{}{}})
		}
	}))
	defer srv.Close()
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if resp != nil {
		resp.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{conn: conn}
	defer s.Close()
	if !ConsoleAtLoad(context.Background(), s) {
		t.Fatal("the page did not take the script")
	}
	if strings.Join(methods, ",") != "Page.enable,Page.addScriptToEvaluateOnNewDocument" {
		t.Errorf("sent %v", methods)
	}
	if !strings.Contains(source, "window.__mobiumConsole") || strings.Contains(source, "__LIMIT__") {
		t.Errorf("the script registered is not the capture: %.80q", source)
	}

	if ConsoleAtLoad(context.Background(), struct{ Page }{}) {
		t.Error("a page with no way to run a script at load said it took one")
	}
}
