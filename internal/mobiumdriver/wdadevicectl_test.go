package mobiumdriver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
