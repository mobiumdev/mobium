package uitree

import "testing"

func uiaEl(kind, name, id string, r Rect, kids ...*UIAElement) *UIAElement {
	return &UIAElement{Type: kind, Name: name, AutomationID: id, Bounds: r, Enabled: true, Toggle: -1, Children: kids}
}

var uiaScreen = Rect{X2: 1000, Y2: 800}

func find(t *Tree, class, id string) *Node {
	var out *Node
	t.Walk(func(n *Node) bool {
		if out == nil && n.Class == class && n.TestID == id {
			out = n
		}
		return out == nil
	})
	return out
}

func TestParseUIAReadsAWindow(t *testing.T) {
	password := uiaEl("Edit", "Security code", "cvc", Rect{X1: 10, Y1: 60, X2: 200, Y2: 90})
	password.Password, password.Value = true, "123"
	agree := uiaEl("CheckBox", "Agree", "agree", Rect{X1: 10, Y1: 100, X2: 200, Y2: 120})
	agree.Toggle = 1
	list := uiaEl("Pane", "", "list", Rect{X1: 0, Y1: 200, X2: 400, Y2: 300},
		uiaEl("ListItem", "In view", "in", Rect{X1: 0, Y1: 210, X2: 400, Y2: 240}),
		uiaEl("ListItem", "Below", "below", Rect{X1: 0, Y1: 400, X2: 400, Y2: 430}))
	list.Scrollable = true
	tree := ParseUIA([]*UIAElement{uiaEl("Window", "Store", "", Rect{X2: 500, Y2: 500},
		uiaEl("Button", "OK", "1", Rect{X1: 10, Y1: 10, X2: 60, Y2: 40}),
		uiaEl("Text", "$24.00", "price", Rect{X1: 70, Y1: 10, X2: 160, Y2: 40}),
		password, agree, list)}, "store.exe", uiaScreen)

	if n := find(tree, "UIAButton", ""); n == nil || n.Label != "OK" || !n.Clickable || !n.Displayed || n.Package != "store.exe" {
		t.Errorf("button = %+v: want it shown, with no test id, as Win32's number is not one", n)
	}
	if n := find(tree, "UIAText", "price"); n == nil || n.Text != "$24.00" || n.Label != "" {
		t.Errorf("text = %+v: its name is its text", n)
	}
	if n := find(tree, "UIAEdit", "cvc"); n == nil || !n.Password || n.Text != "" {
		t.Errorf("password = %+v: its value must never be read out", n)
	}
	if n := find(tree, "UIACheckBox", "agree"); n == nil || !n.Checkable || !n.Checked {
		t.Errorf("checkbox = %+v, want checked", n)
	}
	if n := find(tree, "UIAListItem", "in"); n == nil || !n.Displayed {
		t.Errorf("row in view = %+v, want shown", n)
	}
	if n := find(tree, "UIAListItem", "below"); n == nil || n.Displayed {
		t.Errorf("row below the list's edge = %+v, want hidden", n)
	}
}

func TestParseUIAModalWindowHidesTheRest(t *testing.T) {
	ask := uiaEl("Window", "Remove?", "", Rect{X1: 100, Y1: 100, X2: 300, Y2: 200},
		uiaEl("Button", "Cancel", "no", Rect{X1: 110, Y1: 150, X2: 160, Y2: 180}))
	ask.Modal = true
	main := uiaEl("Window", "Store", "", Rect{X2: 500, Y2: 500},
		uiaEl("Button", "Buy", "buy", Rect{X1: 10, Y1: 10, X2: 60, Y2: 40}), ask)
	tree := ParseUIA([]*UIAElement{main}, "store.exe", uiaScreen)
	if d := tree.Dialog(); d == nil || d.Label != "Remove?" {
		t.Fatalf("Dialog() = %+v, want the modal window", d)
	}
	if n := find(tree, "UIAButton", "buy"); n.Displayed {
		t.Error("a button behind a modal window is shown, and a click on it only beeps")
	}
	if n := find(tree, "UIAButton", "no"); !n.Displayed {
		t.Error("the modal window's own button is hidden")
	}
}

func TestParseUIAOpenMenu(t *testing.T) {
	title := uiaEl("MenuItem", "Store", "", Rect{X1: 0, Y1: 30, X2: 60, Y2: 60},
		uiaEl("MenuItem", "Cart", "", Rect{X1: 0, Y1: 60, X2: 200, Y2: 90}))
	title.Expanded = true
	// As MorphoMarket's WPF menu reads, on Windows 11 build 26300.
	tree := ParseUIA([]*UIAElement{
		uiaEl("Window", "", "", Rect{X1: 0, Y1: 60, X2: 200, Y2: 200},
			uiaEl("MenuItem", "Cart", "", Rect{X1: 0, Y1: 60, X2: 200, Y2: 90})),
		uiaEl("Window", "Store", "", Rect{X2: 500, Y2: 500},
			uiaEl("Menu", "", "", Rect{X1: 0, Y1: 30, X2: 500, Y2: 60}, title),
			uiaEl("Button", "Buy", "buy", Rect{X1: 10, Y1: 300, X2: 60, Y2: 340})),
	}, "store.exe", uiaScreen)
	m := tree.OpenMenu()
	if m == nil || m.MenuTitle != "Store" {
		t.Fatalf("OpenMenu() = %+v, want Store's", m)
	}
	carts, shownTitle, named := 0, false, 0
	tree.Walk(func(n *Node) bool {
		if n.Label == "Cart" && n.Displayed {
			carts++
		}
		if n.Label == "Store" && n.Class != "UIAWindow" && n.Displayed {
			named++
		}
		shownTitle = shownTitle || n.Label == "Store" && n.Class == "UIAMenuItem" && n.Displayed
		return true
	})
	if carts != 1 || !shownTitle {
		t.Errorf("Cart is shown %d times and the title %v, want once and true", carts, shownTitle)
	}
	if named != 1 {
		t.Errorf("%d shown elements are labeled Store with its menu open, want the title alone", named)
	}
	if find(tree, "UIAButton", "buy").Displayed {
		t.Error("a button outside the open menu is shown, and a click on it only closes the menu")
	}
	if d := tree.Dialog(); d != nil {
		t.Errorf("Dialog() = %+v: a menu is not a dialog", d)
	}
}

// As TestParseMacPartlyOffTheScreen, on Windows (CHALLENGES 544).
func TestParseUIAPartlyOffTheScreen(t *testing.T) {
	button := func(id string, y int) *UIAElement {
		return uiaEl("Button", id, id, Rect{X1: 110, Y1: y, X2: 210, Y2: y + 30})
	}
	main := func(kids ...*UIAElement) *UIAElement {
		list := uiaEl("Pane", "", "", Rect{X1: 100, Y1: 660, X2: 500, Y2: 1200},
			uiaEl("Group", "", "", Rect{X1: 100, Y1: 660, X2: 500, Y2: 2000}, button("first", 670), button("below", 810)))
		list.Scrollable = true
		return uiaEl("Window", "Store", "", Rect{X1: 100, Y1: 600, X2: 500, Y2: 1200}, append([]*UIAElement{button("top", 610), list}, kids...)...)
	}
	tree := ParseUIA([]*UIAElement{main()}, "store.exe", uiaScreen)
	for id, want := range map[string]bool{"top": true, "first": true, "below": false} {
		if n := find(tree, "UIAButton", id); n.Displayed != want {
			t.Errorf("%s at %s shown %v, want %v", id, n.Bounds, n.Displayed, want)
		}
	}
	ask := uiaEl("Window", "Remove?", "", Rect{X1: 100, Y1: 650, X2: 300, Y2: 1000}, button("no", 700))
	ask.Modal = true
	tree = ParseUIA([]*UIAElement{main(ask)}, "store.exe", uiaScreen)
	if tree.Dialog() == nil || !find(tree, "UIAButton", "no").Displayed || find(tree, "UIAButton", "top").Displayed {
		t.Error("a dialog whose middle is off the screen is not in front of its window")
	}
	hidden := main()
	hidden.Offscreen = true
	if n := find(ParseUIA([]*UIAElement{hidden}, "store.exe", uiaScreen), "UIAButton", "top"); n.Displayed {
		t.Error("what a window holds is shown, and Windows says the window is not")
	}
}

// A dialog dragged past the window that owns it keeps its buttons, and a
// menu and a list are shown by any part, a text box by its center (544).
func TestParseUIAPastItsWindow(t *testing.T) {
	for _, y := range []int{420, 480, 600} {
		ask := uiaEl("Window", "Remove?", "", Rect{X1: 100, Y1: y, X2: 300, Y2: y + 180},
			uiaEl("Button", "Cancel", "no", Rect{X1: 110, Y1: y + 140, X2: 160, Y2: y + 170}))
		ask.Modal = true
		tree := ParseUIA([]*UIAElement{uiaEl("Window", "Store", "", Rect{X2: 500, Y2: 500},
			uiaEl("Button", "Buy", "buy", Rect{X1: 10, Y1: 10, X2: 60, Y2: 40}), ask)}, "store.exe", uiaScreen)
		if tree.Dialog() == nil || !find(tree, "UIAButton", "no").Displayed || find(tree, "UIAButton", "buy").Displayed {
			t.Errorf("a dialog at %d: its button is hidden, or the one behind it is not", y)
		}
	}
	at := func(kind string, scrolls bool, y int) bool {
		e := uiaEl(kind, "", "x", Rect{Y1: y, X2: 200, Y2: y + 200})
		e.Scrollable = scrolls
		return find(ParseUIA([]*UIAElement{uiaEl("Window", "", "", Rect{X2: 500, Y2: 1200}, e)}, "a", uiaScreen), "UIA"+kind, "x").Displayed
	}
	if !at("Menu", false, 750) || !at("List", true, 750) || at("Edit", true, 750) || at("List", true, 850) {
		t.Errorf("with an edge in view: menu %v, list %v, text box %v; a list out of view %v", at("Menu", false, 750),
			at("List", true, 750), at("Edit", true, 750), at("List", true, 850))
	}
}
