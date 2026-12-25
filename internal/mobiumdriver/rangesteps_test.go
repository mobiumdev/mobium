package mobiumdriver

import (
	"fmt"
	"math"
	"testing"
)

// nearest is how far a slider's thumb must be from x at least: on one with
// steps, the distance to the nearer of the two around it.
func (f *fakeRange) nearest(x int) int {
	if f.steps == 0 {
		return 0
	}
	lo, hi := f.track.X1+f.inset, f.track.X2-f.inset
	w := float64(hi-lo) / float64(f.steps)
	k := math.Floor(float64(x-lo) / w)
	a, b := lo+int(math.Round(k*w)), lo+int(math.Round((k+1)*w))
	return min(abs(x-a), abs(x-b))
}

// startFills fills the start thumb of the slider make builds to every nth
// hundredth, and counts the fills, the ones refused, and the ones accepted on
// any place but the nearest there is.
func startFills(t *testing.T, name string, nth int, build func() *fakeRange) (fills, refused, drags int) {
	t.Helper()
	for i := 1; i < 100; i += nth {
		f := build()
		position := float64(i) / 100
		fills++
		err := f.fill("Range start", position)
		drags = max(drags, f.drags)
		if err != nil {
			refused++
			continue
		}
		x := sliderAlong(f.track, f.inset, position)
		if off := abs(f.start - x); off > max(f.nearest(x)+1, f.track.Width()/200) {
			t.Errorf("%s, to %g: accepted %d pixels off, the nearest is %d", name, position, off, f.nearest(x))
		}
	}
	t.Logf("%s: %d fills, %d refused, at most %d drags", name, fills, refused, drags)
	return fills, refused, drags
}

func rangeOf(t *testing.T, gain float64, steps, slop int) *fakeRange {
	f := newFakeRange(t, gain, 0, 1)
	f.steps, f.trueSlop, f.maxGain = steps, slop, 1
	return f
}

// TestASteppedThumbTakesTheNearerStep: a position between two steps was
// refused, 40 of 101 on a slider of 60 (CHALLENGES 524).
func TestASteppedThumbTakesTheNearerStep(t *testing.T) {
	for _, steps := range []int{10, 20, 60, 90} {
		for _, slop := range []int{0, 4, 28} {
			name := fmt.Sprintf("%d steps, slop %d", steps, slop)
			fills, refused, _ := startFills(t, name, 3, func() *fakeRange { return rangeOf(t, 1, steps, slop) })
			// With the slop not the one assumed, a few run out of drags.
			if refused > 0 && slop == 0 || refused*20 > fills {
				t.Errorf("%s: %d of %d refused", name, refused, fills)
			}
		}
	}
}

// TestASmoothThumbIsNeverTakenForStepped: whatever a drag's gain and slop, a
// slider without steps lands on the position or is refused.
func TestASmoothThumbIsNeverTakenForStepped(t *testing.T) {
	for _, gain := range []float64{0.5, 0.9, 1, 1.1, 1.5} {
		for _, slop := range []int{0, -20, 4, 40, 80} {
			startFills(t, fmt.Sprintf("gain %g, slop %d", gain, slop), 7, func() *fakeRange { return rangeOf(t, gain, 0, slop) })
		}
	}
}

// TestAThumbThatJumpsToTheFingerIsNotStepped: past a threshold some sliders put
// the thumb at the finger. One drag leaves it, one a pixel longer carries it the
// whole threshold, and that was taken for a step.
func TestAThumbThatJumpsToTheFingerIsNotStepped(t *testing.T) {
	for _, steps := range []int{0, 10, 60} {
		for _, assumed := range []int{0, fakeSlop} {
			for _, threshold := range []int{8, 21, 30} {
				startFills(t, fmt.Sprintf("%d steps, threshold %d, slop %d", steps, threshold, assumed), 3, func() *fakeRange {
					f := rangeOf(t, 1, steps, threshold)
					f.slop, f.jumps = assumed, true
					return f
				})
			}
		}
	}
}

// TestAThumbTheAppHoldsIsNotOnTheNearerStep: an app may cap a thumb, or keep a
// gap between the two. It stays put for a longer drag, as one on a step does,
// and was reported as filled hundreds of pixels short.
func TestAThumbTheAppHoldsIsNotOnTheNearerStep(t *testing.T) {
	for _, steps := range []int{0, 10, 60} {
		for name, hold := range map[string]func(*fakeRange){
			"capped at half": func(f *fakeRange) { f.cap = 540 },
			"a gap of 200":   func(f *fakeRange) { f.gap = 200 },
		} {
			_, refused, _ := startFills(t, fmt.Sprintf("%d steps, %s", steps, name), 5, func() *fakeRange {
				f := rangeOf(t, 1, steps, 0)
				hold(f)
				return f
			})
			if refused == 0 {
				t.Errorf("%d steps, %s: nothing refused", steps, name)
			}
		}
	}
}

// TestALostDragIsNotAStep: a drag the device drops leaves the thumb where it
// was too.
func TestALostDragIsNotAStep(t *testing.T) {
	for _, steps := range []int{0, 10, 60} {
		for lost := 1; lost <= 4; lost++ {
			startFills(t, fmt.Sprintf("%d steps, drag %d lost", steps, lost), 5, func() *fakeRange {
				f := rangeOf(t, 1, steps, 0)
				f.lost = func(drag int) bool { return drag == lost }
				return f
			})
		}
	}
}

// Where a drag is known to magnify, as on Horizon OS, a jump says nothing.
func TestStepsAreNotLookedForWhereADragMagnifies(t *testing.T) {
	f := rangeOf(t, 1, 10, 0)
	f.maxGain = 3
	if err := f.fill("Range start", 0.24); err == nil {
		t.Error("between two steps, accepted")
	}
}

// Two drags that end on one place say what is between it and the start only if
// they differ by more than half the way.
func TestNeighborsTakesTwoDragsFarEnoughApart(t *testing.T) {
	to := func(finger, thumb int, held bool) thumbRun { return thumbRun{100, 100 + finger, 100 + thumb, held} }
	for name, c := range map[string]struct {
		runs []thumbRun
		want bool
	}{
		"far apart":             {[]thumbRun{to(60, 40, false), to(85, 40, false)}, true},
		"half the way":          {[]thumbRun{to(60, 40, false), to(80, 40, false)}, false},
		"one drag":              {[]thumbRun{to(60, 40, false)}, false},
		"one stayed":            {[]thumbRun{to(30, 0, false), to(60, 40, false)}, false},
		"further for the more":  {[]thumbRun{to(60, 38, false), to(85, 63, false)}, false},
		"held by the track end": {[]thumbRun{to(60, 40, true), to(200, 40, true)}, false},
	} {
		if got := neighbors(c.runs, 40); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
