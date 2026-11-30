package agent

import (
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
	"github.com/mobiumdev/mobium/internal/webview"
)

// TestWebPointPlacesAndRefuses: a web touch point is placed from the
// visible area the page's check reported, after its own scroll, not the one
// the frame was built with; a point under the iOS keyboard, or outside the
// WebView, is refused and not touched (CHALLENGES 429, 433).
func TestWebPointPlacesAndRefuses(t *testing.T) {
	host := uitree.Rect{X1: 0, Y1: 0, X2: 1080, Y2: 2400}
	// Chrome on the Android 17 emulator, scale 2, panned 182 CSS px: the
	// frame was built before the check's scroll moved the pan to 150.
	frame := &webview.Frame{Scale: 1080.0 / 205.7, Host: host, OffsetX: 182}
	x, _, err := webPoint(frame, &webview.Actionability{PX: 252, PY: 165, OX: 150, View: true}, "@e2")
	if err != nil || x < 530 || x > 550 {
		t.Errorf("the point is at x %d (%v), want about 540, from the pan the check reported", x, err)
	}

	off := &webview.Actionability{PX: 600, PY: 165, View: true}
	if _, _, err := webPoint(frame, off, "@e3"); mobiumerr.CodeOf(err) != mobiumerr.ElementNotReachable {
		t.Errorf("a point outside the WebView: %v", err)
	}

	under := &webview.Frame{Scale: 3, Host: uitree.Rect{X1: 0, Y1: 0, X2: 1320, Y2: 2868},
		Covered: uitree.Rect{X1: 0, Y1: 1950, X2: 1320, Y2: 2868}}
	_, _, err = webPoint(under, &webview.Actionability{PX: 220, PY: 820, View: true}, "testid=fCheck")
	if mobiumerr.CodeOf(err) != mobiumerr.ElementNotReachable {
		t.Errorf("a point under the keyboard: %v", err)
	}
	if e, ok := mobiumerr.As(err); !ok || e.Remedy == "" {
		t.Errorf("the keyboard refusal names no remedy: %v", err)
	}
}
