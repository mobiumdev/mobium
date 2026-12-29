package mobiumdriver

import (
	"context"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// arrivingKeyboard is shown from the start, and on the screen from the
// arrives-th look. Back before that reaches the app.
type arrivingKeyboard struct {
	arrives, looks int
	backs          int
	hidden         bool
	appsBack       bool
	goesAt         int            // the look at which it goes by itself, if any
	declines       func(int) bool // whether it says so at a look
}

func (k *arrivingKeyboard) KeyboardDeclined(context.Context) (bool, error) {
	return k.declines != nil && k.declines(k.looks), nil
}

func (k *arrivingKeyboard) KeyboardShown(context.Context) (bool, error) { return !k.hidden, nil }

func (k *arrivingKeyboard) KeyboardRegions(context.Context) ([][4]int, error) {
	if k.looks++; k.goesAt > 0 && k.looks >= k.goesAt {
		k.hidden = true
	}
	if k.looks < k.arrives {
		return nil, nil
	}
	return [][4]int{{0, 1500, 1080, 2400}}, nil
}

func (k *arrivingKeyboard) PressKey(context.Context, string) error {
	k.backs++
	k.appsBack = k.looks < k.arrives
	k.hidden = true
	return nil
}

func TestBackWaitsForTheKeyboardToBeOnTheScreen(t *testing.T) {
	k := &arrivingKeyboard{arrives: 3}
	if err := androidHideKeyboard(context.Background(), k); err != nil || k.backs != 1 || k.appsBack {
		t.Errorf("err = %v, backs = %d, the app got it = %v; want one, for the keyboard", err, k.backs, k.appsBack)
	}
}

func TestBackIsNotPressedForAKeyboardThatNeverComes(t *testing.T) {
	was := keyboardOnScreenWait
	keyboardOnScreenWait = 100 * time.Millisecond
	defer func() { keyboardOnScreenWait = was }()
	k := &arrivingKeyboard{arrives: 1000}
	if err := androidHideKeyboard(context.Background(), k); mobiumerr.CodeOf(err) != mobiumerr.NotConfirmed || k.backs != 0 {
		t.Errorf("err = %v, backs = %d; want not_confirmed and none", err, k.backs)
	}
}

func TestAKeyboardThatGoesByItselfNeedsNoBack(t *testing.T) {
	was := keyboardOnScreenWait
	keyboardOnScreenWait = 100 * time.Millisecond
	defer func() { keyboardOnScreenWait = was }()
	k := &arrivingKeyboard{arrives: 1000, goesAt: 1}
	if err := androidHideKeyboard(context.Background(), k); err != nil || k.backs != 0 {
		t.Errorf("err = %v, backs = %d; want neither", err, k.backs)
	}
}

// A keyboard with no keys is called shown for good. One still arriving may
// say it is not showing for a moment, and is waited for (CHALLENGES 553).
func TestAKeyboardThatKeepsDecliningIsNotWaitedFor(t *testing.T) {
	was := keyboardDeclinedFor
	keyboardDeclinedFor = 200 * time.Millisecond
	defer func() { keyboardDeclinedFor = was }()
	always := func(int) bool { return true }
	k := &arrivingKeyboard{arrives: 1000, declines: always}
	if err := androidHideKeyboard(context.Background(), k); err != ErrNoKeyboard || k.backs != 0 {
		t.Errorf("keeps declining: err = %v, backs = %d; want ErrNoKeyboard and none", err, k.backs)
	}
	// On and off, never for long enough: longer in all than the limit.
	k = &arrivingKeyboard{arrives: 12, declines: func(look int) bool { return look%3 != 0 }}
	if err := androidHideKeyboard(context.Background(), k); err != nil || k.backs != 1 || k.appsBack {
		t.Errorf("arriving: err = %v, backs = %d, the app got it = %v; want one, for the keyboard", err, k.backs, k.appsBack)
	}
}
