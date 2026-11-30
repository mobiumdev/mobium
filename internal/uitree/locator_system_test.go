package uitree

import "testing"

// Under Android's "Pixel Launcher isn't responding" dialog the hierarchy holds
// the dialog's window alone, owned by the system's "android" package. MobiumApp's
// testid=title found nothing exact there, and its substring fallback matched the
// dialog's android:id/alertTitle, so a wait for the app's title answered
// "visible" with the dialog up and its rule never pressed Wait. Captured on a
// CI emulator, API 35. CHALLENGES 438.
func TestABareTestIDDoesNotReachIntoASystemDialog(t *testing.T) {
	tree := loadFixture(t, "android-not-responding-uia2.xml")
	resolve := func(loc string) []*Node {
		t.Helper()
		l, err := ParseLocator(loc)
		if err != nil {
			t.Fatalf("%s: %v", loc, err)
		}
		return l.Resolve(tree)
	}
	if got := resolve("testid=title"); len(got) != 0 {
		t.Errorf("testid=title found %d node(s) in the system dialog, first %q", len(got), got[0].TestID)
	}
	// Named whole, the dialog's own IDs are still found: that is how a test
	// answers the dialog itself.
	for _, loc := range []string{"testid=aerr_wait", "testid=android:id/aerr_wait", "testid=alertTitle", `testid="android:id/aerr_close"`} {
		if got := resolve(loc); len(got) != 1 {
			t.Errorf("%s: found %d, want 1", loc, len(got))
		}
	}
	// A partial ID that names the android package means the system's IDs.
	if got := resolve("testid=android:id/aerr"); len(got) != 2 {
		t.Errorf("testid=android:id/aerr: found %d, want the two buttons", len(got))
	}
}

// An app's own AlertDialog uses the framework's IDs too, android:id/button1,
// but its nodes are the app's package: a partial test ID still finds them.
func TestAPartialTestIDStillFindsAnAppsOwnDialogButtons(t *testing.T) {
	tree := loadFixture(t, "android-alert-two-uia2.xml")
	l, _ := ParseLocator("testid=button")
	got := 0
	for _, n := range l.Resolve(tree) {
		if n.TestID == "android:id/button1" || n.TestID == "android:id/button2" {
			got++
		}
	}
	if got != 2 {
		t.Errorf("testid=button found %d of the app dialog's two buttons", got)
	}
}
