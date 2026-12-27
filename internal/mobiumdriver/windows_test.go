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
	clicks  int
	typed   string
	deaf    bool
	elevate bool
	// The pointer; a hand moves it once handAt moves were made.
	x, y, moves, handAt int
	down                bool
	letGo               [][2]int
}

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
func (f *fakeWin) Click(_, _, count int) error { f.clicks += count; return nil }
func (f *fakeWin) Move(x, y int) error         { f.x, f.y = x, y; f.moves++; return nil }
func (f *fakeWin) Pointer() (int, int, error) {
	if f.handAt > 0 && f.moves >= f.handAt {
		return f.x + 200, f.y, nil
	}
	return f.x, f.y, nil
}
func (f *fakeWin) LeftButton(down bool) error {
	f.down = down
	if !down {
		f.letGo = append(f.letGo, [2]int{f.x, f.y})
	}
	return nil
}
func (f *fakeWin) Focus(uint32, uiaTarget) error { return nil }
func (f *fakeWin) Key(uint16, []uint16) error    { return nil }
func (f *fakeWin) Text(s string) error           { f.typed = s; return nil }
func (f *fakeWin) Value(uint32, uiaTarget) (string, error) {
	if f.deaf {
		return "", nil
	}
	return f.typed, nil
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

func TestWindowsDragAndHover(t *testing.T) {
	ctx := context.Background()
	f := &fakeWin{}
	w := &Windows{sys: f}
	if err := w.Drag(ctx, 10, 10, 200, 10, 0, 0); err != nil || f.down || len(f.letGo) != 1 || f.letGo[0] != [2]int{200, 10} {
		t.Errorf("a drag: err = %v, let go at %v, button down %v; want one drop at 200,10", err, f.letGo, f.down)
	}
	if err := w.DoubleTap(ctx, 10, 10); err != nil || f.clicks != 2 {
		t.Errorf("a double click: err = %v, %d clicks, want 2", err, f.clicks)
	}
	if err := w.Hover(ctx, 50, 10); err != nil || f.x != 50 {
		t.Errorf("a hover: err = %v, pointer at %d, want 50", err, f.x)
	}

	f = &fakeWin{handAt: 5}
	w = &Windows{sys: f}
	err := w.Drag(ctx, 10, 10, 200, 10, 0, 0)
	if mobiumerr.CodeOf(err) != mobiumerr.ElementNotReachable || f.down || len(f.letGo) != 1 || f.letGo[0] != [2]int{10, 10} {
		t.Errorf("a drag a hand took: err = %v, let go at %v, button down %v; want a refusal, let go at 10,10", err, f.letGo, f.down)
	}

	f = &fakeWin{}
	w = &Windows{sys: f}
	for name, err := range map[string]error{
		"a drag onto":       w.Drag(ctx, 10, 10, 600, 10, 0, 0),
		"a drag from":       w.Drag(ctx, 600, 10, 10, 10, 0, 0),
		"a hover over":      w.Hover(ctx, 600, 10),
		"a double click on": w.DoubleTap(ctx, 600, 10),
	} {
		if mobiumerr.CodeOf(err) != mobiumerr.ElementNotReachable {
			t.Errorf("%s another app's window: err = %v, want element_not_reachable", name, err)
		}
	}
	if f.moves != 0 || f.clicks != 0 || len(f.letGo) != 0 {
		t.Errorf("refused actions still reached the mouse: %d moves, %d clicks, let go at %v", f.moves, f.clicks, f.letGo)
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
	w := &Windows{sys: &fakeWin{}}
	if got := w.AppName("STORE"); got != "store.exe" {
		t.Errorf("AppName(STORE) = %q with store.exe in front", got)
	}
	if got := w.AppName("Other.exe"); got != "Other.exe" {
		t.Errorf("AppName(Other.exe) = %q with store.exe in front", got)
	}
}

// Every desktop driver says where its picture is.
var _ WindowShooter = (*Windows)(nil)
