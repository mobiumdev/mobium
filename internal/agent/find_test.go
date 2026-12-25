package agent

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/uitree"
)

func find(t *testing.T, locator string, tree *uitree.Tree) (string, MapView) {
	t.Helper()
	h, s, _ := withFake(t, tree)
	res, err := h.findOn(context.Background(), s, map[string]interface{}{"locator": locator})
	if err != nil {
		t.Fatalf("find %s: %v", locator, err)
	}
	return textOf(res), res.StructuredContent.(MapView)
}

// TestAMissOnAListSaysItMayBeFurtherDown: Android's tree holds only the rows
// in view, so "no element matches" was believed of a field below the fold
// (CHALLENGES 523). The note is in the structured answer too, which is all
// some MCP clients hand their model.
func TestAMissOnAListSaysItMayBeFurtherDown(t *testing.T) {
	text, view := find(t, "role=input", listScreen(t))
	// Scripts and clients read a miss by how it starts.
	if !strings.HasPrefix(text, "No element matches role=input\n") || !strings.Contains(text, "app_scroll_to") {
		t.Errorf("text = %q", text)
	}
	if len(view.Elements) != 0 || len(view.Notes) != 1 || !strings.Contains(view.Notes[0], "app_scroll_to") {
		t.Errorf("view = %+v", view)
	}
}

// TestAMissWhereNothingScrollsSaysNoMore: there is nowhere further to look.
func TestAMissWhereNothingScrollsSaysNoMore(t *testing.T) {
	text, view := find(t, "role=input", screen(t, "Save"))
	if text != "No element matches role=input" || len(view.Notes) != 0 {
		t.Errorf("text = %q, notes = %v", text, view.Notes)
	}
}

func TestAMatchOnAListHasNoNote(t *testing.T) {
	text, view := find(t, "testid=outcome", listScreen(t))
	if len(view.Elements) != 1 || len(view.Notes) != 0 || strings.Contains(text, "app_scroll_to") {
		t.Errorf("text = %q, notes = %v", text, view.Notes)
	}
}

// TestAWaitOnAListSaysItMayBeFurtherDown, and one where nothing scrolls does not.
func TestAWaitOnAListSaysItMayBeFurtherDown(t *testing.T) {
	for _, c := range []struct {
		tree *uitree.Tree
		want bool
	}{{listScreen(t), true}, {screen(t, "Save"), false}} {
		h, s, _ := withFake(t, c.tree)
		_, err := wait(h, s, map[string]interface{}{"target": "testid=coverField", "timeout_ms": 0})
		if err == nil || !strings.Contains(err.Error(), "it is not on screen") ||
			strings.Contains(err.Error(), "app_scroll_to") != c.want {
			t.Errorf("err = %v, want the note: %v", err, c.want)
		}
	}
}

// TestAWaitForMoreThanAreShownSaysSo: a count short of the one asked for may
// have the rest further down.
func TestAWaitForMoreThanAreShownSaysSo(t *testing.T) {
	for count, want := range map[int]bool{5: true, 0: false} {
		h, s, _ := withFake(t, listScreen(t))
		_, err := wait(h, s, map[string]interface{}{"target": "testid=outcome", "condition": "count", "count": count, "timeout_ms": 0})
		if err == nil || !strings.Contains(err.Error(), "1 match on screen") || strings.Contains(err.Error(), "app_scroll_to") != want {
			t.Errorf("count %d: err = %v, want the note: %v", count, err, want)
		}
	}
}

// TestWhatScrollsOutOfReachIsNotFurther: captured screens that hold a list
// nobody could scroll — an alert's own, one behind a popover, one behind an
// Apple TV's keyboard — and menus with a list of their own in front.
func TestWhatScrollsOutOfReachIsNotFurther(t *testing.T) {
	for name, want := range map[string]bool{
		"ios-app-alert.xml":                    false,
		"ios-save-password.xml":                false,
		"ios26-pocketcasts-player-popover.xml": false,
		"ios-tvos26-morpho-keyboard-typed.xml": false,
		"ios26-icecubes-post-menu.xml":         true,
	} {
		raw, err := os.ReadFile("../uitree/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		tree, err := uitree.ParseIOS(raw)
		if err != nil {
			t.Fatal(err)
		}
		if scrollContainer(tree) == nil {
			t.Fatalf("%s holds nothing that scrolls", name)
		}
		if note := furtherNote(tree); (note != "") != want {
			t.Errorf("%s: note = %q, want one: %v", name, note, want)
		}
	}
}

// TestTheNoteSkipsOnlyWhatIsBehind: a dialog's own list scrolls, a smaller
// list in reach counts beside a larger one that is not, and a row that goes
// sideways is not to be scrolled down, which app_scroll_to refuses.
func TestTheNoteSkipsOnlyWhatIsBehind(t *testing.T) {
	node := func(class string, scrolls bool, h int, kids ...*uitree.Node) *uitree.Node {
		n := &uitree.Node{Class: class, Scrollable: scrolls, Displayed: true, Children: kids,
			Bounds: uitree.Rect{X2: 1000, Y2: h}}
		for _, k := range kids {
			k.Parent = n
		}
		return n
	}
	const list, row = "android.widget.ScrollView", "android.widget.HorizontalScrollView"
	for name, c := range map[string]struct {
		tree *uitree.Node
		want string
	}{
		"a dialog's own":     {node("root", false, 2000, node(uitree.UIADialog, false, 900, node(list, true, 800))), "a direction"},
		"smaller, in reach":  {node("root", false, 2000, node(list, true, 1900), node(uitree.UIADialog, false, 900, node(list, true, 800))), "a direction"},
		"only behind":        {node("root", false, 2000, node(list, true, 1900), node(uitree.UIADialog, false, 900)), ""},
		"behind a menu":      {node("root", false, 2000, node(list, true, 1900), node("AXMenu", false, 900)), ""},
		"the keyboard's own": {node("root", false, 2000, node("XCUIElementTypeKeyboard", false, 900, node(list, true, 800))), ""},
		"sideways alone":     {node("root", false, 2000, node(row, true, 200)), "direction right or left"},
		"sideways and down":  {node("root", false, 2000, node(row, true, 200), node(list, true, 1500)), "a direction"},
	} {
		note := furtherNote(&uitree.Tree{Root: c.tree})
		if c.want == "" && note != "" || !strings.Contains(note, c.want) {
			t.Errorf("%s: note = %q, want %q", name, note, c.want)
		}
	}
}
