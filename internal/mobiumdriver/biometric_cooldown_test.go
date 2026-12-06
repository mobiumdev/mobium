package mobiumdriver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
)

// coolingSensor is the emulator's sensor after a failure: locked out for a
// few reads of its state, during which a touch counts as a lockout and not
// as the finger it was.
type coolingSensor struct {
	*fakeSensor
	cool      int
	permanent bool
}

func (c *coolingSensor) Fingerprints(ctx context.Context) (device.Fingerprints, error) {
	if c.cool > 0 {
		c.cool--
		c.counts.LockedOut = c.cool > 0 || c.permanent
	}
	return c.fakeSensor.Fingerprints(ctx)
}

func (c *coolingSensor) FingerTouch(ctx context.Context, finger int) error {
	c.touched = append(c.touched, finger)
	switch {
	case c.counts.LockedOut:
		c.counts.Lockouts++
		if c.permanent {
			c.counts.PermanentLockouts++
		}
	case finger == enrolledFinger:
		c.counts.Accepted++
	default:
		c.counts.Rejected++
		c.cool, c.counts.LockedOut = 6, true
	}
	return nil
}

// A stranger, then the enrolled finger a second later: on the Android 17
// emulator the match fell in the cooldown after the failure, and was
// answered locked out, which Mobium put down to failures carried over. It
// is waited out and presented again. CHALLENGES 445.
func TestAMatchInTheCooldownIsWaitedOut(t *testing.T) {
	quickSettle(t)
	s := &coolingSensor{fakeSensor: &fakeSensor{emulator: true}}
	s.counts.Enrolled = 1
	ctx := context.Background()
	state := BiometricState{Kind: device.BiometricFinger, Enrolled: true}
	got, err := presentFingerprint(ctx, s, state, s.counts, false)
	if err != nil || got.Outcome != BioNotRecognized {
		t.Fatalf("the stranger: %+v, %v", got, err)
	}
	got, err = presentFingerprint(ctx, s, state, s.counts, true)
	if err != nil || got.Outcome != BioAccepted || !strings.Contains(got.Note, "cooling down") {
		t.Fatalf("the match in the cooldown: %+v, %v", got, err)
	}
	if len(s.touched) != 3 {
		t.Errorf("touches %v, want the stranger, the match, and the match again", s.touched)
	}
}

// A permanent lockout is not waited for: only the screen lock ends it.
func TestAPermanentLockoutIsSaid(t *testing.T) {
	quickSettle(t)
	was := cooldownWait
	cooldownWait = 300 * time.Millisecond
	t.Cleanup(func() { cooldownWait = was })
	s := &coolingSensor{fakeSensor: &fakeSensor{emulator: true}, permanent: true}
	s.counts.Enrolled, s.counts.LockedOut = 1, true
	got, err := presentFingerprint(context.Background(), s, BiometricState{Kind: device.BiometricFinger, Enrolled: true}, s.counts, true)
	if err != nil || got.Outcome != BioLockedOut || len(s.touched) != 1 {
		t.Errorf("permanent: %+v, %v, touches %v", got, err, s.touched)
	}
}

// A touch the sensor took and the prompt did not answer is not a touch
// nobody asked for: on the Android 17 emulator a stranger inside the
// cooldown after a failure moved only the acquired count, and the prompt
// went over to the PIN; Mobium said nothing was asking. CHALLENGES 446.
func TestATouchTakenButUnansweredNamesThePIN(t *testing.T) {
	quickSettle(t)
	s := &fakeSensor{emulator: true, answer: func(_ int, c *device.Fingerprints) { c.Acquired++ }}
	s.counts.Enrolled = 1
	_, err := presentFingerprint(context.Background(), s, BiometricState{Kind: device.BiometricFinger, Enrolled: true}, s.counts, false)
	if err == nil || !strings.Contains(err.Error(), "device's PIN") || strings.Contains(err.Error(), "nothing was asking") {
		t.Fatalf("taken, unanswered: %v", err)
	}
	quiet := &fakeSensor{emulator: true}
	quiet.counts.Enrolled = 1
	if _, err := presentFingerprint(context.Background(), quiet, BiometricState{Kind: device.BiometricFinger, Enrolled: true}, quiet.counts, false); err == nil || !strings.Contains(err.Error(), "nothing was asking") {
		t.Errorf("nothing took it: %v", err)
	}
}

// A stranger answered locked out is reported locked out, touched once: the
// lockout is what a check of the lockout is after, and by the cooldown's end
// the prompt has gone (CHALLENGES 468).
func TestAStrangersLockoutIsReported(t *testing.T) {
	quickSettle(t)
	s := &coolingSensor{fakeSensor: &fakeSensor{emulator: true}}
	s.counts.Enrolled = 1
	ctx := context.Background()
	state := BiometricState{Kind: device.BiometricFinger, Enrolled: true}
	if _, err := presentFingerprint(ctx, s, state, s.counts, false); err != nil {
		t.Fatal(err)
	}
	got, err := presentFingerprint(ctx, s, state, s.counts, false)
	if err != nil || got.Outcome != BioLockedOut {
		t.Fatalf("the second stranger: %+v, %v", got, err)
	}
	if len(s.touched) != 2 {
		t.Errorf("touches %v, want one per stranger", s.touched)
	}
}
