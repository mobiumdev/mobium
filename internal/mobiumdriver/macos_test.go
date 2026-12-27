package mobiumdriver

import (
	"context"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// fakeMac records what the driver does with the mouse. Its front app is pid 1;
// otherFrom, when set, is where another app's window begins, in points.
type fakeMac struct {
	macSystem
	scale  float64
	wheels [][4]float64
	press  []float64

	otherFrom float64
	clicks    [][3]float64
	moves     [][2]float64
	drags     [][4]float64
}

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

func (f *fakeMac) Scale() float64 { return f.scale }
func (f *fakeMac) Wheel(x, y, dx, dy float64, _ time.Duration) error {
	f.wheels = append(f.wheels, [4]float64{x, y, dx, dy})
	return nil
}
func (f *fakeMac) Press(x, y float64, _ time.Duration) error {
	f.press = append(f.press, x, y)
	return nil
}
func (f *fakeMac) Tree(int32) (*uitree.AXElement, error) { return nil, nil }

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
