package uitree

import "testing"

// Jetpack Compose wraps an icon button in a long-clickable tooltip box one
// pixel off the button's own bounds. Each of Seal's three icon buttons
// mapped twice, once bare and once as a button; they are one target each, a
// button, tapped at the clickable node (CHALLENGES 176).
func TestComposeIconButtonsMapOnce(t *testing.T) {
	tree := loadFixture(t, "seal-home-uia2.xml")
	count := map[string]int{}
	for _, e := range tree.Map() {
		count[e.Label]++
		switch e.Label {
		case "Settings", "Running tasks", "Downloads":
			if e.Role != "button" || !e.Node.Clickable {
				t.Errorf("%s: role %q, clickable %v — want the button itself", e.Label, e.Role, e.Node.Clickable)
			}
		}
	}
	for _, l := range []string{"Settings", "Running tasks", "Downloads", "Paste", "Download"} {
		if count[l] != 1 {
			t.Errorf("%q mapped %d times, want once", l, count[l])
		}
	}
}

// Two neighbors that line up within a pixel stay two: only nested nodes
// merge.
func TestNearlyTheSameMergesOnlyNestedNodes(t *testing.T) {
	a := &Node{Bounds: Rect{0, 0, 100, 100}, Clickable: true, Displayed: true, Enabled: true, Text: "a"}
	b := &Node{Bounds: Rect{1, 1, 101, 101}, Clickable: true, Displayed: true, Enabled: true, Text: "b"}
	if got := collapseByBounds([]*Node{a, b}); len(got) != 2 {
		t.Errorf("siblings merged: %d entries", len(got))
	}
	b.Parent, b.Depth = a, 1
	if got := collapseByBounds([]*Node{a, b}); len(got) != 1 || got[0].node != b {
		t.Errorf("nested nodes: %+v", got)
	}
}

// A window that does not cover the screen is a dialog: Seal's Compose "User
// guide" and Android's permission prompt. An app's own window is not, even
// where the device reports the display without its navigation bar, smaller
// than the window (CHALLENGES 177).
func TestAFloatingWindowIsADialog(t *testing.T) {
	for file, want := range map[string]bool{
		"seal-dialog-uia2.xml":        true,
		"android-permission-uia2.xml": true,
		"seal-home-uia2.xml":          false,
		"settings-color-uia2.xml":     false,
		"fdroid-list-uia2.xml":        false,
		"launcher.xml":                false,
	} {
		if got := loadFixture(t, file).Dialog() != nil; got != want {
			t.Errorf("%s: a dialog = %v, want %v", file, got, want)
		}
	}
}

// An app not drawn edge to edge has its window start below the status bar:
// API Demos, targeting Android 13, on the Android 15 emulator. Knowing the
// status bar's height, that window is the app's, not a dialog, and real
// dialogs stay dialogs (CHALLENGES 428).
func TestAWindowBelowTheStatusBarIsNoDialog(t *testing.T) {
	const statusBar = 136
	below := loadFixture(t, "apidemos-below-status-bar-uia2.xml")
	if below.Dialog() == nil {
		t.Fatal("without the status bar's height the window should read as a dialog, as before")
	}
	below.StatusBar = statusBar
	if d := below.Dialog(); d != nil {
		t.Errorf("the app's window below the status bar read as a dialog: %s", DialogWords(d))
	}
	shorter := loadFixture(t, "apidemos-below-status-bar-uia2.xml")
	shorter.StatusBar = statusBar - 1
	if shorter.Dialog() == nil {
		t.Error("a window starting below the status bar's bottom should still read as a dialog")
	}
	for _, file := range []string{"seal-dialog-uia2.xml", "android-permission-uia2.xml"} {
		tree := loadFixture(t, file)
		tree.StatusBar = statusBar
		if tree.Dialog() == nil {
			t.Errorf("%s: no longer a dialog with the status bar's height known", file)
		}
	}
}
