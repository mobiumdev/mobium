package mobiumdriver

import (
	"testing"
	"time"
)

func TestWDAHoldsADragByMovingInPlace(t *testing.T) {
	// WebDriverAgent shortens a pause straight after pointerDown to about
	// 180ms; a move to the same point lasting the hold arrives in full.
	chain := wdaDragActions(100, 200, 100, 600, 1500*time.Millisecond, 400*time.Millisecond)
	third := chain[2]
	if third["type"] != "pointerMove" || third["x"] != 100 || third["y"] != 200 || third["duration"] != int64(1500) {
		t.Errorf("the opening hold is %v, want a 1500ms move to where the finger already is", third)
	}
	// Android's chain keeps its pause, which arrives in full there.
	if got := dragHoldActions(100, 200, 100, 600, 1500*time.Millisecond, 400*time.Millisecond)[2]["type"]; got != "pause" {
		t.Errorf("Android's opening hold is a %v, want the pause it measured as 1522ms", got)
	}
}

// serverTimes is the travel and the closing hold the UiAutomator2 server
// delivers when each move takes `each` ms: it rounds durations up to its 20ms
// tick, injects a move a tick, waits for every move, and lifts by the clock.
func serverTimes(chain []map[string]interface{}, each int64) (travel, hold int64) {
	var clock, now, first, last int64
	for i, a := range chain {
		d, _ := a["duration"].(int64)
		d = (d + 19) / 20 * 20
		if a["type"] == "pointerMove" && i > 0 {
			for t := clock; t < clock+d; t += 20 {
				last = max(now, t)
				now = last + each
				if first == 0 {
					first = last
				}
			}
		}
		clock += d
	}
	return last - first, max(now, clock) - last
}

func TestSlowMovesDoNotEatTheClosingHold(t *testing.T) {
	ms := time.Millisecond
	// The model against what was measured before the fix, at 33ms a move: one
	// interpolated travel of 800ms left about 180ms of 700.
	old := []map[string]interface{}{
		{"type": "pointerMove", "duration": 0}, {"type": "pointerDown"},
		{"type": "pause", "duration": int64(700)}, {"type": "pointerMove", "duration": int64(800)},
		{"type": "pause", "duration": int64(700)}, {"type": "pointerUp"},
	}
	if _, got := serverTimes(old, 33); got < 150 || got > 250 {
		t.Fatalf("the model gives the old chain %dms, but a device gave about 180", got)
	}
	for _, move := range []int64{100, 300, 400, 500, 700, 750, 800, 1600, 5000} {
		for _, each := range []int64{1, 16, 33} {
			travel, hold := serverTimes(dragHoldActions(100, 200, 100, 600, 700*ms, time.Duration(move)*ms), each)
			if hold < 700 || hold > 740 {
				t.Errorf("a %dms travel at %dms a move holds %dms at the end, want 700", move, each, hold)
			}
			// One step is spent before the first move lands.
			if want := max(move, 200); travel < want-60 || travel > want+20 {
				t.Errorf("a travel of %dms at %dms a move takes %dms", move, each, travel)
			}
		}
	}
}
