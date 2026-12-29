package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/uitree"
)

// The regions are what an Android 16 emulator reported for Gboard's keys, and
// for its "Try out your stylus" sheet, which was called the keyboard
// (CHALLENGES 557).
func TestASheetFromTheKeyboardIsNotCalledItsKeys(t *testing.T) {
	field := &uitree.Node{Focused: true, Displayed: true, Bounds: uitree.Rect{X1: 42, Y1: 621, X2: 798, Y2: 768}}
	button := &uitree.Node{Displayed: true, TestID: "checkoutBtn", Bounds: uitree.Rect{X1: 42, Y1: 1600, X2: 1038, Y2: 1726}}
	root := &uitree.Node{Children: []*uitree.Node{field, button}, Bounds: uitree.Rect{X2: 1080, Y2: 2400}}
	field.Parent, button.Parent = root, root
	tree := &uitree.Tree{Root: root}
	loc, _ := uitree.ParseLocator("testid=checkoutBtn")
	h := NewHandlers()
	for _, c := range []struct {
		name  string
		top   int
		sheet bool
	}{{"keys", 1517, false}, {"sheet", 136, true}} {
		s := &session{dev: fakeDevice(), driver: &regionDriver{regions: []uitree.Rect{{Y1: c.top, X2: 1080, Y2: 2400}}}}
		for how, err := range map[string]error{
			"a miss":  h.missWithKeyboardUp(context.Background(), s, tree, loc),
			"covered": h.keyboardOverTarget(context.Background(), s, button, tree, "testid=checkoutBtn"),
		} {
			if err == nil {
				t.Errorf("%s, %s: not refused", c.name, how)
				continue
			}
			if got := strings.Contains(err.Error(), "over the whole screen"); got != c.sheet {
				t.Errorf("%s, %s: %v", c.name, how, err)
			}
			if !strings.Contains(err.Error(), "mobium keyboard --hide") {
				t.Errorf("%s, %s: no remedy: %v", c.name, how, err)
			}
		}
	}
}
