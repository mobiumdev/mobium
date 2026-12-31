package mobiumdriver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// Biometric actions.
const (
	BioStatus   = "status"
	BioEnroll   = "enroll"
	BioUnenroll = "unenroll"
	// BioReset gives an emulator's sensor a fresh start: its driver keeps a
	// count of failed touches, and lengthens the cooldown after each, until
	// it restarts (CHALLENGES 445).
	BioReset   = "reset"
	BioMatch   = "match"
	BioNoMatch = "nomatch"
	// BioCancel answers an app's gray-box sign-in as a person pressing
	// Cancel would. Only the gray box takes it: on a virtual device, the
	// prompt's own Cancel button is the way.
	BioCancel = "cancel"
)

// Biometric outcomes: what the device did with a face or finger, read back
// rather than assumed.
const (
	BioAccepted      = "accepted"
	BioNotRecognized = "not recognized"
	BioLockedOut     = "locked out"
	// BioFailed is a prompt that closed after a face or finger that did not
	// match: it gave up, and the app was told the sign-in failed. Touch ID
	// does it on the third, measured on an iPhone SE simulator.
	BioFailed = "failed"
	// BioCanceled is a gray-box sign-in the test canceled.
	BioCanceled = "canceled"
)

// BiometricState is what a biometric action found, or left.
type BiometricState struct {
	// Kind is device.BiometricFace or device.BiometricFinger: the one this
	// device can be shown.
	Kind     string
	Enrolled bool
	// LockedOut says the sensor refuses every touch for now, after too many
	// that did not match. Android reports it; a simulator has no such state.
	LockedOut bool
	// Outcome is set by match and nomatch: accepted, not recognized, or
	// locked out.
	Outcome string
	// Note says anything done on the way the caller should know of, such as
	// a PIN set so that a fingerprint could be enrolled.
	Note string
}

// Biometrics is implemented by backends that can enroll a face or finger on
// a virtual device and present one to it.
type Biometrics interface {
	Biometric(ctx context.Context, action string) (BiometricState, error)
}

// ErrRealPhoneBiometric is the cause of a real phone's refusal, so a caller
// can tell it from a virtual device that has no sensor.
var ErrRealPhoneBiometric = mobiumerr.New(mobiumerr.Unsupported, "a real phone's biometrics are its owner's")

// GrayBoxBiometricRemedy is the way a real phone's sign-in can be tested.
const GrayBoxBiometricRemedy = "an app linking Mobium's gray-box library can be answered on a phone: it signs " +
	"in with GrayBox.authenticate, in a test build made with MOBIUM_GRAYBOX_BIOMETRICS=1, launched with gray_box"

// A real phone refuses every action, status included: whether a person has
// enrolled a finger is theirs, and nothing presented from outside could use
// the answer. An app's gray box can be answered instead; the caller tries
// that first, and names it in the refusal where it would work.
func phoneBiometricRefusal(what string) error {
	return mobiumerr.Wrap(mobiumerr.Unsupported, ErrRealPhoneBiometric, "nothing outside a real phone can "+
		"present a finger or a face to it, and its enrollment is its owner's — biometrics are for an emulator "+
		"or a simulator; on %s, sign in with the real sensor by hand, or run the flow on a virtual device", what)
}

// Biometric enrolls, reads or presents a fingerprint on an emulator.
func (a *Android) Biometric(ctx context.Context, action string) (BiometricState, error) {
	return androidBiometric(ctx, a, a.adb, action)
}

// Biometric enrolls, reads or presents a fingerprint on an emulator.
func (u *UIA2) Biometric(ctx context.Context, action string) (BiometricState, error) {
	return androidBiometric(ctx, u, u.adb, action)
}

// fingerprintADB is the part of adb biometrics need, so the logic can be
// tested without a device.
type fingerprintADB interface {
	IsEmulator(context.Context) bool
	Fingerprints(context.Context) (device.Fingerprints, error)
	FingerTouch(ctx context.Context, finger int) error
	ScreenLock(context.Context) (string, error)
	SetMobiumPIN(context.Context) error
	ClearMobiumPIN(context.Context) error
	Shell(ctx context.Context, rest ...string) ([]byte, error)
	LaunchApp(ctx context.Context, pkg string) error
	BiometricPromptUp(context.Context) (bool, error)
	RestartFingerprintHAL(context.Context) error
	ScreenLocked(context.Context) (bool, error)
}

// The emulator's console takes a finger by number. Enrolling uses
// enrolledFinger, so it is the one that matches; strangerFinger is never
// enrolled here, so the sensor does not know it.
const (
	enrolledFinger = 1
	strangerFinger = 9
)

// fingerSettle is how long a device is given to answer a face or finger:
// on the Pixel 7 AVD the fingerprint counters had moved within 300ms. A
// variable so the tests need not wait it out.
var fingerSettle = 3 * time.Second

func androidBiometric(ctx context.Context, d Driver, adb fingerprintADB, action string) (BiometricState, error) {
	if !adb.IsEmulator(ctx) {
		return BiometricState{}, phoneBiometricRefusal("an Android phone")
	}
	before, err := adb.Fingerprints(ctx)
	if err != nil {
		return BiometricState{}, err
	}
	state := BiometricState{Kind: device.BiometricFinger, Enrolled: before.Enrolled > 0, LockedOut: before.LockedOut}
	switch action {
	case BioStatus:
		return state, nil
	case BioEnroll:
		if state.Enrolled {
			return state, nil
		}
		return enrollFingerprint(ctx, d, adb, before)
	case BioUnenroll:
		return unenrollFingerprint(ctx, adb, state)
	case BioReset:
		return resetFingerprint(ctx, adb, state)
	case BioMatch, BioNoMatch:
		lockedBefore, _ := adb.ScreenLocked(ctx)
		got, err := presentFingerprint(ctx, adb, state, before, action == BioMatch)
		if err == nil {
			got = whoTookIt(ctx, adb, got, lockedBefore)
		}
		// A finger nothing counted, with the PIN pad up, went to a prompt
		// that had given the fingerprint up (CHALLENGES 446).
		if err != nil && strings.Contains(err.Error(), "nothing was asking") && pinPadUp(ctx, d) {
			return got, onThePIN("the finger was presented to the device's PIN pad, which a biometric prompt went " +
				"over to")
		}
		return got, err
	}
	return state, mobiumerr.New(mobiumerr.InvalidArgument, "unknown biometric action %q", action)
}

// whoTookIt says when the lock screen, not an app, took a finger, and when a
// stranger locked the device: Android locks it on the fifth failure in a
// row, ending the app's sign-in, and the lock screen then takes the next
// finger (CHALLENGES 501).
func whoTookIt(ctx context.Context, adb fingerprintADB, got BiometricState, lockedBefore bool) BiometricState {
	lockedAfter, err := adb.ScreenLocked(ctx)
	if err != nil {
		return got
	}
	// The lock screen goes some time after it takes the finger: still up
	// when read at once on the Android 17 emulator, gone 3 s later.
	for deadline := time.Now().Add(unlockSettle); lockedBefore && lockedAfter && got.Outcome == BioAccepted &&
		time.Now().Before(deadline); {
		select {
		case <-ctx.Done():
			return got
		case <-time.After(250 * time.Millisecond):
		}
		if lockedAfter, err = adb.ScreenLocked(ctx); err != nil {
			return got
		}
	}
	note := ""
	switch {
	case lockedBefore && !lockedAfter:
		note = "the lock screen took it, and the device unlocked"
	case lockedBefore:
		note = "the lock screen took it"
	case lockedAfter && got.Outcome == BioNotRecognized:
		note = "and the device locked: Android locks it on the fifth failure in a row, which ended the app's " +
			"sign-in, and the lock screen takes the next finger"
	}
	if note != "" {
		if got.Note != "" {
			note = got.Note + "; " + note
		}
		got.Note = note
	}
	return got
}

// unlockSettle bounds the wait for the lock screen to go after it accepts a
// finger. A variable so the tests need not wait it out.
var unlockSettle = 3 * time.Second

// presentFingerprint touches the sensor with the enrolled finger or a
// stranger's, and reads the fingerprint service's counters to say what it
// made of it. A touch no prompt and no lock screen was listening for moves
// none of them, and is refused as such rather than reported as sent.
//
// After a failure the emulator's sensor cools down — half a second, then 3
// s from the third failure and 10 s from the fifth, by a count it never
// resets — and a touch in that time is answered locked out, which is not
// what the finger was. So a timed lockout is waited out and the finger
// presented again, as a person would, and the answer says so; a permanent
// one is reported as it is (CHALLENGES 445). Only for the enrolled finger.
func presentFingerprint(ctx context.Context, adb fingerprintADB, state BiometricState, before device.Fingerprints, match bool) (BiometricState, error) {
	if match && !state.Enrolled {
		return state, mobiumerr.New(mobiumerr.DeviceNotReady, "no fingerprint is enrolled on this emulator, so "+
			"none can match — enroll one first").WithRemedy("app_biometric with action \"enroll\"")
	}
	got, after, err := touchOnce(ctx, adb, state, before, match)
	// A stranger's lockout is what the stranger's touches were for, and is
	// reported; by the cooldown's end the prompt has gone (CHALLENGES 468).
	if err != nil || !match || got.Outcome != BioLockedOut || after.PermanentLockouts > before.PermanentLockouts {
		return got, err
	}
	started := time.Now()
	for {
		now, err := adb.Fingerprints(ctx)
		if err != nil {
			return got, err
		}
		if !now.LockedOut {
			again, _, err := touchOnce(ctx, adb, state, now, match)
			if err == nil && again.Outcome != BioLockedOut {
				again.Note = fmt.Sprintf("the sensor was cooling down after a failure; waited %.1f s and "+
					"presented the finger again", time.Since(started).Seconds())
			}
			return again, err
		}
		if time.Since(started) > cooldownWait {
			got.Note = "the sensor stayed locked out past its cooldown"
			return got, nil
		}
		select {
		case <-ctx.Done():
			return got, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// onThePIN is the refusal for a finger presented once the prompt has gone
// over to the device's PIN (CHALLENGES 446).
func onThePIN(what string) error {
	return mobiumerr.New(mobiumerr.DeviceNotReady, "%s: a touch inside the cooldown after a failure locks the "+
		"sensor out, and Android's prompt then goes over to the device's PIN, where no finger counts", what).
		WithRemedy("enter the PIN, or cancel and start the sign-in again; leave the cooldown after a failure — " +
			"up to 10 s on an emulator — before the next finger")
}

// pinPadUp says the screen shows Android's credential view, the PIN pad a
// biometric prompt goes over to: its ids, read on the Android 17 emulator.
func pinPadUp(ctx context.Context, d Driver) bool {
	if d == nil {
		return false
	}
	t, err := d.Snapshot(ctx)
	if err != nil {
		return false
	}
	found := false
	t.Walk(func(n *uitree.Node) bool {
		if strings.HasSuffix(n.TestID, ":id/cred_pin_pad") || strings.HasSuffix(n.TestID, ":id/compose_credential_view") ||
			n.TestID == "cred_pin_pad" {
			found = true
		}
		return !found
	})
	return found
}

// cooldownWait bounds the wait for a timed lockout to end: the emulator's
// longest is 10 s.
var cooldownWait = 12 * time.Second

// touchOnce is one touch and the service's answer to it, with the counters
// read after.
func touchOnce(ctx context.Context, adb fingerprintADB, state BiometricState, before device.Fingerprints, match bool) (BiometricState, device.Fingerprints, error) {
	finger := enrolledFinger
	if !match {
		finger = strangerFinger
	}
	silent := adb.FingerTouch(ctx, finger)
	if silent != nil && !errors.Is(silent, device.ErrConsoleSilent) {
		return state, before, silent
	}
	deadline := time.Now().Add(fingerSettle)
	for {
		after, err := adb.Fingerprints(ctx)
		if err != nil {
			return state, before, err
		}
		switch {
		case after.Lockouts > before.Lockouts:
			state.Outcome = BioLockedOut
		case after.Accepted > before.Accepted:
			state.Outcome = BioAccepted
		case after.Rejected > before.Rejected:
			state.Outcome = BioNotRecognized
		}
		if state.Outcome != "" {
			if match != (state.Outcome == BioAccepted) && state.Outcome != BioLockedOut {
				return state, after, mobiumerr.New(mobiumerr.NotConfirmed, "presented finger %d and the emulator "+
					"answered %s; enrolling here uses finger %d, so a finger enrolled by hand may differ",
					finger, state.Outcome, enrolledFinger)
			}
			return state, after, nil
		}
		if time.Now().After(deadline) && after.LockedOut {
			return state, after, mobiumerr.New(mobiumerr.DeviceNotReady, "the fingerprint sensor is locked out "+
				"after too many failed touches, and counts none until the lockout ends — seconds, or for good "+
				"until the screen lock is used").
				WithRemedy("wait for the lockout to end, or unlock with the screen lock")
		}
		if time.Now().After(deadline) && after.Acquired > before.Acquired {
			// The sensor took the touch and the prompt answered nothing: one
			// that fell in the cooldown after a failure locked the sensor out,
			// and Android's prompt went over to the device's PIN, where no
			// finger counts (CHALLENGES 446).
			return state, after, onThePIN("the sensor took the touch and the prompt counted it as neither a " +
				"match nor a failure")
		}
		if time.Now().After(deadline) {
			if silent != nil {
				return state, after, silent
			}
			return state, after, mobiumerr.New(mobiumerr.DeviceNotReady, "touched the sensor and nothing was asking "+
				"for a fingerprint — no prompt and no lock screen counted the touch; open the app's "+
				"fingerprint prompt first, and present the finger while it is up").
				WithRemedy("start the app's biometric sign-in, then app_biometric again")
		}
		select {
		case <-ctx.Done():
			return state, after, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// settingsPackage is the Settings app, which enrolling walks.
const settingsPackage = "com.android.settings"

// enrollBudget bounds the walk through Settings. It took about 15 seconds on
// the Pixel 7 AVD.
const enrollBudget = 60 * time.Second

// settingsArrive bounds the wait for Settings to come to the front.
const settingsArrive = 10 * time.Second

// enrollFingerprint walks Settings' own enrollment, as a person would: a
// screen lock first, since Android enrolls no fingerprint without one, then
// the credential typed back, the introduction agreed to, and the finger
// touched to the sensor until the service counts one more print.
//
// Nothing is found by what it says, which changes with the language: the
// PIN field by its resource id, and the button that goes on by being the
// footer's right-hand one — MORE, then I AGREE, on the Pixel 7 AVD — while
// the left-hand one declines (NOT NOW, DO IT LATER). On the screen that asks
// for the finger only the left-hand one remains, and that is when the
// sensor is touched. Done is when the count rises, read from the
// fingerprint service, not from any screen.
func enrollFingerprint(ctx context.Context, d Driver, adb fingerprintADB, before device.Fingerprints) (BiometricState, error) {
	state := BiometricState{Kind: device.BiometricFinger}
	lock, err := adb.ScreenLock(ctx)
	if err != nil {
		return state, err
	}
	switch lock {
	case device.LockOther:
		return state, mobiumerr.New(mobiumerr.DeviceNotReady, "this emulator has a screen lock mobium did not "+
			"set, and enrolling a fingerprint means typing it into Settings — remove it in Settings > "+
			"Security, or enroll by hand in Settings > Security > Fingerprint, touching the sensor with "+
			"`adb emu finger touch %d`", enrolledFinger)
	case device.LockNone:
		if err := adb.SetMobiumPIN(ctx); err != nil {
			return state, err
		}
		state.Note = "set the emulator's screen lock to PIN " + device.MobiumPIN + ", since Android enrolls " +
			"no fingerprint without one; unenroll removes both"
	}

	back := ""
	if t, err := d.Snapshot(ctx); err == nil {
		back = t.Package()
	}
	if _, err := adb.Shell(ctx, "am", "start", "-a", "android.settings.FINGERPRINT_ENROLL"); err != nil {
		return state, err
	}
	defer func() {
		_, _ = adb.Shell(context.WithoutCancel(ctx), "am", "force-stop", settingsPackage)
		if back != "" && back != settingsPackage {
			_ = adb.LaunchApp(context.WithoutCancel(ctx), back)
		}
	}()

	typedPIN, inSettings := false, false
	deadline := time.Now().Add(enrollBudget)
	arrive := time.Now().Add(settingsArrive)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return state, ctx.Err()
		}
		now, err := adb.Fingerprints(ctx)
		if err != nil {
			return state, err
		}
		if now.Enrolled > before.Enrolled {
			state.Enrolled = true
			return state, nil
		}
		tree, err := d.Snapshot(ctx)
		if err != nil {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		// `am start` answers when the intent is dispatched, not when Settings
		// is in front: the first read after it still showed MobiumApp, and
		// was taken for Settings having gone. Only an app in front once
		// Settings has been is a walk that left.
		if pkg := tree.Package(); pkg != settingsPackage {
			if inSettings {
				return state, mobiumerr.New(mobiumerr.NotConfirmed, "enrolling a fingerprint left Settings for "+
					"%q before the emulator counted a print", pkg)
			}
			if time.Now().After(arrive) {
				return state, mobiumerr.New(mobiumerr.NotConfirmed, "asked Settings for fingerprint enrollment, "+
					"and %q is still in front after %s", pkg, settingsArrive)
			}
			time.Sleep(300 * time.Millisecond)
			continue
		}
		inSettings = true
		switch step, x, y := enrollStep(tree); step {
		case enrollTypePIN:
			if typedPIN {
				return state, mobiumerr.New(mobiumerr.NotConfirmed, "Settings asked for the screen lock again "+
					"after PIN %s was typed", device.MobiumPIN)
			}
			typedPIN = true
			if err := d.Tap(ctx, x, y); err != nil {
				return state, err
			}
			// Digits only, so `input text` cannot mangle it.
			if _, err := adb.Shell(ctx, "input", "text", device.MobiumPIN); err != nil {
				return state, err
			}
			if _, err := adb.Shell(ctx, "input", "keyevent", "KEYCODE_ENTER"); err != nil {
				return state, err
			}
			time.Sleep(time.Second)
		case enrollGoOn:
			if err := d.Tap(ctx, x, y); err != nil {
				return state, err
			}
			time.Sleep(700 * time.Millisecond)
		default:
			// A silent console is no failure: the count of prints ends this loop.
			if err := adb.FingerTouch(ctx, enrolledFinger); err != nil && !errors.Is(err, device.ErrConsoleSilent) {
				return state, err
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
	return state, mobiumerr.New(mobiumerr.Timeout, "walked Settings' fingerprint enrollment for %s and the "+
		"emulator counted no new print", enrollBudget)
}

const (
	enrollTouch = iota
	enrollTypePIN
	enrollGoOn
)

// enrollStep says what the enrollment screen in front wants: the PIN typed
// into its field, the footer's right-hand button pressed, or — neither being
// there — the finger on the sensor. It answers where to tap.
func enrollStep(tree *uitree.Tree) (step, x, y int) {
	width, height := 0, 0
	if tree.Root != nil {
		width, height = tree.Root.Bounds.X2, tree.Root.Bounds.Y2
	}
	step = enrollTouch
	tree.Walk(func(n *uitree.Node) bool {
		if strings.HasSuffix(n.TestID, ":id/password_entry") {
			step = enrollTypePIN
			x, y = n.Bounds.Center()
			return false
		}
		cx, cy := n.Bounds.Center()
		if n.Clickable && n.Enabled && strings.HasSuffix(n.Class, ".Button") &&
			cx > width/2 && cy > height*3/4 {
			step, x, y = enrollGoOn, cx, cy
		}
		return true
	})
	return step, x, y
}

// unenrollFingerprint removes mobium's PIN, which takes every enrolled print
// with it, and reads the count back.
func unenrollFingerprint(ctx context.Context, adb fingerprintADB, state BiometricState) (BiometricState, error) {
	lock, err := adb.ScreenLock(ctx)
	if err != nil {
		return state, err
	}
	switch lock {
	case device.LockNone:
		// No lock, so no prints: Android removes them with it.
		return state, nil
	case device.LockOther:
		return state, mobiumerr.New(mobiumerr.DeviceNotReady, "this emulator's screen lock is not the one "+
			"mobium sets, so its fingerprints are removed in Settings > Security > Fingerprint, by hand")
	}
	if err := adb.ClearMobiumPIN(ctx); err != nil {
		return state, err
	}
	after, err := adb.Fingerprints(ctx)
	if err != nil {
		return state, err
	}
	state.Enrolled = after.Enrolled > 0
	state.Note = "removed the emulator's PIN " + device.MobiumPIN + ", and every fingerprint with it"
	if state.Enrolled {
		return state, mobiumerr.New(mobiumerr.NotConfirmed, "removed the emulator's PIN, and %d fingerprints "+
			"are still enrolled", after.Enrolled)
	}
	return state, nil
}

// resetFingerprint clears the two counts of failures an emulator keeps. The
// fingerprint driver's lengthens each cooldown until it restarts (CHALLENGES
// 445). Android's own, of failures in a row, locks the device on the fifth,
// and a success or the screen lock clears it (CHALLENGES 501): checking
// mobium's PIN does. A prompt that is up would end with the restart: the app
// hears "hardware not available", measured on the Android 17 emulator. The
// lock screen listens without a prompt, and takes a finger again after.
func resetFingerprint(ctx context.Context, adb fingerprintADB, state BiometricState) (BiometricState, error) {
	up, err := adb.BiometricPromptUp(ctx)
	if err != nil {
		return state, err
	}
	if up {
		return state, mobiumerr.New(mobiumerr.DeviceNotReady, "an app's biometric prompt is up, and restarting "+
			"the fingerprint driver would end its sign-in as hardware not available").
			WithRemedy("cancel the prompt or let it finish, then reset")
	}
	// ScreenLock checks mobium's PIN, which clears Android's count.
	lock, err := adb.ScreenLock(ctx)
	if err != nil {
		return state, err
	}
	if err := adb.RestartFingerprintHAL(ctx); err != nil {
		if errors.Is(err, device.ErrNoRoot) {
			return state, mobiumerr.Wrap(mobiumerr.Unsupported, err, "restarting the fingerprint driver needs "+
				"root, which su gives on a Google APIs emulator image and not on a Google Play one").
				WithRemedy("shut the emulator down and start it with mobium boot, which never loads a " +
					"snapshot, so its fingerprint driver starts afresh")
		}
		return state, err
	}
	after, err := adb.Fingerprints(ctx)
	if err != nil {
		return state, err
	}
	state.Enrolled, state.LockedOut = after.Enrolled > 0, after.LockedOut
	state.Note = "restarted the emulator's fingerprint driver: its count of failed touches, and the " +
		"cooldowns it lengthens, start again"
	switch lock {
	case device.LockMobium:
		state.Note += "; checked PIN " + device.MobiumPIN + ", which clears Android's count of failures in a row " +
			"(the fifth locks the device)"
	case device.LockOther:
		state.Note += "; Android's count of failures in a row, which locks the device on the fifth, is " +
			"cleared only by a sign-in or by this emulator's screen lock, which mobium did not set"
	}
	if state.LockedOut {
		state.Note += "; Android still holds the sensor locked out — a timed lockout ends by itself, a " +
			"permanent one with the screen lock"
	}
	if locked, err := adb.ScreenLocked(ctx); err == nil && locked {
		state.Note += "; the device is locked"
	}
	return state, nil
}

// The simulator's LocalAuthentication prompt, as WebDriverAgent reads it,
// in SpringBoard's tree. Face ID waits for a face as an element named
// authentication_ui, and after one that did not match becomes an alert
// offering Try Face ID Again and Cancel. Touch ID is that alert from the
// start — "Touch ID for “MobiumApp”", then "Try Again" — with only Cancel.
// Read on an iPhone 17 Pro and an iPhone SE simulator, iOS 26.5.
const (
	laWaiting  = "authentication_ui"
	laAlert    = "com.apple.localauthentication.ax.authentication.alert"
	laTryAgain = "com.apple.localauthentication.ax.authentication.button.try-again"
)

// laState is the prompt as the tree shows it.
type laState struct {
	// shown is "" for no prompt; otherwise what it says, so a change can be
	// seen: the waiting element, or the alert's value.
	shown string
	// retry is Face ID's Not Recognized alert, which waits for Try Again.
	retry bool
}

func laPrompt(tree *uitree.Tree) laState {
	var st laState
	tree.Walk(func(n *uitree.Node) bool {
		switch n.TestID {
		case laAlert:
			st.shown = "alert: " + n.Label + "#" + n.Text
		case laWaiting:
			if st.shown == "" {
				st.shown = laWaiting
			}
		case laTryAgain:
			st.retry = true
		}
		return true
	})
	return st
}

// Biometric enrolls, reads or presents a face or finger on a simulator. A
// phone refuses.
func (w *WDA) Biometric(ctx context.Context, action string) (BiometricState, error) {
	if w.phone != nil {
		return BiometricState{}, phoneBiometricRefusal("an iPhone")
	}
	kind, err := w.sim.BiometricKind(ctx)
	if err != nil {
		return BiometricState{}, err
	}
	if kind == "" {
		return BiometricState{}, mobiumerr.New(mobiumerr.Unsupported, "this simulator's model has neither "+
			"Face ID nor Touch ID; boot one that has")
	}
	enrolled, err := w.sim.BiometricEnrolled(ctx)
	if err != nil {
		return BiometricState{}, err
	}
	state := BiometricState{Kind: kind, Enrolled: enrolled}
	switch action {
	case BioStatus:
		return state, nil
	case BioReset:
		state.Note = "a simulator keeps no count of failures between sign-ins, so there is nothing to reset"
		return state, nil
	case BioEnroll, BioUnenroll:
		on := action == BioEnroll
		if err := w.sim.SetBiometricEnrolled(ctx, on); err != nil {
			return state, err
		}
		state.Enrolled = on
		return state, nil
	case BioMatch, BioNoMatch:
		return w.presentBiometric(ctx, state, action == BioMatch)
	}
	return state, mobiumerr.New(mobiumerr.InvalidArgument, "unknown biometric action %q", action)
}

// presentBiometric shows the simulator a face or finger, but only to a
// prompt that is up — shown to none, it goes nowhere and says nothing — and
// reads the prompt again to say what it did: gone after a match, showing
// Not Recognized after one that did not.
func (w *WDA) presentBiometric(ctx context.Context, state BiometricState, match bool) (BiometricState, error) {
	if !state.Enrolled {
		return state, mobiumerr.New(mobiumerr.DeviceNotReady, "no %s is enrolled on this simulator, so the "+
			"app's prompt fails before it looks — enroll one first", state.Kind).
			WithRemedy("app_biometric with action \"enroll\"")
	}
	tree, err := w.Snapshot(ctx)
	if err != nil {
		return state, err
	}
	before := laPrompt(tree)
	if before.shown == "" {
		return state, mobiumerr.New(mobiumerr.DeviceNotReady, "no biometric prompt is up, so nothing would "+
			"look at a %s — start the app's sign-in first, and present it while the prompt waits", state.Kind).
			WithRemedy("start the app's biometric sign-in, then app_biometric again")
	}
	// Measured on the simulator: a face that does not match, shown to Face
	// ID's Not Recognized alert, changes nothing, while one that does is
	// still accepted and Cancel still cancels. Try Again leaves the alert up
	// however it is tapped — by coordinates, or as WebDriverAgent's own
	// element click — so it is not a remedy, and a second failure in a row
	// cannot be shown to one Face ID prompt here.
	if before.retry && !match {
		return state, mobiumerr.New(mobiumerr.DeviceNotReady, "the prompt is showing Not Recognized, and on a "+
			"simulator looks at no further face that does not match — Try Again leaves it up; present a "+
			"match, or tap Cancel and start the sign-in again").
			WithRemedy("app_biometric with action \"match\", or tap the prompt's Cancel")
	}
	if err := w.sim.PresentBiometric(ctx, state.Kind, match); err != nil {
		return state, err
	}
	deadline := time.Now().Add(fingerSettle)
	for {
		time.Sleep(300 * time.Millisecond)
		tree, err := w.Snapshot(ctx)
		if err == nil {
			after := laPrompt(tree)
			switch {
			case match && after.shown == "":
				state.Outcome = BioAccepted
				return state, nil
			case !match && after.shown == "":
				state.Outcome = BioFailed
				return state, nil
			case !match && after.shown != before.shown:
				state.Outcome = BioNotRecognized
				return state, nil
			}
		}
		if time.Now().After(deadline) {
			// Touch ID's second failure: the prompt already said Try Again,
			// and says it again. Sent to a prompt that was listening, and
			// nothing on screen can say what it made of it.
			if !match && strings.HasPrefix(before.shown, "alert: ") {
				state.Note = "the prompt was already asking to try again and still is, so nothing on " +
					"screen confirms what it made of this one"
				return state, nil
			}
			want := "close"
			if !match {
				want = "change"
			}
			return state, mobiumerr.New(mobiumerr.NotConfirmed, "presented a %s and the prompt did not %s "+
				"within %s", state.Kind, want, fingerSettle)
		}
	}
}
