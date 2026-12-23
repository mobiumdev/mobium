package uitree

import "testing"

// A password field answers to its name and its placeholder, never to what it
// holds.
func TestTextNeverMatchesAHeldPassword(t *testing.T) {
	const class = "android.widget.EditText"
	row := func(field, button *Node) *Tree {
		root := &Node{Class: "android.widget.FrameLayout", Displayed: true, Children: []*Node{field, button}}
		for _, c := range root.Children {
			c.Parent = root
			c.Displayed, c.Enabled = true, true
		}
		field.Bounds = Rect{X1: 0, Y1: 0, X2: 500, Y2: 100}
		button.Bounds = Rect{X1: 500, Y1: 0, X2: 600, Y2: 100}
		root.Bounds = Rect{X1: 0, Y1: 0, X2: 600, Y2: 100}
		return &Tree{Root: root}
	}
	button := func() *Node { return &Node{Class: "android.widget.Button", Text: "Go", Clickable: true} }
	guesses := []Locator{
		{Kind: KindText, Value: "hunt"},
		{Kind: KindText, Value: "hunter2", Exact: true},
		{Kind: KindText, Value: "Hunter2", Whole: true},
		{Kind: KindText, Value: "hunter2", Role: "password"},
		{Kind: KindRole, Value: "button", Within: &Locator{Kind: KindText, Value: "hunt"}},
	}
	for _, l := range guesses {
		held := row(&Node{Class: class, Text: "hunter2", Password: true, Clickable: true}, button())
		if got := l.Resolve(held); len(got) != 0 {
			t.Errorf("%s matched %d on a held password", l, len(got))
		}
		plain := row(&Node{Class: class, Text: "hunter2", Clickable: true}, button())
		if got := l.Resolve(plain); l.Role == "" && len(got) != 1 {
			t.Errorf("control: %s matched %d on a plain field", l, len(got))
		}
	}

	// A button whose words are a password child's is not named by them.
	for _, secret := range []bool{false, true} {
		child := &Node{Class: class, Text: "hunter2", Password: secret, Displayed: true, Enabled: true, Bounds: Rect{X1: 10, Y1: 10, X2: 90, Y2: 40}}
		box := &Node{Class: "android.widget.Button", Clickable: true, Displayed: true, Enabled: true,
			Bounds: Rect{X2: 100, Y2: 50}, Children: []*Node{child}}
		child.Parent = box
		n := (Locator{Kind: KindText, Value: "hunter2", Role: "button"}).controlNamedBy(child)
		if (n == nil) != secret {
			t.Errorf("password %v: the control found by its words is %v", secret, n)
		}
	}

	find := Locator{Kind: KindText, Value: "password"}
	for name, f := range map[string]*Node{
		"said to show":  {Class: class, Text: "Password", Password: true, ShowingHint: true, Clickable: true},
		"equal to hint": {Class: class, Text: "Password", Hint: "Password", Password: true, Clickable: true},
	} {
		if got := find.Resolve(row(f, button())); len(got) != 1 {
			t.Errorf("%s: the placeholder matched %d", name, len(got))
		}
	}
}
