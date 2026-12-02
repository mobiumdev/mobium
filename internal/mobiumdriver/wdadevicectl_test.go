package mobiumdriver

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/fakecmd"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// devicectlPhone is a phone whose xcrun runs cases, a sh case body matched
// against "$*", after logging each call. state is a file the cases may keep
// the phone's settings in. Help is answered for the commands in has.
func devicectlPhone(t *testing.T, has []string, cases string) (w *WDA, calls func() []string, state string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	state = filepath.Join(dir, "state")
	var help strings.Builder
	for _, c := range has {
		help.WriteString(`  "devicectl device ` + c + ` --help") echo "USAGE: devicectl device ` + c + ` [<options>] --device <udid>" ;;` + "\n")
	}
	bin := fakecmd.Script(t, dir, "xcrun", `STATE=`+fakecmd.Path(state)+`
case "$*" in *--help) ;; *) echo "$*" >> `+fakecmd.Path(log)+` ;; esac
ok() { echo "{\"info\":{\"outcome\":\"success\"},\"result\":$1}"; }
case "$*" in
`+help.String()+cases+`
  *--help) echo "USAGE: devicectl device [--verbose] <subcommand>" ;;
  *) ok '{}' ;;
esac
`)
	w = &WDA{phone: &device.Devicectl{Path: bin, Phone: device.Phone{UDID: "00008120-TEST"}}, scale: 1}
	return w, func() []string {
		b, _ := os.ReadFile(log)
		if len(b) == 0 {
			return nil
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}, state
}

// The appearance cases keep the style in the state file.
const fakeAppearance = `  *"settings appearance"*"--mode dark"*) echo dark > "$STATE"; ok '{}' ;;
  *"settings appearance"*"--mode light"*) echo light > "$STATE"; ok '{}' ;;
  *"info appearance"*) ok "{\"userInterfaceStyle\":\"$(cat "$STATE" 2>/dev/null || echo light)\"}" ;;
`

func TestAPhoneSwitchesAppearanceThroughDevicectl(t *testing.T) {
	w, calls, _ := devicectlPhone(t, []string{"settings appearance"}, fakeAppearance)
	ctx := context.Background()
	if !w.HasCapability(CapAppearance) {
		t.Fatal("a phone with Xcode 27.1's devicectl declined appearance")
	}
	if got, err := w.Appearance(ctx); err != nil || got != "light" {
		t.Fatalf("read %q, %v", got, err)
	}
	if err := w.SetAppearance(ctx, "dark"); err != nil {
		t.Fatal(err)
	}
	want := "devicectl device settings appearance --device 00008120-TEST --mode dark --json-output -"
	found := false
	for _, c := range calls() {
		found = found || c == want
	}
	if !found {
		t.Errorf("no %q among %q", want, calls())
	}
	if got, _ := w.Appearance(ctx); got != "dark" {
		t.Errorf("reads %q after the change", got)
	}
	if err := w.SetAppearance(ctx, "auto"); mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("auto: %v", err)
	}
}

// A change devicectl accepts and the phone does not show is not reported done.
func TestAPhoneAppearanceThatDoesNotTakeIsNotConfirmed(t *testing.T) {
	w, _, _ := devicectlPhone(t, []string{"settings appearance"},
		`  *"info appearance"*) ok '{"userInterfaceStyle":"light"}' ;;
`)
	if err := w.SetAppearance(context.Background(), "dark"); mobiumerr.CodeOf(err) != mobiumerr.NotConfirmed {
		t.Errorf("a change that did not take: %v", err)
	}
}

// An older devicectl keeps the refusal, and names the Xcode that has it.
func TestAPhoneOnAnOlderXcodeNamesXcode271(t *testing.T) {
	w, calls, _ := devicectlPhone(t, nil, "")
	if w.HasCapability(CapAppearance) {
		t.Error("appearance offered without the devicectl command")
	}
	err := Declined(w, CapAppearance)
	if err == nil || !strings.Contains(err.Error(), "Xcode 27.1") || !strings.Contains(err.Error(), "real iPhone") {
		t.Errorf("refusal: %v", err)
	}
	if err := w.SetAppearance(context.Background(), "dark"); mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("the backstop: %v", err)
	}
	if c := calls(); len(c) != 0 {
		t.Errorf("an older devicectl was asked to act: %q", c)
	}
}

// The accessibility cases keep reduce motion, the text size and Larger
// Accessibility Sizes in files beside the state file.
const fakeAX = `  *"settings appearance"*) set -- $*
    while [ $# -gt 0 ]; do case "$1" in
      --reduce-motion) echo "$2" > "$STATE.rm" ;;
      --text-size) echo "$2" > "$STATE.ts" ;;
      --larger-accessibility-sizes) echo "$2" > "$STATE.las" ;;
    esac; shift; done; ok '{}' ;;
  *"info appearance"*) rm=$(cat "$STATE.rm" 2>/dev/null || echo off); las=$(cat "$STATE.las" 2>/dev/null || echo off)
    ts=$(cat "$STATE.ts" 2>/dev/null || echo large)
    b() { [ "$1" = on ] && echo true || echo false; }
    ok "{\"userInterfaceStyle\":\"light\",\"reduceMotion\":{\"enabled\":$(b $rm)},\"textSize\":\"$ts\",\"largerAccessibilitySizesEnabled\":$(b $las)}" ;;
`

func TestAPhoneSetsAccessibilityThroughDevicectlAndPutsItBack(t *testing.T) {
	w, calls, state := devicectlPhone(t, []string{"settings appearance"}, fakeAX)
	ctx := context.Background()
	read := func(f string) string { b, _ := os.ReadFile(state + "." + f); return strings.TrimSpace(string(b)) }

	if v, err := w.AccessibilitySetting(ctx, device.AXReduceMotion); err != nil || v != device.AXOff {
		t.Fatalf("reduce_motion read %q, %v", v, err)
	}
	undoMotion, err := w.SetAccessibilitySetting(ctx, device.AXReduceMotion, "on")
	if err != nil || read("rm") != "on" {
		t.Fatalf("reduce_motion on: %v; phone has %q", err, read("rm"))
	}
	undoSize, err := w.SetAccessibilitySetting(ctx, device.AXTextSize, "accessibility-large")
	if err != nil || read("ts") != "accessibility-large" || read("las") != "on" {
		t.Fatalf("text size: %v; phone has %q, larger sizes %q", err, read("ts"), read("las"))
	}
	if err := undoMotion(ctx); err != nil || read("rm") != "off" {
		t.Errorf("reduce_motion put back: %v; phone has %q", err, read("rm"))
	}
	if err := undoSize(ctx); err != nil || read("ts") != "large" || read("las") != "off" {
		t.Errorf("text size put back: %v; phone has %q, larger sizes %q", err, read("ts"), read("las"))
	}
	want := []string{
		"devicectl device settings appearance --device 00008120-TEST --reduce-motion on --json-output -",
		"devicectl device settings appearance --device 00008120-TEST --text-size accessibility-large --larger-accessibility-sizes on --json-output -",
		"devicectl device settings appearance --device 00008120-TEST --reduce-motion off --json-output -",
		"devicectl device settings appearance --device 00008120-TEST --text-size large --larger-accessibility-sizes off --json-output -",
	}
	var sets []string
	for _, c := range calls() {
		if strings.Contains(c, "settings appearance") {
			sets = append(sets, c)
		}
	}
	if strings.Join(sets, "\n") != strings.Join(want, "\n") {
		t.Errorf("sets\n %q\nwant\n %q", sets, want)
	}
	if _, err := w.SetAccessibilitySetting(ctx, device.AXTextSize, "huge"); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("an unknown size: %v", err)
	}
}

// A text size devicectl reports in a form not read is refused, not guessed,
// and nothing is changed.
func TestAPhoneTextSizeInAnUnknownFormIsRefused(t *testing.T) {
	w, calls, _ := devicectlPhone(t, []string{"settings appearance"},
		`  *"info appearance"*) ok '{"userInterfaceStyle":"light","textSize":{"category":3}}' ;;
`)
	if _, err := w.SetAccessibilitySetting(context.Background(), device.AXTextSize, "large"); mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("set: %v", err)
	}
	for _, c := range calls() {
		if strings.Contains(c, "settings appearance") {
			t.Errorf("changed the phone: %s", c)
		}
	}
}

// On an older Xcode, text size keeps its refusal and names Xcode 27.1.
func TestAPhoneTextSizeOnAnOlderXcode(t *testing.T) {
	w, _, _ := devicectlPhone(t, nil, "")
	_, err := w.AccessibilitySetting(context.Background(), device.AXTextSize)
	if mobiumerr.CodeOf(err) != mobiumerr.Unsupported || !strings.Contains(err.Error(), "Xcode 27.1") {
		t.Errorf("refusal: %v", err)
	}
}

// The orientation cases keep devicectl's name for the turn in the state
// file, which the WebDriverAgent below reads as the app's rotation; the
// rotation lock is on.
const fakeOrientation = `  *"orientation set"*) set -- $*; echo "$7" > "$STATE"; ok '{}' ;;
  *"orientation get"*) ok '{"deviceOrientation":"portrait","deviceOrientationNonFlat":"portrait","deviceIsOrientationLocked":true}' ;;
`

// phoneRotation is WebDriverAgent in front of an app that turns as the
// phone's devicectl was told, when allowed lists the turn.
func phoneRotation(t *testing.T, w *WDA, state string, allowed ...string) {
	t.Helper()
	z := map[string]int{"portrait": 0, "landscapeLeft": 270, "portraitUpsideDown": 180, "landscapeRight": 90}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			t.Errorf("WebDriverAgent was asked to turn the phone: %s", r.URL.Path)
			rw.Write([]byte(`{"value":null}`))
			return
		}
		b, _ := os.ReadFile(state)
		name, deg := strings.TrimSpace(string(b)), 0
		for _, a := range allowed {
			if a == name {
				deg = z[name]
			}
		}
		fmt.Fprintf(rw, `{"value":{"x":0,"y":0,"z":%d}}`, deg)
	}))
	t.Cleanup(srv.Close)
	c := newW3CClient(5 * time.Second)
	c.setBase(srv.URL)
	c.sessionID = "S1"
	w.w3c = c
}

func TestAPhoneTurnsThroughDevicectl(t *testing.T) {
	w, calls, state := devicectlPhone(t, []string{"orientation set"}, fakeOrientation)
	phoneRotation(t, w, state, "portrait", "landscapeLeft", "landscapeRight")
	ctx := context.Background()

	undo, err := w.SaveOrientation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{OrientationLandscape, OrientationLandscapeReverse} {
		if err := w.SetOrientation(ctx, mode); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if got, _, _ := w.Orientation(ctx); got != mode {
			t.Errorf("after %s read %s", mode, got)
		}
	}
	if err := undo(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := w.Orientation(ctx); got != OrientationPortrait {
		t.Errorf("the session's end left the phone %s", got)
	}
	var sets []string
	for _, c := range calls() {
		if strings.Contains(c, "orientation set") {
			sets = append(sets, c)
		}
	}
	want := []string{
		"devicectl device orientation set --device 00008120-TEST landscapeLeft --json-output -",
		"devicectl device orientation set --device 00008120-TEST landscapeRight --json-output -",
		"devicectl device orientation set --device 00008120-TEST portrait --json-output -",
	}
	if strings.Join(sets, "\n") != strings.Join(want, "\n") {
		t.Errorf("sets\n %q\nwant\n %q", sets, want)
	}
}

// The session's end turns the phone back even when the app in front reads
// the saved orientation already: on the iPhone 15 Plus, a session ended on
// the home screen, portrait only, left the phone in landscapeLeft.
func TestAPhoneIsTurnedBackUnderAPortraitOnlyApp(t *testing.T) {
	w, calls, state := devicectlPhone(t, []string{"orientation set"}, fakeOrientation)
	phoneRotation(t, w, state, "portrait", "landscapeLeft")
	ctx := context.Background()
	undo, err := w.SaveOrientation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetOrientation(ctx, OrientationLandscape); err != nil {
		t.Fatal(err)
	}
	phoneRotation(t, w, state, "portrait") // the home screen comes to the front
	if err := undo(ctx); err != nil {
		t.Fatal(err)
	}
	c := calls()
	if last := c[len(c)-1]; !strings.Contains(last, "orientation set --device 00008120-TEST portrait ") {
		t.Errorf("the phone was not turned back: %q", c)
	}
	if b, _ := os.ReadFile(state); strings.TrimSpace(string(b)) != "portrait" {
		t.Errorf("the phone was left %s", b)
	}
}

// A portrait-only app stays upright, and the request is taken back.
func TestAPhonePortraitOnlyAppIsStillRefused(t *testing.T) {
	w, calls, state := devicectlPhone(t, []string{"orientation set"}, fakeOrientation)
	phoneRotation(t, w, state, "portrait")
	old := orientationWait
	orientationWait = 300 * time.Millisecond
	t.Cleanup(func() { orientationWait = old })

	err := w.SetOrientation(context.Background(), OrientationLandscape)
	if mobiumerr.CodeOf(err) != mobiumerr.NotConfirmed || !strings.Contains(err.Error(), "still portrait") {
		t.Fatalf("a portrait-only app: %v", err)
	}
	// The phone's Rotation Lock refuses a turn the same way, and nothing
	// outside the phone reads it (CHALLENGES 453).
	if e, _ := mobiumerr.As(err); !strings.Contains(err.Error(), "Rotation Lock") ||
		!strings.Contains(e.Remedy, "turn Rotation Lock off in Control Center") {
		t.Errorf("the refusal does not name the phone's Rotation Lock: %v", err)
	}
	c := calls()
	if last := c[len(c)-1]; !strings.Contains(last, "orientation set --device 00008120-TEST portrait ") {
		t.Errorf("the request was not taken back: %q", c)
	}
}

// Without the devicectl command a phone turns through WebDriverAgent.
func TestAPhoneOnAnOlderXcodeTurnsAsBefore(t *testing.T) {
	w, _, _ := devicectlPhone(t, nil, "")
	d := fakeRotation(t, 0, 270)
	d.phone = w.phone
	if err := d.SetOrientation(context.Background(), OrientationLandscape); err != nil {
		t.Errorf("turn through WebDriverAgent: %v", err)
	}
}

func TestAPhoneSimulatesLocationThroughDevicectl(t *testing.T) {
	w, calls, _ := devicectlPhone(t, []string{"simulate location coordinate", "simulate location route"}, "")
	ctx := context.Background()
	if !w.HasCapability(CapGeolocation) || !w.HasCapability(CapRoutes) {
		t.Fatal("a phone with Xcode 27.1's devicectl declined a location")
	}
	if err := w.SetLocation(ctx, 51.5074, -0.1278); err != nil {
		t.Fatal(err)
	}
	if err := w.StartRoute(ctx, []device.Point{{Lat: 1, Lon: 2}, {Lat: 3, Lon: 4}}, 5); err != nil {
		t.Fatal(err)
	}
	if err := w.ClearLocation(ctx); err != nil {
		t.Fatal(err)
	}
	c := calls()
	if len(c) != 3 || c[0] != "devicectl device simulate location coordinate --device 00008120-TEST --latitude=51.5074 --longitude=-0.1278 --json-output -" ||
		!strings.HasPrefix(c[1], "devicectl device simulate location route --device 00008120-TEST --route-file ") ||
		c[2] != "devicectl device simulate location clear --device 00008120-TEST --json-output -" {
		t.Errorf("calls %q", c)
	}

	old, _, _ := devicectlPhone(t, nil, "")
	for _, capability := range []string{CapGeolocation, CapRoutes} {
		if err := Declined(old, capability); err == nil || !strings.Contains(err.Error(), "Xcode 27.1") {
			t.Errorf("%s on an older Xcode: %v", capability, err)
		}
	}
	if err := old.SetLocation(ctx, 1, 2); mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("the backstop: %v", err)
	}
}

func TestAPhoneClipboardThroughDevicectl(t *testing.T) {
	w, calls, _ := devicectlPhone(t, []string{"pasteboard copy", "pasteboard paste"},
		`  *"pasteboard copy"*) cat > "$STATE"; ok '{}' ;;
  *"pasteboard paste"*) set -- $*; ok '{"contentType":"public.utf8-plain-text","contentSize":1}' > "$9"; cat "$STATE" ;;
`)
	ctx := context.Background()
	if !w.HasCapability(CapClipboard) || !w.HasCapability(CapClipboardRead) {
		t.Fatal("a phone with Xcode 27.1's devicectl declined the clipboard")
	}
	if err := w.SetClipboard(ctx, "mobium clip"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.ClipboardText(ctx); err != nil || got != "mobium clip" {
		t.Errorf("read %q, %v", got, err)
	}
	if c := calls(); len(c) != 2 || c[0] != "devicectl device pasteboard copy --device 00008120-TEST --json-output -" {
		t.Errorf("calls %q", c)
	}

	old, oldCalls, _ := devicectlPhone(t, nil, "")
	for _, capability := range []string{CapClipboard, CapClipboardRead} {
		if err := Declined(old, capability); err == nil || !strings.Contains(err.Error(), "Xcode 27.1") {
			t.Errorf("%s on an older Xcode: %v", capability, err)
		}
	}
	if _, err := old.ClipboardText(ctx); mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("the backstop: %v", err)
	}
	if c := oldCalls(); len(c) != 0 {
		t.Errorf("an older devicectl was asked to act: %q", c)
	}
}
