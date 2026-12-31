package mobiumdriver

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// iOS orientation, through WebDriverAgent's rotation endpoint.
//
// Its orientation endpoint is the WebDriver one, which may only answer
// "PORTRAIT" or "LANDSCAPE": it reads both landscapes as LANDSCAPE and both
// portraits as PORTRAIT, so setting the reverse landscape read back as the
// one it was not. The rotation endpoint reads the front app's interface
// orientation in degrees and tells all four apart, so it is the one used,
// both ways. Measured on an iPhone 15 Plus, iOS 26.6.2, in Safari: 270, 90
// and 0 each read back as set, and the window's size turned with them.
//
// Degrees are WebDriverAgent's device orientations: 270 is "landscape left",
// the home side on the right — the device turned counterclockwise, which is
// Android's first quarter turn and so this vocabulary's "landscape".
var iosRotationZ = map[string]int{
	OrientationPortrait:         0,
	OrientationLandscape:        270,
	OrientationPortraitReverse:  180,
	OrientationLandscapeReverse: 90,
}

// iosOrientationForZ is iosRotationZ backwards.
func iosOrientationForZ(z int) (string, error) {
	for mode, deg := range iosRotationZ {
		if deg == z {
			return mode, nil
		}
	}
	return "", mobiumerr.New(mobiumerr.DeviceServer, "WebDriverAgent reported a rotation of %d degrees, which "+
		"is not a quarter turn", z)
}

// Orientation reports which way the front app is turned. Whether rotation is
// locked cannot be read on iOS: locked is false here, and the tool says what
// that means.
func (w *WDA) Orientation(ctx context.Context) (string, bool, error) {
	var resp struct {
		Value struct {
			X, Y, Z int
		} `json:"value"`
	}
	if err := w.w3c.do(ctx, http.MethodGet, w.w3c.sessionPath("/rotation"), nil, &resp); err != nil {
		return "", false, fmt.Errorf("read the orientation: %w", err)
	}
	mode, err := iosOrientationForZ(resp.Value.Z)
	return mode, false, err
}

// orientationWait is how long a turn has to show in what the app reports.
var orientationWait = 2 * time.Second

// SetOrientation turns the front app and reads it back.
//
// An app that supports only some orientations is not turned, and
// WebDriverAgent says so: MobiumApp, portrait only, answered "Unable To
// Rotate Device" and stayed upright. So does a Face ID iPhone asked for
// portrait-reverse, which iOS does not offer on one, even in Safari. Both are
// refused as Android's pinned activity is, with the likeliest cause offered
// rather than asserted.
func (w *WDA) SetOrientation(ctx context.Context, mode string) error {
	if mode == OrientationAuto {
		return mobiumerr.New(mobiumerr.Unsupported, "iOS has nothing that hands rotation back to the device from "+
			"outside: an orientation set here holds until the device is physically turned")
	}
	z, ok := iosRotationZ[mode]
	if !ok {
		_, err := OrientationQuarter(mode)
		return err
	}
	// The turn is waited for, not read once: Safari brought back from the
	// background answered still portrait at once, three times in three, and
	// was taken back; a second later the same request turned it. An app that
	// cannot turn costs the wait, and is refused as before. CHALLENGES 289.
	var setErr, readErr error
	var got string
	deadline := time.Now().Add(orientationWait)
	sent := false
	for {
		// Sent again only while WebDriverAgent refuses it; one it took is
		// read until it shows, so a refused turn is asked for once and taken
		// back once.
		if !sent {
			setErr = w.sendRotation(ctx, z)
			sent = setErr == nil
		}
		got, _, readErr = w.Orientation(ctx)
		if setErr == nil && readErr == nil && got == mode {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if readErr != nil {
		return mobiumerr.New(mobiumerr.NotConfirmed, "asked for %s and could not read the orientation back: %w",
			mode, readErr)
	}
	// The app did not turn, but the request did not go away: WebDriverAgent
	// sets the device's orientation, and the next app opened in it. Settings,
	// portrait only, refused landscape on the iPhone 15 Plus and stayed
	// upright; Wikipedia, launched next, came up in landscape, and so did
	// everything after it until the phone was turned by hand. So the request
	// is taken back, to where the app stayed, before the refusal.
	if back, ok := iosRotationZ[got]; ok {
		_ = w.sendRotation(ctx, back)
	}
	cause := "an app that supports only some orientations, which cannot be turned from outside"
	remedy := "use an app that turns, or turn the device by hand"
	if w.phone != nil {
		// devicectl reported the lock off with it on (CHALLENGES 453).
		cause += ", or the phone's Rotation Lock, which Control Center sets and nothing outside the phone reads"
		remedy = "turn Rotation Lock off in Control Center, or use an app that turns"
	}
	if mode == OrientationPortraitReverse {
		cause, remedy = "that a Face ID iPhone never turns upside down, in any app", "use another orientation"
	}
	return mobiumerr.New(mobiumerr.NotConfirmed, "asked for %s and the app in front is still %s, and the request "+
		"was taken back so the next app is not turned. The usual cause is %s", mode, got, cause).
		WithRemedy(remedy).
		WithDetail("orientation", got)
}

// sendRotation asks for a turn, on a phone too: devicectl's `device
// orientation set` took longer with each one, up to 29 s. CHALLENGES 569.
func (w *WDA) sendRotation(ctx context.Context, z int) error {
	defer w.withoutIdleWaits(ctx)()
	return w.w3c.do(ctx, http.MethodPost, w.w3c.sessionPath("/rotation"),
		map[string]interface{}{"x": 0, "y": 0, "z": z}, nil)
}

// withoutIdleWaits shortens WebDriverAgent's waits for the app to be still,
// and returns what puts them back. In an app that never is, they held each
// turn 12 s, and the turn is read back here anyway. CHALLENGES 569.
func (w *WDA) withoutIdleWaits(ctx context.Context) func() {
	const idle, coolOff = "waitForIdleTimeout", "animationCoolOffTimeout"
	path := w.w3c.sessionPath("/appium/settings")
	var got struct {
		Value map[string]interface{} `json:"value"`
	}
	if err := w.w3c.do(ctx, http.MethodGet, path, nil, &got); err != nil || got.Value[idle] == nil || got.Value[coolOff] == nil {
		return func() {}
	}
	set := func(ctx context.Context, idleFor, coolFor interface{}) {
		_ = w.w3c.do(ctx, http.MethodPost, path, map[string]interface{}{
			"settings": map[string]interface{}{idle: idleFor, coolOff: coolFor},
		}, nil)
	}
	set(ctx, 0.5, 0)
	return func() {
		back, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		set(back, got.Value[idle], got.Value[coolOff])
	}
}

// SaveOrientation keeps the device's orientation as it is and returns the
// undo that turns it back. iOS keeps no lock that can be read, and a turn
// made here holds until the phone is turned by hand, so the angle is all
// there is to keep. An app in front that refuses it is taken back to where
// it stayed, as any refused turn is.
func (w *WDA) SaveOrientation(ctx context.Context) (func(context.Context) error, error) {
	mode, _, err := w.Orientation(ctx)
	if err != nil {
		return nil, err
	}
	// Sent even when the app in front reads it already: a portrait-only app,
	// the home screen too, reads portrait over a phone still turned, and the
	// next app that turns opened sideways (CHALLENGES 453).
	return func(ctx context.Context) error {
		return w.SetOrientation(ctx, mode)
	}, nil
}
