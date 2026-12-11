package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// BiometricView is the result of app_biometric.
type BiometricView struct {
	Device string `json:"device"`
	// Kind is "face" or "fingerprint": the one this device can be shown.
	Kind     string `json:"kind"`
	Enrolled bool   `json:"enrolled"`
	// LockedOut is an emulator's sensor refusing every touch for now, after
	// too many that did not match.
	LockedOut bool `json:"locked_out,omitempty"`
	// Outcome is what the device made of a face or finger presented to it —
	// accepted, not recognized, failed (the prompt gave up) or locked out —
	// read back, and empty when nothing on screen could say. Whether the app
	// signed in is the app's to show.
	Outcome string `json:"outcome,omitempty"`
	Note    string `json:"note,omitempty"`
	// Through is "gray box" when the answer went to the app's gray box on a
	// real phone, not to the OS: the phone's own Face ID or fingerprint
	// sensor was never presented anything. Empty otherwise.
	Through string `json:"through,omitempty"`
	// Asking, on a phone with a gray-box app, says whether a sign-in is
	// waiting for an answer.
	Asking *bool `json:"asking,omitempty"`
}

func (h *Handlers) biometric(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	action := stringArg(args, "action")
	if action == "" {
		action = mobiumdriver.BioStatus
	}
	switch action {
	case mobiumdriver.BioStatus, mobiumdriver.BioEnroll, mobiumdriver.BioUnenroll, mobiumdriver.BioReset,
		mobiumdriver.BioMatch, mobiumdriver.BioNoMatch, mobiumdriver.BioCancel:
	default:
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "action must be status, enroll, unenroll, reset, "+
			"match, nomatch or cancel, not %q", action)
	}
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	b, ok := mobiumdriver.AsBiometrics(s.driver)
	if !ok {
		return nil, cannot(s, mobiumdriver.CapBiometric, "enroll or present a face or finger")
	}
	if action == mobiumdriver.BioCancel {
		// Only a gray box takes a cancel; a virtual device's prompt has its
		// own Cancel button.
		if res, ok, err := h.grayBoxBiometric(ctx, s, action, nil); ok {
			return res, err
		}
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "cancel answers an app's gray-box sign-in on a real "+
			"phone, and none is asking; on an emulator or a simulator, tap the prompt's Cancel button")
	}
	st, err := b.Biometric(ctx, action)
	if errors.Is(err, mobiumdriver.ErrRealPhoneBiometric) {
		if res, ok, gerr := h.grayBoxBiometric(ctx, s, action, err); ok {
			return res, gerr
		}
		// Enrollment and the sensor stay the owner's; a sign-in can go
		// through the gray box.
		if e, ok := mobiumerr.As(err); ok && !ownersAction(action) {
			err = e.WithRemedy(mobiumdriver.GrayBoxBiometricRemedy)
		}
	}
	if err != nil {
		return nil, err
	}
	if action == mobiumdriver.BioMatch || action == mobiumdriver.BioNoMatch || action == mobiumdriver.BioEnroll {
		// A sign-in that went through, or Settings visited, changes the
		// screen: the last map's refs may be gone.
		delete(h.refs, s.dev.Serial)
	}
	view := BiometricView{Device: s.dev.Serial, Kind: st.Kind, Enrolled: st.Enrolled, LockedOut: st.LockedOut, Outcome: st.Outcome, Note: st.Note}
	enrolled := "no " + st.Kind + " enrolled"
	if st.Enrolled {
		enrolled = "a " + st.Kind + " enrolled"
	}
	msg := enrolled
	if st.LockedOut && action == mobiumdriver.BioStatus {
		msg += "; the sensor is locked out after too many that did not match"
	}
	switch {
	case st.Outcome != "":
		msg = fmt.Sprintf("presented a %s: %s", st.Kind, st.Outcome)
	case action == mobiumdriver.BioMatch || action == mobiumdriver.BioNoMatch:
		msg = "presented a " + st.Kind
	}
	if st.Note != "" {
		msg += "; " + st.Note
	}
	return Result(msg, view), nil
}

// grayBoxBiometricWait is how long app_biometric waits for the gray-box app
// to say a sign-in is asking: a tap on the app's sign-in reaches its
// JavaScript a moment after the tap returns.
const grayBoxBiometricWait = 3 * time.Second

// grayBoxBiometricHook is the reserved hook GrayBox.authenticate answers.
const grayBoxBiometricHook = "mobium.biometric"

// grayBoxBiometric answers an app's gray-box sign-in on a real phone, where
// the OS can be presented nothing (decision 0011): the app, built with
// MOBIUM_GRAYBOX_BIOMETRICS and launched with gray_box, signs in through
// GrayBox.authenticate, which writes `biometric asking` to the device log and
// waits for this answer instead of drawing a prompt. ok is false when the
// session has no gray-box app to ask, and the phone's refusal stands.
//
// Every answer says it went to the app and not to the phone's sensor, so a
// transcript or a trace never reads as the OS's Face ID.
func (h *Handlers) grayBoxBiometric(ctx context.Context, s *session, action string, refusal error) (*ToolsCallResult, bool, error) {
	gb, ok := mobiumdriver.AsGrayBoxer(s.driver)
	if !ok {
		return nil, false, nil
	}
	g := gb.GrayBox()
	if g == nil || !g.On() {
		return nil, false, nil
	}
	if ownersAction(action) {
		return nil, true, refusal
	}
	wait := grayBoxBiometricWait
	if action == mobiumdriver.BioStatus {
		wait = 0
	}
	kind, asking := g.AwaitBiometricAsking(ctx, wait)
	if action == mobiumdriver.BioStatus {
		msg := "the gray-box app is not asking for a biometric"
		if asking {
			msg = "the gray-box app is asking for a " + kind + "; answer it with match, nomatch or cancel"
		}
		return Result(msg, BiometricView{Device: s.dev.Serial, Kind: kind, Through: "gray box", Asking: &asking}), true, nil
	}
	if !asking && refusal == nil {
		return nil, false, nil
	}
	if !asking {
		return nil, true, mobiumerr.New(mobiumerr.DeviceNotReady, "the app was launched with gray_box, but no sign-in is "+
			"asking for a biometric, so nothing was answered — start its sign-in first; and the app must sign in "+
			"with GrayBox.authenticate, in a build made with MOBIUM_GRAYBOX_BIOMETRICS=1, or the phone's own "+
			"prompt is up instead, which nothing outside the phone can answer").
			WithRemedy(mobiumdriver.GrayBoxBiometricRemedy)
	}
	answer, err := h.callHook(ctx, s, grayBoxBiometricHook, []string{action}, grayBoxHookLimit)
	if err != nil {
		return nil, true, err
	}
	if !answer.OK {
		return nil, true, mobiumerr.New(mobiumerr.DeviceNotReady, "the app's gray box did not take the answer: %s",
			uitree.OneLine(answer.Payload))
	}
	var reply struct {
		Outcome  string `json:"outcome"`
		Ended    bool   `json:"ended"`
		Failures int    `json:"failures"`
	}
	if err := json.Unmarshal([]byte(answer.Payload), &reply); err != nil {
		return nil, true, mobiumerr.New(mobiumerr.DeviceServer, "the app's gray box answered something unreadable: %s",
			uitree.OneLine(answer.Payload))
	}
	outcome, ok := grayBoxOutcomes[reply.Outcome]
	if !ok {
		outcome = reply.Outcome
	}
	// A sign-in that ended changes the screen: the last map's refs may be gone.
	delete(h.refs, s.dev.Serial)
	sensor := "Face ID"
	if kind != "face" {
		sensor = "fingerprint sensor"
	}
	presented := "presented a " + kind
	if action == mobiumdriver.BioCancel {
		presented = "canceled the sign-in"
	}
	msg := fmt.Sprintf("%s: %s — to the app, through its gray box (a real phone's %s is never presented)",
		presented, outcome, sensor)
	if !reply.Ended {
		msg += fmt.Sprintf("; the sign-in is still asking, after %d that did not match", reply.Failures)
	}
	return Result(msg, BiometricView{Device: s.dev.Serial, Kind: kind, Outcome: outcome, Through: "gray box",
		LockedOut: reply.Outcome == "lockout", Asking: boolPtr(!reply.Ended)}), true, nil
}

// grayBoxOutcomes maps the library's outcome words to app_biometric's.
var grayBoxOutcomes = map[string]string{
	"success":        mobiumdriver.BioAccepted,
	"not_recognized": mobiumdriver.BioNotRecognized,
	"lockout":        mobiumdriver.BioLockedOut,
	"user_cancel":    mobiumdriver.BioCanceled,
}

func boolPtr(b bool) *bool { return &b }

// ownersAction is an action on a phone's own sensor or enrollment, which
// stays its owner's: no gray box takes it.
func ownersAction(action string) bool {
	return action == mobiumdriver.BioEnroll || action == mobiumdriver.BioUnenroll || action == mobiumdriver.BioReset
}
