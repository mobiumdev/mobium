package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// fakeDriver plays back a scripted sequence of screens, one per Snapshot, so
// a wait can be tested against a screen that changes without a device.
type fakeDriver struct {
	screens []*uitree.Tree
	calls   atomic.Int32
	err     error
	// errs fail the first reads, one each.
	errs   []error
	tapped []string
}

func (f *fakeDriver) Snapshot(ctx context.Context) (*uitree.Tree, error) {
	if f.err != nil {
		return nil, f.err
	}
	n := int(f.calls.Add(1)) - 1
	if n < len(f.errs) {
		return nil, f.errs[n]
	}
	n -= len(f.errs)
	if len(f.screens) == 0 {
		// Nothing scripted: an empty screen, for a test about something else.
		return &uitree.Tree{Root: &uitree.Node{Class: "hierarchy", Displayed: true, Enabled: true}}, nil
	}
	if n >= len(f.screens) {
		n = len(f.screens) - 1 // the last screen persists
	}
	return f.screens[n], nil
}

func (f *fakeDriver) Screenshot(ctx context.Context) ([]byte, error) { return testPNG(5, 3), nil }
func (f *fakeDriver) Tap(ctx context.Context, x, y int) error {
	f.tapped = append(f.tapped, fmt.Sprintf("%d,%d", x, y))
	return nil
}
func (f *fakeDriver) Name() string { return "fake" }

// fakeDevice is the device every scripted session claims to be.
func fakeDevice() *device.Device { return &device.Device{Serial: "fake"} }

// screen builds a one-button screen. An empty label produces a screen with
// nothing on it, which is what "not there yet" and "gone" both look like.
func screen(t *testing.T, label string) *uitree.Tree {
	t.Helper()
	body := ""
	if label != "" {
		body = fmt.Sprintf(`<node index="0" text="%s" resource-id="app:id/b" class="android.widget.Button" `+
			`content-desc="" clickable="true" enabled="true" bounds="[100,200][300,280]" />`, label)
	}
	xml := fmt.Sprintf(`<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0">`+
		`<node index="0" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]">%s</node></hierarchy>`, body)
	tree, err := uitree.ParseAndroid([]byte(xml))
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return tree
}

// withFake builds a session backed by a scripted driver and turns the
// implicit wait off, so a test measures only the wait it is exercising.
//
// The tools are called below sessionFor, which would otherwise go looking for
// a real emulator over adb.
func withFake(t *testing.T, screens ...*uitree.Tree) (*Handlers, *session, *fakeDriver) {
	t.Helper()
	f := &fakeDriver{screens: screens}
	h := NewHandlers()
	h.implicitWait = 0
	h.settleWindow = 0
	s := &session{dev: fakeDevice(), driver: f, backend: BackendDump}
	h.sessions["fake"] = s
	return h, s, f
}

// wait calls app_wait_for on the scripted session.
func wait(h *Handlers, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return h.waitOn(ctx, s, args)
}

// tap calls app_tap on the scripted session.
func tap(h *Handlers, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return h.tapOn(ctx, s, args)
}

func TestPollUntilRunsOnceWithZeroTimeout(t *testing.T) {
	// A zero timeout must mean "try once", not "fail without trying" —
	// otherwise turning the implicit wait off would break every action.
	calls := 0
	err := pollUntil(context.Background(), 0, func(context.Context) (bool, error) {
		calls++
		return false, nil
	})
	if !errors.Is(err, errPollTimeout) {
		t.Errorf("err = %v, want a poll timeout", err)
	}
	if calls != 1 {
		t.Errorf("attempted %d times, want exactly 1", calls)
	}
}

func TestPollUntilStopsOnFatalError(t *testing.T) {
	// A device that cannot be asked is not a condition that will come true.
	boom := errors.New("adb: device offline")
	calls := 0
	err := pollUntil(context.Background(), time.Second, func(context.Context) (bool, error) {
		calls++
		return false, boom
	})
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want the fatal error", err)
	}
	if calls != 1 {
		t.Errorf("retried a fatal error %d times", calls)
	}
}

func TestPollUntilHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := pollUntil(ctx, time.Minute, func(context.Context) (bool, error) { return false, nil })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestWaitForVisibleSucceedsOnceItAppears(t *testing.T) {
	h, sess, f := withFake(t, screen(t, ""), screen(t, ""), screen(t, "Welcome"))
	res, err := wait(h, sess, map[string]interface{}{
		"target": "text=Welcome", "timeout_ms": 5000,
	})
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if f.calls.Load() < 3 {
		t.Errorf("gave up after %d snapshots", f.calls.Load())
	}
	view, ok := res.StructuredContent.(WaitView)
	if !ok {
		t.Fatalf("structured content = %T", res.StructuredContent)
	}
	if view.Condition != condVisible {
		t.Errorf("condition = %q", view.Condition)
	}
	// The point of remapping on success: the caller can tap without a
	// separate app_map.
	if view.Element == nil {
		t.Fatal("no element reported; the caller has nothing to tap")
	}
	if view.Element.Ref == "" {
		t.Errorf("element has no ref: %+v", view.Element)
	}
	if _, err := h.locatorFor("fake", view.Element.Ref); err != nil {
		t.Errorf("the ref the wait handed back does not resolve: %v", err)
	}
}

func TestWaitForTimesOutSayingWhatWasOnScreen(t *testing.T) {
	h, sess, _ := withFake(t, screen(t, "Loading"))
	_, err := wait(h, sess, map[string]interface{}{
		"target": "text=Welcome", "timeout_ms": 300,
	})
	if err == nil {
		t.Fatal("waited for something that never appeared and reported success")
	}
	for _, want := range []string{"timed out", "Welcome", "not on screen"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestWaitForHidden(t *testing.T) {
	h, sess, _ := withFake(t, screen(t, "Loading"), screen(t, "Loading"), screen(t, ""))
	res, err := wait(h, sess, map[string]interface{}{
		"target": "text=Loading", "condition": "hidden", "timeout_ms": 5000,
	})
	if err != nil {
		t.Fatalf("wait hidden: %v", err)
	}
	view := res.StructuredContent.(WaitView)
	// Nothing is left to point at once it is gone, and inventing an element
	// would be worse than omitting one.
	if view.Element != nil {
		t.Errorf("a hidden element was reported as present: %+v", view.Element)
	}
}

func TestWaitForHiddenTreatsZeroSizedAsGone(t *testing.T) {
	// An element still in the hierarchy but collapsed to nothing has gone as
	// far as the user is concerned, and it cannot be tapped.
	xml := `<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0">` +
		`<node index="0" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]">` +
		`<node index="0" text="Loading" class="android.widget.TextView" bounds="[100,200][100,200]" />` +
		`</node></hierarchy>`
	tree, err := uitree.ParseAndroid([]byte(xml))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	h, sess, _ := withFake(t, tree)
	if _, err := wait(h, sess, map[string]interface{}{
		"target": "text=Loading", "condition": "hidden", "timeout_ms": 100,
	}); err != nil {
		t.Errorf("zero-sized element counted as visible: %v", err)
	}
}

// A wait goes on past a screen that is not ready yet: a Mac with no window
// open, or an app that does not answer accessibility yet (CHALLENGES 548).
func TestWaitGoesOnUntilTheScreenIsReady(t *testing.T) {
	noAnswer := mobiumerr.New(mobiumerr.DeviceNotReady, "dev.mobium.desk does not answer accessibility")
	for _, notReady := range []error{mobiumdriver.ErrNoWindow, noAnswer} {
		h, s, f := withFake(t, screen(t, "Home"))
		s.backend = BackendMac
		f.errs = []error{notReady, notReady}
		if _, err := wait(h, s, map[string]interface{}{"target": "text=Home", "timeout_ms": 5000.0}); err != nil {
			t.Errorf("after %q: %v", notReady, err)
		}
	}
}

// With no window on screen a target is absent, so a wait for it to go holds
// and one for it to show times out, saying why.
func TestWaitWithNoWindow(t *testing.T) {
	for name, args := range map[string]map[string]interface{}{
		"hidden":      {"condition": "hidden"},
		"not visible": {"not": true},
		"count 0":     {"condition": "count", "count": 0.0},
	} {
		h, s, f := withFake(t)
		f.err = mobiumdriver.ErrNoWindow
		args["target"], args["timeout_ms"] = "text=Home", 0.0
		if _, err := wait(h, s, args); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	h, s, f := withFake(t)
	f.err = mobiumdriver.ErrNoWindow
	_, err := wait(h, s, map[string]interface{}{"target": "text=Home", "timeout_ms": 0.0})
	if mobiumerr.CodeOf(err) != mobiumerr.Timeout || !strings.Contains(err.Error(), "no app has a window on screen") {
		t.Errorf("err = %v, want a timeout saying no app has a window", err)
	}
}

// A screen that could not be read says nothing of what is on it: no condition
// holds, a target gone least of all, and the reason is the answer.
func TestWaitOnAnUnreadScreen(t *testing.T) {
	locked := mobiumerr.New(mobiumerr.DeviceNotReady, "the screen could not be read because this Mac is locked")
	for _, args := range []map[string]interface{}{
		{}, {"condition": "hidden"}, {"not": true}, {"condition": "count", "count": 0.0},
	} {
		h, s, f := withFake(t, screen(t, "Home"))
		s.backend = BackendMac
		f.err = locked
		args["target"], args["timeout_ms"] = "text=Home", 0.0
		if _, err := wait(h, s, args); !errors.Is(err, locked) {
			t.Errorf("%v: err = %v, want the read's", args, err)
		}
	}
	// Once the screen is read, what it shows is the reason, not the old failure.
	h, s, f := withFake(t, screen(t, "Home"))
	s.backend = BackendMac
	f.errs = []error{locked}
	_, err := wait(h, s, map[string]interface{}{"target": "text=Away", "timeout_ms": 600.0})
	if mobiumerr.CodeOf(err) != mobiumerr.Timeout {
		t.Errorf("err = %v, want a timeout", err)
	}
	// Any other failure ends the wait at once, and so does a phone's.
	gone := mobiumerr.New(mobiumerr.DeviceNotReady, "device 'emulator-5554' not found")
	for backend, fatal := range map[Backend]error{BackendMac: errors.New("boom"), BackendDump: gone} {
		h, s, f := withFake(t, screen(t, "Home"))
		s.backend = backend
		f.errs = []error{fatal}
		if _, err := wait(h, s, map[string]interface{}{"target": "text=Home", "timeout_ms": 5000.0}); !errors.Is(err, fatal) {
			t.Errorf("%s: err = %v, want %v", backend, err, fatal)
		}
	}
}

func TestWaitForText(t *testing.T) {
	h, sess, _ := withFake(t,
		screen(t, "Sending"), screen(t, "Sending"), screen(t, "Sent"))
	// The locator has to match across the change, so match on the id rather
	// than on the text that is changing.
	res, err := wait(h, sess, map[string]interface{}{
		"target": "testid=b", "condition": "text", "text": "Sent", "timeout_ms": 5000,
	})
	if err != nil {
		t.Fatalf("wait text: %v", err)
	}
	if got := res.StructuredContent.(WaitView).Element; got == nil || got.Label != "Sent" {
		t.Errorf("element = %+v", got)
	}
}

func TestWaitForTextReportsTheTextItFound(t *testing.T) {
	h, sess, _ := withFake(t, screen(t, "Sending"))
	_, err := wait(h, sess, map[string]interface{}{
		"target": "testid=b", "condition": "text", "text": "Sent", "timeout_ms": 200,
	})
	if err == nil {
		t.Fatal("text never changed but the wait succeeded")
	}
	if !strings.Contains(err.Error(), `"Sending"`) {
		t.Errorf("error %q does not report the text that was actually there", err)
	}
}

func TestWaitForRejectsBadArguments(t *testing.T) {
	h, sess, _ := withFake(t, screen(t, "Go"))
	cases := []struct {
		name string
		args map[string]interface{}
		want string
	}{
		{"no target", map[string]interface{}{}, "needs a target"},
		{"unknown condition", map[string]interface{}{
			"target": "text=Go", "condition": "twinkling"}, "unknown condition"},
		{"text condition without text", map[string]interface{}{
			"target": "text=Go", "condition": "text"}, "needs the text"},
		{"timeout beyond the call budget", map[string]interface{}{
			"target": "text=Go", "timeout_ms": 999999}, "ceiling"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := wait(h, sess, c.args)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %q does not mention %q", err, c.want)
			}
		})
	}
}

func TestWaitTimeoutStaysUnderTheCallBudget(t *testing.T) {
	// A wait allowed to outlast the call would be killed by callTimeout and
	// report a context deadline instead of naming what never appeared.
	if maxWaitTimeout >= callTimeout {
		t.Errorf("maxWaitTimeout (%s) is not under callTimeout (%s)", maxWaitTimeout, callTimeout)
	}
	if defaultWaitTimeout > maxWaitTimeout {
		t.Errorf("default wait (%s) exceeds the maximum (%s)", defaultWaitTimeout, maxWaitTimeout)
	}
}

func TestActionsRetryWhileTheScreenSettles(t *testing.T) {
	// The implicit wait is what removes the sleep before a tap: the element
	// is not there for the first two snapshots and the tap must still land.
	h, sess, f := withFake(t, screen(t, ""), screen(t, ""), screen(t, "Continue"))
	h.implicitWait = 2 * time.Second

	if _, err := tap(h, sess, map[string]interface{}{"target": "text=Continue"}); err != nil {
		t.Fatalf("tap gave up while the screen was still arriving: %v", err)
	}
	if len(f.tapped) != 1 || f.tapped[0] != "200,240" {
		t.Errorf("tapped %v, want the button's center once", f.tapped)
	}
}

func TestActionsStillFailWhenTheElementNeverArrives(t *testing.T) {
	h, sess, _ := withFake(t, screen(t, "Something else"))
	h.implicitWait = 200 * time.Millisecond

	_, err := tap(h, sess, map[string]interface{}{"target": "text=Continue"})
	if err == nil {
		t.Fatal("tapped an element that was never on screen")
	}
	// The retry must not swallow the original explanation.
	if !strings.Contains(err.Error(), "no element matches") {
		t.Errorf("error %q lost the reason resolution failed", err)
	}
}

func TestWaitReportsTheMappedAncestorNotTheRawMatch(t *testing.T) {
	// Found on a real device: waiting for text="Network & internet" matched
	// the TextView carrying that text, but the map collapses the row and
	// hands out a ref for the clickable parent. Matching nodes exactly meant
	// the wait reported no element at all, even though the ref table it had
	// just written did contain the row.
	xml := `<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0">` +
		`<node index="0" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]">` +
		`<node index="0" class="android.widget.LinearLayout" clickable="true" enabled="true" bounds="[0,778][1080,1009]">` +
		`<node index="0" text="Network &amp; internet" class="android.widget.TextView" bounds="[60,800][600,900]" />` +
		`</node></node></hierarchy>`
	tree, err := uitree.ParseAndroid([]byte(xml))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	h, sess, _ := withFake(t, tree)

	res, err := wait(h, sess, map[string]interface{}{
		"target": "text=Network & internet", "timeout_ms": 1000,
	})
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	view := res.StructuredContent.(WaitView)
	if view.Element == nil {
		t.Fatal("no element reported for a match nested inside the mapped row")
	}
	if view.Element.Ref == "" {
		t.Fatalf("element has no ref: %+v", view.Element)
	}
	// The ref must name the row that can be tapped, not the inert label.
	if view.Element.Bounds.Y1 != 778 || view.Element.Bounds.Y2 != 1009 {
		t.Errorf("ref points at %+v, want the clickable row", view.Element.Bounds)
	}
}

// What a dialog covers is not on screen to wait_for, as it is not to an
// action: on the iPhone 15 Plus a target under "Save Password?" read visible
// in 816ms while text refused it. The captured sheet, with the covered target
// marked visible as the phone reported it.
func TestWaitDoesNotSeeUnderADialog(t *testing.T) {
	raw, err := os.ReadFile("../uitree/testdata/ios-save-password.xml")
	if err != nil {
		t.Fatal(err)
	}
	flipped := strings.Replace(string(raw),
		`name="welcomeText" label="Welcome, mobium!" enabled="true" visible="false"`,
		`name="welcomeText" label="Welcome, mobium!" enabled="true" visible="true"`, 1)
	if flipped == string(raw) {
		t.Fatal("the fixture no longer has the covered welcome text to flip")
	}
	tree, err := uitree.ParseIOS([]byte(flipped))
	if err != nil {
		t.Fatal(err)
	}
	h, s, _ := withFake(t, tree)
	_, err = wait(h, s, map[string]interface{}{"target": "testid=welcomeText", "timeout_ms": 0})
	if mobiumerr.CodeOf(err) != mobiumerr.Timeout || !strings.Contains(err.Error(), "under a dialog") {
		t.Errorf("waiting for a target under the sheet: %v, want a timeout naming the dialog", err)
	}
	if _, err := wait(h, s, map[string]interface{}{"target": "testid=welcomeText", "condition": "hidden", "timeout_ms": 0}); err != nil {
		t.Errorf("a target under the sheet was not hidden, as Android reports it: %v", err)
	}
}

// Visible means on the screen. iOS keeps a list's rows off screen in the
// tree with real bounds, and a wait for a post's author 728 pixels above the
// top answered "visible" (CHALLENGES 311): a match below the screen does not
// satisfy visible, says it is off screen, and counts as hidden.
func TestAWaitForVisibleIsOnScreen(t *testing.T) {
	tree := func(y int) *uitree.Tree {
		tr, err := uitree.ParseAndroid([]byte(fmt.Sprintf(`<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0">`+
			`<node index="0" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]" displayed="true" enabled="true">`+
			`<node index="0" class="android.widget.Button" text="Author" clickable="true" bounds="[0,%d][500,%d]" displayed="true" enabled="true"/>`+
			`</node></hierarchy>`, y, y+100)))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	h, s, _ := withFake(t, tree(3000))
	_, err := wait(h, s, map[string]interface{}{"target": "text=Author", "condition": "visible", "timeout_ms": 300})
	if err == nil || !strings.Contains(err.Error(), "off screen") {
		t.Errorf("below the screen: %v", err)
	}
	h, s, _ = withFake(t, tree(3000))
	if _, err := wait(h, s, map[string]interface{}{"target": "text=Author", "condition": "hidden", "timeout_ms": 300}); err != nil {
		t.Errorf("below the screen is hidden: %v", err)
	}
	h, s, _ = withFake(t, tree(500))
	if _, err := wait(h, s, map[string]interface{}{"target": "text=Author", "condition": "visible", "timeout_ms": 300}); err != nil {
		t.Errorf("on the screen: %v", err)
	}
}

// A SwiftUI option drawn as a button reports its choice in the Selected
// trait, and nothing else: Morpho Market's sizes on an Apple TV, M chosen,
// as captured on a tvOS 26.5 simulator. "selected" reads it, "unselected"
// holds for the rest, and "checked" — which a checkbox, radio or switch has
// and this has not — is refused naming "selected" (CHALLENGES 335).
func TestWaitForSelected(t *testing.T) {
	raw, err := os.ReadFile("../uitree/testdata/ios-tvos26-morpho-product-size-m.xml")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := uitree.ParseIOS(raw)
	if err != nil {
		t.Fatal(err)
	}
	h, s, _ := withFake(t, tree)
	for _, c := range []struct{ target, cond string }{
		{"testid=size_M", "selected"},
		{"testid=size_L", "unselected"},
	} {
		if _, err := wait(h, s, map[string]interface{}{"target": c.target, "condition": c.cond, "timeout_ms": 0}); err != nil {
			t.Errorf("%s %s: %v", c.target, c.cond, err)
		}
	}
	_, err = wait(h, s, map[string]interface{}{"target": "testid=size_L", "condition": "selected", "timeout_ms": 0})
	if mobiumerr.CodeOf(err) != mobiumerr.Timeout || !strings.Contains(err.Error(), "it is unselected") {
		t.Errorf("size_L selected: %v, want a timeout saying it is unselected", err)
	}
	_, err = wait(h, s, map[string]interface{}{"target": "testid=size_M", "condition": "checked", "timeout_ms": 0})
	if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument || !strings.Contains(err.Error(), `condition "selected"`) {
		t.Errorf("size_M checked: %v, want a refusal naming selected", err)
	}
}

// listScreen has a plain text and a clickable row in a list, on a screen where
// the map keeps only the list and the row. CHALLENGES 387.
func listScreen(t *testing.T) *uitree.Tree {
	t.Helper()
	tree, err := uitree.ParseAndroid([]byte(`<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0">` +
		`<node index="0" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]">` +
		`<node index="0" class="android.widget.ScrollView" scrollable="true" enabled="true" bounds="[0,100][1080,2300]">` +
		`<node index="0" text="Outcome: none" resource-id="outcome" class="android.widget.TextView" enabled="true" bounds="[40,200][1040,260]" />` +
		`<node index="1" class="android.view.ViewGroup" clickable="true" enabled="true" bounds="[0,300][1080,400]">` +
		`<node index="0" text="Open" resource-id="openLabel" class="android.widget.TextView" enabled="true" bounds="[40,320][300,380]" />` +
		`</node></node></node></hierarchy>`))
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return tree
}

func TestWaitForAPlainTextInAListHasNoRef(t *testing.T) {
	h, sess, _ := withFake(t, listScreen(t))
	res, err := wait(h, sess, map[string]interface{}{"target": "testid=outcome", "timeout_ms": 1000})
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	got := res.StructuredContent.(WaitView).Element
	if got == nil || got.Ref != "" || got.Role == "list" || got.Label != "Outcome: none" {
		t.Errorf("element = %+v, want the text with no ref", got)
	}
	if got != nil && got.Bounds != boundsView(uitree.Rect{X1: 40, Y1: 200, X2: 1040, Y2: 260}) {
		t.Errorf("bounds = %+v, want the text's", got.Bounds)
	}
	if text := textOf(res); !strings.Contains(text, "(no ref) Outcome: none") {
		t.Errorf("text = %q", text)
	}
}

func TestWaitForATextInARowReturnsTheRow(t *testing.T) {
	h, sess, _ := withFake(t, listScreen(t))
	res, err := wait(h, sess, map[string]interface{}{"target": "text=Open", "timeout_ms": 1000})
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	got := res.StructuredContent.(WaitView).Element
	if got == nil || got.Ref == "" || got.Role == "list" {
		t.Errorf("element = %+v, want the row's ref", got)
	}
}

func TestWaitForTheListItselfReturnsTheList(t *testing.T) {
	h, sess, _ := withFake(t, listScreen(t))
	res, err := wait(h, sess, map[string]interface{}{"target": "role=list", "timeout_ms": 1000})
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if got := res.StructuredContent.(WaitView).Element; got == nil || got.Ref == "" || got.Role != "list" {
		t.Errorf("element = %+v, want the list's ref", got)
	}
}

func TestNoRefElementIsLabeledAsMapLabels(t *testing.T) {
	for name, tc := range map[string]struct {
		node *uitree.Node
		want string
	}{
		"text and label alike": {&uitree.Node{Text: "nothing yet", Label: "nothing yet"}, "nothing yet"},
		"markup":               {&uitree.Node{Label: `<span lang="en">Thomas Hardy</span>`}, "Thomas Hardy"},
		"lines":                {&uitree.Node{Text: "one\nnext: tap Pay"}, "one next: tap Pay"},
		"id only":              {&uitree.Node{TestID: "app:id/spacer"}, "spacer"},
	} {
		line, ev := noRefElement(tc.node)
		if ev.Label != tc.want {
			t.Errorf("%s: label = %q, want %q", name, ev.Label, tc.want)
		}
		if strings.Contains(line, "\n") {
			t.Errorf("%s: line = %q", name, line)
		}
	}
}

func TestNoRefElementBoundsALongText(t *testing.T) {
	_, ev := noRefElement(&uitree.Node{Text: strings.Repeat("word ", 400)})
	if n := len([]rune(ev.Label)); n > 125 {
		t.Errorf("label is %d runes", n)
	}
}

func TestNoRefElementHidesAPassword(t *testing.T) {
	line, ev := noRefElement(&uitree.Node{Text: "hunter2", Password: true})
	if strings.Contains(line, "hunter2") || strings.Contains(ev.Label, "hunter2") {
		t.Errorf("printed a password: %q, %q", line, ev.Label)
	}
}

func TestScrollToAPlainTextInAListHasNoRef(t *testing.T) {
	h, sess, _ := withFake(t, listScreen(t))
	res, err := h.scrollToOn(context.Background(), sess, map[string]interface{}{"target": "testid=outcome"})
	if err != nil {
		t.Fatalf("scroll-to: %v", err)
	}
	got := res.StructuredContent.(ScrollView).Element
	if got == nil || got.Ref != "" || got.Label != "Outcome: none" {
		t.Errorf("element = %+v, want the text with no ref", got)
	}
}

// wrapperScreen is React Native on iOS's shape: a testID on a plain view around
// the control. CHALLENGES 392.
func wrapperScreen(t *testing.T) *uitree.Tree {
	t.Helper()
	tree, err := uitree.ParseAndroid([]byte(`<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0">` +
		`<node index="0" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]">` +
		`<node index="0" resource-id="same" class="android.view.View" enabled="true" bounds="[0,100][1080,1100]">` +
		`<node index="0" class="android.widget.ScrollView" scrollable="true" enabled="true" bounds="[0,100][1080,1100]" />` +
		`</node>` +
		`<node index="1" resource-id="around" class="android.view.View" enabled="true" bounds="[0,1200][1080,1800]">` +
		`<node index="0" text="Pay" class="android.widget.Button" clickable="true" enabled="true" bounds="[100,1300][400,1400]" />` +
		`</node></node></hierarchy>`))
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return tree
}

func TestAWrapperOnItsControlsRectangleHasItsRef(t *testing.T) {
	h, sess, _ := withFake(t, wrapperScreen(t))
	res, err := wait(h, sess, map[string]interface{}{"target": "testid=same", "timeout_ms": 1000})
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if got := res.StructuredContent.(WaitView).Element; got == nil || got.Ref == "" || got.Role != "list" {
		t.Errorf("element = %+v, want the list's ref", got)
	}
}

// Its ref would touch the button, not the wrapper that matched: #329's defect
// from the other side.
func TestAWrapperAroundASmallerControlHasNoRef(t *testing.T) {
	h, sess, _ := withFake(t, wrapperScreen(t))
	res, err := wait(h, sess, map[string]interface{}{"target": "testid=around", "timeout_ms": 1000})
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if got := res.StructuredContent.(WaitView).Element; got == nil || got.Ref != "" {
		t.Errorf("element = %+v, want no ref", got)
	}
}
