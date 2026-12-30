package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// bioPhone is a real phone whose app links the gray-box library: the OS
// refuses every biometric, and the app's GrayBox.authenticate, when it is
// asking, takes the test's answer through the mailbox, as the library does.
type bioPhone struct {
	fakeDriver
	gray     *device.GrayBox
	failures int
	// built is whether the app was built with MOBIUM_GRAYBOX_BIOMETRICS.
	built   bool
	written []string
}

func (d *bioPhone) Biometric(ctx context.Context, action string) (mobiumdriver.BiometricState, error) {
	return mobiumdriver.BiometricState{}, mobiumerr.Wrap(mobiumerr.Unsupported, mobiumdriver.ErrRealPhoneBiometric,
		"a real phone refuses")
}
func (d *bioPhone) LaunchGrayBox(ctx context.Context, app string) error { return nil }
func (d *bioPhone) GrayBox() *device.GrayBox                            { return d.gray }

func (d *bioPhone) say(line string) {
	d.gray.Feed("MOBIUM-GRAYBOX "+line+" t=1", 1, time.Now())
}

// ask is the app's sign-in calling GrayBox.authenticate.
func (d *bioPhone) ask() {
	if d.built {
		d.failures = 0
		d.say("biometric asking kind=face")
	}
}

func (d *bioPhone) WriteMailbox(ctx context.Context, text string) error {
	d.written = append(d.written, text)
	var call struct {
		I string   `json:"i"`
		H string   `json:"h"`
		A []string `json:"a"`
	}
	if err := json.Unmarshal([]byte(text), &call); err != nil {
		return err
	}
	answer := func(payload string) { d.say("hook id=" + call.I + " ok " + payload) }
	switch call.A[0] {
	case "match":
		d.say("biometric answered success")
		answer(`{"outcome":"success","ended":true}`)
	case "cancel":
		d.say("biometric answered user_cancel")
		answer(`{"outcome":"user_cancel","ended":true}`)
	case "nomatch":
		d.failures++
		if d.failures >= 3 {
			d.say("biometric answered lockout")
			answer(`{"outcome":"lockout","ended":true,"failures":3}`)
			return nil
		}
		answer(`{"outcome":"not_recognized","ended":false,"failures":` + string(rune('0'+d.failures)) + `}`)
	}
	return nil
}

var (
	_ mobiumdriver.Biometrics = (*bioPhone)(nil)
	_ mobiumdriver.GrayBoxer  = (*bioPhone)(nil)
	_ mobiumdriver.Mailboxer  = (*bioPhone)(nil)
)

func newBioPhone(built bool) (*Handlers, *bioPhone) {
	h := NewHandlers()
	d := &bioPhone{gray: device.NewGrayBox(), built: built}
	d.say("on")
	h.sessions["fake"] = &session{dev: fakeDevice(), driver: d, backend: BackendWDA}
	return h, d
}

func bio(t *testing.T, h *Handlers, action string) (*ToolsCallResult, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return h.biometric(ctx, map[string]interface{}{"action": action})
}

// On a real phone, an app in a gray-box launch of a test build is answered
// in the app — match, nomatch until the third locks out, cancel — and every
// answer says it went to the app, never the phone's Face ID. Decision 0011.
func TestAGrayBoxSignInIsAnsweredInTheApp(t *testing.T) {
	h, d := newBioPhone(true)

	d.ask()
	res, err := bio(t, h, "match")
	if err != nil {
		t.Fatal(err)
	}
	msg := textOf(res)
	if !strings.Contains(msg, "accepted") || !strings.Contains(msg, "through its gray box") ||
		!strings.Contains(msg, "never presented") {
		t.Errorf("a match through the gray box says %q", msg)
	}
	if v := res.StructuredContent.(BiometricView); v.Through != "gray box" || v.Outcome != mobiumdriver.BioAccepted {
		t.Errorf("the view is %+v, want through gray box, accepted", v)
	}

	d.ask()
	for i, want := range []string{"not recognized", "not recognized", "locked out"} {
		res, err := bio(t, h, "nomatch")
		if err != nil {
			t.Fatalf("nomatch %d: %v", i+1, err)
		}
		if msg := textOf(res); !strings.Contains(msg, want) {
			t.Errorf("nomatch %d says %q, want %s", i+1, msg, want)
		}
	}

	d.ask()
	if res, err := bio(t, h, "cancel"); err != nil || !strings.Contains(textOf(res), "canceled") {
		t.Errorf("cancel: %v %v", err, res)
	}

	// Nothing asking: nothing is written, and the call says why.
	n := len(d.written)
	if _, err := bio(t, h, "match"); err == nil || !strings.Contains(err.Error(), "no sign-in is asking") {
		t.Errorf("a match with nothing asking: %v", err)
	}
	if len(d.written) != n {
		t.Errorf("a match with nothing asking was written: %v", d.written[n:])
	}

	// status reads the app, and enrollment stays the owner's.
	if res, err := bio(t, h, "status"); err != nil || !strings.Contains(textOf(res), "not asking") {
		t.Errorf("status: %v %v", err, res)
	}
	if _, err := bio(t, h, "enroll"); !errors.Is(err, mobiumdriver.ErrRealPhoneBiometric) {
		t.Errorf("enroll on a phone in a gray-box launch: %v, want the phone's refusal", err)
	}
}

// A build without the flag never asks — it raised the platform's prompt —
// so nothing is answered, and the refusal names the way that works.
func TestABuildWithoutTheFlagIsNotAnswered(t *testing.T) {
	h, d := newBioPhone(false)
	d.ask()
	_, err := bio(t, h, "match")
	if err == nil || !strings.Contains(err.Error(), "MOBIUM_GRAYBOX_BIOMETRICS") {
		t.Errorf("a release build: %v", err)
	}
	if len(d.written) != 0 {
		t.Errorf("an answer was written to a build that cannot take one: %v", d.written)
	}
}

// Without a gray-box launch the phone's refusal stands, with the remedy.
func TestAPhoneWithoutAGrayBoxRefuses(t *testing.T) {
	h, d := newBioPhone(true)
	d.gray = device.NewGrayBox() // launched the ordinary way: nothing heard
	_, err := bio(t, h, "match")
	if !errors.Is(err, mobiumdriver.ErrRealPhoneBiometric) {
		t.Fatalf("%v, want the phone's refusal", err)
	}
	if e, _ := mobiumerr.As(err); e == nil || !strings.Contains(e.Remedy, "GrayBox.authenticate") {
		t.Errorf("a sign-in's refusal does not name the gray box: %+v", e)
	}
	_, err = bio(t, h, "enroll")
	if e, _ := mobiumerr.As(err); e == nil || e.Remedy != "" {
		t.Errorf("enroll's refusal offers a remedy that cannot enroll: %+v", e)
	}
}
