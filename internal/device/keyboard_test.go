package device

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/fakecmd"
)

// The head of `dumpsys input_method` captured on the Pixel 7 AVD (API 35)
// with a text field focused and the keyboard up.
func TestParseInputShownReadsARealDump(t *testing.T) {
	raw, err := os.ReadFile("testdata/input-method-shown-api35.txt")
	if err != nil {
		t.Fatal(err)
	}
	up, err := parseInputShown(string(raw))
	if err != nil || !up {
		t.Fatalf("up = %v, err = %v; want true", up, err)
	}
	if up, err := parseInputShown("mCurMethodId=x mInputShown=false mSystemReady=true"); err != nil || up {
		t.Errorf("hidden read as %v, %v", up, err)
	}
	// Output that does not say is not taken as "hidden".
	if _, err := parseInputShown("Current Input Method Manager state:"); err == nil {
		t.Error("an answer with no mInputShown was read as hidden")
	}
}

// The keyboard's own dump follows the line, and is not read (CHALLENGES 550).
func TestKeyboardShownStopsAtItsLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in adb is a shell script")
	}
	// Text, as a dump is: GNU grep may answer "binary file matches" for zeros.
	const rest = "yes | head -c 1000000 && touch \"$0.read\""
	for _, c := range []struct {
		name, dump string
		up, fails  bool
	}{
		{"up", "echo '  mShowRequested=true mInputShown=true'; " + rest, true, false},
		{"hidden", "echo '      mInputShown=false'; " + rest, false, false},
		{"not said", "echo 'Current Input Method Manager state:'", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range map[string]string{
				"dumpsys": c.dump,
				"adb":     `while [ "$1" != shell ]; do shift; done; shift; PATH="` + dir + `:$PATH" exec sh -c "$*"`,
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			up, err := (&ADB{Path: filepath.Join(dir, "adb"), Serial: "emulator-5554"}).KeyboardShown(context.Background())
			if up != c.up || (err != nil) != c.fails {
				t.Errorf("up = %v, err = %v; want %v, error %v", up, err, c.up, c.fails)
			}
			if c.fails && !strings.Contains(err.Error(), "did not say") {
				t.Errorf("err = %v; want that Android did not say", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "dumpsys.read")); err == nil {
				t.Error("the whole dump was read")
			}
		})
	}
}

// The input method's touchable region, as `dumpsys window InputMethod` gave it
// on a headed Pixel 7 AVD: Gboard's floating toolbar at the left edge, and a
// strip along the bottom. Its frame is the whole screen below the status
// bar, which covers everything and means nothing.
func TestIMERegions(t *testing.T) {
	out := `  Window #0 Window{d131759 u0 InputMethod}:
    mViewVisibility=0x0 mHaveFrame=true mObscured=false
    touchable region=SkRegion((21,965,169,1525)(0,2337,1080,2400))
    Frames: parent=[0,136][1080,2400] display=[0,136][1080,2400] frame=[0,136][1080,2400]
    isVisible=true`
	got := parseIMERegions(out)
	want := [][4]int{{21, 965, 169, 1525}, {0, 2337, 1080, 2400}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("regions = %v, want %v", got, want)
	}
	hidden := strings.Replace(out, "isVisible=true", "isVisible=false", 1)
	if got := parseIMERegions(hidden); got != nil {
		t.Errorf("a hidden keyboard has regions: %v", got)
	}
}

// The clipboard's preview, from the same dumpsys on the same AVD a moment
// after app_clipboard wrote: its window and, after it, the display's list of
// every visible window, whose "touchableRegion=" is another spelling and
// must not be read as the preview's.
func TestClipboardPreviewRegions(t *testing.T) {
	out := `  Window #0 Window{7f76725 u0 ClipboardOverlay}:
    mTouchableInsets=3 mGivenInsetsPending=false
    touchable region=SkRegion((179,1985,367,2048)(32,2048,367,2121)(-31,2121,654,2336)(253,2336,654,2352))
    isVisible=true
    3 visible windows: [f96b7a9 ScreenDecorOverlay, frame=[Rect(0, 0 - 1080, 136)], touchableRegion=SkRegion((480,0,625,136))]`
	got := parseIMERegions(out)
	want := [][4]int{{179, 1985, 367, 2048}, {32, 2048, 367, 2121}, {-31, 2121, 654, 2336}, {253, 2336, 654, 2352}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("regions = %v, want %v", got, want)
	}
	// With no preview up, dumpsys names no window.
	if got := parseIMERegions("WINDOW MANAGER WINDOWS (dumpsys window windows)\n"); got != nil {
		t.Errorf("no preview has regions: %v", got)
	}
}

// As `dumpsys input_method` gave it on Android 15 for a keyboard with no keys
// and for Gboard (CHALLENGES 553).
func TestKeyboardDeclinedReadsTheKeyboardsOwnAnswer(t *testing.T) {
	const line = "  mShowInputRequested=%s mLastShowInputRequested=%[1]s mShowInputFlags=0x0"
	for answer, want := range map[string]bool{fmt.Sprintf(line, "false"): true, fmt.Sprintf(line, "true"): false, "": false} {
		dir := t.TempDir()
		bin := fakecmd.Script(t, dir, "adb", `case "$*" in *mShowInputRequested=*) echo "`+answer+`" ;; esac`)
		got, err := (&ADB{Path: bin, Serial: "emulator-5554"}).KeyboardDeclined(context.Background())
		if err != nil || got != want {
			t.Errorf("%q: declined = %v, %v; want %v", answer, got, err, want)
		}
	}
}
