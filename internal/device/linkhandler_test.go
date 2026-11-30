package device

import "testing"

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
