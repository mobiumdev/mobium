package agent

import (
	"context"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// A phone has no keyboard Mobium presses and no secondary click: both are
// refused, with a remedy that works there, and nothing is touched.
func TestKeysAndRightClickAreRefusedOnAPhone(t *testing.T) {
	h, s, f := withFake(t, screen(t, "Sign In"))
	ctx := context.Background()

	_, err := h.pressOn(ctx, s, map[string]interface{}{"keys": "cmd+shift+r"})
	if mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Fatalf("keys on a phone: err = %v, want unsupported", err)
	}
	if e, _ := mobiumerr.As(err); e.Remedy == "" {
		t.Error("the refusal of keys names no remedy")
	}

	_, err = tap(h, s, map[string]interface{}{"target": "text=Sign In", "button": "right"})
	if mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Fatalf("a right-click on a phone: err = %v, want unsupported", err)
	}
	if len(f.tapped) != 0 {
		t.Errorf("a refused right-click touched %v", f.tapped)
	}

	_, err = tap(h, s, map[string]interface{}{"target": "text=Sign In", "button": "middle"})
	if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("button middle: err = %v, want invalid_argument", err)
	}
	_, err = h.pressOn(ctx, s, map[string]interface{}{"keys": "hyper+q"})
	if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("keys hyper+q: err = %v, want invalid_argument", err)
	}
	_, err = h.pressOn(ctx, s, map[string]interface{}{"keys": "escape", "button": "back"})
	if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("keys and button together: err = %v, want invalid_argument", err)
	}
}

func TestPressIsKeys(t *testing.T) {
	for in, want := range map[string]bool{
		"back": false, "home": false, "dpad-up": false, "escape": true, "cmd+shift+r": true,
		"cmd+home": true, "nonsense": false,
	} {
		if got := PressIsKeys(in); got != want {
			t.Errorf("PressIsKeys(%q) = %v, want %v", in, got, want)
		}
	}
}
