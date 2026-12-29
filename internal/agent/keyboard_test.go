package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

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
	hideErr error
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
	return k.hideErr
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

// A keyboard that shows nothing is not one that was hidden (CHALLENGES 553).
func TestHidingAKeyboardThatShowsNothingSaysSo(t *testing.T) {
	h := withKeyboard(t, &keyboardDriver{shown: true, hideErr: mobiumdriver.ErrNoKeyboard})
	res, err := h(map[string]interface{}{"hide": true})
	if err != nil || !strings.Contains(textOf(res), "no keyboard is on the screen") {
		t.Errorf("result %q, err = %v", textOf(res), err)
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

// Typing touches no point, so its answer has none: a zero one read as the
// screen's corner (CHALLENGES 545). A tap's always has one, at the corner too.
func TestTypingReportsNoPoint(t *testing.T) {
	field := &uitree.Node{Class: "android.widget.EditText", TestID: "user", Text: "held",
		Clickable: true, Enabled: true, Displayed: true, Bounds: uitree.Rect{X1: 0, Y1: 100, X2: 100, Y2: 150}}
	root := &uitree.Node{Class: "android.widget.FrameLayout", Package: "com.example", Displayed: true,
		Bounds: uitree.Rect{X1: 0, Y1: 0, X2: 1000, Y2: 2000}, Children: []*uitree.Node{field}}
	field.Parent = root
	d := &typeDriver{}
	d.screens = []*uitree.Tree{{Root: root}}
	h := NewHandlers()
	h.implicitWait, h.settleWindow = 0, 0
	s := &session{dev: fakeDevice(), driver: d, backend: BackendUIA2}
	fields := func(res *ToolsCallResult, err error) map[string]interface{} {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(res.StructuredContent)
		var v map[string]interface{}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		text    string
		replace bool
	}{{"a", false}, {"a", true}, {"", true}} {
		v := fields(h.typeTextOn(context.Background(), s, map[string]interface{}{"target": "testid=user", "text": c.text}, c.replace))
		_, x := v["x"]
		_, y := v["y"]
		if x || y || v["target"] != "testid=user" {
			t.Errorf("text %q, replace %v: %v, want the target and no point", c.text, c.replace, v)
		}
	}
	v := fields(h.tapOn(context.Background(), s, map[string]interface{}{"x": 0.0, "y": 0.0}))
	if v["x"] != 0.0 || v["y"] != 0.0 {
		t.Errorf("a tap at the corner: %v, want its point", v)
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

// androidKeys is an Android device whose keyboard takes touches in regions,
// recording each swipe; nothing it does moves the list.
type androidKeys struct {
	keyboardDriver
	recordingGesturer
	regions []uitree.Rect
	swipes  int
}

func (a *androidKeys) KeyboardRegions(ctx context.Context) ([]uitree.Rect, error) {
	return a.regions, nil
}
func (a *androidKeys) Tap(ctx context.Context, x, y int) error { return nil }
func (a *androidKeys) Swipe(ctx context.Context, x1, y1, x2, y2 int, d time.Duration) error {
	a.swipes++
	return a.recordingGesturer.Swipe(ctx, x1, y1, x2, y2, d)
}

// CHALLENGES 536: a swipe that started on Android's keyboard typed "Ty" into
// the field, and a miss at the end of the list did not name the keyboard.
func TestASwipeStaysOffAndroidsKeyboard(t *testing.T) {
	list := &uitree.Node{Class: "android.widget.ScrollView", Scrollable: true, Displayed: true,
		Bounds: uitree.Rect{X1: 0, Y1: 300, X2: 1080, Y2: 2100}}
	row := &uitree.Node{Text: "One", Displayed: true, Bounds: uitree.Rect{X1: 0, Y1: 400, X2: 1080, Y2: 500}, Parent: list}
	list.Children = []*uitree.Node{row}
	root := &uitree.Node{Children: []*uitree.Node{list}, Displayed: true, Bounds: uitree.Rect{X2: 1080, Y2: 2400}}
	list.Parent = root
	tree := &uitree.Tree{Root: root}
	docked := []uitree.Rect{{X1: 0, Y1: 1500, X2: 1080, Y2: 2400}}
	device := func(regions []uitree.Rect) (*Handlers, *androidKeys, *session) {
		d := &androidKeys{regions: regions}
		d.shown = len(regions) > 0
		d.screens = []*uitree.Tree{tree}
		return NewHandlers(), d, &session{dev: fakeDevice(), driver: d}
	}

	h, d, s := device(docked)
	_, err := h.scrollToOn(context.Background(), s, map[string]interface{}{"target": "text=Missing"})
	if d.swipes == 0 || d.y1 >= 1500 || d.y2 >= 1500 || d.y1 <= d.y2 {
		t.Errorf("%d swipes, the last from %d to %d, with the keyboard at 1500", d.swipes, d.y1, d.y2)
	}
	if mobiumerr.CodeOf(err) != mobiumerr.NoSuchElement || !strings.Contains(err.Error(), "the keyboard is up") ||
		!strings.Contains(err.Error(), "end of the list") {
		t.Errorf("the miss did not name the keyboard: %v", err)
	}

	h, d, s = device(nil)
	if _, err := h.scrollToOn(context.Background(), s, map[string]interface{}{"target": "text=Missing"}); err == nil ||
		strings.Contains(err.Error(), "keyboard") || d.y1 <= 1500 {
		t.Errorf("with no keyboard: swiped from %d, %v", d.y1, err)
	}

	// One that covers the whole list leaves nowhere to swipe.
	h, d, s = device([]uitree.Rect{{X1: 0, Y1: 200, X2: 1080, Y2: 2400}})
	if _, err := h.scrollToOn(context.Background(), s, map[string]interface{}{"target": "text=Missing"}); d.swipes != 0 ||
		mobiumerr.CodeOf(err) != mobiumerr.DeviceNotReady {
		t.Errorf("under the keyboard: %d swipes, %v", d.swipes, err)
	}
}

func TestTheAreaClearOfTheKeyboard(t *testing.T) {
	screen := uitree.Rect{X2: 1080, Y2: 2400}
	tree := &uitree.Tree{Root: &uitree.Node{Bounds: screen}}
	for name, c := range map[string]struct {
		keys []uitree.Rect
		want uitree.Rect
	}{
		"docked":               {[]uitree.Rect{{Y1: 1500, X2: 1080, Y2: 2400}}, uitree.Rect{X2: 1080, Y2: 1500}},
		"in two, out of order": {[]uitree.Rect{{Y1: 1150, X2: 1080, Y2: 2400}, {Y1: 1100, X2: 1080, Y2: 1150}}, uitree.Rect{X2: 1080, Y2: 1100}},
		"floating, at the top": {[]uitree.Rect{{X1: 200, Y1: 100, X2: 900, Y2: 900}}, uitree.Rect{Y1: 900, X2: 1080, Y2: 2400}},
		"to one side":          {[]uitree.Rect{{X1: 560, Y1: 1500, X2: 1080, Y2: 2400}}, uitree.Rect{X2: 1080, Y2: 1500}},
		"the toolbar":          {[]uitree.Rect{{X1: 21, Y1: 965, X2: 169, Y2: 1525}}, screen},
	} {
		got, err := clearOfKeyboard(context.Background(), &androidKeys{regions: c.keys}, screen, tree)
		if err != nil || got != c.want {
			t.Errorf("%s: %v, %v; want %v", name, got, err, c.want)
		}
	}
}

func TestASwipeByDirectionStaysOffTheKeyboard(t *testing.T) {
	root := &uitree.Node{Displayed: true, Enabled: true, Bounds: uitree.Rect{X2: 1080, Y2: 2400}}
	card := &uitree.Node{TestID: "card", Displayed: true, Enabled: true, Parent: root,
		Bounds: uitree.Rect{X1: 40, Y1: 600, X2: 1040, Y2: 1900}}
	root.Children = []*uitree.Node{card}
	tree := &uitree.Tree{Root: root}
	d := &androidKeys{regions: []uitree.Rect{{Y1: 1500, X2: 1080, Y2: 2400}}}
	d.screens = []*uitree.Tree{tree}

	_, sy, _, ey, err := acrossScreen(context.Background(), d, tree, swipeDirections["up"])
	if err != nil || sy != 1050 || ey != 450 {
		t.Errorf("across the screen: from %d to %d, %v; want 1050 to 450", sy, ey, err)
	}

	h := NewHandlers()
	s := &session{dev: fakeDevice(), driver: d}
	if _, err := h.swipeOn(context.Background(), s, d, "testid=card", "up", time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if d.y1 >= 1500 || d.y1 <= d.y2 {
		t.Errorf("on an element: from %d to %d, with the keyboard at 1500", d.y1, d.y2)
	}
}

// The keyboard over a carousel's lower part puts a chip out to the right out
// at the bottom too. It still comes in sideways (CHALLENGES 261), above the
// keys.
func TestANudgeOverTheKeyboardKeepsItsAxis(t *testing.T) {
	carousel := &uitree.Node{Bounds: uitree.Rect{X1: 0, Y1: 440, X2: 402, Y2: 600}}
	chip := &uitree.Node{Bounds: uitree.Rect{X1: 380, Y1: 450, X2: 480, Y2: 590}}
	area := uitree.Rect{X1: 0, Y1: 440, X2: 402, Y2: 560}
	g := &recordingGesturer{}
	if ok, _, _, err := nudgeInto(context.Background(), g, carousel, chip, area, false, true); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if g.y1 != g.y2 || g.x2 >= g.x1 || g.y1 != 500 {
		t.Errorf("swiped (%d,%d) to (%d,%d), want leftward at 500", g.x1, g.y1, g.x2, g.y2)
	}

	// Downward the finger stays above them.
	list := &uitree.Node{Bounds: uitree.Rect{X1: 0, Y1: 300, X2: 1080, Y2: 2100}}
	below := &uitree.Node{Bounds: uitree.Rect{X1: 0, Y1: 2050, X2: 1080, Y2: 2250}}
	g = &recordingGesturer{}
	if ok, _, _, _ := nudgeInto(context.Background(), g, list, below, uitree.Rect{Y1: 300, X2: 1080, Y2: 1200}, false, false); !ok || g.y1 >= 1200 || g.y1 <= g.y2 {
		t.Errorf("nudged %v from %d to %d, with the keyboard at 1200", ok, g.y1, g.y2)
	}
}

// scrollingKeys is androidKeys whose list of rows, 200 pixels each, moves
// with the finger.
type scrollingKeys struct {
	androidKeys
	offset int
}

func (k *scrollingKeys) Swipe(ctx context.Context, x1, y1, x2, y2 int, d time.Duration) error {
	k.offset = max(0, k.offset+y1-y2)
	return k.androidKeys.Swipe(ctx, x1, y1, x2, y2, d)
}

func (k *scrollingKeys) Snapshot(ctx context.Context) (*uitree.Tree, error) {
	list := &uitree.Node{Class: "android.widget.ScrollView", Scrollable: true, Displayed: true,
		Bounds: uitree.Rect{X1: 0, Y1: 300, X2: 1080, Y2: 2400}}
	for i := 0; i < 60; i++ {
		b := uitree.Rect{X1: 0, Y1: 300 + 200*i - k.offset, X2: 1080, Y2: 500 + 200*i - k.offset}
		b.Y1, b.Y2 = max(b.Y1, 300), min(b.Y2, 2400)
		if b.Y1 < b.Y2 {
			list.Children = append(list.Children, &uitree.Node{Class: "android.widget.TextView",
				Text: "Row " + strconv.Itoa(i) + ".", Displayed: true, Bounds: b, Parent: list})
		}
	}
	root := &uitree.Node{Children: []*uitree.Node{list}, Displayed: true, Bounds: uitree.Rect{X2: 1080, Y2: 2400}}
	list.Parent = root
	return &uitree.Tree{Root: root}, nil
}

// A swipe above the keyboard is shorter, and one that left a row flush at the
// top was taken for the start of the list with 2,400 pixels above it.
func TestAShortSwipeOverTheKeyboardIsNotTheStart(t *testing.T) {
	k := &scrollingKeys{offset: 3000}
	k.regions = []uitree.Rect{{Y1: 1500, X2: 1080, Y2: 2400}}
	h := NewHandlers()
	s := &session{dev: fakeDevice(), driver: k}
	if _, err := h.scrollToOn(context.Background(), s, map[string]interface{}{"target": `text="Row 0."`, "direction": "up"}); err != nil {
		t.Errorf("after %d swipes, %d above: %v", k.swipes, k.offset, err)
	}
}

func TestAScrollsMissNamesOnlyAKeyboardOverTheList(t *testing.T) {
	toolbar := []uitree.Rect{{X1: 21, Y1: 965, X2: 169, Y2: 1525}, {X1: 0, Y1: 2337, X2: 1080, Y2: 2400}}
	docked := []uitree.Rect{{Y1: 1500, X2: 1080, Y2: 2400}}
	miss := func() *mobiumerr.Error { return mobiumerr.New(mobiumerr.NoSuchElement, "no element matches x") }
	for name, c := range map[string]struct {
		regions []uitree.Rect
		err     error
		named   bool
	}{
		"docked":           {docked, miss(), true},
		"the toolbar":      {toolbar, miss(), false},
		"none":             {nil, miss(), false},
		"the list goes on": {docked, miss().WithRemedy("app_scroll_to again"), false},
		"not a miss":       {docked, mobiumerr.New(mobiumerr.Timeout, "slow"), false},
	} {
		k := &scrollingKeys{}
		k.regions, k.shown = c.regions, c.regions != nil
		err := NewHandlers().missUnderKeyboard(context.Background(), &session{dev: fakeDevice(), driver: k}, "down", c.err)
		if got := strings.Contains(err.Error(), "the keyboard is up"); got != c.named {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A card cut off at the list's edge is brought in with the finger above the
// keys.
func TestRevealingTheRestStaysOffTheKeyboard(t *testing.T) {
	k := &scrollingKeys{offset: 250} // the last row shown is cut to 50 pixels
	k.regions = []uitree.Rect{{Y1: 1200, X2: 1080, Y2: 2400}}
	tree, _ := k.Snapshot(context.Background())
	list := tree.Root.Children[0]
	last := list.Children[len(list.Children)-1]
	loc, _ := uitree.ParseLocator("text=" + last.Text)
	_, _, n, err := revealWhole(context.Background(), k, k, loc, last, tree, "down")
	if err != nil || n == 0 || k.y1 >= 1200 || k.y1 <= k.y2 {
		t.Errorf("%d swipes, the last from %d to %d, %v, with the keyboard at 1200", n, k.y1, k.y2, err)
	}
}
