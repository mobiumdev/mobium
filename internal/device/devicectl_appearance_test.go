package device

import (
	"context"
	"encoding/json"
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

// The keys `device info appearance` returned on the iPhone 15 Plus, with the
// switches as `reduceMotion.enabled`. increaseContrast and textSize are given
// in each shape they might take, since theirs was not recorded.
func TestParsePhoneAppearanceSettings(t *testing.T) {
	const base = `"userInterfaceStyle":"light","reduceMotion":{"enabled":true},"reduceTransparency":{"enabled":false},` +
		`"showBorders":{"enabled":false},"colorFilter":{"enabled":false},"largerAccessibilitySizesEnabled":false,` +
		`"lookAndFeel":"clear","liquidGlassOpacity":0.5,"supportedLooksAndFeels":["clear","tinted"],"deviceIdentifier":"X"`
	cases := []struct {
		contrast, size string
		wantOn         *bool
		wantSize       string
	}{
		{`true`, `"large"`, ptr(true), "large"},
		{`{"enabled":false}`, `"accessibility-medium"`, ptr(false), "accessibility-medium"},
		{`"on"`, `"UICTContentSizeCategoryAccessibilityXL"`, ptr(true), "accessibility-extra-large"},
		{`"disabled"`, `"xxl"`, ptr(false), "extra-extra-large"},
		{`{"level":2}`, `{"category":"large"}`, nil, ""},
	}
	for _, c := range cases {
		a, err := parsePhoneAppearance(json.RawMessage(`{` + base + `,"increaseContrast":` + c.contrast + `,"textSize":` + c.size + `}`))
		if err != nil {
			t.Fatal(err)
		}
		if a.Style != "light" || a.ReduceMotion == nil || !*a.ReduceMotion || a.ReduceTransparency == nil ||
			*a.ReduceTransparency || a.LargerSizes == nil || *a.LargerSizes {
			t.Errorf("%s: switches read %+v", c.contrast, a)
		}
		if (a.IncreaseContrast == nil) != (c.wantOn == nil) || a.IncreaseContrast != nil && *a.IncreaseContrast != *c.wantOn {
			t.Errorf("increaseContrast %s read %v", c.contrast, a.IncreaseContrast)
		}
		if a.TextSize != c.wantSize {
			t.Errorf("textSize %s read %q, want %q", c.size, a.TextSize, c.wantSize)
		}
	}
}

func ptr(b bool) *bool { return &b }

func TestPhoneOrientationArgv(t *testing.T) {
	d, calls := fakeDevicectl(t, "")
	if err := d.SetOrientation(context.Background(), "landscapeLeft"); err != nil {
		t.Fatal(err)
	}
	want := "devicectl device orientation set --device 00008120-TEST landscapeLeft --json-output -"
	if got := calls(); len(got) != 1 || got[0] != want {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// A negative coordinate goes with "=", or devicectl reads it as an option;
// a route goes in a file, which is gone afterwards.
func TestPhoneLocationArgv(t *testing.T) {
	d, calls := fakeDevicectl(t, `  *"location route"*) set -- $*; cp "$9" "$(dirname "$0")/route.json"; echo '{"info":{"outcome":"success"},"result":{}}' ;;
`)
	ctx := context.Background()
	if err := d.SimulateLocation(ctx, -33.8688, -122.4194); err != nil {
		t.Fatal(err)
	}
	if err := d.ClearLocation(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.SimulateRoute(ctx, []Point{{37.7749, -122.4194}, {-33.8688, 151.2093}}, 12.5); err != nil {
		t.Fatal(err)
	}
	got := calls()
	want := []string{
		"devicectl device simulate location coordinate --device 00008120-TEST --latitude=-33.8688 --longitude=-122.4194 --json-output -",
		"devicectl device simulate location clear --device 00008120-TEST --json-output -",
	}
	if len(got) != 3 || strings.Join(got[:2], "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls\n %q\nwant\n %q", got, want)
	}
	route := strings.Fields(got[2])
	if strings.Join(route[:8], " ") != "devicectl device simulate location route --device 00008120-TEST --route-file" {
		t.Errorf("route call %q", got[2])
	}
	if _, err := os.Stat(route[8]); !os.IsNotExist(err) {
		t.Errorf("the route file was left behind: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(d.Path), "route.json"))
	if err != nil {
		t.Fatal(err)
	}
	const wantRoute = `{"mode":"interval","interval":1,"speed":12.5,"waypoints":[{"latitude":37.7749,"longitude":-122.4194},{"latitude":-33.8688,"longitude":151.2093}]}`
	if string(b) != wantRoute {
		t.Errorf("route file\n %s\nwant\n %s", b, wantRoute)
	}
}

// Copy hands the text over on standard input; paste takes it from standard
// output, with the JSON in a file, since paste refuses `--json-output -`.
func TestPhonePasteboardArgv(t *testing.T) {
	d, calls := fakeDevicectl(t, `  *"pasteboard copy"*) cat > "$(dirname "$0")/pasted"; echo '{"info":{"outcome":"success"},"result":{}}' ;;
  *"pasteboard paste"*) set -- $*; [ "$7" = "-q" ] && [ "$8" = "--json-output" ] && [ "$9" != "-" ] || exit 9
    echo '{"info":{"outcome":"success"},"result":{"contentType":"public.utf8-plain-text","contentSize":12}}' > "$9"; printf '%s' "$(cat "$(dirname "$0")/pasted")" ;;
`)
	ctx := context.Background()
	const text = "héllo\nwörld"
	if err := d.Copy(ctx, text); err != nil {
		t.Fatal(err)
	}
	got, err := d.Paste(ctx)
	if err != nil || got != text {
		t.Fatalf("pasted %q, %v", got, err)
	}
	c := calls()
	if c[0] != "devicectl device pasteboard copy --device 00008120-TEST --json-output -" {
		t.Errorf("copy %q", c[0])
	}
	f := strings.Fields(c[1])
	if len(f) != 9 || strings.Join(f[:8], " ") != "devicectl device pasteboard paste --device 00008120-TEST -q --json-output" || f[8] == "-" {
		t.Fatalf("paste %q", c[1])
	}
	if _, err := os.Stat(f[8]); !os.IsNotExist(err) {
		t.Errorf("devicectl's answer file was left behind: %v", err)
	}
}

// An empty pasteboard reads as "", whatever devicectl prints: without -q,
// on a real iPhone, it printed "Pasteboard is empty." where the text goes,
// and Mobium answered that the clipboard held those words. CHALLENGES 455.
func TestPhoneEmptyPasteboardIsEmpty(t *testing.T) {
	for _, result := range []string{`{}`, `{"contentType":"public.utf8-plain-text","contentSize":0}`} {
		d, _ := fakeDevicectl(t, `  *"pasteboard paste"*) set -- $*; echo '{"info":{"outcome":"success"},"result":`+result+`}' > "$9"; echo "Pasteboard is empty." ;;
`)
		if got, err := d.Paste(context.Background()); err != nil || got != "" {
			t.Errorf("result %s: pasted %q, %v", result, got, err)
		}
	}
}

// A paste devicectl reports failed is an error, never an empty clipboard.
func TestPhonePasteFailureIsNotEmpty(t *testing.T) {
	d, _ := fakeDevicectl(t, `  *"pasteboard paste"*) set -- $*; echo '{"info":{"outcome":"failed"},"error":{"code":1,"domain":"X","userInfo":{"NSLocalizedDescription":{"string":"no text"}}}}' > "$9"; exit 1 ;;
`)
	if _, err := d.Paste(context.Background()); err == nil || !strings.Contains(err.Error(), "no text") {
		t.Errorf("paste: %v", err)
	}
}
