package mobiumdriver

import (
	"context"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/uitree"
)

// fakeMac records the wheel and press calls the driver makes.
type fakeMac struct {
	macSystem
	scale  float64
	wheels [][4]float64
	press  []float64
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
