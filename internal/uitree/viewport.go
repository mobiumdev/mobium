package uitree

// Viewport is the part of a scroll container a person can see and touch:
// its bounds, less any bar drawn over its top or bottom edge, and less what
// runs past the edge of the screen.
//
// iOS 26 runs a list the full height of the screen, under its navigation
// bar and toolbar, which are drawn over it. A row behind the toolbar is
// inside the list's bounds and so was taken as in view: NetNewsWire's feed
// list put "NetNewsWire Blog" there, and a tap on it touched the toolbar
// between its buttons and was reported done (CHALLENGES 197). Judged
// against the viewport, the row is out of view, and the scroll that brings
// a row in from below the list's end brings it out from under the bar.
//
// A bar is drawn after the container, outside it, as wide as it, no more
// than a third of its height, across its top or bottom edge, and it holds a
// control — what makes it a bar rather than the transparent full-screen
// layers both platforms lay over everything. Android draws its bars beside
// a list rather than over it, so there the viewport is the bounds.
func (t *Tree) Viewport(c *Node) Rect {
	if t == nil || c == nil {
		return Rect{}
	}
	v := c.Bounds
	if v.Empty() {
		return v
	}
	seen := false
	dialog := t.Dialog()
	t.Walk(func(n *Node) bool {
		if n == c {
			seen = true
			return true
		}
		if seen && !n.Within(c) && !c.Within(n) && n.Displayed && (dialog == nil || !n.Within(dialog)) &&
			pinnedOverTop(n, c) && n.Bounds.Y2 > v.Y1 {
			v.Y1 = n.Bounds.Y2
			return true
		}
		if !seen || n.Within(c) || c.Within(n) || !n.Displayed || !isBar(n, c) {
			return true
		}
		b := n.Bounds
		switch {
		case b.Y1 <= c.Bounds.Y1 && b.Y2 > v.Y1:
			v.Y1 = b.Y2
		case (b.Y2 >= c.Bounds.Y2 || floatsOverBottom(n, c)) && b.Y1 < v.Y2:
			v.Y2 = b.Y1
		}
		return true
	})
	if v.Y2 <= v.Y1 {
		v = c.Bounds
	}
	return t.onScreen(withinAncestors(c, v))
}

// withinAncestors is r less whatever of it runs past the bounds of what holds
// c. A list can be taller than the panel that shows it: Ice Cubes' long-press
// menu, once it fit on the screen, was a list 875 points tall in a panel 334
// tall that clips it, and scroll-to answered "on screen already" for Report
// Post, 170 points below the panel's edge, which iOS reports hidden and map
// does not list. The screen's edge was what clipped it while the menu ran
// past the screen (onScreen). Unclipped by an ancestor it does not meet.
// CHALLENGES 262.
func withinAncestors(c *Node, r Rect) Rect {
	for p := c.Parent; p != nil; p = p.Parent {
		b := p.Bounds
		if b.Empty() || b.X2 <= r.X1 || b.X1 >= r.X2 || b.Y2 <= r.Y1 || b.Y1 >= r.Y2 {
			continue
		}
		r = Rect{X1: max(r.X1, b.X1), Y1: max(r.Y1, b.Y1), X2: min(r.X2, b.X2), Y2: min(r.Y2, b.Y2)}
	}
	return r
}

// onScreen is r less whatever of it runs past the screen. A container can
// be taller than the screen it is on: the menu a long press on an Ice Cubes
// post opens is a list from y 487 to 1362 points on an 874-point screen,
// and the rows past the bottom edge were taken as in view — scroll-to
// answered "on screen already" for an item nobody could see or touch, and
// map, which asks the platform, did not list it. Unclipped when the two do
// not meet, so a container wholly off screen keeps its own bounds.
func (t *Tree) onScreen(r Rect) Rect {
	var screen Rect
	if len(t.Displays) > 0 {
		screen = t.ScreenOf(r)
	}
	t.Walk(func(n *Node) bool {
		if screen.Empty() && !n.Bounds.Empty() {
			screen = n.Bounds
		}
		return screen.Empty()
	})
	if screen.Empty() {
		return r
	}
	c := Rect{X1: max(r.X1, screen.X1), Y1: max(r.Y1, screen.Y1), X2: min(r.X2, screen.X2), Y2: min(r.Y2, screen.Y2)}
	if c.Empty() {
		return r
	}
	return c
}

// isBar reports a node laid across the top or bottom edge of c, as wide as
// c, at most a third of its height, with a control in it — or floating over
// its bottom (floatsOverBottom).
func isBar(n, c *Node) bool {
	b, cb := n.Bounds, c.Bounds
	if b.Empty() || 3*b.Height() > cb.Height() {
		return false
	}
	if floatsOverBottom(n, c) {
		return holdsControl(n)
	}
	if b.X1 > cb.X1 || b.X2 < cb.X2 {
		return false
	}
	acrossTop := b.Y1 <= cb.Y1 && b.Y2 > cb.Y1
	acrossBottom := b.Y2 >= cb.Y2 && b.Y1 < cb.Y2
	if !acrossTop && !acrossBottom {
		return false
	}
	return holdsControl(n)
}

// pinnedOverTop reports something pinned over the top of c that starts
// below its edge: Ice Cubes' Display Settings pins a preview post, inset
// 40 points each side, from 153 to 372 points over a list the full height
// of the screen, and its navigation bar, from 59 to 113. Neither crosses
// the list's top edge, which is under the status bar, so neither was a
// bar: scroll-to called a heading under the bar in view, and a slider under
// the card was filled where the card took the touch (CHALLENGES 481).
// Starting in c's top third, no more than a third of its height, at least
// half its width, inside it across, holding a control, and not the
// keyboard: an alert sits lower, and is a dialog besides.
func pinnedOverTop(n, c *Node) bool {
	b, cb := n.Bounds, c.Bounds
	return !b.Empty() && b.Y1 >= cb.Y1 && 3*(b.Y1-cb.Y1) <= cb.Height() && 3*b.Height() <= cb.Height() &&
		2*b.Width() >= cb.Width() && b.X1 >= cb.X1 && b.X2 <= cb.X2 && !keyboardPart(n) && holdsControl(n)
}

// floatsOverBottom reports a bar that floats over the bottom of c rather
// than crossing its edge: iOS 27's Settings lays its search field over its
// list, inset 28 points from each side and from the bottom, and the
// General row under it — reported hidden, and with its center on the field
// — was taken as in view, so a tap was refused as behind another screen
// instead of scrolled out from under it (CHALLENGES 338). Inside c's
// bottom third, at least half its width, and no further above its bottom
// edge than the bar is tall: a control floating in the middle of a list is
// not one. Nor the keyboard, which stops above the home indicator the same
// way and has its own rule (107): a button under it is refused as under the
// keyboard, not scrolled for.
func floatsOverBottom(n, c *Node) bool {
	b, cb := n.Bounds, c.Bounds
	return b.Y2 < cb.Y2 && cb.Y2-b.Y2 <= b.Height() && 3*(b.Y1-cb.Y1) >= 2*cb.Height() &&
		b.X1 >= cb.X1 && b.X2 <= cb.X2 && 2*b.Width() >= cb.Width() && !keyboardPart(n)
}

// keyboardPart reports the keyboard, a node inside it, or one holding it.
func keyboardPart(n *Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p.Class == "XCUIElementTypeKeyboard" {
			return true
		}
	}
	var holds func(*Node) bool
	holds = func(m *Node) bool {
		for _, k := range m.Children {
			if k.Class == "XCUIElementTypeKeyboard" || holds(k) {
				return true
			}
		}
		return false
	}
	return holds(n)
}

func holdsControl(n *Node) bool {
	for _, c := range n.Children {
		if c.Displayed && IsControl(c) || holdsControl(c) {
			return true
		}
	}
	return false
}
