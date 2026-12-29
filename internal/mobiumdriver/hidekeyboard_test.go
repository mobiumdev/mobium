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
}

func (k *arrivingKeyboard) KeyboardShown(context.Context) (bool, error) { return !k.hidden, nil }

func (k *arrivingKeyboard) KeyboardRegions(context.Context) ([][4]int, error) {
	if k.looks++; k.looks < k.arrives {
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
