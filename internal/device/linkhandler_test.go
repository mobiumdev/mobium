package device

import (
	"context"
	"testing"

	"github.com/mobiumdev/mobium/internal/fakecmd"
)

// The answers are resolve-activity --brief's on the Android 17 emulator.
func TestLinkHandlerOf(t *testing.T) {
	for out, want := range map[string]string{
		"priority=0 preferredOrder=0 match=0x208000 specificIndex=-1 isDefault=true\ncom.android.chrome/com.google.android.apps.chrome.IntentDispatcher\n": "com.android.chrome",
		"dev.mobium.shop/.MainActivity\n": "dev.mobium.shop",
		"No activity found\n":             "",
		"priority=0 preferredOrder=0 match=0x200000 specificIndex=-1 isDefault=false\nandroid/com.android.internal.app.ResolverActivity\n": "",
		"": "",
	} {
		if got := linkHandlerOf(out); got != want {
			t.Errorf("%q: got %q, want %q", out, got, want)
		}
	}
}

// A link nothing handles is said plainly on both platforms. The outputs are
// the Android 17 emulator's, the iOS 27 simulator's and a real iPhone's
// for nosuchapp://x. CHALLENGES 437, 447.
func TestNoAppOpensIt(t *testing.T) {
	for out, want := range map[string]bool{
		"exit status 1: Error: Activity not started, unable to resolve Intent { act=android.intent.action.VIEW dat=nosuchapp://x/... flg=0x10000000 xflg=0x4 }":                  true,
		"exit status 115: An error was encountered processing the command (domain=LSApplicationWorkspaceErrorDomain, code=115):\nSimulator device failed to open nosuchapp://x.": true,
		// A real iPhone 15 Plus (iOS 27.0.1) through WebDriverAgent's /url, CHALLENGES 447.
		"unknown error: Error Domain=LSApplicationWorkspaceErrorDomain Code=115 \"(null)\" UserInfo={_LSFile=LSDOpenService.mm, _LSLine=282}": true,
		"Starting: Intent { act=android.intent.action.VIEW dat=mobiumshop://reset }":                                                          false,
		"exit status 1: Error: Activity class does not exist.":                                                                                false,
	} {
		if got := NoAppOpensIt(out); got != want {
			t.Errorf("%q: %v, want %v", out, got, want)
		}
	}
}

// An approved app link resolves to its app only with the DEFAULT category
// that am start adds; without it, to the chooser. Measured on the Android
// 17 emulator, CHALLENGES 494.
func TestLinkHandlerAsksAsAmStartDoes(t *testing.T) {
	bin := fakecmd.Script(t, t.TempDir(), "adb", `case "$*" in
  *resolve-activity*android.intent.category.DEFAULT*) echo twin.app/.Link ;;
  *resolve-activity*) echo android/com.android.internal.app.ResolverActivity ;;
esac`)
	a := &ADB{Path: bin, Serial: "fake"}
	got, err := a.LinkHandler(context.Background(), "https://twin.example.com/x")
	if err != nil {
		t.Fatal(err)
	}
	if got != "twin.app" {
		t.Errorf("LinkHandler = %q, want twin.app", got)
	}
}
