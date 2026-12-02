package device

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/fakecmd"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// fakeDevicectl is an xcrun whose devicectl runs cases, a sh case body
// matched against "$*", after logging each call's arguments. A call no case
// answers succeeds with an empty result.
func fakeDevicectl(t *testing.T, cases string) (*Devicectl, func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin := fakecmd.Script(t, dir, "xcrun", `echo "$*" >> `+fakecmd.Path(log)+`
case "$*" in
`+cases+`
  *--help) echo "USAGE: devicectl device [--verbose] <subcommand>" ;;
  *) echo '{"info":{"outcome":"success"},"result":{}}' ;;
esac
`)
	d := &Devicectl{Path: bin, Phone: Phone{UDID: "00008120-TEST"}}
	return d, func() []string {
		b, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

// helpFor answers `--help` for a command devicectl has.
func helpFor(cmd string) string {
	return `  "devicectl device ` + cmd + ` --help") echo "OVERVIEW: x"; echo; echo "USAGE: devicectl device ` +
		cmd + ` [<options>] --device <udid>" ;;
`
}

// An unknown subcommand is answered with its parent's help and exit 0, as
// Xcode 27.1's devicectl answered `device nosuchcmd --help`: that is "no",
// and the answer is asked for once.
func TestSupportsReadsTheUsageLine(t *testing.T) {
	d, calls := fakeDevicectl(t, helpFor("settings appearance"))
	ctx := context.Background()
	if !d.Supports(ctx, "settings", "appearance") {
		t.Error("a command whose help names it was not supported")
	}
	if d.Supports(ctx, "pasteboard", "copy") {
		t.Error("a parent's help was read as the command's")
	}
	d.Supports(ctx, "settings", "appearance")
	if n := len(calls()); n != 2 {
		t.Errorf("asked devicectl %d times for two commands", n)
	}
	if (&Devicectl{}).Supports(ctx, "settings", "appearance") {
		t.Error("a devicectl that cannot run supports something")
	}
	if helpNames([]byte("USAGE: devicectl device settings appearances"), "devicectl device settings appearance") {
		t.Error("a longer command name matched")
	}
}

func TestNeedsNewerNamesXcode(t *testing.T) {
	err := (&Devicectl{}).NeedsNewer("switch light and dark", "settings", "appearance")
	if mobiumerr.CodeOf(err) != mobiumerr.Unsupported || !strings.Contains(err.Error(), "Xcode 27.1") ||
		!strings.Contains(err.Error(), "devicectl device settings appearance") {
		t.Errorf("refusal: %v", err)
	}
}

func TestPhoneAppearanceArgvAndParse(t *testing.T) {
	d, calls := fakeDevicectl(t, `  *"info appearance"*) echo '{"info":{"outcome":"success"},"result":{"userInterfaceStyle":"dark","deviceIdentifier":"X"}}' ;;
`)
	ctx := context.Background()
	a, err := d.Appearance(ctx)
	if err != nil || a.Style != "dark" {
		t.Fatalf("read %+v, %v", a, err)
	}
	if err := d.SetAppearance(ctx, "--mode", "light"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"devicectl device info appearance --device 00008120-TEST --json-output -",
		"devicectl device settings appearance --device 00008120-TEST --mode light --json-output -",
	}
	if got := calls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls\n %q\nwant\n %q", got, want)
	}
}
