package mobiumdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/uitree"
)

// focusApp is a Compose form as UiAutomator2 serves it: fields a and b take
// text without focus, a click gives focus, and /keys writes to what has it.
type focusApp struct {
	focus string
	text  map[string]string
	// advance moves focus to b when a is filled, as a one-time code's boxes do.
	advance bool
	log     []string
}

func (a *focusApp) driver(t *testing.T) (*UIA2, func() string) {
	t.Helper()
	a.text = map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)
		answer := func(v interface{}) { json.NewEncoder(w).Encode(map[string]interface{}{"value": v}) }
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/session/S1/"), "/")
		switch {
		case r.URL.Path == "/session/S1/element":
			answer(map[string]string{"ELEMENT": body["selector"].(string)})
		case r.URL.Path == "/session/S1/element/active":
			if a.focus == "" {
				answer(map[string]string{"error": "no such element", "message": "none"})
				return
			}
			answer(map[string]string{"ELEMENT": a.focus})
		case r.URL.Path == "/session/S1/keys":
			a.text[a.focus] = body["text"].(string)
			a.log = append(a.log, "keys "+a.focus)
			answer(nil)
		case len(parts) == 3 && parts[2] == "click":
			a.focus = parts[1]
			a.log = append(a.log, "click "+parts[1])
			answer(nil)
		case len(parts) == 3 && parts[2] == "value":
			a.text[parts[1]] = body["text"].(string)
			a.log = append(a.log, "value "+parts[1])
			if a.advance && parts[1] == "a" {
				a.focus = "b"
			}
			answer(nil)
		case len(parts) == 3 && parts[2] == "text":
			answer(a.text[parts[1]])
		case len(parts) == 4 && parts[3] == "focused":
			answer(fmt.Sprint(a.focus == parts[1]))
		default:
			answer(nil)
		}
	}))
	t.Cleanup(srv.Close)
	c := newW3CClient(5 * time.Second)
	c.setBase(srv.URL)
	c.sessionID = "S1"
	adb, _ := fakeADB(t, "exit 0")
	return &UIA2{w3c: c, adb: adb}, func() string { return strings.Join(a.log, ", ") }
}

func composeForm(t *testing.T, focused string) map[string]*uitree.Node {
	t.Helper()
	src := "<hierarchy><android.widget.FrameLayout>"
	for _, id := range []string{"a", "b"} {
		src += fmt.Sprintf(`<android.widget.EditText resource-id=%q focused="%t" drawing-order="0" actions="ACTION_FOCUS,ACTION_SET_TEXT" />`, id, id == focused)
	}
	tree, err := uitree.ParseAndroid([]byte(src + "</android.widget.FrameLayout></hierarchy>"))
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]*uitree.Node{}
	for _, n := range tree.All() {
		if n.TestID != "" {
			fields[n.TestID] = n
		}
	}
	return fields
}

// A key or text after a fill goes to the field filled, and to the field the
// app moved focus to when it did (CHALLENGES 509).
func TestUIA2KeyboardAfterAFillWithoutFocus(t *testing.T) {
	ctx := context.Background()
	key := func(u *UIA2) error { return u.PressKeyboardKey(ctx, "enter") }
	text := func(u *UIA2) error { _, err := u.TypeIntoFocus(ctx, "2"); return err }
	for _, tc := range []struct {
		name    string
		focused string
		advance bool
		then    func(*UIA2) error
		want    string
	}{
		// Set again after the click, which leaves the cursor mid-text.
		{"a key", "", false, key, "value a, click a, value a"},
		{"text", "", false, text, "value a, click a, value a, keys a"},
		{"another field had focus", "b", false, key, "value a, click a, value a"},
		{"a key, the app moved focus", "", true, key, "value a"},
		{"text, the app moved focus", "", true, text, "value a, keys b"},
	} {
		app := &focusApp{focus: tc.focused, advance: tc.advance}
		u, log := app.driver(t)
		if err := u.SetText(ctx, composeForm(t, tc.focused)["a"], "1"); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if err := tc.then(u); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if got := log(); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Anything that can move focus or change the screen lets the field go: a
// click on it then could land on another screen.
func TestUIA2LetsAFilledFieldGo(t *testing.T) {
	// The fake phone answers nothing, so no call is left to wait for it.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := Point{X: 1, Y: 1}
	for name, act := range map[string]func(*UIA2){
		"Tap":           func(u *UIA2) { u.Tap(ctx, 1, 1) },
		"LongPress":     func(u *UIA2) { u.LongPress(ctx, 1, 1, 0) },
		"DoubleTap":     func(u *UIA2) { u.DoubleTap(ctx, 1, 1) },
		"MultiTap":      func(u *UIA2) { u.MultiTap(ctx, []Point{p, p}) },
		"PressTap":      func(u *UIA2) { u.PressTap(ctx, p, p, 0) },
		"PressDrag":     func(u *UIA2) { u.PressDrag(ctx, p, p, p, 0, 0) },
		"Swipe":         func(u *UIA2) { u.Swipe(ctx, 1, 1, 2, 2, 0) },
		"Drag":          func(u *UIA2) { u.Drag(ctx, 1, 1, 2, 2, 0, 0) },
		"Pinch":         func(u *UIA2) { u.Pinch(ctx, 1, 1, 2, 2, 0) },
		"Press":         func(u *UIA2) { u.Press(ctx, "back") },
		"Launch":        func(u *UIA2) { u.Launch(ctx, "com.x") },
		"LaunchOptions": func(u *UIA2) { u.LaunchOptions(ctx, "com.x", LaunchOptions{}) },
		"LaunchGrayBox": func(u *UIA2) { u.LaunchGrayBox(ctx, "com.x") },
		"Terminate":     func(u *UIA2) { u.Terminate(ctx, "com.x") },
		"ClearData":     func(u *UIA2) { u.ClearData(ctx, "com.x") },
		"OpenURL":       func(u *UIA2) { u.OpenURL(ctx, "x://y") },
		"OpenURLIn":     func(u *UIA2) { u.OpenURLIn(ctx, "x://y", "com.x") },
		"AnswerAlert":   func(u *UIA2) { u.AnswerAlert(ctx, true) },
	} {
		t.Run(name, func(t *testing.T) {
			u, _ := (&focusApp{}).driver(t)
			u.filled = filledField{el: "a"}
			act(u)
			if u.filled.el != "" {
				t.Errorf("still holds %q", u.filled.el)
			}
		})
	}
}
