package agent

import (
	"os"
	"testing"

	"github.com/mobiumdev/mobium/internal/uitree"
	"github.com/mobiumdev/mobium/internal/webview"
)

// WebView 158, on the Pixel 8 Pro, drew MobiumApp's Web form with every
// field and the checkbox nameless: no placeholder as a hint, and no text of
// the label wrapped around the checkbox. The page names them, matched by
// rectangle: a field by its input, a checkbox by the one small box inside
// its wide node, with the page's state. CHALLENGES 448, 449.
func TestNamelessWebFieldsAreNamedFromThePage(t *testing.T) {
	raw, err := os.ReadFile("../uitree/testdata/mobiumapp-webform-webview158-uia2.xml")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := uitree.ParseAndroid(raw)
	if err != nil {
		t.Fatal(err)
	}
	var others []*uitree.Node
	tree.WalkFront(func(n *uitree.Node) bool {
		if inWebView(n) && n.Text == "" && n.Label == "" &&
			(uitree.HasClassRole(n, "checkbox") || uitree.HasClassRole(n, "input") && n.Hint == "") {
			others = append(others, n)
		}
		return true
	})
	// Text, Email, Notes, aria-readonly, Disabled, Password and the
	// checkbox; Read-only holds "fixed", which names it.
	if len(others) != 7 {
		t.Fatalf("%d nameless web controls, want 7", len(others))
	}
	// The page's elements, in device pixels (a frame of scale 1): each input
	// over its field, and the checkbox's box at the left of its row.
	labels := []string{"text input", "email input", "notes", "aria-readonly", "disabled", "password"}
	var els []webview.Element
	var box *uitree.Node
	keys := make([]string, len(others))
	li := 0
	for i, n := range others {
		keys[i] = n.Bounds.String()
		b := n.Bounds
		if uitree.HasClassRole(n, "checkbox") {
			box = n
			checked := true
			els = append(els, webview.Element{Tag: "input", Type: "checkbox", Label: "A checkbox", Checked: &checked,
				X: float64(b.X1), Y: float64(b.Y1), W: 40, H: float64(b.Height())})
			continue
		}
		els = append(els, webview.Element{Tag: "input", Label: labels[li],
			X: float64(b.X1), Y: float64(b.Y1), W: float64(b.Width()), H: float64(b.Height())})
		li++
	}
	frame := &webview.Frame{Scale: 1}
	names := pairOthers(frame, els, others, keys)
	if len(names) != 7 {
		t.Fatalf("named %d of 7: %v", len(names), names)
	}
	if got := names[box.Bounds.String()]; got != [2]string{"A checkbox", "true"} {
		t.Errorf("the checkbox is %q, want A checkbox, checked: its state is the page's (CHALLENGES 449)", got)
	}
	if got := names[others[0].Bounds.String()][1]; got != "" {
		t.Errorf("a field has a state, %q", got)
	}

	// Two checkboxes inside one node: neither is a guess.
	two := append([]webview.Element{}, els...)
	b := box.Bounds
	two = append(two, webview.Element{Tag: "input", Type: "checkbox", Label: "Another",
		X: float64(b.X1 + 100), Y: float64(b.Y1), W: 40, H: float64(b.Height())})
	if got, ok := pairOthers(frame, two, others, keys)[box.Bounds.String()]; ok {
		t.Errorf("two boxes in one node named it %q", got[0])
	}

	// An input over less than two thirds of a field names nothing.
	thin := []webview.Element{{Tag: "input", Label: "text input",
		X: float64(others[0].Bounds.X1), Y: float64(others[0].Bounds.Y1),
		W: float64(others[0].Bounds.Width()) / 2, H: float64(others[0].Bounds.Height())}}
	if got, ok := pairOthers(frame, thin, others[:1], keys[:1])[keys[0]]; ok {
		t.Errorf("half an input named the field %q", got[0])
	}
}
