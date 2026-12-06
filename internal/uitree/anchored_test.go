package uitree

import (
	"fmt"
	"strings"
	"testing"
)

// settingsRows is Ice Cubes' Display Settings as measured on an iPhone 15
// Plus, iOS 27.2.1, in shape: each row a Cell holding three Others, then a
// heading that ends in its value and an unnamed slider. headings gives each
// row's heading; "" leaves the row without one.
func settingsRows(t *testing.T, headings ...string) *Tree {
	t.Helper()
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><AppiumAUT>` +
		`<XCUIElementTypeApplication type="XCUIElementTypeApplication" name="Ice Cubes" enabled="true" visible="true" accessible="false" x="0" y="0" width="430" height="932">` +
		`<XCUIElementTypeCollectionView type="XCUIElementTypeCollectionView" enabled="true" visible="true" accessible="false" x="0" y="0" width="430" height="932">`)
	for i, h := range headings {
		y := 40 + i*110
		fmt.Fprintf(&b, `<XCUIElementTypeCell type="XCUIElementTypeCell" enabled="true" visible="true" accessible="false" x="0" y="%d" width="430" height="102">`, y)
		fmt.Fprintf(&b, `<XCUIElementTypeOther type="XCUIElementTypeOther" enabled="true" visible="true" accessible="false" x="0" y="%d" width="430" height="102">`, y)
		fmt.Fprintf(&b, `<XCUIElementTypeOther type="XCUIElementTypeOther" enabled="true" visible="false" accessible="false" x="0" y="%d" width="430" height="102">`, y)
		if h != "" {
			fmt.Fprintf(&b, `<XCUIElementTypeStaticText type="XCUIElementTypeStaticText" name="%s" label="%s" enabled="true" visible="true" accessible="true" x="20" y="%d" width="390" height="31"/>`, h, h, y+56)
		}
		fmt.Fprintf(&b, `<XCUIElementTypeSlider type="XCUIElementTypeSlider" value="50%%" enabled="true" visible="true" accessible="true" x="20" y="%d" width="390" height="32"/>`, y+15)
		b.WriteString(`</XCUIElementTypeOther></XCUIElementTypeOther></XCUIElementTypeCell>`)
	}
	b.WriteString(`</XCUIElementTypeCollectionView></XCUIElementTypeApplication></AppiumAUT>`)
	tree, err := ParseIOS([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func sliders(tree *Tree) []*Node {
	var out []*Node
	tree.Walk(func(n *Node) bool {
		if n.Class == "XCUIElementTypeSlider" {
			out = append(out, n)
		}
		return true
	})
	return out
}

// An unnamed slider is located within its row's heading, not by a path, and
// the locator still finds it once the value in the heading has changed.
// CHALLENGES 480.
func TestAnUnnamedSliderIsLocatedByItsHeading(t *testing.T) {
	tree := settingsRows(t, "Font Scaling: 1.5", "Line Spacing: 1.2", "")
	ss := sliders(tree)
	loc := Derive(ss[0], tree)
	if got := loc.String(); got != "role=slider within label=Font Scaling" {
		t.Fatalf("the Font Scaling slider is located as %s", got)
	}
	moved := settingsRows(t, "Font Scaling: 0.8", "Line Spacing: 1.2", "")
	back, err := ParseLocator(loc.String())
	if err != nil {
		t.Fatal(err)
	}
	if r := back.Resolve(moved); len(r) != 1 || r[0] != sliders(moved)[0] {
		t.Errorf("%s does not find the slider once its value changed: %d matches", loc, len(r))
	}
	if got := Derive(ss[1], tree).String(); got != "role=slider within label=Line Spacing" {
		t.Errorf("the Line Spacing slider is located as %s", got)
	}
	// With nothing to anchor on, a path, as before.
	if got := Derive(ss[2], tree); got.Kind != KindPath {
		t.Errorf("a slider in a row with no words is located as %s", got)
	}
}
