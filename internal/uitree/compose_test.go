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

// A Compose button carries no text: its words are a child's. map names the
// button by them, and a locator with the role it shows must find the button,
// as it does on iOS. Morpho Market's cart on the Android 17 emulator
// (CHALLENGES 435).
func TestTextWithARoleFindsTheComposeButtonItNames(t *testing.T) {
	tree := loadFixture(t, "morpho-cart-compose-uia2.xml")
	for loc, want := range map[string]string{
		`text="Checkout",role=button`:                        "checkoutBtn",
		`text=Checkout,role=button`:                          "checkoutBtn",
		`text="+",role=button within text="Wait For It Mug"`: "linePlus_mug",
		`text="+",role=button,nth=2`:                         "linePlus_mug",
	} {
		l, err := ParseLocator(loc)
		if err != nil {
			t.Fatalf("%s: %v", loc, err)
		}
		got := l.Resolve(tree)
		if len(got) != 1 || got[0].ShortTestID() != want {
			var ids []string
			for _, n := range got {
				ids = append(ids, n.ShortTestID()+"/"+n.Class)
			}
			t.Errorf("%s: found %v, want %s", loc, ids, want)
		}
	}
	// Without a role, the text is found as before: the text node itself.
	l, _ := ParseLocator(`text="Checkout"`)
	if got := l.Resolve(tree); len(got) != 1 || got[0].Text != "Checkout" {
		t.Errorf(`text="Checkout": %d found`, len(got))
	}
	// A role the button does not have still finds nothing.
	l, _ = ParseLocator(`text="Checkout",role=input`)
	if got := l.Resolve(tree); len(got) != 0 {
		t.Errorf(`text="Checkout",role=input: %d found, want none`, len(got))
	}
}
