package device

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/fakecmd"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// launchADB is an adb that resolves a phone app by its bare package and a TV
// app only by LEANBACK_LAUNCHER, as a Fire TV did for Prime Video, and
// records what am start was asked to start.
func launchADB(t *testing.T) (*ADB, string) {
	t.Helper()
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	bin := fakecmd.Script(t, dir, "adb", `case "$*" in
  *resolve-activity*LEANBACK_LAUNCHER*tv.app) echo "priority=0 preferredOrder=0 match=0x108000"; echo tv.app/.Ignition ;;
  *resolve-activity*phone.app) echo phone.app/.Main ;;
  *resolve-activity*) echo "No activity found" ;;
  *"am start"*) echo "$*" > `+fakecmd.Path(started)+`; echo "Starting: Intent" ;;
esac`)
	return &ADB{Path: bin, Serial: "fake"}, started
}

func TestLaunchFallsBackToLeanback(t *testing.T) {
	cases := []struct{ pkg, component string }{
		{"phone.app", "phone.app/.Main"},
		{"tv.app", "tv.app/.Ignition"},
	}
	for _, c := range cases {
		a, started := launchADB(t)
		if err := a.LaunchApp(context.Background(), c.pkg); err != nil {
			t.Fatalf("%s: %v", c.pkg, err)
		}
		got, err := os.ReadFile(started)
		if err != nil {
			t.Fatal(err)
		}
		// Unquoted: the fake adb's shell on Windows strips the quotes that
		// IntentOpts' own test holds.
		if !strings.Contains(strings.ReplaceAll(string(got), "'", ""), "-n "+c.component) {
			t.Errorf("%s: am start got %q, want %s", c.pkg, got, c.component)
		}
	}

	a, _ := launchADB(t)
	err := a.LaunchApp(context.Background(), "missing.app")
	var me *mobiumerr.Error
	if !errors.As(err, &me) || me.Code != mobiumerr.InvalidArgument {
		t.Errorf("an app with neither launcher: %v, want invalid_argument", err)
	}
}

// TestIntentOptsTypesAndQuotes: each extra takes its flag from its JSON
// type, and every value is quoted for the device's shell, where a space or
// a $ in a value or a nested class's name would otherwise split or expand.
func TestIntentOptsTypesAndQuotes(t *testing.T) {
	got, err := IntentOpts("android.intent.action.VIEW", "shop://cart?id=1&x=2", map[string]interface{}{
		"api": "https://dev.example.com/v 2", "beta": true, "count": float64(3),
		"big": float64(5_000_000_000), "ratio": 0.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "-a 'android.intent.action.VIEW' -d 'shop://cart?id=1&x=2' " +
		"--es 'api' 'https://dev.example.com/v 2' --ez 'beta' 'true' --el 'big' '5000000000' " +
		"--ei 'count' '3' --ef 'ratio' '0.5'"
	if s := strings.Join(got, " "); s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
	if _, err := IntentOpts("", "", map[string]interface{}{"list": []interface{}{1}}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("a list extra: %v", err)
	}
}

// TestLaunchTiming: `am start -W` on Android 17, read for its launch state and
// times; a launch that reported no time is not given one.
func TestLaunchTiming(t *testing.T) {
	out := "Starting: Intent { cmp=org.wikipedia/.main.MainActivity }\nStatus: ok\nLaunchState: COLD\n" +
		"Activity: org.wikipedia/.main.MainActivity\nTotalTime: 812\nWaitTime: 815\nComplete\n"
	got, err := launchTiming(out)
	if err != nil || got.State != "COLD" || got.TotalMs != 812 || got.WaitMs != 815 {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := launchTiming("Starting: Intent\nStatus: timeout\nComplete\n"); mobiumerr.CodeOf(err) != mobiumerr.NotConfirmed {
		t.Errorf("a timed-out launch: %v", err)
	}
	front := "Starting: Intent { cmp=org.wikipedia/.DefaultIcon }\nWarning: Activity not started, intent has been " +
		"delivered to currently running top-most instance.\nStatus: ok\nLaunchState: UNKNOWN (0)\nTotalTime: 0\nWaitTime: 3\nComplete\n"
	if got, err := launchTiming(front); err != nil || got.State != LaunchInFront || got.TotalMs != 0 {
		t.Errorf("an app already in front: %+v, %v", got, err)
	}
	hot := "Warning: Activity not started, its current task has been brought to the front\nStatus: ok\n" +
		"LaunchState: HOT\nTotalTime: 35\nWaitTime: 37\nComplete\n"
	if got, err := launchTiming(hot); err != nil || got.State != "HOT" || got.TotalMs != 35 {
		t.Errorf("a hot start: %+v, %v", got, err)
	}
}

// TestLaunchSpecNamesTheActivity: a named activity is started as given, with
// no launcher resolved; an activity the app does not export is refused with
// what am start said, though it exits 0.
func TestLaunchSpecNamesTheActivity(t *testing.T) {
	a, started := launchADB(t)
	if _, err := a.LaunchSpec(context.Background(), "phone.app", Launch{Activity: ".Settings$Inner"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(started)
	if !strings.Contains(strings.ReplaceAll(string(got), "'", ""), "-n phone.app/.Settings$Inner") {
		t.Errorf("am start got %q", got)
	}

	// Android 17: the exception on stderr, and exit 255.
	dir := t.TempDir()
	bin := fakecmd.Script(t, dir, "adb", `case "$*" in
  *"am start"*) echo "Starting: Intent"; echo "Exception occurred while executing 'start':" >&2
    echo "java.lang.SecurityException: Permission Denial: starting Intent { cmp=phone.app/.Hidden } from null not exported from uid 10237" >&2
    exit 255 ;;
esac`)
	_, err := (&ADB{Path: bin, Serial: "fake"}).LaunchSpec(context.Background(), "phone.app", Launch{Activity: ".Hidden"})
	if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument || !strings.Contains(err.Error(), "does not export") ||
		strings.Contains(err.Error(), "SecurityException") {
		t.Errorf("an activity not exported: %v", err)
	}
}
