package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/plist"
)

// Biometrics on an emulator and a simulator. Nothing outside a real phone
// can present a finger or a face to it, so both halves here are for virtual
// devices only; the driver refuses a phone before reaching them.

// Fingerprints is what an Android device's fingerprint service reports:
// how many prints are enrolled, and how many times it has accepted,
// rejected, locked out and been touched at all since boot — summed across
// sensors. A touch nobody was listening for moves none of the counters, which
// is how a finger presented to no prompt is told from one a prompt refused.
type Fingerprints struct {
	Enrolled int
	Accepted int
	Rejected int
	Lockouts int
	Acquired int
	// LockedOut says the sensor is locked out now, timed or for good, for
	// strong biometrics: while it is, no touch is counted at all.
	// PermanentLockouts counts the lockouts only the screen lock ends;
	// Lockouts counts those and the timed ones together.
	LockedOut         bool
	PermanentLockouts int
}

// lockoutNow is the service's live lockout state, one line per user:
// "(BIOMETRIC_STRONG, permanentLockout=false, timedLockout=false)".
var lockoutNow = regexp.MustCompile(`BIOMETRIC_STRONG, permanentLockout=(\w+), timedLockout=(\w+)`)

// fingerprintJSON is the one line of `dumpsys fingerprint` that is JSON:
// {"service":"FingerprintProvider/default","prints":[{"id":0,"count":1,…}]}.
// Measured on the Pixel 7 AVD, Android 15. The crypto counters are kept
// apart by the service — an app asking with a CryptoObject is counted there —
// so each answer is the sum of both.
var fingerprintJSON = regexp.MustCompile(`(?m)^\{"service":.*"prints":.*\}\s*$`)

// ParseFingerprints reads the counters out of `dumpsys fingerprint`.
func ParseFingerprints(out []byte) (Fingerprints, error) {
	var f Fingerprints
	lines := fingerprintJSON.FindAll(out, -1)
	if len(lines) == 0 {
		return f, mobiumerr.New(mobiumerr.Unsupported, "this device reports no fingerprint sensor")
	}
	for _, line := range lines {
		var v struct {
			Prints []struct {
				Count, Accept, Reject, Acquire, Lockout, PermanentLockout int
				AcceptCrypto, RejectCrypto, AcquireCrypto                 int
			} `json:"prints"`
		}
		if err := json.Unmarshal(line, &v); err != nil {
			return f, mobiumerr.New(mobiumerr.DeviceServer, "read the fingerprint service's counters: %w", err)
		}
		for _, p := range v.Prints {
			f.Enrolled += p.Count
			f.Accepted += p.Accept + p.AcceptCrypto
			f.Rejected += p.Reject + p.RejectCrypto
			f.Lockouts += p.Lockout + p.PermanentLockout
			f.PermanentLockouts += p.PermanentLockout
			f.Acquired += p.Acquire + p.AcquireCrypto
		}
	}
	for _, m := range lockoutNow.FindAllSubmatch(out, -1) {
		if string(m[1]) == "true" || string(m[2]) == "true" {
			f.LockedOut = true
		}
	}
	return f, nil
}

// Fingerprints reads the fingerprint service's counters.
func (a *ADB) Fingerprints(ctx context.Context) (Fingerprints, error) {
	out, err := a.Shell(ctx, "dumpsys", "fingerprint")
	if err != nil {
		return Fingerprints{}, err
	}
	return ParseFingerprints(out)
}

// FingerTouch puts a finger on the emulator's sensor and lifts it. The
// console takes a finger by number; enrolling records which ones touched, and
// a number never enrolled is a finger the sensor does not recognize. On an
// ErrConsoleSilent the finger was held and lifted all the same, and the
// service's counters say whether it was felt.
func (a *ADB) FingerTouch(ctx context.Context, finger int) error {
	id := fmt.Sprint(finger)
	silent := a.emuConsole(ctx, "finger", "touch", id)
	if silent != nil && !errors.Is(silent, ErrConsoleSilent) {
		return silent
	}
	// Held for as long as a touch takes: lifted at once, the enrolling screen
	// counted some touches and not others.
	select {
	case <-time.After(300 * time.Millisecond):
	case <-ctx.Done():
	}
	if err := a.emuConsole(context.WithoutCancel(ctx), "finger", "remove", id); silent == nil {
		return err
	}
	return silent
}

// MobiumPIN is the screen lock mobium sets on an emulator that has none,
// because Android enrolls no fingerprint without one. Clearing it removes
// every enrolled fingerprint with it, which is how they are unenrolled.
const MobiumPIN = "1111"

// Screen lock, as enrolling a fingerprint needs to know it.
const (
	LockNone   = "none"   // no credential: mobium may set its own
	LockMobium = "mobium" // mobium's PIN, MobiumPIN
	LockOther  = "other"  // somebody else's, which mobium does not know
)

// ScreenLock says whose screen lock the device has, by asking the lock
// service to check MobiumPIN. Its three answers, on the Pixel 7 AVD, each
// exiting 0: "verified successfully", "didn't match", and "user has no
// password". A bare verify with no --old is no use: with no credential it
// says "verified successfully", and with one it throws.
func (a *ADB) ScreenLock(ctx context.Context) (string, error) {
	out, diag, err := a.ShellDiagnostics(ctx, "cmd", "lock_settings", "verify", "--old", MobiumPIN)
	text := string(out) + string(diag)
	switch {
	case strings.Contains(text, "has no password"):
		return LockNone, nil
	case strings.Contains(text, "verified successfully"):
		return LockMobium, nil
	case strings.Contains(text, "didn't match"):
		return LockOther, nil
	case err != nil:
		return "", err
	}
	return "", mobiumerr.New(mobiumerr.DeviceServer, "could not tell whether the device has a screen lock: %s",
		firstLine(strings.TrimSpace(text)))
}

// SetMobiumPIN sets MobiumPIN as the screen lock, and reads it back.
func (a *ADB) SetMobiumPIN(ctx context.Context) error {
	if _, err := a.Shell(ctx, "locksettings", "set-pin", MobiumPIN); err != nil {
		return err
	}
	if lock, err := a.ScreenLock(ctx); err != nil || lock != LockMobium {
		return mobiumerr.New(mobiumerr.NotConfirmed, "set a PIN on the emulator, and its screen lock reads %q", lock)
	}
	return nil
}

// ClearMobiumPIN removes MobiumPIN, and with it every enrolled fingerprint
// (measured: the count went from 1 to 0). It reads the lock back.
func (a *ADB) ClearMobiumPIN(ctx context.Context) error {
	if _, err := a.Shell(ctx, "locksettings", "clear", "--old", MobiumPIN); err != nil {
		return err
	}
	if lock, err := a.ScreenLock(ctx); err != nil || lock != LockNone {
		return mobiumerr.New(mobiumerr.NotConfirmed, "cleared the emulator's PIN, and its screen lock reads %q", lock)
	}
	return nil
}

// The emulator's fingerprint driver, its process and its init service, the
// same on the Android 15 and 17 emulators. The service is oneshot: init never
// brings it back by itself once it stops.
const (
	fingerprintHALProcess = "android.hardware.biometrics.fingerprint-service.ranchu"
	fingerprintHALService = "vendor.biometrics.fingerprint-service.ranchu"
)

// fingerprintHALStart bounds the wait for the driver to run again.
const fingerprintHALStart = 5 * time.Second

// currentSession is the line `dumpsys biometric` gives an app's biometric
// prompt: "CurrentSession: null" with none up. The lock screen listens for a
// finger without one.
var currentSession = regexp.MustCompile(`(?m)^CurrentSession: (\S+)`)

// BiometricPromptUp reports an app's biometric prompt waiting for an answer,
// read from the biometric service rather than from the screen.
func (a *ADB) BiometricPromptUp(ctx context.Context) (bool, error) {
	out, err := a.Shell(ctx, "dumpsys", "biometric")
	if err != nil {
		return false, err
	}
	m := currentSession.FindSubmatch(out)
	if m == nil {
		return false, mobiumerr.New(mobiumerr.DeviceServer, "could not read whether a biometric prompt is up: "+
			"`dumpsys biometric` names no current session")
	}
	return string(m[1]) != "null", nil
}

// ErrNoRoot is the cause when su gives no root: a Google Play emulator image,
// which is a user build.
var ErrNoRoot = mobiumerr.New(mobiumerr.Unsupported, "su gives no root here")

// lockScreenListening is the lock screen's own sign-in, the current
// operation while the device is locked.
var lockScreenListening = regexp.MustCompile(`(?m)^Current operation: \{.*AuthenticationClient.*owner=com\.android\.systemui`)

// RestartFingerprintHAL stops the emulator's fingerprint driver and starts it
// again, as root. The driver keeps a count of failed touches, and the
// cooldown after each, until it restarts (CHALLENGES 445). It returns once a
// new process runs, and on a locked device once the lock screen listens
// again: a touch 0.3 s after the restart reached nothing, one at 0.8 s was
// counted. An app's prompt reconnects by itself when it opens.
func (a *ADB) RestartFingerprintHAL(ctx context.Context) error {
	if !a.CanShape(ctx) {
		return ErrNoRoot
	}
	before := a.pidof(ctx, fingerprintHALProcess)
	if before == "" {
		return mobiumerr.New(mobiumerr.Unsupported, "this emulator runs no %s, the driver Mobium restarts",
			fingerprintHALProcess)
	}
	locked, err := a.ScreenLocked(ctx)
	if err != nil {
		return err
	}
	if err := a.asRoot(ctx, "restart the fingerprint driver", "stop "+fingerprintHALService+
		" && start "+fingerprintHALService); err != nil {
		return err
	}
	deadline := time.Now().Add(fingerprintHALStart)
	for {
		after := a.pidof(ctx, fingerprintHALProcess)
		listening := true
		if locked {
			out, err := a.Shell(ctx, "dumpsys", "fingerprint")
			if err != nil {
				return err
			}
			listening = lockScreenListening.Match(out)
		}
		if after != "" && after != before && listening {
			return nil
		}
		if time.Now().After(deadline) {
			return mobiumerr.New(mobiumerr.NotConfirmed, "restarted the fingerprint driver, and after %s its "+
				"process is %q (was %q), with the lock screen listening: %v", fingerprintHALStart, after, before,
				listening)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (a *ADB) pidof(ctx context.Context, process string) string {
	out, _ := a.Shell(ctx, "pidof", process)
	return strings.TrimSpace(string(out))
}

// A simulator's biometrics are Darwin notifications, the ones its Features
// menu posts. Enrollment is a notification's state, which reads back.
const (
	simEnrollment = "com.apple.BiometricKit.enrollmentChanged"
	// simFace is Face ID's sensor, which Apple calls Pearl; Touch ID's is
	// fingerTouch.
	simFace   = "com.apple.BiometricKit_Sim.pearl."
	simFinger = "com.apple.BiometricKit_Sim.fingerTouch."
)

// Biometric kinds.
const (
	BiometricFace   = "face"
	BiometricFinger = "fingerprint"
)

// BiometricKind says whether the simulator is a Face ID or a Touch ID model,
// from its device type's capabilities — pearl-id and touch-id. "" means
// neither, which an iPad without a sensor would be.
func (s *Simctl) BiometricKind(ctx context.Context) (string, error) {
	caps, err := s.deviceTypeCapabilities(ctx)
	if err != nil {
		return "", err
	}
	switch {
	case caps["pearl-id"] == true:
		return BiometricFace, nil
	case caps["touch-id"] == true:
		return BiometricFinger, nil
	}
	return "", nil
}

func (s *Simctl) deviceTypeCapabilities(ctx context.Context) (map[string]any, error) {
	out, err := s.Run(ctx, "list", "devices", "-j")
	if err != nil {
		return nil, err
	}
	var devs struct {
		Devices map[string][]struct {
			UDID       string `json:"udid"`
			DeviceType string `json:"deviceTypeIdentifier"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(out, &devs); err != nil {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "read simctl's device list: %w", err)
	}
	var typ string
	for _, list := range devs.Devices {
		for _, d := range list {
			if d.UDID == s.UDID {
				typ = d.DeviceType
			}
		}
	}
	out, err = s.Run(ctx, "list", "devicetypes", "-j")
	if err != nil {
		return nil, err
	}
	var types struct {
		DeviceTypes []struct {
			Identifier string `json:"identifier"`
			BundlePath string `json:"bundlePath"`
		} `json:"devicetypes"`
	}
	if err := json.Unmarshal(out, &types); err != nil {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "read simctl's device types: %w", err)
	}
	for _, t := range types.DeviceTypes {
		if t.Identifier != typ || typ == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(t.BundlePath, "Contents", "Resources", "capabilities.plist"))
		if err != nil {
			return nil, mobiumerr.New(mobiumerr.DeviceServer, "read the capabilities of %s: %w", typ, err)
		}
		v, err := plist.Unmarshal(data)
		if err != nil {
			return nil, mobiumerr.New(mobiumerr.DeviceServer, "read the capabilities of %s: %w", typ, err)
		}
		root, _ := v.(map[string]any)
		caps, _ := root["capabilities"].(map[string]any)
		return caps, nil
	}
	return nil, mobiumerr.New(mobiumerr.DeviceServer, "simctl names no device type for %s", s.UDID)
}

// BiometricEnrolled reads whether the simulator has a face or finger
// enrolled: the enrollment notification's state, 1 or 0.
func (s *Simctl) BiometricEnrolled(ctx context.Context) (bool, error) {
	out, err := s.Run(ctx, "spawn", s.UDID, "notifyutil", "-g", simEnrollment)
	if err != nil {
		return false, err
	}
	f := strings.Fields(string(out))
	if len(f) != 2 || f[0] != simEnrollment {
		return false, mobiumerr.New(mobiumerr.DeviceServer, "could not read the simulator's enrollment: %q",
			strings.TrimSpace(string(out)))
	}
	return f[1] != "0", nil
}

// SetBiometricEnrolled enrolls or unenrolls, as the Features menu does: the
// state is set, then posted so a running app hears of it — MobiumApp's
// Biometrics Demo read the change within a second, with no relaunch. It is
// read back.
func (s *Simctl) SetBiometricEnrolled(ctx context.Context, on bool) error {
	state := "0"
	if on {
		state = "1"
	}
	if _, err := s.Run(ctx, "spawn", s.UDID, "notifyutil", "-s", simEnrollment, state); err != nil {
		return err
	}
	if _, err := s.Run(ctx, "spawn", s.UDID, "notifyutil", "-p", simEnrollment); err != nil {
		return err
	}
	got, err := s.BiometricEnrolled(ctx)
	if err != nil {
		return err
	}
	if got != on {
		return mobiumerr.New(mobiumerr.NotConfirmed, "set the simulator's enrollment to %v, and it reads %v", on, got)
	}
	return nil
}

// PresentBiometric shows the simulator's sensor a matching face or finger,
// or one that does not match. kind is BiometricFace or BiometricFinger.
func (s *Simctl) PresentBiometric(ctx context.Context, kind string, match bool) error {
	name := simFace
	if kind == BiometricFinger {
		name = simFinger
	}
	if match {
		name += "match"
	} else {
		name += "nomatch"
	}
	_, err := s.Run(ctx, "spawn", s.UDID, "notifyutil", "-p", name)
	return err
}

var (
	currentUser  = regexp.MustCompile(`(?m)^Current user: (\d+)`)
	startedUsers = regexp.MustCompile(`(?m)^\s*Started users state: \[([^\]]*)\]`)
)

// userState is the current user's state in `dumpsys user`: RUNNING_LOCKED
// until the screen lock is entered once after a boot, RUNNING_UNLOCKED after.
// Empty when the dump does not say.
func userState(dump []byte) string {
	cur := currentUser.FindSubmatch(dump)
	started := startedUsers.FindSubmatch(dump)
	if cur == nil || started == nil {
		return ""
	}
	for _, s := range strings.Split(string(started[1]), ",") {
		if id, state, ok := strings.Cut(strings.TrimSpace(s), "="); ok && id == string(cur[1]) {
			return state
		}
	}
	return ""
}

// storageUnlockWait bounds the wait for a user's storage to unlock after
// mobium's PIN is checked: it was unlocked when read 2 s after.
const storageUnlockWait = 5 * time.Second

// storageSelfUnlockWait bounds the wait for an emulator with no screen lock
// to unlock its storage by itself: 2 to 18 s after its launcher had focus, on
// the Android 16 emulator with four processors down to one.
const storageSelfUnlockWait = 60 * time.Second

// awaitStorageUnlocked waits up to limit for the user's storage to be
// unlocked, and reports whether it was.
func (a *ADB) awaitStorageUnlocked(ctx context.Context, limit time.Duration) (bool, error) {
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		out, err := a.Shell(ctx, "dumpsys", "user")
		if err != nil {
			return false, err
		}
		if userState(out) == "RUNNING_UNLOCKED" {
			return true, nil
		}
	}
	return false, nil
}

// storageStillUnlocking reports whether no app can start yet though nobody
// has anything to enter: the storage is locked, and there is no screen lock,
// or it is mobium's PIN, which ScreenLock enters by asking (CHALLENGES 502).
func (a *ADB) storageStillUnlocking(ctx context.Context) bool {
	out, err := a.Shell(ctx, "dumpsys", "user")
	if err != nil {
		return true
	}
	switch userState(out) {
	case "RUNNING_UNLOCKING":
		return true
	case "BOOTING", "RUNNING_LOCKED":
	default:
		return false
	}
	lock, err := a.ScreenLock(ctx)
	return err != nil || lock != LockOther
}

// EnsureStorageUnlocked makes sure the user's storage has been unlocked
// since the device booted. Until it has, no app can start, the UiAutomator2
// server included (CHALLENGES 502). On an emulator with mobium's PIN it
// checks the PIN, which unlocks the storage and leaves the lock screen up,
// and reports true. A phone's PIN is never guessed: a wrong one counts
// against its owner.
func (a *ADB) EnsureStorageUnlocked(ctx context.Context) (bool, error) {
	out, err := a.Shell(ctx, "dumpsys", "user")
	if err != nil {
		return false, err
	}
	switch userState(out) {
	case "RUNNING_LOCKED", "BOOTING":
	case "RUNNING_UNLOCKING":
		// Already entered, or nothing to enter, on a phone too.
		unlocked, err := a.awaitStorageUnlocked(ctx, storageSelfUnlockWait)
		if err != nil || unlocked {
			return false, err
		}
		return false, mobiumerr.New(mobiumerr.DeviceNotReady, "the device's storage was still unlocking after %s, "+
			"so no app can start", storageSelfUnlockWait).WithRemedy("restart the device")
	default:
		return false, nil
	}
	remedy := "unlock the device once with its PIN, pattern or password, then run the command again"
	if a.IsEmulator(ctx) {
		lock, err := a.ScreenLock(ctx)
		if err != nil {
			return false, err
		}
		if lock == LockNone {
			// Nothing for anyone to enter: Android is still starting, and
			// unlocks by itself. CHALLENGES 564.
			unlocked, err := a.awaitStorageUnlocked(ctx, storageSelfUnlockWait)
			if err != nil || unlocked {
				return false, err
			}
			return false, mobiumerr.New(mobiumerr.DeviceNotReady, "the emulator has no screen lock, and %s on its "+
				"storage is still locked, so no app can start: Android has not finished starting", storageSelfUnlockWait).
				WithRemedy("restart it: `mobium shutdown " + a.Serial + "`, then `mobium boot <its AVD>`")
		}
		if lock == LockMobium {
			unlocked, err := a.awaitStorageUnlocked(ctx, storageUnlockWait)
			if err != nil || unlocked {
				return unlocked, err
			}
			return false, mobiumerr.New(mobiumerr.NotConfirmed, "checked mobium's PIN %s on the emulator, and after %s "+
				"its storage is still locked", MobiumPIN, storageUnlockWait)
		}
		remedy = "unlock the emulator once with its screen lock, or check its PIN with " +
			"`adb shell cmd lock_settings verify --old <PIN>`, which leaves the lock screen up, then run the command again"
	}
	return false, mobiumerr.New(mobiumerr.DeviceNotReady, "the device has not been unlocked since it started: "+
		"Android keeps apps' storage locked until the screen lock is entered once, and the UiAutomator2 "+
		"server cannot start before then").WithRemedy(remedy)
}

// pinPadWait is how long the lock screen takes to show its PIN pad after
// dismiss-keyguard: typed 0.7 s after, the PIN unlocked the Android 17
// emulator from a cold boot and from sleep.
const pinPadWait = 700 * time.Millisecond

// UnlockWithMobiumPIN unlocks an emulator whose screen lock is mobium's PIN
// by typing it on the lock screen, and confirms it. The first unlock after a
// boot needs the PIN typed: no finger counts until then. It reports false
// and does nothing on a phone, whose PIN is never guessed, on an emulator
// with no screen lock or another's, and on a device already unlocked.
func (a *ADB) UnlockWithMobiumPIN(ctx context.Context) (bool, error) {
	if !a.IsEmulator(ctx) {
		return false, nil
	}
	if locked, err := a.ScreenLocked(ctx); err != nil || !locked {
		return false, err
	}
	if lock, err := a.ScreenLock(ctx); err != nil || lock != LockMobium {
		return false, err
	}
	if err := a.PressKey(ctx, "KEYCODE_WAKEUP"); err != nil {
		return false, err
	}
	if _, err := a.Shell(ctx, "wm", "dismiss-keyguard"); err != nil {
		return false, err
	}
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-time.After(pinPadWait):
	}
	if _, err := a.Shell(ctx, "input", "text", MobiumPIN); err != nil {
		return false, err
	}
	if err := a.PressKey(ctx, "KEYCODE_ENTER"); err != nil {
		return false, err
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		locked, err := a.ScreenLocked(ctx)
		if err != nil {
			return false, err
		}
		if !locked {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, mobiumerr.New(mobiumerr.NotConfirmed, "typed mobium's PIN %s on the emulator's lock "+
				"screen, and after 5s it is still locked", MobiumPIN)
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}
