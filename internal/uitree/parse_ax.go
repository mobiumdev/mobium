package uitree

import (
	"strconv"
	"strings"
)

// AXElement is one element of a macOS app's accessibility tree, as the
// macOS driver reads it: the AX attributes Mobium uses, in points.
type AXElement struct {
	Role        string
	Subrole     string
	Title       string
	Description string
	// Value is AXValue when it is a string or a number, as text.
	Value       string
	Identifier  string
	Placeholder string
	// Frame is AXPosition and AXSize in screen points; nil when the element
	// has no geometry.
	Frame    []float64
	Enabled  bool
	Focused  bool
	Selected bool
	Children []*AXElement
}

// macClickable are the AX roles a click presses. A list's row is; the cell
// inside it is the row's content, and listing both named every row twice. AXPress is not read from
// each element's action list: that is one more round trip per node.
var macClickable = map[string]bool{
	"AXButton": true, "AXCheckBox": true, "AXRadioButton": true, "AXPopUpButton": true,
	"AXMenuButton": true, "AXMenuItem": true, "AXMenuBarItem": true, "AXLink": true,
	"AXDisclosureTriangle": true, "AXRow": true, "AXIncrementor": true,
	"AXComboBox": true, "AXColorWell": true,
}

// macButtonNames name a window's own buttons, which carry no title.
var macButtonNames = map[string]string{
	"AXCloseButton": "Close", "AXMinimizeButton": "Minimize", "AXZoomButton": "Zoom",
	"AXFullScreenButton": "Full Screen",
}

// macInput are the AX roles that take typing.
var macInput = map[string]bool{"AXTextField": true, "AXTextArea": true, "AXComboBox": true}

// ParseMac turns a macOS app's accessibility tree into a Tree. scale is the
// display's pixels per point; Mobium's coordinates are pixels everywhere.
// bundle is the app's bundle id, set as every node's Package. displays are
// what screen encloses, when there is more than one.
func ParseMac(app *AXElement, bundle string, scale float64, screen Rect, displays ...Rect) *Tree {
	if scale <= 0 {
		scale = 1
	}
	root := &Node{Class: "hierarchy", Enabled: true, Displayed: true, Bounds: screen}
	tree := &Tree{Root: root, Screen: screen, Displays: displays}
	if app != nil {
		n := macNodeFrom(app, root, 0, bundle, scale, screen, screen, true)
		root.Children = []*Node{n}
	}
	if len(displays) > 0 {
		tree.Walk(func(n *Node) bool {
			if n.Bounds.Empty() || tree.OnScreen(n.Bounds.Center()) {
				return true
			}
			for _, d := range displays {
				if isPane(n) && overlaps(d, n.Bounds) {
					return true
				}
			}
			n.Displayed = false
			return true
		})
	}
	if m := tree.OpenMenu(); m != nil {
		hideOutsideMenuBar(root, m)
	}
	return tree
}

// OpenMenu is a Mac or Windows menu that is open, or nil. A closed menu's frame has no
// size; an open one's does.
func (t *Tree) OpenMenu() *Node {
	var open *Node
	t.Walk(func(n *Node) bool {
		if open == nil && (n.Class == "AXMenu" || n.Class == uiaOpenMenu) && n.Displayed && !n.Bounds.Empty() {
			open = n
		}
		return open == nil
	})
	return open
}

// isMenuBar tells an app's menu bar: on Windows, a menu not itself open.
func isMenuBar(n *Node) bool {
	return n.Class == "AXMenuBar" || n.Class == uiaPrefix+"Menu" && n.Parent != nil && n.Parent.Class != uiaOpenMenu
}

// InMenuBar reports whether n is the menu bar or inside it.
func InMenuBar(n *Node) bool {
	for p := n; p != nil; p = p.Parent {
		if isMenuBar(p) {
			return true
		}
	}
	return false
}

// hideOutsideMenuBar hides what an open menu makes unreachable: a click
// outside it and the menu bar only closes it (CHALLENGES 418). A context
// menu is open outside the menu bar.
func hideOutsideMenuBar(n, open *Node) {
	if isMenuBar(n) || n == open {
		return
	}
	if n.Class != "hierarchy" && n.Class != "AXApplication" && !open.Within(n) {
		n.Displayed = false
	}
	for _, c := range n.Children {
		hideOutsideMenuBar(c, open)
	}
}

// isPane tells what is looked into and not pressed: a window, a sheet, a
// dialog, a list, an open menu. It is shown when any of it is in view; a
// control is shown when its center is, where a tap goes (CHALLENGES 544).
func isPane(n *Node) bool {
	if uiaInput[strings.TrimPrefix(n.Class, uiaPrefix)] {
		return false // a text box scrolls, and is pressed
	}
	return n.Window || n.Scrollable || n.Class == "AXSheet" || n.Class == "AXMenu" || n.Class == uiaPrefix+"Menu"
}

// clip is what of the screen the parent's window and scroll areas show, and
// inView whether any of the parent is in it.
func macNodeFrom(e *AXElement, parent *Node, sibling int, bundle string, scale float64, screen, clip Rect, inView bool) *Node {
	path := strconv.Itoa(sibling)
	if parent.Parent != nil || parent.Path != "" {
		path = parent.Path + "/" + path
	}
	n := &Node{
		Class:     e.Role,
		Package:   bundle,
		TestID:    macTestID(e.Identifier),
		Label:     firstNonEmpty(e.Description, e.Title),
		Hint:      e.Placeholder,
		Enabled:   e.Enabled,
		Focused:   e.Focused,
		Selected:  e.Selected,
		Clickable: macClickable[e.Role],
		Focusable: macInput[e.Role],
		Password:  e.Subrole == "AXSecureTextField",
		Window:    e.Role == "AXWindow",
		Depth:     parent.Depth + 1,
		Index:     sibling,
		Parent:    parent,
		Path:      path,
	}
	if parent.Parent == nil {
		n.Depth = 0
	}
	if n.Label == "" {
		n.Label = macButtonNames[e.Subrole]
	}
	switch e.Subrole {
	case "AXSwitch":
		n.DeclaredRole = "switch"
	case "AXTabButton":
		n.DeclaredRole = "tab"
	case "AXSearchField":
		n.DeclaredRole = "input"
	}
	switch e.Role {
	case "AXCheckBox", "AXRadioButton":
		// Their AXValue is 0, 1 or 2 (mixed), never text.
		n.Checkable = true
		n.Checked = e.Value == "1"
	case "AXSlider", "AXProgressIndicator", "AXScrollBar", "AXValueIndicator", "AXLevelIndicator":
		n.Value = e.Value
	case "AXScrollArea":
		n.Scrollable = true
	default:
		// A password's AXValue is empty already: macOS hides it from
		// accessibility, measured on a SwiftUI SecureField.
		if !n.Password {
			n.Text = e.Value
		}
	}
	if n.Text == "" && !macInput[e.Role] && !n.Password {
		n.Text = e.Title
	}
	if n.Text != "" && n.Text == e.Placeholder {
		n.ShowingHint = true
	}
	// A disabled menu item with no title is a separator, shown as nothing.
	// SwiftUI's context menu put one at its item's frame, and map called the
	// item covered by it.
	separator := e.Role == "AXMenuItem" && e.Title == "" && !e.Enabled
	// An element with no frame, the application itself, is as shown as its
	// parent. What an element wholly out of view holds is hidden too.
	n.Displayed = inView
	// AppKit nests a sheet in a zero-size sheet; the outer one hides nothing.
	if e.Frame != nil && !(e.Role == "AXSheet" && macEmpty(e.Frame)) {
		if e.Role == "AXSheet" || e.Role == "AXMenu" {
			clip = screen // either may run past its window's edge
		}
		var on bool
		n.Bounds, on = macBounds(e.Frame, scale, screen)
		inView = inView && on && overlaps(clip, n.Bounds) && !separator
		x, y := n.Bounds.Center()
		n.Displayed = inView && (isPane(n) || contains(clip, x, y))
	}
	if e.Role == "AXWindow" || e.Role == "AXScrollArea" || e.Role == "AXSheet" && !n.Bounds.Empty() {
		clip = macIntersect(clip, n.Bounds)
	}
	// A scroll bar's arrows and pages are driven by scrolling, not by name.
	if e.Role == "AXScrollBar" || parent.Class == "AXScrollBar" {
		n.Clickable = false
	}
	if separator {
		n.Clickable = false
	}
	for i, c := range e.Children {
		n.Children = append(n.Children, macNodeFrom(c, n, i, bundle, scale, screen, clip, inView))
	}
	if n.Window {
		blockBehindSheet(n)
	}
	return n
}

// blockBehindSheet hides what a window shows outside its sheet. A sheet is
// modal: a click elsewhere in the window is swallowed, and was reported done.
func blockBehindSheet(w *Node) {
	var sheet *Node
	for _, c := range w.Children {
		if c.Class == "AXSheet" && hasShownSheet(c) {
			sheet = c
		}
	}
	if sheet == nil {
		return
	}
	for _, c := range w.Children {
		if c != sheet {
			hide(c)
		}
	}
}

func hasShownSheet(n *Node) bool {
	if n.Class == "AXSheet" && n.Displayed && !n.Bounds.Empty() {
		return true
	}
	for _, c := range n.Children {
		if hasShownSheet(c) {
			return true
		}
	}
	return false
}

func hide(n *Node) {
	n.Displayed = false
	for _, c := range n.Children {
		hide(c)
	}
}

func macEmpty(f []float64) bool { return len(f) == 4 && (f[2] <= 0 || f[3] <= 0) }

// macBounds converts a frame in points to pixels and says whether any of it
// is on screen. A row scrolled out of a SwiftUI list reports a zero-size
// frame at the screen's bottom edge, [0, 768, 0, 0] on a 768-point display,
// so a frame with no area is never shown.
func macBounds(f []float64, scale float64, screen Rect) (Rect, bool) {
	if len(f) != 4 {
		return Rect{}, false
	}
	r := Rect{
		X1: int(f[0] * scale), Y1: int(f[1] * scale),
		X2: int((f[0] + f[2]) * scale), Y2: int((f[1] + f[3]) * scale),
	}
	if r.X2 <= r.X1 || r.Y2 <= r.Y1 {
		return r, false
	}
	if screen.X2 > screen.X1 && (r.X2 <= screen.X1 || r.X1 >= screen.X2 || r.Y2 <= screen.Y1 || r.Y1 >= screen.Y2) {
		return r, false
	}
	return r, true
}

// macTestID drops identifiers an app never chose. SwiftUI names a window by
// its view's Swift type ("SwiftUI.ModifiedContent<…>-1-AppWindow-1"), and
// AppKit names a menu item by its action's selector ("_aboutThisMacRequested:").
// AppKit numbers views it names itself ("_NS:8"). None of them is a test id.
func macTestID(id string) string {
	if strings.HasPrefix(id, "_NS:") || strings.HasSuffix(id, ":") || strings.Contains(id, "SwiftUI.") || strings.ContainsAny(id, "<>") {
		return ""
	}
	return id
}

// IsMac reports whether a node came from a macOS accessibility tree.
func IsMac(n *Node) bool { return strings.HasPrefix(n.Class, "AX") }

// macRoleTypes maps a neutral role onto the AX roles that satisfy it. Roles
// an element states by its subrole (switch, tab, search field) are in
// DeclaredRole instead.
var macRoleTypes = map[string][]string{
	"button":      {"AXButton", "AXPopUpButton", "AXMenuButton", "AXDisclosureTriangle"},
	"input":       {"AXTextField", "AXTextArea", "AXComboBox"},
	"checkbox":    {"AXCheckBox"},
	"radio":       {"AXRadioButton"},
	"slider":      {"AXSlider"},
	"progressbar": {"AXProgressIndicator", "AXBusyIndicator"},
	"image":       {"AXImage"},
	"text":        {"AXStaticText"},
	"link":        {"AXLink"},
	"list":        {"AXScrollArea", "AXList", "AXOutline", "AXTable"},
	"tab":         {"AXTabGroup"},
	"cell":        {"AXCell", "AXRow"},
}

func macHasRole(n *Node, role string) bool {
	if role == "checkbox" && n.DeclaredRole == "switch" {
		// A switch is an AXCheckBox to AppKit; it is not a checkbox to a user.
		return false
	}
	for _, want := range macRoleTypes[role] {
		if n.Class == want {
			return true
		}
	}
	return false
}

func macIntersect(a, b Rect) Rect {
	return Rect{X1: max(a.X1, b.X1), Y1: max(a.Y1, b.Y1), X2: min(a.X2, b.X2), Y2: min(a.Y2, b.Y2)}
}
