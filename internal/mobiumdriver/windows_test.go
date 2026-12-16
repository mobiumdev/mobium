package mobiumdriver

import (
	"context"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// fakeWin is a desktop with one app in front and another's window over part
// of it, and a field that keeps what is typed, or not.
type fakeWin struct {
	winSystem
	vm      bool
	clicks  int
	typed   string
	deaf    bool
	elevate bool
}

func (f *fakeWin) InVM() (bool, error)            { return f.vm, nil }
func (f *fakeWin) Desktop() error                 { return nil }
func (f *fakeWin) Front() (uint32, string, error) { return 7, "store.exe", nil }
func (f *fakeWin) WindowAt(x, _ int) (uint32, string, error) {
	if x > 500 {
		return 8, "other.exe", nil
	}
	return 7, "store.exe", nil
}
func (f *fakeWin) MayDrive(uint32) error {
	if f.elevate {
		return mobiumerr.New(mobiumerr.NotPermitted, "elevated")
	}
	return nil
}
func (f *fakeWin) Click(int, int) error          { f.clicks++; return nil }
func (f *fakeWin) Focus(uint32, uiaTarget) error { return nil }
func (f *fakeWin) Key(uint16, []uint16) error    { return nil }
func (f *fakeWin) Text(s string) error           { f.typed = s; return nil }
func (f *fakeWin) Value(uint32, uiaTarget) (string, error) {
	if f.deaf {
		return "", nil
	}
	return f.typed, nil
}

func TestWindowsRefusesARealComputer(t *testing.T) {
	t.Setenv(HostOptIn, "")
	if err := (&Windows{sys: &fakeWin{}}).Start(context.Background(), nil); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("on a computer that is not a virtual machine: err = %v, want not_permitted", err)
	}
	if err := (&Windows{sys: &fakeWin{vm: true}}).Start(context.Background(), nil); err != nil {
		t.Errorf("in a virtual machine: %v", err)
	}
	t.Setenv(HostOptIn, "1")
	if err := (&Windows{sys: &fakeWin{}}).Start(context.Background(), nil); err != nil {
		t.Errorf("with %s=1: %v", HostOptIn, err)
	}
}

func TestWindowsRefusesAClickThatWouldMiss(t *testing.T) {
	f := &fakeWin{}
	w := &Windows{sys: f}
	if err := w.Tap(context.Background(), 600, 10); mobiumerr.CodeOf(err) != mobiumerr.ElementNotReachable {
		t.Errorf("over another app's window: err = %v, want element_not_reachable", err)
	}
	f.elevate = true
	if err := w.Tap(context.Background(), 10, 10); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("on an administrator's window: err = %v, want not_permitted", err)
	}
	if f.clicks != 0 {
		t.Fatalf("%d clicks were sent by refused taps", f.clicks)
	}
	f.elevate = false
	if err := w.Tap(context.Background(), 10, 10); err != nil || f.clicks != 1 {
		t.Errorf("on the app: err = %v, %d clicks, want one", err, f.clicks)
	}
}

func TestWindowsTypingIsReadBack(t *testing.T) {
	field := &uitree.Node{Class: "UIAEdit", Package: "store.exe", Bounds: uitree.Rect{X2: 10, Y2: 10}}
	if err := (&Windows{sys: &fakeWin{}}).SetText(context.Background(), field, "mug"); err != nil {
		t.Errorf("a field that took the text: %v", err)
	}
	if err := (&Windows{sys: &fakeWin{deaf: true}}).SetText(context.Background(), field, "mug"); mobiumerr.CodeOf(err) != mobiumerr.NotConfirmed {
		t.Errorf("a field that did not: err = %v, want not_confirmed", err)
	}
}

func TestWinKey(t *testing.T) {
	k, _ := ParseKeys("ctrl+shift+r")
	if code, mods, err := winKey(k); err != nil || code != 'R' || len(mods) != 2 || mods[0] != 0x10 || mods[1] != vkControl {
		t.Errorf("ctrl+shift+r = %#x %#x %v", code, mods, err)
	}
	if got := winAppName(`C:\Apps\Store`); got != "Store.exe" {
		t.Errorf("winAppName = %q", got)
	}
}
