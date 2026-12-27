package uitree

import (
	"strconv"
	"strings"
)

// UIAElement is one element of a Windows app's UI Automation tree, as the
// Windows driver reads it: the properties Mobium uses, in pixels.
type UIAElement struct {
	// Type is the control type's name: "Button", "Edit", "Window".
	Type         string
	Name         string
	AutomationID string
	HelpText     string
	// Value is the Value or RangeValue pattern's value.
	Value string
	// Bounds is the bounding rectangle in screen pixels.
	Bounds     Rect
	Enabled    bool
	Offscreen  bool
	Focused    bool
	Focusable  bool
	Password   bool
	Selected   bool
	Scrollable bool
	// Toggle is the Toggle pattern's state, 0, 1 or 2 (mixed); -1 without one.
	Toggle int
	// Expanded says an item that opens a menu or a list has it open.
	Expanded bool
	// Modal is a window that blocks the rest of its app until it is answered.
	Modal    bool
	Children []*UIAElement
}

// uiaPrefix marks a node as Windows' own, as "AX" marks a Mac's.
const uiaPrefix = "UIA"

// UIADialog is the class of a window that blocks the rest of its app.
const UIADialog = uiaPrefix + "Dialog"

var uiaClickable = map[string]bool{
	"Button": true, "CheckBox": true, "ComboBox": true, "Hyperlink": true, "ListItem": true,
	"MenuItem": true, "RadioButton": true, "SplitButton": true, "TabItem": true,
	"TreeItem": true, "DataItem": true, "HeaderItem": true,
}

var uiaInput = map[string]bool{"Edit": true, "Document": true}

// uiaOpenMenu is the class of the window an open menu is drawn in.
const uiaOpenMenu = uiaPrefix + "OpenMenu"

// ParseUIA turns a Windows app's top-level windows, front first, into a Tree.
// app is the program's file name, set as every node's Package.
func ParseUIA(windows []*UIAElement, app string, screen Rect) *Tree {
	root := &Node{Class: "hierarchy", Enabled: true, Displayed: true, Bounds: screen}
	tree := &Tree{Root: root, Screen: screen}
	menu := ""
	for _, w := range windows {
		if uiaIsMenu(w) {
			menu = uiaTakeExpanded(windows)
			break
		}
	}
	// The tree's later windows are over its earlier ones.
	for i := range windows {
		w := windows[len(windows)-1-i]
		n := uiaNodeFrom(w, root, i, app, screen, screen, true)
		if uiaIsMenu(w) {
			n.Class, n.MenuTitle = uiaOpenMenu, menu
		}
		root.Children = append(root.Children, n)
	}
	if d := uiaDialog(root); d != nil {
		hideOutsideUIA(root, d)
	}
	if m := tree.OpenMenu(); m != nil {
		hideOutsideMenuBar(root, m)
	}
	return tree
}

func uiaNodeFrom(e *UIAElement, parent *Node, sibling int, app string, screen, clip Rect, inView bool) *Node {
	path := strconv.Itoa(sibling)
	if parent.Parent != nil || parent.Path != "" {
		path = parent.Path + "/" + path
	}
	n := &Node{
		Class:      uiaPrefix + e.Type,
		Package:    app,
		TestID:     uiaTestID(e.AutomationID),
		Label:      e.Name,
		Hint:       e.HelpText,
		Enabled:    e.Enabled,
		Focused:    e.Focused,
		Selected:   e.Selected,
		Clickable:  uiaClickable[e.Type],
		Focusable:  e.Focusable,
		Scrollable: e.Scrollable,
		Password:   e.Password,
		Window:     e.Type == "Window",
		Bounds:     e.Bounds,
		Depth:      parent.Depth + 1,
		Index:      sibling,
		Parent:     parent,
		Path:       path,
	}
	if parent.Parent == nil {
		n.Depth = 0
	}
	if e.Modal {
		n.Class = UIADialog
	}
	switch e.Type {
	case "Text":
		// A label's words are its Name, and it has no other.
		n.Text, n.Label = e.Name, ""
	case "Slider", "ProgressBar", "ScrollBar":
		n.Value = e.Value
	default:
		if !e.Password {
			n.Text = e.Value
		}
	}
	if n.Text == "" && !uiaInput[e.Type] && !e.Password && e.Type != "Window" {
		n.Text = e.Name
	}
	if e.Toggle >= 0 {
		n.Checkable, n.Checked = true, e.Toggle == 1
	}
	if e.Type == "RadioButton" {
		n.Checkable, n.Checked = true, e.Selected
	}
	if e.Type == "Window" {
		clip = screen // a dialog may run past the window that owns it
	}
	x, y := n.Bounds.Center()
	inView = inView && !n.Bounds.Empty() && !e.Offscreen && overlaps(clip, n.Bounds)
	n.Displayed = inView && (isPane(n) || contains(clip, x, y))
	// A window the app put at no place on screen still holds what it holds.
	if parent.Parent == nil || e.Scrollable || e.Type == "Window" {
		clip = macIntersect(clip, n.Bounds)
	}
	// A scroll bar's arrows and thumb are driven by scrolling, not by name.
	if e.Type == "ScrollBar" || parent.Class == uiaPrefix+"ScrollBar" {
		n.Clickable = false
	}
	for i, c := range e.Children {
		// The menu behind a window's icon, not the app's.
		if e.Type == "TitleBar" && c.Type == "MenuBar" {
			continue
		}
		n.Children = append(n.Children, uiaNodeFrom(c, n, i, app, screen, clip, inView))
	}
	return n
}

// uiaIsMenu tells the window an open menu is drawn in: it has no name, and
// holds menu items and no title bar.
func uiaIsMenu(w *UIAElement) bool {
	if w.Type == "Menu" {
		return true
	}
	return w.Type == "Window" && w.Name == "" && uiaHolds(w, "MenuItem") && !uiaHolds(w, "TitleBar")
}

func uiaHolds(e *UIAElement, kind string) bool {
	for _, c := range e.Children {
		if c.Type == kind || uiaHolds(c, kind) {
			return true
		}
	}
	return false
}

// uiaTakeExpanded removes the items a menu bar's open title holds, which WPF
// lists there and again in the menu's own window, and returns the title's
// name. It is empty for a context menu.
func uiaTakeExpanded(es []*UIAElement) string {
	for _, e := range es {
		if e.Type == "MenuItem" && e.Expanded {
			e.Children = nil
			return e.Name
		}
		if name := uiaTakeExpanded(e.Children); name != "" {
			return name
		}
	}
	return ""
}

// uiaDialog is the innermost modal window shown.
func uiaDialog(n *Node) *Node {
	var found *Node
	if n.Class == UIADialog && n.Displayed {
		found = n
	}
	for _, c := range n.Children {
		if d := uiaDialog(c); d != nil {
			found = d
		}
	}
	return found
}

// hideOutsideUIA hides what a modal window blocks: Windows disables the
// windows behind it, and a click there only sounds a beep.
func hideOutsideUIA(n, dialog *Node) {
	if n == dialog {
		return
	}
	if n.Class != "hierarchy" && !dialog.Within(n) {
		n.Displayed = false
	}
	for _, c := range n.Children {
		hideOutsideUIA(c, dialog)
	}
}

// uiaTestID drops ids no app chose: Win32 reports a control's number, and
// Windows Forms its window handle.
func uiaTestID(id string) string {
	if strings.Trim(id, "0123456789") == "" {
		return ""
	}
	return id
}

// IsUIA reports whether a node came from Windows' UI Automation.
func IsUIA(n *Node) bool { return strings.HasPrefix(n.Class, uiaPrefix) }

// uiaRoleTypes maps a neutral role onto the control types that satisfy it.
var uiaRoleTypes = map[string][]string{
	"button":      {"Button", "SplitButton"},
	"input":       {"Edit", "Document"},
	"checkbox":    {"CheckBox"},
	"radio":       {"RadioButton"},
	"slider":      {"Slider"},
	"progressbar": {"ProgressBar"},
	"image":       {"Image"},
	"text":        {"Text"},
	"link":        {"Hyperlink"},
	"list":        {"List", "DataGrid", "Table", "Tree"},
	"tab":         {"TabItem"},
	"cell":        {"ListItem", "DataItem", "TreeItem"},
}

func uiaHasRole(n *Node, role string) bool {
	kind := strings.TrimPrefix(n.Class, uiaPrefix)
	for _, want := range uiaRoleTypes[role] {
		if kind == want {
			return true
		}
	}
	return role == "list" && n.Scrollable
}
