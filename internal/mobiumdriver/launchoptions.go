package mobiumdriver

import (
	"context"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// LaunchOptions are what an app is started with beyond its id.
type LaunchOptions struct {
	// Fresh stops the app first, so it starts as a new process. Arguments
	// and extras reach only a process that starts.
	Fresh bool
	// Arguments and Environment are iOS's launch arguments and environment.
	Arguments   []string
	Environment map[string]string
	// Activity, Action, Data and Extras are Android's intent.
	Activity string
	Action   string
	Data     string
	Extras   map[string]interface{}
	// Timed asks Android how long the activity took to draw.
	Timed bool
}

func (o LaunchOptions) ios() bool { return len(o.Arguments) > 0 || len(o.Environment) > 0 }
func (o LaunchOptions) android() bool {
	return o.Activity != "" || o.Action != "" || o.Data != "" || len(o.Extras) > 0
}

// OptionLauncher is implemented by backends that can start an app with
// launch options.
type OptionLauncher interface {
	LaunchOptions(ctx context.Context, app string, o LaunchOptions) (*device.LaunchTiming, error)
}

// AsOptionLauncher returns the driver's launch-with-options support, if any.
func AsOptionLauncher(d Driver) (OptionLauncher, bool) {
	l, ok := d.(OptionLauncher)
	return l, ok && has(d, CapApps)
}

// LaunchOptions starts an Android app with an intent: a named activity,
// action, data and typed extras, through `am start` (-S when fresh, -W when
// timed). An Android app has no launch arguments or environment.
func (a *Android) LaunchOptions(ctx context.Context, app string, o LaunchOptions) (*device.LaunchTiming, error) {
	return androidLaunchOptions(ctx, a.adb, app, o)
}

// LaunchOptions is Android's, as for the dump driver.
func (u *UIA2) LaunchOptions(ctx context.Context, app string, o LaunchOptions) (*device.LaunchTiming, error) {
	u.filled = filledField{}
	return androidLaunchOptions(ctx, u.adb, app, o)
}

func androidLaunchOptions(ctx context.Context, adb *device.ADB, app string, o LaunchOptions) (*device.LaunchTiming, error) {
	if o.ios() {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "an Android app has no launch arguments or "+
			"environment; it reads its intent").
			WithRemedy("pass extras (and action, data or activity) instead")
	}
	opts, err := device.IntentOpts(o.Action, o.Data, o.Extras)
	if err != nil {
		return nil, err
	}
	if o.Fresh || o.android() {
		opts = append([]string{"-S"}, opts...)
	}
	return adb.LaunchSpec(ctx, app, device.Launch{Activity: o.Activity, Opts: opts, Wait: o.Timed})
}

// LaunchOptions starts an iOS app with launch arguments and environment,
// alongside the session's own language and time zone. Stopped first: a
// running app brought to the front keeps the arguments it started with.
func (w *WDA) LaunchOptions(ctx context.Context, app string, o LaunchOptions) (*device.LaunchTiming, error) {
	if o.android() {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "an iOS app has no intent, activity or extras; "+
			"it reads its launch arguments and environment").
			WithRemedy("pass arguments or environment instead")
	}
	if o.Timed {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "an iOS launch is not timed here: nothing "+
			"WebDriverAgent reports says when the app drew its first frame")
	}
	_ = w.Terminate(ctx, app)
	return nil, w.launchWithExtra(ctx, app, w.pinnedLocale(app), w.sessionZone(), o.Arguments, o.Environment)
}
