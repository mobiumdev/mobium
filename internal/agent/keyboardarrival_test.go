package agent

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/uitree"
)

// loginForm is MobiumApp's Login Demo as a real iPhone reported it after a
// password was typed: the frames measured on iOS 27.2.1, the labels made up.
// kbY is where the keyboard is, and the Passwords bar 44 points above it.
func loginForm(t *testing.T, kbY int) *uitree.Tree {
	t.Helper()
	x := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<XCUIElementTypeApplication type="XCUIElementTypeApplication" name="MobiumApp" label="MobiumApp" enabled="true" visible="true" accessible="false" x="0" y="0" width="430" height="932" index="0">
  <XCUIElementTypeWindow type="XCUIElementTypeWindow" enabled="true" visible="true" accessible="false" x="0" y="0" width="430" height="932" index="0">
    <XCUIElementTypeButton type="XCUIElementTypeButton" name="loginBtn" label="Log In" enabled="true" visible="true" accessible="true" x="16" y="564" width="398" height="49" index="0"/>
    <XCUIElementTypeButton type="XCUIElementTypeButton" name="Passwords" label="Passwords" enabled="true" visible="true" accessible="true" x="30" y="%d" width="370" height="44" index="1"/>
    <XCUIElementTypeKeyboard type="XCUIElementTypeKeyboard" enabled="true" visible="true" accessible="false" x="0" y="%d" width="430" height="245" index="2"/>
  </XCUIElementTypeWindow>
</XCUIElementTypeApplication>`, kbY-44, kbY)
	tree, err := uitree.ParseIOS([]byte(x))
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// arrivingKeyboard serves the trees in turn, then the last one on every read.
type arrivingKeyboard struct {
	contactsForm
	trees []*uitree.Tree
	reads int
}

func (f *arrivingKeyboard) Snapshot(ctx context.Context) (*uitree.Tree, error) {
	i := f.reads
	if i >= len(f.trees) {
		i = len(f.trees) - 1
	}
	f.reads++
	return f.trees[i], nil
}

// TestTapWaitsForAnArrivingKeyboard: the first read after typing a password
// put the keyboard below the screen, and a tap at Log In's center then
// pressed the Passwords bar that had arrived over it (CHALLENGES 463).
func TestTapWaitsForAnArrivingKeyboard(t *testing.T) {
	d := &arrivingKeyboard{trees: []*uitree.Tree{loginForm(t, 976), loginForm(t, 629)}}
	h := NewHandlers()
	h.settleWindow = 0
	s := &session{dev: fakeDevice(), driver: d, backend: BackendWDA}
	_, _ = tap(h, s, map[string]interface{}{"target": "testid=loginBtn"})
	if d.reads < 2 {
		t.Fatalf("the screen was read %d time(s): the keyboard below it was not waited for", d.reads)
	}
	for _, p := range d.taps {
		var x, y int
		fmt.Sscanf(p, "%d,%d", &x, &y)
		if y >= 585 {
			t.Errorf("tapped %s, under the Passwords bar at y 585", p)
		}
	}
	if s.keyboardParked {
		t.Error("an arriving keyboard was taken for a parked one")
	}
}

// TestParkedKeyboardIsWaitedForOnce: a keyboard that stays below the screen
// is a hardware keyboard's, waited for once in a session.
func TestParkedKeyboardIsWaitedForOnce(t *testing.T) {
	d := &arrivingKeyboard{trees: []*uitree.Tree{loginForm(t, 976)}}
	h := NewHandlers()
	h.settleWindow = 0
	s := &session{dev: fakeDevice(), driver: d, backend: BackendWDA}
	start := time.Now()
	_, _ = tap(h, s, map[string]interface{}{"target": "testid=loginBtn"})
	if took := time.Since(start); took < keyboardArrival {
		t.Errorf("the first tap took %v, less than keyboardArrival", took)
	}
	if !s.keyboardParked {
		t.Fatal("a keyboard below the screen for all of keyboardArrival was not taken for parked")
	}
	start = time.Now()
	_, _ = tap(h, s, map[string]interface{}{"target": "testid=loginBtn"})
	if took := time.Since(start); took >= keyboardArrival {
		t.Errorf("the second tap waited %v again", took)
	}
	if len(d.taps) != 2 {
		t.Errorf("tapped %v, not twice", d.taps)
	}
}
