package device

import (
	"os"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// Captured on the Pixel 7 AVD, Android 15, after a print was enrolled, used
// and unenrolled: none enrolled, and the counters kept since boot.
func TestParseFingerprints(t *testing.T) {
	data, err := os.ReadFile("testdata/dumpsys-fingerprint-api35.txt")
	if err != nil {
		t.Fatal(err)
	}
	f, err := ParseFingerprints(data)
	if err != nil {
		t.Fatal(err)
	}
	if f.Enrolled != 0 || f.Accepted == 0 || f.Rejected == 0 || f.Acquired < f.Accepted+f.Rejected {
		t.Errorf("counters read wrong: %+v", f)
	}
	if f.LockedOut {
		t.Error("read a lockout the capture does not have")
	}
}

// The crypto counters are an app asking with a CryptoObject, counted apart
// by the service; an answer is either. And the live lockout is its own line.
func TestParseFingerprintsSumsCryptoAndReadsLockout(t *testing.T) {
	out := []byte(`Dumping for sensorId: 0, provider: FingerprintProvider
{"service":"FingerprintProvider\/default","prints":[{"id":0,"count":2,"accept":1,"reject":2,"acquire":3,"lockout":0,"permanentLockout":0,"acceptCrypto":4,"rejectCrypto":1,"acquireCrypto":5}]}
UserId=0, {(BIOMETRIC_STRONG, permanentLockout=false, timedLockout=true), (BIOMETRIC_WEAK, permanentLockout=false, timedLockout=false)}
`)
	f, err := ParseFingerprints(out)
	if err != nil {
		t.Fatal(err)
	}
	want := Fingerprints{Enrolled: 2, Accepted: 5, Rejected: 3, Acquired: 8, LockedOut: true}
	if f != want {
		t.Errorf("got %+v, want %+v", f, want)
	}
}

func TestParseFingerprintsWithNoSensor(t *testing.T) {
	_, err := ParseFingerprints([]byte("Can't find service: fingerprint\n"))
	if mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("no sensor: %v", err)
	}
}

// The session line of `dumpsys biometric`, as the Android 17 emulator gave
// it with an app's prompt up, and with none (the lock screen listens with
// none, too).
func TestCurrentSession(t *testing.T) {
	for in, want := range map[string]string{
		"Sensors:\nCurrentSession: State: 3, isCrypto: false\n": "State:",
		" ID(0), modality 2\nCurrentSession: null\n":            "null",
	} {
		m := currentSession.FindStringSubmatch(in)
		if m == nil || m[1] != want {
			t.Errorf("%q: %v, want %s", in, m, want)
		}
	}
	if currentSession.MatchString("no session line\n") {
		t.Error("matched a dump without the line")
	}
}

// The lock screen's sign-in, as the Android 15 emulator gave it after a
// restart on the lock screen, and an app's, which is not it.
func TestRestartMarkers(t *testing.T) {
	on := "Current operation: {[54] com.android.server.biometrics.sensors.fingerprint.aidl.FingerprintAuthenticationClient, proto=3, owner=com.android.systemui, cookie=0, requestId=15, userId=0}, State: 2\n"
	app := "Current operation: {[22] com.android.server.biometrics.sensors.fingerprint.aidl.FingerprintAuthenticationClient, proto=3, owner=dev.mobium.mobiumapp, cookie=944353408}, State: 2\n"
	if !lockScreenListening.MatchString(on) || lockScreenListening.MatchString("Current operation: null\n") ||
		lockScreenListening.MatchString(app) {
		t.Error("lock screen's sign-in misread")
	}
}

// The current user's state, from `dumpsys user` in the shape the Android 15
// and 17 emulators gave it: locked after a cold boot, unlocked after the PIN.
func TestUserState(t *testing.T) {
	dump := func(cur, started string) []byte {
		return []byte("Current user: " + cur + "\nUsers:\n  UserInfo{0:null:4c13} serialNo=0\n    State: X\n" +
			"  Started users state: [" + started + "]\n  Current user id: " + cur + "\n")
	}
	for _, c := range []struct {
		dump []byte
		want string
	}{
		{dump("0", "0=RUNNING_LOCKED"), "RUNNING_LOCKED"},
		{dump("0", "0=RUNNING_UNLOCKED"), "RUNNING_UNLOCKED"},
		{dump("10", "0=RUNNING_UNLOCKED, 10=RUNNING_LOCKED"), "RUNNING_LOCKED"},
		{dump("0", "0=RUNNING_UNLOCKED, 10=RUNNING_LOCKED"), "RUNNING_UNLOCKED"},
		{[]byte("Users:\n"), ""},
	} {
		if got := userState(c.dump); got != c.want {
			t.Errorf("%q: got %q, want %q", c.dump, got, c.want)
		}
	}
}
