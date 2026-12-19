package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
	"github.com/mobiumdev/mobium/internal/webview"
)

// keyboardDriver is a device with a soft keyboard and one focused field.
type keyboardDriver struct {
	fakeDriver
	shown   bool
	field   *mobiumdriver.FocusedField
	pressed []string
	hides   int
	// rewrites has the field not read back as typed.
	rewrites bool
}

func (k *keyboardDriver) KeyboardShown(ctx context.Context) (bool, error) { return k.shown, nil }
func (k *keyboardDriver) FocusedField(ctx context.Context) (*mobiumdriver.FocusedField, error) {
	return k.field, nil
}
func (k *keyboardDriver) TypeIntoFocus(ctx context.Context, text string) (*mobiumdriver.FocusedField, error) {
	if k.field == nil {
		return nil, mobiumdriver.ErrNoFocus
	}
	k.field.Value += text
	if k.rewrites {
		return k.field, mobiumerr.New(mobiumerr.NotConfirmed, "typed %q into %s and it holds %q", text, k.field.ID, k.field.Value)
	}
	return k.field, nil
}
func (k *keyboardDriver) PressKeyboardKey(ctx context.Context, key string) error {
	k.pressed = append(k.pressed, key)
	return nil
}
func (k *keyboardDriver) HideKeyboard(ctx context.Context) error {
	k.hides++
	k.shown = false
	return nil
}

var _ mobiumdriver.Keyboard = (*keyboardDriver)(nil)

// kbCall runs app_keyboard against a fake session, as the other handler
// tests do through their …On variants.
type kbCall func(args map[string]interface{}) (*ToolsCallResult, error)

func withKeyboard(t *testing.T, d *keyboardDriver) kbCall {
	t.Helper()
	d.screens = []*uitree.Tree{{Root: &uitree.Node{Class: "android.widget.FrameLayout", Package: "com.example"}}}
	h := NewHandlers()
	h.implicitWait = 0
	h.settleWindow = 0
	s := &session{dev: fakeDevice(), driver: d, backend: BackendUIA2}
	return func(args map[string]interface{}) (*ToolsCallResult, error) {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		return h.keyboardOn(ctx, s, args)
	}
}

func TestKeyboardArgumentsAreChecked(t *testing.T) {
	h := withKeyboard(t, &keyboardDriver{shown: true})
	if _, err := h(map[string]interface{}{"hide": true, "text": "x"}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("hide with text gave %v", err)
	}
	if _, err := h(map[string]interface{}{"key": "tab"}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("tab — two meanings, deliberately absent — gave %v", err)
	}
}

// Hiding an already-hidden keyboard must send nothing: on Android the key
// that hides it is Back, which with no keyboard up navigates the app.
func TestHidingAHiddenKeyboardSendsNothing(t *testing.T) {
	d := &keyboardDriver{shown: false}
	h := withKeyboard(t, d)
	res, err := h(map[string]interface{}{"hide": true})
	if err != nil {
		t.Fatal(err)
	}
	if d.hides != 0 || !strings.Contains(textOf(res), "already hidden") {
		t.Errorf("hides = %d, result %q", d.hides, textOf(res))
	}
	d.shown = true
	if _, err := h(map[string]interface{}{"hide": true}); err != nil || d.hides != 1 {
		t.Errorf("a shown keyboard: hides = %d, err = %v", d.hides, err)
	}
}

// A password field's value is typed into and never shown, in the text or
// the structured result — the rule every path that surfaces text follows.
func TestAPasswordIsNeverShown(t *testing.T) {
	d := &keyboardDriver{shown: true, field: &mobiumdriver.FocusedField{ID: "password", Password: true}}
	h := withKeyboard(t, d)
	res, err := h(map[string]interface{}{"text": "hunter2"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(textOf(res), "hunter2") {
		t.Errorf("the text shows the password: %q", textOf(res))
	}
	view := res.StructuredContent.(KeyboardView)
	if view.Focused == nil || strings.Contains(view.Focused.Value, "hunter2") || !view.Focused.Password || view.Typed != "" {
		t.Errorf("the structured result shows the password: typed %q, %+v", view.Typed, view.Focused)
	}
}

func TestTypingWithNothingFocusedNamesTheWayThrough(t *testing.T) {
	h := withKeyboard(t, &keyboardDriver{shown: false})
	_, err := h(map[string]interface{}{"text": "x"})
	if mobiumerr.CodeOf(err) != mobiumerr.NoSuchElement || !strings.Contains(err.Error(), "app_type") {
		t.Errorf("err = %v", err)
	}
}

// typeDriver accepts typing into any node.
type typeDriver struct {
	fakeDriver
	typed string
}

func (d *typeDriver) SetText(ctx context.Context, n *uitree.Node, text string) error {
	d.typed = text
	return nil
}
func (d *typeDriver) Clear(ctx context.Context, n *uitree.Node) error { return nil }

// app_type confirmed with `typed "hunter2" into testid=password` until it
// was noticed while building app_keyboard: the caller's own input, echoed
// into every transcript and log the result reaches. It says the length now.
func TestAppTypeDoesNotEchoAPassword(t *testing.T) {
	pw := &uitree.Node{Class: "android.widget.EditText", TestID: "password", Password: true,
		Clickable: true, Enabled: true, Displayed: true, Bounds: uitree.Rect{X1: 0, Y1: 0, X2: 100, Y2: 50}}
	root := &uitree.Node{Class: "android.widget.FrameLayout", Package: "com.example", Displayed: true,
		Bounds: uitree.Rect{X1: 0, Y1: 0, X2: 1000, Y2: 2000}, Children: []*uitree.Node{pw}}
	pw.Parent = root
	d := &typeDriver{}
	d.screens = []*uitree.Tree{{Root: root}}
	h := NewHandlers()
	h.implicitWait = 0
	h.settleWindow = 0
	s := &session{dev: fakeDevice(), driver: d, backend: BackendUIA2}
	res, err := h.typeTextOn(context.Background(), s, map[string]interface{}{"target": "testid=password", "text": "hunter2"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if d.typed != "hunter2" {
		t.Errorf("typed %q", d.typed)
	}
	if strings.Contains(textOf(res), "hunter2") || !strings.Contains(textOf(res), "7 characters") {
		t.Errorf("result = %q", textOf(res))
	}
}

// secretPage is a page that says whether its focused field is secret.
type secretPage struct {
	webview.Page
	says string
	err  error
}

func (p secretPage) Evaluate(context.Context, string) (string, error) { return p.says, p.err }

// The platform reads a password the page has shown as plain text. In the
// page's context the page is asked, and one that cannot say is not echoed.
func TestTheKeyboardAsksThePageAboutAPassword(t *testing.T) {
	for _, c := range []struct {
		page webview.Page
		echo bool
	}{
		{secretPage{says: "true"}, false},
		{secretPage{err: errors.New("the page is gone")}, false},
		{secretPage{says: "false"}, true},
		{nil, true},
	} {
		d := &keyboardDriver{shown: true, field: &mobiumdriver.FocusedField{ID: "pw", Kind: "EditText"}}
		d.screens = []*uitree.Tree{{Root: &uitree.Node{Class: "android.widget.FrameLayout", Package: "com.example"}}}
		h := NewHandlers()
		h.implicitWait, h.settleWindow = 0, 0
		s := &session{dev: fakeDevice(), driver: d, backend: BackendUIA2, web: c.page}
		for _, args := range []map[string]interface{}{{"text": "hunter2"}, {}} {
			res, err := h.keyboardOn(context.Background(), s, args)
			if err != nil {
				t.Fatal(err)
			}
			said, _ := json.Marshal(res)
			if strings.Contains(string(said), "hunter2") != c.echo {
				t.Errorf("page %+v, %v: %s", c.page, args, said)
			}
		}
		d.rewrites = true
		if _, err := h.keyboardOn(context.Background(), s, map[string]interface{}{"text": "hunter2"}); err == nil || strings.Contains(err.Error(), "hunter2") != c.echo {
			t.Errorf("page %+v, not read back: %v", c.page, err)
		}
	}
}

// movingPage has focus on a secret field when first asked, and then on another.
type movingPage struct {
	webview.Page
	asked int
}

func (p *movingPage) Evaluate(context.Context, string) (string, error) {
	p.asked++
	return strconv.FormatBool(p.asked == 1), nil
}

func TestAPasswordFocusHasJustLeftIsNotShown(t *testing.T) {
	d := &keyboardDriver{shown: true, field: &mobiumdriver.FocusedField{ID: "pw", Kind: "EditText", Value: "hunter2"}}
	s := &session{dev: fakeDevice(), driver: d, backend: BackendUIA2, web: &movingPage{}}
	res, err := NewHandlers().keyboardOn(context.Background(), s, map[string]interface{}{"key": "enter"})
	if err != nil {
		t.Fatal(err)
	}
	if said, _ := json.Marshal(res); strings.Contains(string(said), "hunter2") {
		t.Errorf("shown: %s", said)
	}
}
