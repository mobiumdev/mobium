// Package uitree parses a platform UI hierarchy into a neutral node tree and
// derives the locators and @refs that the CLI hands back to an agent.
//
// The tree is deliberately platform-neutral: the Android uiautomator parser
// here fills the same Node shape that an iOS/WDA source parser will, so
// everything above this file (locators, snapshots, refs) is written once.
package uitree

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Rect is a node's on-screen bounding box in device pixels.
type Rect struct {
	X1 int `json:"x1"`
	Y1 int `json:"y1"`
	X2 int `json:"x2"`
	Y2 int `json:"y2"`
}

func (r Rect) Width() int  { return r.X2 - r.X1 }
func (r Rect) Height() int { return r.Y2 - r.Y1 }
func (r Rect) Empty() bool { return r.Width() <= 0 || r.Height() <= 0 }

// Center is the point a tap targets.
func (r Rect) Center() (int, int) {
	return r.X1 + r.Width()/2, r.Y1 + r.Height()/2
}

func (r Rect) String() string {
	return fmt.Sprintf("[%d,%d][%d,%d]", r.X1, r.Y1, r.X2, r.Y2)
}

// Node is one element of the UI hierarchy, normalized across platforms.
//
// Text/Label/TestID/Class are the four fields the semantic finders match on.
// On Android they come from text / content-desc / resource-id / class; on iOS
// they will come from label+value / accessibility label / identifier / type.
type Node struct {
	Text    string
	Label   string // content-desc on Android, accessibility label on iOS
	TestID  string // resource-id on Android, accessibilityIdentifier on iOS
	Class   string // fully-qualified widget class / XCUIElementType
	Package string
	Bounds  Rect

	Clickable     bool
	LongClickable bool
	Checkable     bool
	// DeclaredRole is a role the element claims for itself, rather than one
	// inferred from its class. Only iOS sets it, and only for custom controls
	// that compose their role into the accessibility value the way React
	// Native does — `value="checkbox, checked"`. Android needs nothing here:
	// its widget classes are the answer. See CHALLENGES 65.
	DeclaredRole string
	Checked      bool
	Scrollable   bool
	Focusable    bool
	Enabled      bool
	Selected     bool
	Password     bool
	// NotAccessible is iOS's accessible="false": not an element VoiceOver
	// reads. Its text is kept out of a label composed from what a container
	// holds — NetNewsWire's rows carried a disclosure arrow named "chevron"
	// that VoiceOver never says, and map printed "On My iPhone chevron".
	// Zero on Android, which has no such attribute, and on a Node built by
	// hand.
	NotAccessible bool
	// Value is a slider's position as the platform states it — on iOS
	// whatever the app made of it, "80%" or "1.2". Not its text: a slider
	// labeled by its value printed as `100% (button)` (CHALLENGES 219).
	Value string
	// ValueSteps says Value is an Android seek bar's progress in its own
	// steps, whose maximum UiAutomator2 does not report — not a percentage,
	// and not the app's number: MobiumApp's Volume at 20 reads "2.0". Said
	// wherever the value is shown, since an agent told "2.0" after filling
	// 0.2 concluded the slider ran to 10 (CHALLENGES 302).
	ValueSteps bool
	// shaped is iOS's Clickable before visibility is consulted: what the
	// node would be if it were shown. A locator asks it when deciding that a
	// node is a control's wrapper, icon or title, which is a matter of the
	// tree's shape, so a read without `visible` decides it as a full read
	// does. Unset on Android, which reports no hidden node.
	shaped bool
	// Hint is the field's placeholder: Android's `hint`, iOS's
	// `placeholderValue`. ShowingHint says the platform reported that the
	// field is empty and its text is that placeholder — UiAutomator2's
	// `showing-hint`, or on iOS a value equal to the placeholder. Both
	// platforms put an empty field's placeholder where its text goes, and a
	// password field's placeholder was reported as a hidden password of the
	// same length (CHALLENGES 102).
	Hint        string
	ShowingHint bool
	// Focused is Android's `focused`, and iOS's `focused` since CHALLENGES
	// 297: this node has input focus. It is how an action knows the keyboard
	// may be up without asking the device, and how a TV's D-pad press is
	// read back.
	Focused bool
	// ReaderFocused is UiAutomator2's `a11y-focused`: the screen reader's
	// cursor is on this node — TalkBack's green rectangle, which is not
	// input focus. app_speech pairs what TalkBack said with the node it said
	// it about through it. The dump format and iOS have no such attribute.
	ReaderFocused bool
	// Virtual is Android's `drawing-order="0"`: a node an accessibility
	// provider made up rather than a real View, which a real View's drawing
	// order is never 0. Flutter's are; MobiumApp's React Native fields read 10
	// and 12. A virtual field may take text only once it has focus
	// (CHALLENGES 206).
	Virtual bool
	// TakesText says the node offers Android's set-text action as it is.
	// Compose's fields do without focus; Flutter's only with it. Never set in
	// a WebView, whose page hears focus and blur.
	TakesText bool
	// Window is the root of one of several windows a hierarchy holds, on a
	// device where apps are windows over one another (MarkWindows). A window
	// takes every touch inside its bounds, whatever is drawn there.
	Window bool
	// MenuTitle is the title an open Windows menu dropped from. It is not a
	// Label, or the title and its menu would both answer to the one name.
	MenuTitle string

	// Displayed is the platform's own visibility answer.
	//
	// Beware the zero value: an unset Displayed means *hidden*, so a Node
	// built by hand — in a test, or by a future parser — must set it or it
	// will be filtered out of `map` by Actionable. Every parser here sets it,
	// including on its synthetic root.
	//
	// What it is worth differs by platform, and Actionable says which.
	//
	// The dump format does not report it, so it defaults to true there
	// rather than hiding everything.
	Displayed bool

	Depth    int
	Index    int   // sibling index as reported by the platform
	Parent   *Node `json:"-"`
	Children []*Node

	// Path is the sibling-index path from the root ("0/3/1"). It is the
	// locator of last resort: unambiguous within one snapshot, but the first
	// thing to break when the screen changes.
	Path string
}

// Tree is a parsed snapshot of one screen.
type Tree struct {
	Root     *Node
	Rotation int
	// Screen is the display, from UiAutomator2's width and height on the
	// hierarchy; empty where the source gives none (iOS, the dump backend).
	// It is what tells a window that floats — a dialog — from the app's.
	Screen Rect
	// Displays are a Mac's displays, which Screen encloses: where they differ
	// in size part of Screen is on none. Empty where Screen is one display.
	Displays []Rect
	// FrontWindow is the part of a Mac app's front window on its display.
	FrontWindow Rect
	// VisibilityInferred is set when which elements are shown was worked out
	// from where they are rather than read from the platform (InferVisibility).
	VisibilityInferred bool
	// Windowed is set when the hierarchy holds every window on the display,
	// bottom first, each root marked Window (MarkWindows).
	Windowed bool
	// SystemBars names the packages whose windows lie over every app on a
	// windowed display and take touches with it: a car's top and bottom bars.
	// They are never the app in front (CHALLENGES 394).
	SystemBars []string
	// StatusBar is the status bar's height in pixels on a phone, or 0 when the
	// device did not say. An app not drawn edge to edge has its window start
	// below it, and that window is no dialog (CHALLENGES 428).
	StatusBar int
	// KeyboardPackage is the package of the input method, whose window covers the
	// app beneath it but is not mapped, as a phone's hierarchy never holds it.
	KeyboardPackage string
	// Hidden counts the nodes Hide blanked: a real phone's own (CHALLENGES 422).
	Hidden int
	// HiddenAreas is where they are, for masking a screenshot (CHALLENGES 425).
	HiddenAreas []Rect
}

// OnScreen reports whether a display shows the point (x, y). With no screen
// known, every point is.
func (t *Tree) OnScreen(x, y int) bool {
	for _, d := range t.Displays {
		if contains(d, x, y) {
			return true
		}
	}
	s := t.ScreenOf(Rect{})
	return len(t.Displays) == 0 && (s.Empty() || contains(s, x, y))
}

// ScreenOf is the display r is on, or most of it is, and the screen where
// there is one display.
func (t *Tree) ScreenOf(r Rect) Rect {
	screen, most := t.Screen, 0
	if screen.Empty() && t.Root != nil {
		screen = t.Root.Bounds
	}
	for _, d := range t.Displays {
		if o := macIntersect(d, r); !o.Empty() && area(o) > most {
			screen, most = d, area(o)
		}
	}
	return screen
}

var boundsRe = regexp.MustCompile(`\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]`)

// ParseBounds reads uiautomator's "[x1,y1][x2,y2]" bounds attribute.
func ParseBounds(s string) (Rect, error) {
	m := boundsRe.FindStringSubmatch(s)
	if m == nil {
		return Rect{}, mobiumerr.New(mobiumerr.DeviceServer, "malformed bounds %q", s)
	}
	v := make([]int, 4)
	for i := 0; i < 4; i++ {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Rect{}, fmt.Errorf("malformed bounds %q: %w", s, err)
		}
		v[i] = n
	}
	return Rect{X1: v[0], Y1: v[1], X2: v[2], Y2: v[3]}, nil
}

// ParseAndroid parses an Android UI hierarchy.
//
// It accepts both shapes Android produces, because they carry the same
// attributes under different element names:
//
//	uiautomator dump:  <node class="android.widget.Button" text="OK" .../>
//	UiAutomator2:      <android.widget.Button class="..." text="OK" .../>
//
// So the element name is ignored entirely and every child element is a node.
// UiAutomator2 also omits empty attributes, which reads the same as absent.
//
// Leading junk is tolerated: some API levels prefix the dump with a status
// line, so parsing starts at the first '<'.
func ParseAndroid(data []byte) (*Tree, error) {
	if i := bytes.IndexByte(data, '<'); i > 0 {
		data = data[i:]
	} else if i < 0 {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "parse ui hierarchy: no XML found")
	}

	dec := xml.NewDecoder(bytes.NewReader(data))
	// Hierarchies from real apps carry text in arbitrary encodings; without
	// this a non-UTF-8 declaration fails the whole parse.
	dec.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }

	// Displayed is set explicitly: the zero value of that field is "hidden",
	// and the iOS parser's root already sets it. The root has empty bounds so
	// nothing looks at it today, but the two parsers disagreeing about their
	// own root is the kind of difference that only matters once.
	root := &Node{Class: "hierarchy", Enabled: true, Displayed: true}
	tree := &Tree{Root: root}

	stack := []*Node{root}
	seenRoot := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse ui hierarchy: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			if !seenRoot && t.Name.Local == "hierarchy" {
				seenRoot = true
				tree.Rotation, _ = strconv.Atoi(attr(t, "rotation"))
				w, _ := strconv.Atoi(attr(t, "width"))
				h, _ := strconv.Atoi(attr(t, "height"))
				tree.Screen = Rect{0, 0, w, h}
				continue
			}
			parent := stack[len(stack)-1]
			n := nodeFrom(t, parent, len(parent.Children))
			parent.Children = append(parent.Children, n)
			stack = append(stack, n)

		case xml.EndElement:
			if t.Name.Local == "hierarchy" && len(stack) == 1 {
				continue
			}
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		}
	}

	if !seenRoot {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "parse ui hierarchy: no <hierarchy> element")
	}
	// A single top-level node is the common case; adopt its bounds so the
	// root has a usable screen rect.
	if len(root.Children) == 1 {
		root.Bounds = root.Children[0].Bounds
	}
	// The display UiAutomator2 names can be smaller than the app drawn on
	// it: with gesture navigation on the Android 15 emulator it named
	// 1080x2201, the display without the gesture bar's inset, over an
	// edge-to-edge app's window of 1080x2400, so a bottom tab bar centered
	// at y=2232, on screen and tappable, was refused as off the screen. A
	// window is on the display, so the screen takes in every window it
	// holds: a menu's or a dialog's lies inside it, and changes nothing
	// (CHALLENGES 326, 336).
	if !tree.Screen.Empty() {
		for _, w := range root.Children {
			tree.Screen = tree.Screen.union(w.Bounds)
		}
		// Several windows leave the root with no bounds of its own, and an
		// untargeted swipe had no screen to cross (CHALLENGES 396).
		if root.Bounds.Empty() {
			root.Bounds = tree.Screen
		}
	}
	foldCheckableRows(root)
	nameWebSlidersByLabel(root)
	return tree, nil
}

// nameWebSlidersByLabel names a seek bar a WebView draws, and left nameless,
// by the label just before it. WebView 124 gave a page's range its
// <label> as its text (319); WebView 155, on the Pixel 8 Pro, gives it no
// text at all and puts the label in a node of its own just before it, so
// MobiumApp's "Range, 0 to 100 in steps of 10" mapped as "r", its HTML id
// (CHALLENGES 347). Only the sibling right before it, only plain text — a
// node with nothing in it and nothing to press — and only a seek bar with
// no name of its own. One named only by aria-label has no such node and is
// named from the page instead.
func nameWebSlidersByLabel(n *Node) {
	for i, c := range n.Children {
		if i > 0 && HasClassRole(c, "slider") && insideWebView(c) && c.Text == "" && c.Label == "" {
			if prev := n.Children[i-1]; prev.Text != "" && len(prev.Children) == 0 && !prev.Clickable &&
				!prev.Checkable && !HasClassRole(prev, "slider") {
				c.Text = prev.Text
			}
		}
		nameWebSlidersByLabel(c)
	}
}

// union is the smallest rectangle holding both; an empty one adds nothing.
func (r Rect) union(o Rect) Rect {
	if o.Empty() {
		return r
	}
	if r.Empty() {
		return o
	}
	return Rect{min(r.X1, o.X1), min(r.Y1, o.Y1), max(r.X2, o.X2), max(r.Y2, o.Y2)}
}

// foldCheckableRows makes an Android settings row one control, named by the
// row and carrying the switch's state — what foldSwitchRows does for iOS.
//
// Android's Settings draws a row as a clickable layout holding its title and,
// in a side frame, a switch that is not clickable, has no name and carries
// the state. map listed both: "Bold text (button)", which had no state, and
// "switchWidget (switch, unchecked)", named for its resource id and reachable
// only by position. Measured on a Pixel 7 AVD (Android 15), on Display size
// and text, and on Color and motion. Unlike iOS, the row is what a tap
// operates here — tapping it toggles the switch — so the row stays the
// target and takes the widget's role and state (CHALLENGES 120).
//
// Only a row with exactly one such widget and no other control inside it is
// folded: a row with a second button in it is two controls, and saying so is
// map's job.
func foldCheckableRows(n *Node) {
	for _, c := range n.Children {
		foldCheckableRows(c)
	}
	if !n.Clickable || n.Checkable {
		return
	}
	var widget *Node
	others := false
	var walk func(*Node)
	walk = func(x *Node) {
		for _, c := range x.Children {
			if c.Clickable || c.LongClickable {
				others = true
			}
			if c.Checkable {
				if widget != nil {
					others = true
				}
				widget = c
			}
			walk(c)
		}
	}
	walk(n)
	if widget == nil || others || widget.Label != "" || !unnamedSwitchText(widget.Text) {
		return
	}
	role := roleOf(widget)
	if role != "switch" && role != "checkbox" && role != "radio" {
		return
	}
	n.Checkable, n.Checked, n.DeclaredRole = true, widget.Checked, role
	widget.Checkable = false
}

// unnamedSwitchText reports whether a switch's text names nothing: empty, or
// the ON/OFF some Android versions print on the thumb.
func unnamedSwitchText(t string) bool {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "", "ON", "OFF":
		return true
	}
	return false
}

// attr reads one attribute, returning "" when absent — UiAutomator2 omits
// empty attributes rather than emitting them.
func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func boolAttr(e xml.StartElement, name string) bool {
	return attr(e, name) == "true"
}

// offersAction finds one name in UiAutomator2's comma-separated `actions`.
func offersAction(actions, name string) bool {
	for _, a := range strings.Split(actions, ",") {
		if strings.TrimSpace(a) == name {
			return true
		}
	}
	return false
}

func nodeFrom(e xml.StartElement, parent *Node, sibling int) *Node {
	path := strconv.Itoa(sibling)
	if parent.Path != "" || parent.Parent != nil {
		path = parent.Path + "/" + path
	}

	class := attr(e, "class")
	if class == "" {
		// UiAutomator2 names the element after the class; fall back to it so
		// a node is never classless.
		class = e.Name.Local
	}
	idx, _ := strconv.Atoi(attr(e, "index"))
	bounds, _ := ParseBounds(attr(e, "bounds"))

	n := &Node{
		Text:          attr(e, "text"),
		Label:         androidLabel(attr(e, "content-desc")),
		TestID:        attr(e, "resource-id"),
		Class:         class,
		Package:       attr(e, "package"),
		Bounds:        bounds,
		Clickable:     boolAttr(e, "clickable"),
		LongClickable: boolAttr(e, "long-clickable"),
		Checkable:     boolAttr(e, "checkable"),
		Checked:       boolAttr(e, "checked"),
		Scrollable:    boolAttr(e, "scrollable"),
		Focusable:     boolAttr(e, "focusable"),
		Enabled:       boolAttr(e, "enabled"),
		Selected:      boolAttr(e, "selected"),
		Password:      boolAttr(e, "password"),
		Hint:          attr(e, "hint"),
		ShowingHint:   boolAttr(e, "showing-hint"),
		Focused:       boolAttr(e, "focused"),
		ReaderFocused: boolAttr(e, "a11y-focused"),
		Virtual:       attr(e, "drawing-order") == "0",
		Depth:         parent.Depth + 1,
		Index:         idx,
		Parent:        parent,
		Path:          path,
	}
	n.TakesText = offersAction(attr(e, "actions"), "ACTION_SET_TEXT") && !insideWebView(n)
	if parent.Parent == nil {
		n.Depth = 0
	}
	// UiAutomator2 reports real visibility; the dump format has no such
	// attribute, so absent means "assume displayed" rather than "hidden".
	n.Displayed = attr(e, "displayed") != "false"
	// A seek bar's text is its progress in its own units — MobiumApp's
	// Volume, 50 to the app, read "5.0" on the Pixel 8 Pro — which is its
	// state, not its name: kept as its value, as iOS's is (CHALLENGES 227).
	// Not one a WebView draws for a page's <input type="range">: Chrome
	// gives its seek bar the range's label as its text and no value, so
	// the label read as "the value" and the seek bar was named SeekBar
	// (CHALLENGES 319).
	if HasClassRole(n, "slider") && !insideWebView(n) {
		n.Value, n.Text = n.Text, ""
		n.ValueSteps = n.Value != ""
	}
	return n
}

// carUIMarker is the prefix of the ids car-ui writes into a container's
// content-desc for the rotary controller, such as ROTARY_CONTAINER on car
// Settings' list: a marker, not a name, and `text` read it out as the
// screen's first line (CHALLENGES 402).
const carUIMarker = "com.android.car.ui.utils."

func androidLabel(desc string) string {
	if strings.HasPrefix(desc, carUIMarker) {
		return ""
	}
	return desc
}

// insideWebView reports a node a WebView draws for its page.
func insideWebView(n *Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if strings.HasSuffix(p.Class, "WebView") {
			return true
		}
	}
	return false
}

// Package reports the app in the foreground, taken from the hierarchy that was
// already fetched rather than from a separate device call.
//
// Android puts the package on every node; iOS puts a bundleId on the
// application element. Both amount to the same answer.
func (t *Tree) Package() string {
	if t == nil || t.Root == nil {
		return ""
	}
	if w := t.frontWindow(); w != nil {
		return w.Package
	}
	var pkg string
	t.Walk(func(n *Node) bool {
		if n.Package != "" {
			pkg = n.Package
			return false
		}
		return true
	})
	return pkg
}

// Walk visits every node below the root in document order.
func (t *Tree) Walk(fn func(*Node) bool) {
	if t == nil || t.Root == nil {
		return
	}
	walkBelow(t.Root, fn)
}

func walkBelow(n *Node, fn func(*Node) bool) bool {
	for _, c := range n.Children {
		if !fn(c) || !walkBelow(c, fn) {
			return false
		}
	}
	return true
}

// All returns every node below the root in document order.
func (t *Tree) All() []*Node {
	var out []*Node
	t.Walk(func(n *Node) bool { out = append(out, n); return true })
	return out
}

// AllFront is All over the app in front (WalkFront).
func (t *Tree) AllFront() []*Node {
	var out []*Node
	t.WalkFront(func(n *Node) bool { out = append(out, n); return true })
	return out
}

// ShortClass is the class name without its package ("android.widget.Button" ->
// "Button"), which is what map output shows.
//
// On iOS the XCUITest prefix goes too: an unlabeled table printed as
// "XCUIElementTypeTable (list)", where Android's prints "RecyclerView".
func (n *Node) ShortClass() string {
	if s, ok := strings.CutPrefix(n.Class, "XCUIElementType"); ok && s != "" {
		return s
	}
	if s, ok := strings.CutPrefix(n.Class, "AX"); ok && s != "" {
		return s
	}
	if s, ok := strings.CutPrefix(n.Class, uiaPrefix); ok && s != "" {
		return s
	}
	if i := strings.LastIndexByte(n.Class, '.'); i >= 0 {
		return n.Class[i+1:]
	}
	return n.Class
}

// ShortTestID strips the "package:id/" prefix from an Android resource-id.
func (n *Node) ShortTestID() string {
	if i := strings.LastIndexByte(n.TestID, '/'); i >= 0 {
		return n.TestID[i+1:]
	}
	return n.TestID
}

// Scale multiplies every node's bounds by factor, in place.
//
// WebDriverAgent reports geometry in points while screenshots are in pixels —
// 3x apart on a modern iPhone. Mobium's coordinate space is device pixels on
// both platforms, so an iOS tree is scaled on the way in and gestures are
// scaled back on the way out. A factor of 1 is a no-op.
func (t *Tree) Scale(factor float64) {
	if t == nil || t.Root == nil || factor == 1 || factor <= 0 {
		return
	}
	scaleRect := func(r Rect) Rect {
		return Rect{
			X1: int(float64(r.X1)*factor + 0.5),
			Y1: int(float64(r.Y1)*factor + 0.5),
			X2: int(float64(r.X2)*factor + 0.5),
			Y2: int(float64(r.Y2)*factor + 0.5),
		}
	}
	t.Root.Bounds = scaleRect(t.Root.Bounds)
	t.Walk(func(n *Node) bool {
		n.Bounds = scaleRect(n.Bounds)
		return true
	})
}
