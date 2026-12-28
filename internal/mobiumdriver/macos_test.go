package mobiumdriver

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// fakeMac records what the driver does with the mouse. Its front app is pid 1;
// otherFrom, when set, is where another app's window begins, in points.
type fakeMac struct {
	macSystem
	locked bool
	// locks has the Mac lock while its tree is read.
	locks bool
	scale float64
	// displays and win, when set, are the displays and the front window.
	displays []macDisplay
	win      macRect
	tree     *uitree.AXElement
	wheels   [][4]float64
	press    []float64

	otherFrom float64
	clicks    [][3]float64
	moves     [][2]float64
	drags     [][4]float64
}

func (f *fakeMac) Locked() bool                  { return f.locked }
func (f *fakeMac) Front() (int32, string, error) { return 1, "dev.mobium.desk", nil }
func (f *fakeMac) ElementAt(x, _ float64) (int32, string, error) {
	if f.otherFrom > 0 && x >= f.otherFrom {
		return 2, "AXWindow", nil
	}
	return 1, "AXButton", nil
}
func (f *fakeMac) Click(x, y float64, n int) error {
	f.clicks = append(f.clicks, [3]float64{x, y, float64(n)})
	return nil
}
func (f *fakeMac) Move(x, y float64) error {
	f.moves = append(f.moves, [2]float64{x, y})
	return nil
}
func (f *fakeMac) Drag(x1, y1, x2, y2 float64, _, _ time.Duration) error {
	f.drags = append(f.drags, [4]float64{x1, y1, x2, y2})
	return nil
}

func (f *fakeMac) Displays() []macDisplay {
	if f.displays != nil {
		return f.displays
	}
	return []macDisplay{{macRect{W: 2560, H: 1440}, f.scale}}
}
func (f *fakeMac) Window(int32) (macRect, bool) { return f.win, f.win != macRect{} }
func (f *fakeMac) Wheel(x, y, dx, dy float64, _ time.Duration) error {
	f.wheels = append(f.wheels, [4]float64{x, y, dx, dy})
	return nil
}
func (f *fakeMac) Press(x, y float64, _ time.Duration) error {
	f.press = append(f.press, x, y)
	return nil
}
func (f *fakeMac) Tree(int32) (*uitree.AXElement, error) {
	f.locked = f.locked || f.locks
	return f.tree, nil
}

func TestMacSwipeIsTheWheel(t *testing.T) {
	f := &fakeMac{scale: 2}
	m := &Mac{sys: f}
	// A finger moving up from y 1075 to 460: on a phone that brings in
	// what is below. Measured on MobiumDesk's list in a macOS 26.6.2 guest,
	// a wheel delta of the same sign did: Rows 1-8 became 13-20.
	if err := m.Swipe(context.Background(), 1024, 1075, 1024, 460, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	want := [4]float64{512, 537.5, 0, -307.5}
	if len(f.wheels) != 1 || f.wheels[0] != want {
		t.Errorf("wheel = %v, want %v: at the start point in points, by the finger's travel", f.wheels, want)
	}
	if err := m.LongPress(context.Background(), 100, 200, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if len(f.press) != 2 || f.press[0] != 50 || f.press[1] != 100 {
		t.Errorf("press = %v, want at 50, 100 points", f.press)
	}
}

func TestMacMouse(t *testing.T) {
	ctx := context.Background()
	f := &fakeMac{scale: 2, otherFrom: 300}
	m := &Mac{sys: f}
	for name, do := range map[string]func() error{
		"tap":        func() error { return m.Tap(ctx, 20, 40) },
		"double tap": func() error { return m.DoubleTap(ctx, 20, 40) },
		"hover":      func() error { return m.Hover(ctx, 20, 40) },
		"drag":       func() error { return m.Drag(ctx, 20, 40, 200, 60, time.Millisecond, time.Millisecond) },
	} {
		if err := do(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.clicks) != 2 || f.clicks[0][2]+f.clicks[1][2] != 3 || f.clicks[0][0] != 10 || f.clicks[0][1] != 20 {
		t.Errorf("clicks = %v, want one single and one double at 10, 20 points", f.clicks)
	}
	if len(f.moves) != 1 || f.moves[0] != [2]float64{10, 20} {
		t.Errorf("moves = %v", f.moves)
	}
	if len(f.drags) != 1 || f.drags[0] != [4]float64{10, 20, 100, 30} {
		t.Errorf("drags = %v, want from 10, 20 to 100, 30 points", f.drags)
	}
}

// Another app's window is out of reach of every way of pressing, and of both
// ends of a drag.
func TestMacMouseStaysInTheFrontApp(t *testing.T) {
	ctx := context.Background()
	f := &fakeMac{scale: 1, otherFrom: 300}
	m := &Mac{sys: f}
	for name, do := range map[string]func() error{
		"tap":        func() error { return m.Tap(ctx, 400, 5) },
		"double tap": func() error { return m.DoubleTap(ctx, 400, 5) },
		"long press": func() error { return m.LongPress(ctx, 400, 5, time.Millisecond) },
		"hover":      func() error { return m.Hover(ctx, 400, 5) },
		"drag from":  func() error { return m.Drag(ctx, 400, 5, 10, 5, time.Millisecond, time.Millisecond) },
		"drag to":    func() error { return m.Drag(ctx, 10, 5, 400, 5, time.Millisecond, time.Millisecond) },
	} {
		if err := do(); mobiumerr.CodeOf(err) != mobiumerr.ElementNotReachable {
			t.Errorf("%s onto another app's window: %v, want a refusal", name, err)
		}
	}
	if len(f.clicks)+len(f.press)+len(f.moves)+len(f.drags) != 0 {
		t.Errorf("something was pressed anyway: %v %v %v %v", f.clicks, f.press, f.moves, f.drags)
	}
}

func (f *fakeMac) Screenshot(int32) ([]byte, float64, float64, error) {
	if f.win != (macRect{}) {
		return []byte("png"), f.win.X, f.win.Y, nil
	}
	return []byte("png"), 100.5, 80, nil
}

// A screenshot is the front window, and WindowShot says where that is in the
// pixels a tap takes, not the points macOS counts in (CHALLENGES 540).
func TestMacWindowShotIsPlacedInPixels(t *testing.T) {
	var d WindowShooter = &Mac{sys: &fakeMac{scale: 2}}
	png, x, y, err := d.WindowShot(context.Background())
	if err != nil || string(png) != "png" || x != 201 || y != 160 {
		t.Errorf("%s at %d, %d: %v; want 201, 160", png, x, y, err)
	}
}

// A window on a display other than the main one is mapped, pictured and
// tapped in the pixels of its own display, wherever that display is, and the
// same driver follows the displays as they change (CHALLENGES 542, 543). The
// layouts are an iMac at 2x and a TV at 1x, each the main display in turn.
func TestMacWindowOnAnotherDisplay(t *testing.T) {
	ctx := context.Background()
	imac := func(x float64) macDisplay { return macDisplay{macRect{x, 0, 2560, 1440}, 2} }
	tv := func(x float64) macDisplay { return macDisplay{macRect{x, 0, 1920, 1080}, 1} }
	f := &fakeMac{}
	m := &Mac{sys: f}
	for _, c := range []struct {
		name     string
		displays []macDisplay
		winX     float64
		// at is the window's corner in pixels, scale its display's.
		at    [2]int
		scale float64
	}{
		{"TV main, on the TV", []macDisplay{tv(0), imac(1920)}, 300, [2]int{300, 200}, 1},
		{"TV main, on the iMac right of it", []macDisplay{tv(0), imac(1920)}, 2220, [2]int{4440, 400}, 2},
		{"TV main, on the iMac left of it", []macDisplay{tv(0), imac(-2560)}, -2260, [2]int{600, 400}, 2},
		{"iMac main, on the TV", []macDisplay{imac(0), tv(2560)}, 2860, [2]int{2860, 200}, 1},
		{"iMac main, on the iMac", []macDisplay{imac(0), tv(2560)}, 300, [2]int{600, 400}, 2},
	} {
		f.displays, f.win, f.clicks = c.displays, macRect{c.winX, 200, 230, 408}, nil
		f.tree = &uitree.AXElement{Role: "AXApplication", Enabled: true, Children: []*uitree.AXElement{
			{Role: "AXWindow", Enabled: true, Frame: []float64{c.winX, 200, 230, 408}, Children: []*uitree.AXElement{
				{Role: "AXButton", Description: "5", Enabled: true, Frame: []float64{c.winX + 64, 441, 48, 48}},
			}},
		}}
		_, x, y, err := m.WindowShot(ctx)
		if err != nil || x != c.at[0] || y != c.at[1] {
			t.Errorf("%s: the picture is at %d, %d (%v), want %v", c.name, x, y, err, c.at)
		}
		if got := m.PointScale(); got != c.scale {
			t.Errorf("%s: scale %v, want %v", c.name, got, c.scale)
		}
		tree, err := m.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var five *uitree.Node
		tree.Walk(func(n *uitree.Node) bool {
			if n.Label == "5" {
				five = n
			}
			return true
		})
		if five == nil || !five.Displayed {
			t.Errorf("%s: 5 is not on screen: %+v", c.name, five)
			continue
		}
		s := int(c.scale)
		want := uitree.Rect{X1: x + 64*s, Y1: y + 241*s, X2: x + 112*s, Y2: y + 289*s}
		if five.Bounds != want {
			t.Errorf("%s: 5 is at %v, want %v", c.name, five.Bounds, want)
		}
		cx, cy := five.Bounds.Center()
		if err := m.Tap(ctx, cx, cy); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if len(f.clicks) != 1 || f.clicks[0] != [3]float64{c.winX + 88, 465, 1} {
			t.Errorf("%s: clicked %v, want the middle of 5 at %v, 465 points", c.name, f.clicks, c.winX+88)
		}
	}
}

// A window across two displays is on the one that holds most of it.
func TestMacWindowAcrossDisplays(t *testing.T) {
	displays := []macDisplay{{macRect{0, 0, 1920, 1080}, 1}, {macRect{1920, 0, 2560, 1440}, 2}}
	for x, want := range map[float64]float64{1720: 1, 1880: 2} {
		if got := newMacSpace(displays, macRect{x, 200, 230, 408}).scale; got != want {
			t.Errorf("a window at %v: scale %v, want %v", x, got, want)
		}
	}
}

// The wheel turns what is under the pointer, so a swipe that starts over
// another app's window is refused and turns nothing (CHALLENGES 542).
func TestMacSwipeStaysInTheFrontApp(t *testing.T) {
	f := &fakeMac{scale: 1, otherFrom: 300}
	m := &Mac{sys: f}
	err := m.Swipe(context.Background(), 400, 700, 400, 300, time.Millisecond)
	if mobiumerr.CodeOf(err) != mobiumerr.ElementNotReachable || len(f.wheels) != 0 {
		t.Errorf("a swipe over another app's window: %v, wheel %v", err, f.wheels)
	}
	// It may end over one: only the start is under the pointer.
	if err := m.Swipe(context.Background(), 200, 700, 400, 700, time.Millisecond); err != nil || len(f.wheels) != 1 {
		t.Errorf("a swipe from the front window: %v, wheel %v", err, f.wheels)
	}
}

// Displays of different heights leave a part of the screen on neither. What a
// window has there is not shown, and the front window ends at its display.
func TestMacWindowPastItsDisplay(t *testing.T) {
	win := macRect{300, 900, 230, 408}
	f := &fakeMac{win: win, displays: []macDisplay{{macRect{0, 0, 1920, 1080}, 1}, {macRect{1920, 0, 2560, 1440}, 2}},
		tree: &uitree.AXElement{Role: "AXApplication", Enabled: true, Children: []*uitree.AXElement{
			{Role: "AXButton", Description: "shown", Enabled: true, Frame: []float64{320, 920, 48, 48}},
			{Role: "AXButton", Description: "below", Enabled: true, Frame: []float64{320, 1200, 48, 48}},
		}}}
	tree, err := (&Mac{sys: f}).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (uitree.Rect{X1: 300, Y1: 900, X2: 530, Y2: 1080}); tree.FrontWindow != want {
		t.Errorf("the front window is %v, want %v", tree.FrontWindow, want)
	}
	shown := map[string]bool{}
	tree.Walk(func(n *uitree.Node) bool { shown[n.Label] = n.Displayed; return true })
	if !shown["shown"] || shown["below"] {
		t.Errorf("shown: %v; want what is on a display and not what is below it", shown)
	}
	if tree.OnScreen(400, 1200) || !tree.OnScreen(400, 1000) || !tree.OnScreen(2000, 1200) {
		t.Error("the part of the screen on no display counts as shown, or a display does not")
	}
}

// emptyMac has no window on screen, so nothing is in front.
type emptyMac struct{ macSystem }

func (emptyMac) Quit(string) error { return nil }
func (emptyMac) Front() (int32, string, error) {
	return 0, "", ErrNoWindow
}

// An app has left the front when no window is on screen (CHALLENGES 547).
func TestMacTerminateNoWindows(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := (&Mac{sys: emptyMac{}}).Terminate(ctx, "dev.mobium.desk"); err != nil {
		t.Fatal(err)
	}
}

// blindMac is asked for the windows on screen and gets no list.
type blindMac struct{ macSystem }

func (blindMac) Quit(string) error { return nil }
func (blindMac) Front() (int32, string, error) {
	return 0, "", mobiumerr.New(mobiumerr.DeviceNotReady, "macOS gave no list of the windows on screen")
}

// A screen that cannot be read does not say an app has gone.
func TestMacTerminateUnreadScreen(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := (&Mac{sys: blindMac{}}).Terminate(ctx, "dev.mobium.desk"); mobiumerr.CodeOf(err) != mobiumerr.Timeout {
		t.Errorf("err = %v, want a timeout", err)
	}
}

// A locked Mac is not an empty desktop, though an app has a window behind the
// lock screen (CHALLENGES 549).
func TestMacSnapshotLocked(t *testing.T) {
	for name, sys := range map[string]*fakeMac{
		"before the read": {scale: 1, locked: true, tree: &uitree.AXElement{Role: "AXApplication"}},
		"during the read": {scale: 1, locks: true, tree: &uitree.AXElement{Role: "AXApplication"}},
	} {
		_, err := (&Mac{sys: sys}).Snapshot(context.Background())
		if mobiumerr.CodeOf(err) != mobiumerr.DeviceNotReady || errors.Is(err, ErrNoWindow) {
			t.Errorf("locked %s: err = %v, want device_not_ready, and not ErrNoWindow", name, err)
		}
	}
}
