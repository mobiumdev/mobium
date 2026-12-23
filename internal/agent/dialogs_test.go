package agent

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// A rule is added, replaced by one with the same when, listed and cleared,
// per device; half a rule is refused.
func TestDialogRules(t *testing.T) {
	h := NewHandlers()
	s := &session{dev: &device.Device{Serial: "A"}}
	if _, err := h.dialogsOn(s, map[string]interface{}{"when": "Save Password"}); err == nil {
		t.Error("a rule with no press was accepted")
	}
	h.dialogsOn(s, map[string]interface{}{"when": "Save Password", "press": "Save"})
	h.dialogsOn(s, map[string]interface{}{"when": "save password", "press": "Not Now"})
	res, _ := h.dialogsOn(s, map[string]interface{}{})
	view := res.StructuredContent.(DialogsView)
	if len(view.Rules) != 1 || view.Rules[0].Press != "Not Now" {
		t.Errorf("rules = %+v, want the one, replaced", view.Rules)
	}
	other := &session{dev: &device.Device{Serial: "B"}}
	if res, _ := h.dialogsOn(other, map[string]interface{}{}); len(res.StructuredContent.(DialogsView).Rules) != 0 {
		t.Error("a rule leaked to another device")
	}
	h.dialogsOn(s, map[string]interface{}{"clear": true})
	if len(h.dialogRules["A"]) != 0 {
		t.Error("clear left rules")
	}
}

// A caption is found on both platforms: the text on Android, in capitals or
// not, and the label on iOS — and only among the dialog's own buttons, never
// the app's beneath it.
func TestButtonByCaption(t *testing.T) {
	ios := func(name string) *uitree.Tree {
		raw, err := os.ReadFile("../uitree/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		tree, err := uitree.ParseIOS(raw)
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	if b, _ := buttonByCaption(ios("ios-save-password.xml"), "not now"); b == nil || b.Label != "Not Now" {
		t.Errorf("Not Now on the iOS sheet: %+v", b)
	}
	// Log Out is the app's, under the sheet: not a caption of the dialog.
	b, captions := buttonByCaption(ios("ios-save-password.xml"), "Log Out")
	if b != nil {
		t.Error("found a button under the dialog")
	}
	if !strings.Contains(strings.Join(captions, ","), "Not Now") {
		t.Errorf("the refusal would not list the dialog's buttons: %v", captions)
	}

	raw, err := os.ReadFile("../uitree/testdata/android-permission-uia2.xml")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := uitree.ParseAndroid(raw)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := buttonByCaption(tree, "WHILE USING THE APP"); b == nil {
		t.Error("an Android caption, in capitals, was not found")
	}
}

// What a rule answered is reported in both halves of the result.
func TestHandledDialogsAreReported(t *testing.T) {
	h := NewHandlers()
	h.handled = []HandledDialog{{Dialog: "Save Password?", Press: "Not Now"}}
	res, err := h.reportHandled(Result("tapped testid=logoutBtn", ActionView{Action: "tap"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Content[0].Text, `"Save Password?" — pressed "Not Now"`) {
		t.Errorf("text: %q", res.Content[0].Text)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if !strings.Contains(string(raw), `"dialogs_handled"`) {
		t.Errorf("structured: %s", raw)
	}
}

// ruleDriver is iOS's "Save Password?" sheet over the screen a wait is
// waiting for, gone once Not Now is tapped.
type ruleDriver struct {
	alertDriver
	covered, after *uitree.Tree
}

func (d *ruleDriver) Snapshot(ctx context.Context) (*uitree.Tree, error) {
	if len(d.tapped) > 0 {
		return d.after, nil
	}
	return d.covered, nil
}

func (d *ruleDriver) AlertText(ctx context.Context) (string, error) {
	if len(d.tapped) > 0 {
		return "", mobiumdriver.ErrNoAlert
	}
	return d.text, nil
}

// A wait answers a declared rule for the dialog over its target, as an
// action does; it timed out in front of the sheet on a real iPhone. A wait
// for the target to go is left alone, since the sheet already covers it.
func TestAWaitAnswersADialogRule(t *testing.T) {
	raw, err := os.ReadFile("../uitree/testdata/ios-save-password.xml")
	if err != nil {
		t.Fatal(err)
	}
	covered, err := uitree.ParseIOS(raw)
	if err != nil {
		t.Fatal(err)
	}
	fresh := func() (*Handlers, *session, *ruleDriver) {
		d := &ruleDriver{alertDriver: alertDriver{text: "Save Password?\nSecurely store your password"},
			covered: covered, after: screen(t, "Log Out")}
		h := NewHandlers()
		h.implicitWait, h.settleWindow = 0, 0
		s := &session{dev: fakeDevice(), driver: d, backend: BackendWDA}
		return h, s, d
	}

	h, s, d := fresh()
	if _, err := h.dialogsOn(s, map[string]interface{}{"when": "Save Password", "press": "Not Now"}); err != nil {
		t.Fatal(err)
	}
	res, err := h.reportHandled(wait(h, s, map[string]interface{}{"target": "text=Log Out", "timeout_ms": float64(2000)}))
	if err != nil {
		t.Fatalf("the wait did not answer the rule: %v", err)
	}
	if len(d.tapped) != 1 || !strings.Contains(res.Content[0].Text, `pressed "Not Now"`) {
		t.Errorf("tapped %v, and said %q", d.tapped, res.Content[0].Text)
	}

	// No rule: the wait says the dialog is in the way, and taps nothing.
	h, s, d = fresh()
	_, err = wait(h, s, map[string]interface{}{"target": "text=Log Out", "timeout_ms": float64(300)})
	if err == nil || !strings.Contains(err.Error(), "under a dialog") || len(d.tapped) != 0 {
		t.Errorf("with no rule: %v, tapped %v", err, d.tapped)
	}

	// Waiting for the target to go: the sheet covering it is the answer.
	h, s, d = fresh()
	h.dialogsOn(s, map[string]interface{}{"when": "Save Password", "press": "Not Now"})
	if _, err := wait(h, s, map[string]interface{}{"target": "text=Log Out", "not": true, "timeout_ms": float64(300)}); err != nil || len(d.tapped) != 0 {
		t.Errorf("a wait for it to go: %v, tapped %v", err, d.tapped)
	}
}

// Seal's "User guide" is a Jetpack Compose dialog, which the platform's alert
// endpoint does not know. It is read from the hierarchy — its title and
// message, not its buttons' captions — and a rule's caption finds its Close
// button, whose words are on a child (CHALLENGES 177).
func TestAnAppsOwnDialogIsReadAndAnswered(t *testing.T) {
	raw, err := os.ReadFile("../uitree/testdata/seal-dialog-uia2.xml")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := uitree.ParseAndroid(raw)
	if err != nil {
		t.Fatal(err)
	}
	text := appDialogText(tree)
	if !strings.HasPrefix(text, "User guide\n") || strings.Contains(text, "Open settings") {
		t.Errorf("the dialog reads %q", text)
	}
	b, captions := buttonByCaption(tree, "close")
	if b == nil || !b.Clickable {
		t.Fatalf("Close not found; captions %v", captions)
	}
	if b, _ := buttonByCaption(tree, "Settings"); b != nil {
		t.Error("found a button that is not the dialog's")
	}
	home, _ := os.ReadFile("../uitree/testdata/seal-home-uia2.xml")
	ht, _ := uitree.ParseAndroid(home)
	if got := appDialogText(ht); got != "" {
		t.Errorf("the app's own screen read as a dialog: %q", got)
	}
}

// arrivingDriver is a dialog that comes up between resolving a tap's target
// and tapping it: the first read is the app's screen, every read after is
// the dialog's window alone until a button on it is pressed, and the alert
// endpoint knows of it only from the second read on — as it opens.
type arrivingDriver struct {
	alertDriver
	app, dialog *uitree.Tree
	reads       int
}

func (d *arrivingDriver) Snapshot(ctx context.Context) (*uitree.Tree, error) {
	d.reads++
	if d.reads == 1 || d.answered != "" {
		return d.app, nil
	}
	return d.dialog, nil
}

func (d *arrivingDriver) AlertText(ctx context.Context) (string, error) {
	if d.reads < 2 {
		return "", mobiumdriver.ErrNoAlert
	}
	return d.alertDriver.AlertText(ctx)
}

// A tap whose target goes while it settles, because a dialog is arriving,
// asks for the dialog and answers a rule for it, then taps its target. It
// failed no_such_element in 0.7 s on Android, the rule never consulted
// (mobiumdev/mobium#316).
func TestADialogArrivingWhileATapSettlesIsAnsweredByRule(t *testing.T) {
	dialogXML := `<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0">` +
		`<node index="0" class="android.widget.FrameLayout" bounds="[100,900][980,1500]">` +
		`<node index="0" text="Discard changes?" resource-id="android:id/alertTitle" class="android.widget.TextView" bounds="[150,950][900,1020]" />` +
		`<node index="1" text="Keep editing" resource-id="android:id/button2" class="android.widget.Button" clickable="true" enabled="true" bounds="[300,1380][620,1460]" />` +
		`<node index="2" text="Discard" resource-id="android:id/button1" class="android.widget.Button" clickable="true" enabled="true" bounds="[640,1380][940,1460]" />` +
		`</node></hierarchy>`
	dialog, err := uitree.ParseAndroid([]byte(dialogXML))
	if err != nil {
		t.Fatal(err)
	}
	fresh := func() (*Handlers, *session, *arrivingDriver) {
		d := &arrivingDriver{alertDriver: alertDriver{text: "Discard changes?\nYour edits are not saved."},
			app: screen(t, "One Button"), dialog: dialog}
		h := NewHandlers()
		h.implicitWait = 300 * time.Millisecond
		s := &session{dev: fakeDevice(), driver: d}
		return h, s, d
	}

	h, s, d := fresh()
	h.dialogsOn(s, map[string]interface{}{"when": "Discard changes?", "press": "Keep editing"})
	res, err := h.reportHandled(tap(h, s, map[string]interface{}{"target": "text=One Button"}))
	if err != nil {
		t.Fatalf("the tap failed instead of answering the rule: %v", err)
	}
	if !strings.Contains(res.Content[0].Text, `pressed "Keep editing"`) {
		t.Errorf("the rule's answer is not reported: %q", res.Content[0].Text)
	}
	// Keep editing at its center, then One Button at its own.
	if len(d.tapped) != 2 || d.tapped[0] != "460,1420" || d.tapped[1] != "200,240" {
		t.Errorf("tapped %v, want Keep editing and then One Button", d.tapped)
	}

	// No rule: the refusal names the dialog, not "the screen may have changed".
	h, s, d = fresh()
	_, err = tap(h, s, map[string]interface{}{"target": "text=One Button"})
	if err == nil || !strings.Contains(err.Error(), "Discard changes?") || len(d.tapped) != 0 {
		t.Errorf("with no rule: %v, tapped %v", err, d.tapped)
	}
}

// dialogThenPage shows a dialog until something is tapped, then the app.
type dialogThenPage struct {
	alertDriver
	dialog, page *uitree.Tree
}

func (d *dialogThenPage) Snapshot(ctx context.Context) (*uitree.Tree, error) {
	if len(d.tapped) == 0 {
		return d.dialog, nil
	}
	return d.page, nil
}

// A tap into a page under a dialog answers a rule for it, as a native tap
// does. CHALLENGES 475.
func TestADialogOverAPageIsAnsweredByRule(t *testing.T) {
	dialog, err := uitree.ParseAndroid([]byte(`<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0" width="1080" height="2400">` +
		`<node index="0" package="org.wikipedia" class="android.widget.FrameLayout" bounds="[60,600][1020,1800]">` +
		`<node index="0" package="org.wikipedia" text="The internet is changing." resource-id="android:id/alertTitle" class="android.widget.TextView" bounds="[100,650][980,720]" />` +
		`<node index="1" package="org.wikipedia" text="Close" resource-id="android:id/button2" class="android.widget.Button" clickable="true" enabled="true" bounds="[100,1680][400,1760]" />` +
		`</node></hierarchy>`))
	if err != nil {
		t.Fatal(err)
	}
	page, err := uitree.ParseAndroid([]byte(`<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0" width="1080" height="2400">` +
		`<node index="0" package="org.wikipedia" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]" /></hierarchy>`))
	if err != nil {
		t.Fatal(err)
	}
	fresh := func() (*Handlers, *session, *dialogThenPage) {
		d := &dialogThenPage{dialog: dialog, page: page}
		s := &session{dev: fakeDevice(), driver: d, backend: BackendUIA2,
			webApp: "org.wikipedia", webCtx: "WEBVIEW_org.wikipedia"}
		return NewHandlers(), s, d
	}

	h, s, d := fresh()
	h.dialogsOn(s, map[string]interface{}{"when": "The internet is changing", "press": "Close"})
	_, err = h.webFrame(context.Background(), s)
	if len(d.tapped) != 1 || d.tapped[0] != "250,1720" {
		t.Errorf("tapped %v, want Close", d.tapped)
	}
	if dialogInTheWay(err) {
		t.Errorf("the dialog still stands in the way: %v", err)
	}

	h, s, d = fresh()
	_, err = h.webFrame(context.Background(), s)
	if !dialogInTheWay(err) || len(d.tapped) != 0 {
		t.Errorf("with no rule: %v, tapped %v", err, d.tapped)
	}
}

// A password field in a dialog is not a button captioned with what it holds.
func TestButtonByCaptionNeverMatchesAPassword(t *testing.T) {
	for _, secret := range []bool{false, true} {
		f := &uitree.Node{Class: "android.widget.EditText", Text: "hunter2", TestID: "a:id/pin", Password: secret,
			Clickable: true, Enabled: true, Displayed: true, Bounds: uitree.Rect{X2: 500, Y2: 100}}
		root := &uitree.Node{Class: "android.widget.FrameLayout", Displayed: true, Bounds: f.Bounds, Children: []*uitree.Node{f}}
		f.Parent = root
		if n, _ := buttonByCaption(&uitree.Tree{Root: root}, "hunter2"); (n == nil) != secret {
			t.Errorf("password %v: found %v", secret, n)
		}
	}
}
