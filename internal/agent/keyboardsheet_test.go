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

// Through the calls a person makes. Under a dialog, uiautomator's hierarchy is
// the dialog's window alone and does not give the display.
func TestAMissSaysWhetherTheKeysOrASheetAreUp(t *testing.T) {
	window := func(b uitree.Rect) *uitree.Tree {
		field := &uitree.Node{Class: "android.widget.EditText", Focused: true, Displayed: true, Bounds: uitree.Rect{X1: 100, Y1: 700, X2: 900, Y2: 800}}
		root := &uitree.Node{Displayed: true, Bounds: b, Children: []*uitree.Node{field}}
		field.Parent = root
		return &uitree.Tree{Root: root}
	}
	screen, dialog := window(uitree.Rect{X2: 1080, Y2: 2400}), window(uitree.Rect{X1: 42, Y1: 480, X2: 1038, Y2: 1400})
	for _, c := range []struct {
		name   string
		tree   *uitree.Tree
		region uitree.Rect
		sheet  bool
	}{
		{"keys", screen, uitree.Rect{Y1: 1517, X2: 1080, Y2: 2400}, false},
		{"tall keys", screen, uitree.Rect{Y1: 700, X2: 1080, Y2: 2400}, false},
		{"a narrow one", screen, uitree.Rect{Y1: 100, X2: 700, Y2: 2400}, false},
		{"a sheet", screen, uitree.Rect{Y1: 136, X2: 1080, Y2: 2400}, true},
		{"keys under a dialog", dialog, uitree.Rect{Y1: 1517, X2: 1080, Y2: 2400}, false},
		{"tall keys under a dialog", dialog, uitree.Rect{Y1: 1100, X2: 1080, Y2: 2400}, false},
		{"a sheet over a dialog", dialog, uitree.Rect{Y1: 136, X2: 1080, Y2: 2400}, true},
	} {
		d := &androidKeys{regions: []uitree.Rect{c.region}}
		d.shown = true
		d.screens = []*uitree.Tree{c.tree}
		h, s := NewHandlers(), &session{dev: fakeDevice(), driver: d}
		h.implicitWait, h.settleWindow = 0, 0
		_, _, tap := h.resolveNode(context.Background(), s, "text=Missing")
		h.sessions["fake"] = s
		_, text := h.text(context.Background(), map[string]interface{}{"device": "fake", "target": "text=Missing"})
		for how, err := range map[string]error{"tap": tap, "text": text} {
			if err == nil || !strings.Contains(err.Error(), "keyboard") || strings.Contains(err.Error(), "over the whole screen") != c.sheet {
				t.Errorf("%s, %s: %v", c.name, how, err)
			}
		}
	}
}
