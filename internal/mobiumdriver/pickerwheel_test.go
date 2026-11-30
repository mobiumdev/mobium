package mobiumdriver

import (
	"context"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

func wheelDriver(f *fakeServer) *WDA {
	c := newW3CClient(5 * time.Second)
	c.setBase(f.URL)
	c.sessionID = "S1"
	return &WDA{w3c: c, scale: 1}
}

// TestPickerWheelIsReadBack: the wheel is sent the value and its value read
// back; WebDriverAgent answers success for a value the wheel lacks, so the
// read back is what refuses it, and a near miss in case names the exact one
// (CHALLENGES 423).
func TestPickerWheelIsReadBack(t *testing.T) {
	wheel := &uitree.Node{Class: "XCUIElementTypePickerWheel", Text: "May"}

	f := newFakeServer(t)
	f.typed = "May"
	if err := wheelDriver(f).SetPickerWheel(context.Background(), wheel, "March"); err != nil {
		t.Errorf("a wheel that turned: %v", err)
	}

	f = newFakeServer(t)
	f.typed, f.stuck = "March", true
	err := wheelDriver(f).SetPickerWheel(context.Background(), wheel, "Smarch")
	if mobiumerr.CodeOf(err) != mobiumerr.NotConfirmed {
		t.Fatalf("a wheel left where it was: %v", err)
	}
	err = wheelDriver(f).SetPickerWheel(context.Background(), wheel, "march")
	if e, ok := mobiumerr.As(err); !ok || e.Remedy != `app_fill with "March"` {
		t.Errorf("a near miss in case: %v", err)
	}
}
