package uitree

import "testing"

func macFixture() *AXElement {
	return &AXElement{Role: "AXApplication", Title: "MobiumDesk", Enabled: true, Children: []*AXElement{
		{Role: "AXWindow", Identifier: "SwiftUI.ModifiedContent<MobiumDesk.Root>-1-AppWindow-1", Title: "MobiumDesk",
			Frame: []float64{62, 143, 900, 452}, Enabled: true, Children: []*AXElement{
				{Role: "AXButton", Subrole: "AXCloseButton", Frame: []float64{70, 151, 16, 16}, Enabled: true},
				{Role: "AXTextField", Identifier: "username", Frame: []float64{78, 191, 868, 24}, Enabled: true},
				{Role: "AXTextField", Subrole: "AXSecureTextField", Identifier: "password", Frame: []float64{78, 225, 868, 24}, Enabled: true},
				{Role: "AXButton", Identifier: "signin", Title: "Sign In", Frame: []float64{78, 259, 65.5, 24}, Enabled: true},
				{Role: "AXStaticText", Identifier: "status", Value: "Signed out", Frame: []float64{78, 293, 65.5, 16}, Enabled: true},
				{Role: "AXCheckBox", Subrole: "AXSwitch", Identifier: "dark", Title: "Dark", Value: "1", Frame: []float64{78, 319, 40, 24}, Enabled: true},
				{Role: "AXScrollArea", Identifier: "rows", Frame: []float64{78, 353, 868, 226}, Enabled: true, Children: []*AXElement{
					{Role: "AXStaticText", Identifier: "row-1", Value: "Row 1", Frame: []float64{94, 367, 35.5, 16}, Enabled: true},
					{Role: "AXStaticText", Identifier: "row-30", Value: "Row 30", Frame: []float64{0, 768, 0, 0}, Enabled: true},
					{Role: "AXRow", Frame: []float64{88, 400, 831, 24}, Enabled: true, Children: []*AXElement{
						{Role: "AXCell", Frame: []float64{88, 400, 831, 24}, Enabled: true, Children: []*AXElement{
							{Role: "AXStaticText", Identifier: "row-3", Value: "Row 3", Frame: []float64{94, 404, 37, 16}, Enabled: true},
						}},
					}},
					{Role: "AXRow", Frame: []float64{88, 600, 831, 24}, Enabled: true, Children: []*AXElement{
						{Role: "AXCell", Frame: []float64{88, 600, 831, 24}, Enabled: true, Children: []*AXElement{
							{Role: "AXStaticText", Identifier: "row-12", Value: "Row 12", Frame: []float64{94, 604, 37, 16}, Enabled: true},
						}},
					}},
					{Role: "AXScrollBar", Frame: []float64{932, 353, 11, 226}, Enabled: true, Children: []*AXElement{
						{Role: "AXButton", Subrole: "AXIncrementPage", Frame: []float64{932, 407, 11, 169}, Enabled: true},
					}},
				}},
			}},
		{Role: "AXScrollArea", Identifier: "_NS:8", Frame: []float64{62, 600, 100, 50}, Enabled: true},
		{Role: "AXMenuBar", Frame: []float64{0, 0, 1024, 30}, Enabled: true, Children: []*AXElement{
			{Role: "AXMenuBarItem", Title: "Probe", Frame: []float64{300, 0, 50, 30}, Enabled: true, Children: []*AXElement{
				{Role: "AXMenu", Frame: []float64{0, 768, 0, 0}, Enabled: true, Children: []*AXElement{
					{Role: "AXMenuItem", Identifier: "reset:", Title: "Reset Counter", Frame: []float64{310, 40, 200, 22}, Enabled: true},
				}},
			}},
		}},
	}}
}

func macFind(n *Node, id string) *Node {
	if n.TestID == id {
		return n
	}
	for _, c := range n.Children {
		if f := macFind(c, id); f != nil {
			return f
		}
	}
	return nil
}

func TestParseMac(t *testing.T) {
	tree := ParseMac(macFixture(), "dev.mobium.desk", 2, Rect{X2: 2048, Y2: 1536})
	app := tree.Root.Children[0]
	if !app.Displayed || app.Path != "0" {
		t.Fatalf("app element: displayed=%v path=%q, want shown at 0", app.Displayed, app.Path)
	}
	win := app.Children[0]
	if !win.Window || win.TestID != "" {
		t.Errorf("window: Window=%v TestID=%q, want a window with SwiftUI's type name dropped", win.Window, win.TestID)
	}
	if c := win.Children[0]; c.Label != "Close" || !HasRole(c, "button") {
		t.Errorf("close button: label %q", c.Label)
	}
	signin := macFind(tree.Root, "signin")
	if signin == nil || !Actionable(signin) || signin.Label != "Sign In" || !HasRole(signin, "button") {
		t.Fatalf("signin = %+v, want an actionable button labeled Sign In", signin)
	}
	if signin.Bounds != (Rect{X1: 156, Y1: 518, X2: 287, Y2: 566}) {
		t.Errorf("signin bounds = %+v, want points times 2", signin.Bounds)
	}
	user := macFind(tree.Root, "username")
	if !Actionable(user) || !HasRole(user, "input") {
		t.Errorf("username: actionable=%v input=%v", Actionable(user), HasRole(user, "input"))
	}
	if pw := macFind(tree.Root, "password"); !pw.Password || !HasRole(pw, "password") {
		t.Errorf("password field not marked: %+v", pw)
	}
	sw := macFind(tree.Root, "dark")
	if !HasRole(sw, "switch") || HasRole(sw, "checkbox") || !sw.Checked {
		t.Errorf("switch: switch=%v checkbox=%v checked=%v", HasRole(sw, "switch"), HasRole(sw, "checkbox"), sw.Checked)
	}
	if st := macFind(tree.Root, "status"); st.Text != "Signed out" || !HasRole(st, "text") {
		t.Errorf("status text = %q", st.Text)
	}
	if r := macFind(tree.Root, "row-1"); !r.Displayed {
		t.Error("row-1 is on screen and was hidden")
	}
	if r := macFind(tree.Root, "row-30"); r.Displayed {
		t.Error("row-30 has a zero-size frame and was shown")
	}
	var rows, inMap []string
	tree.Walk(func(n *Node) bool {
		if n.Class == "AXRow" && Actionable(n) {
			rows = append(rows, describe(n))
		}
		if Actionable(n) && (n.Class == "AXCell" || n.Parent.Class == "AXScrollBar") {
			inMap = append(inMap, n.Class)
		}
		return true
	})
	if len(rows) != 1 || rows[0] != "Row 3" {
		t.Errorf("rows in map = %q, want only Row 3: Row 12 lies below the list's bottom edge", rows)
	}
	if len(inMap) != 0 {
		t.Errorf("a cell or a scroll bar part is in map: %v", inMap)
	}
	if got := (&Node{Class: "AXScrollArea"}).ShortClass(); got != "ScrollArea" {
		t.Errorf("ShortClass = %q", got)
	}
	if id := app.Children[1].TestID; id != "" {
		t.Errorf("AppKit's own view number %q kept as a test id", id)
	}
	bar := app.Children[2].Children[0]
	if !bar.Displayed || !Actionable(bar) {
		t.Errorf("menu bar item: displayed=%v actionable=%v", bar.Displayed, Actionable(bar))
	}
	item := bar.Children[0].Children[0]
	if item.Displayed || item.TestID != "" {
		t.Errorf("closed menu's item: displayed=%v testid=%q, want hidden and the selector dropped", item.Displayed, item.TestID)
	}
}

func TestParseMacSheet(t *testing.T) {
	app := &AXElement{Role: "AXApplication", Enabled: true, Children: []*AXElement{
		{Role: "AXWindow", Frame: []float64{62, 143, 900, 452}, Enabled: true, Children: []*AXElement{
			{Role: "AXButton", Identifier: "signin", Title: "Sign In", Frame: []float64{78, 259, 65.5, 24}, Enabled: true},
			{Role: "AXSheet", Frame: []float64{512, 369, 1, 0}, Enabled: true, Children: []*AXElement{
				{Role: "AXSheet", Frame: []float64{292, 175, 440, 515}, Enabled: true, Children: []*AXElement{
					{Role: "AXButton", Identifier: "unlock", Title: "Unlock", Frame: []float64{645.5, 646, 66.5, 24}, Enabled: true},
				}},
			}},
		}},
	}}
	tree := ParseMac(app, "dev.mobium.desk", 1, Rect{X2: 1024, Y2: 768})
	if n := macFind(tree.Root, "signin"); Actionable(n) {
		t.Error("Sign In is behind a sheet and was actionable")
	}
	if n := macFind(tree.Root, "unlock"); !Actionable(n) {
		t.Error("Unlock is on the sheet, inside a zero-size sheet, and was not actionable")
	}
	d := tree.Dialog()
	if d == nil || d.Bounds.Empty() {
		t.Fatalf("Dialog() = %+v, want the inner sheet", d)
	}
	if !macFind(tree.Root, "unlock").Within(d) || macFind(tree.Root, "signin").Within(d) {
		t.Error("Unlock must be on the dialog and Sign In under it")
	}
}

func TestParseMacOpenMenu(t *testing.T) {
	app := &AXElement{Role: "AXApplication", Enabled: true, Children: []*AXElement{
		{Role: "AXWindow", Frame: []float64{62, 143, 900, 452}, Enabled: true, Children: []*AXElement{
			{Role: "AXButton", Identifier: "increment", Title: "Increment", Frame: []float64{78, 319, 85, 24}, Enabled: true},
		}},
		{Role: "AXMenuBar", Frame: []float64{0, 0, 1024, 30}, Enabled: true, Children: []*AXElement{
			{Role: "AXMenuBarItem", Title: "File", Frame: []float64{200, 0, 40, 30}, Enabled: true},
			{Role: "AXMenuBarItem", Title: "Probe", Frame: []float64{276, 0, 54, 30}, Selected: true, Enabled: true, Children: []*AXElement{
				{Role: "AXMenu", Frame: []float64{272, 31, 178, 34}, Enabled: true, Children: []*AXElement{
					{Role: "AXMenuItem", Identifier: "menuAction:", Title: "Reset Counter", Frame: []float64{272, 36, 178, 24}, Enabled: true},
				}},
			}},
		}},
	}}
	tree := ParseMac(app, "dev.mobium.desk", 1, Rect{X2: 1024, Y2: 768})
	menu := tree.OpenMenu()
	if menu == nil {
		t.Fatal("OpenMenu() = nil with the Probe menu open")
	}
	var item, inc, file *Node
	tree.Walk(func(n *Node) bool {
		switch n.Label {
		case "Reset Counter":
			item = n
		case "Increment":
			inc = n
		case "File":
			file = n
		}
		return true
	})
	if !Actionable(item) || !item.Within(menu) {
		t.Error("Reset Counter is on the open menu and was not actionable")
	}
	if Actionable(inc) {
		t.Error("Increment is behind an open menu, where a click only closes it, and was actionable")
	}
	if !Actionable(file) || !InMenuBar(file) {
		t.Error("another menu's title stays reachable with a menu open")
	}

	app.Children[1].Children[1].Children[0].Frame = []float64{0, 768, 0, 0}
	if tree := ParseMac(app, "dev.mobium.desk", 1, Rect{X2: 1024, Y2: 768}); tree.OpenMenu() != nil {
		t.Error("a closed menu, with no size, was taken as open")
	}
}

func TestParseMacContextMenu(t *testing.T) {
	app := &AXElement{Role: "AXApplication", Enabled: true, Children: []*AXElement{
		{Role: "AXWindow", Frame: []float64{62, 143, 900, 452}, Enabled: true, Children: []*AXElement{
			{Role: "AXButton", Identifier: "increment", Title: "Increment", Frame: []float64{78, 319, 85, 24}, Enabled: true},
		}},
		{Role: "AXMenuBar", Frame: []float64{0, 0, 1024, 30}, Enabled: true},
	}}
	// As measured: the menu inside the window's hosting group, with a
	// disabled, untitled item at its one item's frame.
	app.Children[0].Children = append(app.Children[0].Children, &AXElement{Role: "AXGroup",
		Frame: []float64{62, 143, 900, 452}, Enabled: true, Children: []*AXElement{
			{Role: "AXMenu", Frame: []float64{121, 359, 84, 34}, Enabled: true, Children: []*AXElement{
				{Role: "AXMenuItem", Identifier: "add-ten", Title: "Add Ten", Frame: []float64{121, 364, 84, 24}, Enabled: true},
				{Role: "AXMenuItem", Frame: []float64{121, 364, 84, 24}},
			}},
		}})
	tree := ParseMac(app, "dev.mobium.desk", 1, Rect{X2: 1024, Y2: 768})
	m := tree.OpenMenu()
	if m == nil || m.Parent.Class == "AXMenuBarItem" {
		t.Fatalf("OpenMenu() = %+v, want the context menu", m)
	}
	var add, inc *Node
	tree.Walk(func(n *Node) bool {
		switch n.Label {
		case "Add Ten":
			add = n
		case "Increment":
			inc = n
		}
		return true
	})
	if !Actionable(add) {
		t.Error("the context menu's item was not actionable")
	}
	if a := tree.AimAt(add); a.Blocker != nil || a.Over != nil {
		t.Errorf("Add Ten is aimed at with %+v: a separator takes no click", a)
	}
	if Actionable(inc) {
		t.Error("Increment is behind an open context menu and was actionable")
	}
}

// A window whose middle is off the screen, and a list and a group whose
// middles are, still show what of them is in view (CHALLENGES 544). So does
// a sheet, which still blocks the window behind it.
func TestParseMacPartlyOffTheScreen(t *testing.T) {
	button := func(id string, x, y float64) *AXElement {
		return &AXElement{Role: "AXButton", Identifier: id, Title: id, Frame: []float64{x, y, 100, 24}, Enabled: true}
	}
	app := func(x, y float64, sheet ...*AXElement) *AXElement {
		return &AXElement{Role: "AXApplication", Enabled: true, Children: []*AXElement{
			{Role: "AXWindow", Frame: []float64{x, y, 400, 600}, Enabled: true, Children: append([]*AXElement{
				button("top", x+10, y+10),
				{Role: "AXScrollArea", Frame: []float64{x, y + 50, 400, 500}, Enabled: true, Children: []*AXElement{
					{Role: "AXGroup", Frame: []float64{x, y + 50, 400, 2000}, Enabled: true, Children: []*AXElement{
						button("first", x+10, y+60), button("last", x+290, y+500), button("scrolled out", x+10, y+560),
						{Role: "AXScrollArea", Identifier: "inner", Frame: []float64{x, y + 555, 400, 40}, Enabled: true},
					}},
				}},
			}, sheet...)},
		}}
	}
	display := Rect{X2: 1024, Y2: 768}
	for _, c := range []struct {
		name     string
		x, y     float64
		displays []Rect
		want     map[string]bool
	}{
		{"whole", 100, 100, nil, map[string]bool{"top": true, "first": true, "last": true}},
		{"below", 100, 600, nil, map[string]bool{"top": true, "first": true}},
		{"to the left", -270, 100, nil, map[string]bool{"last": true}},
		{"out of view", 100, 800, nil, map[string]bool{}},
		{"below the shorter display", 100, 600, []Rect{display, {X1: 1024, X2: 3000, Y2: 1400}}, map[string]bool{"top": true, "first": true}},
	} {
		screen := display
		if c.displays != nil {
			screen = Rect{X2: 3000, Y2: 1400}
		}
		tree := ParseMac(app(c.x, c.y), "a", 1, screen, c.displays...)
		for _, id := range []string{"top", "first", "last", "scrolled out", "inner"} {
			if n := macFind(tree.Root, id); n.Displayed != c.want[id] {
				t.Errorf("%s: %s at %s shown %v, want %v", c.name, id, n.Bounds, n.Displayed, c.want[id])
			}
		}
		w := tree.Root.Children[0].Children[0]
		if list := w.Children[1]; w.Displayed != (len(c.want) > 0) || list.Displayed != w.Displayed {
			t.Errorf("%s: the window is shown %v, its list %v", c.name, w.Displayed, list.Displayed)
		}
	}
	sheet := &AXElement{Role: "AXSheet", Frame: []float64{120, 640, 300, 400}, Enabled: true, Children: []*AXElement{button("ok", 130, 650)}}
	tree := ParseMac(app(100, 600, sheet), "a", 1, display)
	if !macFind(tree.Root, "ok").Displayed || macFind(tree.Root, "top").Displayed || tree.Dialog() == nil {
		t.Error("a sheet whose middle is off the screen is not in front of its window")
	}
}

// A menu opened near its window's bottom runs past it, and past the screen:
// every item in view is shown (CHALLENGES 544).
func TestParseMacMenuPastItsWindow(t *testing.T) {
	for _, top := range []float64{480, 510, 700} {
		menu := &AXElement{Role: "AXMenu", Frame: []float64{150, top, 200, 220}, Enabled: true}
		for i := 0; i < 10; i++ {
			menu.Children = append(menu.Children, &AXElement{Role: "AXMenuItem", Identifier: string(rune('a' + i)), Title: "Item",
				Frame: []float64{150, top + float64(i*22), 200, 22}, Enabled: true})
		}
		tree := ParseMac(&AXElement{Role: "AXApplication", Enabled: true, Children: []*AXElement{
			{Role: "AXWindow", Frame: []float64{100, 100, 400, 400}, Enabled: true, Children: []*AXElement{
				{Role: "AXButton", Identifier: "behind", Title: "Behind", Frame: []float64{110, 110, 80, 24}, Enabled: true}, menu,
			}}}}, "a", 1, Rect{X2: 1024, Y2: 768})
		if tree.OpenMenu() == nil || macFind(tree.Root, "behind").Displayed {
			t.Errorf("a menu at %v is not the open one", top)
		}
		for i := 0; i < 10; i++ {
			n := macFind(tree.Root, string(rune('a'+i)))
			if want := top+float64(i*22)+11 < 768; n.Displayed != want {
				t.Errorf("a menu at %v: item %d at %s shown %v, want %v", top, i, n.Bounds, n.Displayed, want)
			}
		}
	}
}

// With two displays, a control shows by its center and a window by any part.
func TestParseMacBesideTheShorterDisplay(t *testing.T) {
	displays := []Rect{{X2: 1000, Y2: 800}, {X1: 1000, X2: 3000, Y2: 1400}}
	at := func(role string, y float64) bool {
		tree := ParseMac(&AXElement{Role: "AXApplication", Enabled: true, Children: []*AXElement{
			{Role: role, Frame: []float64{100, y, 200, 100}, Enabled: true}}}, "a", 1, Rect{X2: 3000, Y2: 1400}, displays...)
		return tree.Root.Children[0].Children[0].Displayed
	}
	if at("AXButton", 780) || !at("AXWindow", 780) || at("AXWindow", 900) {
		t.Errorf("button with an edge in view %v, window %v, window on neither display %v; want false, true, false",
			at("AXButton", 780), at("AXWindow", 780), at("AXWindow", 900))
	}
}
