package device

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// Accessibility settings, one vocabulary for every platform that has them.
//
// Each is written the way the platform stores it and confirmed by reading it
// back, and each change comes with an undo that restores the exact raw values
// found — an unset key is deleted again rather than written as a default,
// since on a freshly booted emulator most of these are unset, not off; after
// its off value is written, so the running system hears it (unsetMeans). What
// each write reaches was measured, not assumed: on a Pixel 7 AVD (API 35)
// every Android one was confirmed by Android's own Accessibility screens and
// by MobiumApp's Accessibility Demo, and on an iPhone 17 Pro simulator every
// iOS one by the Settings app and the demo, live, on 2026-09-26.
const (
	AXReduceMotion              = "reduce_motion"
	AXBoldText                  = "bold_text"
	AXIncreaseContrast          = "increase_contrast"
	AXReduceTransparency        = "reduce_transparency"
	AXButtonShapes              = "button_shapes"
	AXDifferentiateWithoutColor = "differentiate_without_color"
	AXInvertColors              = "invert_colors"
	AXGrayscale                 = "grayscale"
	// AXTextSize is iOS's Dynamic Type, a named category.
	AXTextSize = "text_size"
	// AXTextScale is Android's font scale, a number. The two are not the
	// same thing under two names: iOS picks from categories and Android
	// multiplies, and mapping one onto the other would be a guess.
	AXTextScale = "text_scale"
	// AXScreenReader is TalkBack on Android and VoiceOver on an iPhone. It
	// changes how the device answers touch, so it is a setting like the
	// rest: confirmed by reading it back, and put back when the session ends.
	AXScreenReader = "screen_reader"
)

// AXSettings is every setting, in the order they are reported.
var AXSettings = []string{
	AXReduceMotion, AXBoldText, AXIncreaseContrast, AXReduceTransparency, AXButtonShapes,
	AXDifferentiateWithoutColor, AXInvertColors, AXGrayscale, AXTextSize, AXTextScale,
	AXScreenReader,
}

// AXOn and AXOff are the values of every setting that is a switch.
const (
	AXOn  = "on"
	AXOff = "off"
)

// IOSTextSizes are the categories iOS offers, smallest first; "large" is the
// default.
var IOSTextSizes = []string{
	"extra-small", "small", "medium", "large", "extra-large", "extra-extra-large",
	"extra-extra-extra-large", "accessibility-medium", "accessibility-large",
	"accessibility-extra-large", "accessibility-extra-extra-large",
	"accessibility-extra-extra-extra-large",
}

// AXUndo puts a setting back exactly as it was found.
type AXUndo func(context.Context) error

// switchValue reads "on" or "off" from a caller, refusing anything else.
func switchValue(name, value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case AXOn, "true", "1", "yes":
		return true, nil
	case AXOff, "false", "0", "no":
		return false, nil
	}
	return false, mobiumerr.New(mobiumerr.InvalidArgument, "%s is a switch: give %q or %q, not %q", name, AXOn, AXOff, value)
}

func onOff(b bool) string {
	if b {
		return AXOn
	}
	return AXOff
}

// ---- Android ---------------------------------------------------------------

// androidKey is one row of `settings`.
type androidKey struct{ namespace, key string }

var (
	animationScales = []androidKey{
		{"global", "animator_duration_scale"},
		{"global", "transition_animation_scale"},
		{"global", "window_animation_scale"},
	}
	boldTextKey  = androidKey{"secure", "font_weight_adjustment"}
	contrastKey  = androidKey{"secure", "high_text_contrast_enabled"}
	inversionKey = androidKey{"secure", "accessibility_display_inversion_enabled"}
	daltonOnKey  = androidKey{"secure", "accessibility_display_daltonizer_enabled"}
	daltonKey    = androidKey{"secure", "accessibility_display_daltonizer"}
	fontScaleKey = androidKey{"system", "font_scale"}
)

// boldTextWeight is what Android's own Bold text switch writes.
const boldTextWeight = "300"

// androidLacks names what Android has no setting for, and what to use
// instead where there is something.
var androidLacks = map[string]string{
	AXReduceTransparency:        "Android has no Reduce Transparency setting",
	AXButtonShapes:              "Android has no Button Shapes setting",
	AXDifferentiateWithoutColor: "Android has no Differentiate Without Color setting",
	AXTextSize:                  "Android sizes text by a scale, not a category — use text_scale, such as 1.3",
}

// rawGet reads one setting, "null" when it is unset.
func (a *ADB) rawGet(ctx context.Context, k androidKey) (string, error) {
	out, err := a.Shell(ctx, "settings", "get", k.namespace, k.key)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// unsetMeans is what the running system takes an unset key to mean — the
// value Android's own switch writes for off. Deleting a key does not tell the
// system anything: on a Pixel 8 Pro, Android 17, bold text put on and then
// deleted read back unset while the configuration still said
// fontWeightAdjustment=300, and the phone's text stayed bold after the
// session had "put it back". So an unset key is restored by writing this
// first, which the system hears, and then deleting it, which leaves the row
// exactly as found; measured: unset, and fontWeightAdjustment=0.
// CHALLENGES 143.
var unsetMeans = map[androidKey]string{
	boldTextKey:        "0",
	contrastKey:        "0",
	inversionKey:       "0",
	daltonOnKey:        "0",
	fontScaleKey:       "1.0",
	animationScales[0]: "1.0",
	animationScales[1]: "1.0",
	animationScales[2]: "1.0",
}

// liveMeans is what the window's configuration shows once the system has
// heard a key written to what unset means. The write and the delete went
// out back to back, and the system read the key after the delete, found
// nothing and kept the old value: on the Android 15 emulator the session
// ended with font_weight_adjustment unset and fontWeightAdjustment=300 on
// screen minutes later, the text still bold. So the delete waits for this.
// CHALLENGES 266.
var liveMeans = map[androidKey]string{
	boldTextKey:  "fontWeightAdjustment=0",
	fontScaleKey: "fontScale=1.0",
}

// liveWait is how long a restore waits for the system to show what it wrote
// before deleting the key regardless.
const liveWait = 3 * time.Second

func (a *ADB) rawPut(ctx context.Context, k androidKey, v string) error {
	if v == "null" {
		if off, ok := unsetMeans[k]; ok {
			if _, err := a.Shell(ctx, "settings", "put", k.namespace, k.key, off); err != nil {
				return err
			}
			if want, ok := liveMeans[k]; ok {
				a.awaitWindowConfig(ctx, want)
			}
		}
		_, err := a.Shell(ctx, "settings", "delete", k.namespace, k.key)
		return err
	}
	_, err := a.Shell(ctx, "settings", "put", k.namespace, k.key, shellQuote(v))
	return err
}

// awaitWindowConfig waits, up to liveWait, until the window manager's
// configuration shows want.
func (a *ADB) awaitWindowConfig(ctx context.Context, want string) {
	deadline := time.Now().Add(liveWait)
	for time.Now().Before(deadline) {
		out, err := a.Shell(ctx, "dumpsys", "window")
		if err == nil && strings.Contains(string(out), want) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// snapshot reads keys as they are, for an undo that restores them exactly.
func (a *ADB) snapshot(ctx context.Context, keys []androidKey) (AXUndo, error) {
	was := make([]string, len(keys))
	for i, k := range keys {
		v, err := a.rawGet(ctx, k)
		if err != nil {
			return nil, err
		}
		was[i] = v
	}
	return func(ctx context.Context) error {
		for i, k := range keys {
			if err := a.rawPut(ctx, k, was[i]); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

func isZero(v string) bool {
	f, err := strconv.ParseFloat(v, 64)
	return err == nil && f == 0
}

// AccessibilitySetting reads one setting in the shared vocabulary.
func (a *ADB) AccessibilitySetting(ctx context.Context, name string) (string, error) {
	if reason, ok := androidLacks[name]; ok {
		return "", mobiumerr.New(mobiumerr.Unsupported, "%s", reason)
	}
	switch name {
	case AXReduceMotion:
		// Android's own Remove animations switch sets all three to zero, and
		// an app asking whether motion is reduced reads the animator scale.
		for _, k := range animationScales {
			v, err := a.rawGet(ctx, k)
			if err != nil {
				return "", err
			}
			if !isZero(v) {
				return AXOff, nil
			}
		}
		return AXOn, nil
	case AXBoldText:
		v, err := a.rawGet(ctx, boldTextKey)
		if err != nil {
			return "", err
		}
		n, _ := strconv.Atoi(v)
		return onOff(n > 0), nil
	case AXIncreaseContrast, AXInvertColors:
		k := contrastKey
		if name == AXInvertColors {
			k = inversionKey
		}
		v, err := a.rawGet(ctx, k)
		if err != nil {
			return "", err
		}
		return onOff(v == "1"), nil
	case AXGrayscale:
		on, err := a.rawGet(ctx, daltonOnKey)
		if err != nil {
			return "", err
		}
		mode, err := a.rawGet(ctx, daltonKey)
		if err != nil {
			return "", err
		}
		// Grayscale is color correction switched on in its monochrome mode,
		// 0; the other modes correct for a kind of color blindness instead.
		return onOff(on == "1" && mode == "0"), nil
	case AXTextScale:
		v, err := a.rawGet(ctx, fontScaleKey)
		if err != nil {
			return "", err
		}
		if v == "null" {
			return "1.0", nil
		}
		return v, nil
	case AXScreenReader:
		return a.screenReader(ctx)
	}
	return "", unknownAXSetting(name)
}

// SetAccessibilitySetting changes one setting, confirms it by reading it
// back, and returns how to put it back.
//
// Bold text and the text scale are configuration changes on Android: a
// running app's activity is recreated, which on MobiumApp meant returning
// to its home screen. A caller's refs are stale afterwards either way.
func (a *ADB) SetAccessibilitySetting(ctx context.Context, name, value string) (AXUndo, error) {
	if reason, ok := androidLacks[name]; ok {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "%s", reason)
	}
	if name == AXScreenReader {
		on, err := switchValue(name, value)
		if err != nil {
			return nil, err
		}
		return a.setScreenReader(ctx, on)
	}
	var keys []androidKey
	var writes map[androidKey]string
	var want string
	switch name {
	case AXReduceMotion:
		on, err := switchValue(name, value)
		if err != nil {
			return nil, err
		}
		keys, writes = animationScales, map[androidKey]string{}
		for _, k := range animationScales {
			writes[k] = map[bool]string{true: "0", false: "1.0"}[on]
		}
		want = onOff(on)
	case AXBoldText:
		on, err := switchValue(name, value)
		if err != nil {
			return nil, err
		}
		if sdk, err := a.sdkLevel(ctx); err == nil && sdk < 31 {
			return nil, mobiumerr.New(mobiumerr.Unsupported, "Bold text arrived in Android 12 (API 31); this device is API %d", sdk)
		}
		keys = []androidKey{boldTextKey}
		writes = map[androidKey]string{boldTextKey: map[bool]string{true: boldTextWeight, false: "0"}[on]}
		want = onOff(on)
	case AXIncreaseContrast, AXInvertColors:
		on, err := switchValue(name, value)
		if err != nil {
			return nil, err
		}
		k := contrastKey
		if name == AXInvertColors {
			k = inversionKey
		}
		keys = []androidKey{k}
		writes = map[androidKey]string{k: map[bool]string{true: "1", false: "0"}[on]}
		want = onOff(on)
	case AXGrayscale:
		on, err := switchValue(name, value)
		if err != nil {
			return nil, err
		}
		keys = []androidKey{daltonOnKey, daltonKey}
		writes = map[androidKey]string{daltonOnKey: "0"}
		if on {
			writes = map[androidKey]string{daltonOnKey: "1", daltonKey: "0"}
		}
		want = onOff(on)
	case AXTextScale:
		f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		// Android's own slider runs 0.85 to 2.0; outside a wider margin
		// than that is a typo rather than a test.
		if err != nil || f < 0.5 || f > 3 {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "text_scale is a number from 0.5 to 3, such as 1.3 — got %q", value)
		}
		want = strconv.FormatFloat(f, 'f', -1, 64)
		keys = []androidKey{fontScaleKey}
		writes = map[androidKey]string{fontScaleKey: want}
	default:
		return nil, unknownAXSetting(name)
	}

	undo, err := a.snapshot(ctx, keys)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		if v, ok := writes[k]; ok {
			if err := a.rawPut(ctx, k, v); err != nil {
				return undo, err
			}
		}
	}
	got, err := a.AccessibilitySetting(ctx, name)
	if err != nil {
		return undo, err
	}
	if !sameAXValue(name, got, want) {
		return undo, mobiumerr.New(mobiumerr.NotConfirmed, "asked for %s %s and the device reports %s", name, want, got)
	}
	return undo, nil
}

// sdkLevel is the device's API level.
func (a *ADB) sdkLevel(ctx context.Context) (int, error) {
	out, err := a.Shell(ctx, "getprop", "ro.build.version.sdk")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

// ---- iOS simulator ---------------------------------------------------------

// iosAXKeys are the switches kept in the simulator's com.apple.Accessibility
// defaults. Found by flipping each in the simulator's Settings app and
// diffing the domain; a write reached a running app live.
var iosAXKeys = map[string]string{
	AXReduceMotion:              "ReduceMotionEnabled",
	AXBoldText:                  "EnhancedTextLegibilityEnabled",
	AXReduceTransparency:        "EnhancedBackgroundContrastEnabled",
	AXButtonShapes:              "ButtonShapesEnabled",
	AXDifferentiateWithoutColor: "DifferentiateWithoutColor",
}

// simulatorLacks names what the simulator will not do here, and why.
var simulatorLacks = map[string]string{
	AXInvertColors: "Smart Invert is not set on a simulator: the Settings app writes a display filter " +
		"in a second domain as well as the switch, and no screenshot shows a display filter, so " +
		"nothing could confirm the screen inverted — turn it on in the simulator's Settings > " +
		"Accessibility > Display & Text Size",
	AXGrayscale: "the iOS simulator has no Color Filters, so there is no grayscale to set",
	AXTextScale: "iOS sizes text by a category, not a scale — use text_size, such as accessibility-large",
}

const accessibilityDomain = "com.apple.Accessibility"

// contrastKeys are what `simctl ui increase_contrast` writes.
var contrastKeys = []string{"DarkenSystemColors", "PointerIncreasedContrastEnabled"}

// snapshotDefaults reads boolean keys as they are, absent included, for an
// undo that puts each back exactly.
func (s *Simctl) snapshotDefaults(ctx context.Context, keys []string) (AXUndo, error) {
	type was struct{ value, present bool }
	found := make([]was, len(keys))
	for i, k := range keys {
		v, present, err := s.defaultsBool(ctx, k)
		if err != nil {
			return nil, err
		}
		found[i] = was{v, present}
	}
	return func(ctx context.Context) error {
		for i, k := range keys {
			var err error
			if !found[i].present {
				_, err = s.Run(ctx, "spawn", s.UDID, "defaults", "delete", accessibilityDomain, k)
			} else {
				_, err = s.Run(ctx, "spawn", s.UDID, "defaults", "write", accessibilityDomain, k, "-bool", strconv.FormatBool(found[i].value))
			}
			if err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// defaultsBool reads one switch, absent meaning off.
func (s *Simctl) defaultsBool(ctx context.Context, key string) (value, present bool, err error) {
	out, err := s.Run(ctx, "spawn", s.UDID, "defaults", "read", accessibilityDomain, key)
	if err != nil {
		if defaultsKeyMissing(err) {
			return false, false, nil
		}
		return false, false, err
	}
	return strings.TrimSpace(string(out)) == "1", true, nil
}

// defaultsKeyMissing reports a read of a key never written. iOS 26 says
// the pair "does not exist"; iOS 27 "Could not find key" (CHALLENGES 458).
func defaultsKeyMissing(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "does not exist") || strings.Contains(msg, "Could not find key")
}

// AccessibilitySetting reads one setting in the shared vocabulary.
func (s *Simctl) AccessibilitySetting(ctx context.Context, name string) (string, error) {
	if reason, ok := simulatorLacks[name]; ok {
		return "", mobiumerr.New(mobiumerr.Unsupported, "%s", reason)
	}
	switch name {
	case AXIncreaseContrast:
		out, err := s.Run(ctx, "ui", s.UDID, "increase_contrast")
		if err != nil {
			return "", err
		}
		return onOff(strings.TrimSpace(string(out)) == "enabled"), nil
	case AXTextSize:
		out, err := s.Run(ctx, "ui", s.UDID, "content_size")
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	}
	key, ok := iosAXKeys[name]
	if !ok {
		return "", unknownAXSetting(name)
	}
	v, _, err := s.defaultsBool(ctx, key)
	if err != nil {
		return "", err
	}
	return onOff(v), nil
}

// SetAccessibilitySetting changes one setting, confirms it by reading it
// back, and returns how to put it back.
func (s *Simctl) SetAccessibilitySetting(ctx context.Context, name, value string) (AXUndo, error) {
	if reason, ok := simulatorLacks[name]; ok {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "%s", reason)
	}
	var undo AXUndo
	var want string
	switch name {
	case AXIncreaseContrast:
		on, err := switchValue(name, value)
		if err != nil {
			return nil, err
		}
		was, err := s.AccessibilitySetting(ctx, name)
		if err != nil {
			return nil, err
		}
		set := func(ctx context.Context, v string) error {
			_, err := s.Run(ctx, "ui", s.UDID, "increase_contrast", map[string]string{AXOn: "enabled", AXOff: "disabled"}[v])
			return err
		}
		// simctl stores Increase Contrast in two keys, and turning it off
		// writes both as 0 where they had been absent: the setting reads the
		// same, the domain does not. They are put back raw after simctl has
		// switched it, which is what tells a running app.
		raw, err := s.snapshotDefaults(ctx, contrastKeys)
		if err != nil {
			return nil, err
		}
		undo = func(ctx context.Context) error {
			if err := set(ctx, was); err != nil {
				return err
			}
			return raw(ctx)
		}
		want = onOff(on)
		if err := set(ctx, want); err != nil {
			return undo, err
		}
	case AXTextSize:
		want = strings.ToLower(strings.TrimSpace(value))
		known := false
		for _, c := range IOSTextSizes {
			known = known || c == want
		}
		if !known {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "text_size is one of %s — got %q",
				strings.Join(IOSTextSizes, ", "), value)
		}
		was, err := s.AccessibilitySetting(ctx, name)
		if err != nil {
			return nil, err
		}
		undo = func(ctx context.Context) error {
			_, err := s.Run(ctx, "ui", s.UDID, "content_size", was)
			return err
		}
		if _, err := s.Run(ctx, "ui", s.UDID, "content_size", want); err != nil {
			return undo, err
		}
	default:
		key, ok := iosAXKeys[name]
		if !ok {
			return nil, unknownAXSetting(name)
		}
		on, err := switchValue(name, value)
		if err != nil {
			return nil, err
		}
		was, present, err := s.defaultsBool(ctx, key)
		if err != nil {
			return nil, err
		}
		undo = func(ctx context.Context) error {
			if !present {
				_, err := s.Run(ctx, "spawn", s.UDID, "defaults", "delete", accessibilityDomain, key)
				return err
			}
			_, err := s.Run(ctx, "spawn", s.UDID, "defaults", "write", accessibilityDomain, key, "-bool", strconv.FormatBool(was))
			return err
		}
		want = onOff(on)
		if _, err := s.Run(ctx, "spawn", s.UDID, "defaults", "write", accessibilityDomain, key, "-bool", strconv.FormatBool(on)); err != nil {
			return undo, err
		}
	}
	got, err := s.AccessibilitySetting(ctx, name)
	if err != nil {
		return undo, err
	}
	if !sameAXValue(name, got, want) {
		return undo, mobiumerr.New(mobiumerr.NotConfirmed, "asked for %s %s and the simulator reports %s", name, want, got)
	}
	return undo, nil
}

// sameAXValue compares a read-back with what was asked for: numerically for
// a scale, since Android may store 1.30 for 1.3.
func sameAXValue(name, got, want string) bool {
	if name == AXTextScale {
		g, e1 := strconv.ParseFloat(got, 64)
		w, e2 := strconv.ParseFloat(want, 64)
		return e1 == nil && e2 == nil && g == w
	}
	return got == want
}

func unknownAXSetting(name string) error {
	return mobiumerr.New(mobiumerr.InvalidArgument, "unknown accessibility setting %q — one of %s",
		name, strings.Join(AXSettings, ", "))
}

// ---- Android's screen reader -------------------------------------------------

// TalkBack is on when its service is among the enabled ones, and Android
// says so by binding it and turning touch exploration on, a second or two
// after the setting is written. Measured on the Android 15 emulator and a
// Pixel 8 Pro on Android 17 (screen-reader.sh, CHALLENGES 208 and 348).
const talkBackService = "com.google.android.marvin.talkback/com.google.android.marvin.talkback.TalkBackService"

var (
	a11yServicesKey = androidKey{"secure", "enabled_accessibility_services"}
	a11yEnabledKey  = androidKey{"secure", "accessibility_enabled"}
)

// screenReaderWait bounds waiting for TalkBack to come up or go: up to 30
// seconds on the first enable after a boot, measured.
const screenReaderWait = 30 * time.Second

func (a *ADB) talkBackInstalled(ctx context.Context) (bool, error) {
	out, err := a.Shell(ctx, "pm", "path", "com.google.android.marvin.talkback")
	if err != nil {
		return false, err
	}
	return strings.Contains(string(out), "package:"), nil
}

// noTalkBack is the refusal on a device without Google's TalkBack.
const noTalkBack = "this device has no TalkBack (com.google.android.marvin.talkback) — a Fire TV's screen " +
	"reader is VoiceView and a Samsung phone's is its own TalkBack, neither of which Mobium sets yet"

func (a *ADB) screenReader(ctx context.Context) (string, error) {
	ok, err := a.talkBackInstalled(ctx)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", mobiumerr.New(mobiumerr.Unsupported, "%s", noTalkBack)
	}
	v, err := a.rawGet(ctx, a11yServicesKey)
	if err != nil {
		return "", err
	}
	return onOff(hasService(v, talkBackService)), nil
}

// hasService says whether a colon-separated service list holds svc.
func hasService(list, svc string) bool {
	for _, s := range strings.Split(list, ":") {
		if strings.EqualFold(strings.TrimSpace(s), svc) {
			return true
		}
	}
	return false
}

// withService is list with svc added or taken out, the others kept in order.
func withService(list, svc string, on bool) string {
	var out []string
	for _, s := range strings.Split(list, ":") {
		s = strings.TrimSpace(s)
		if s == "" || s == "null" || strings.EqualFold(s, svc) {
			continue
		}
		out = append(out, s)
	}
	if on {
		out = append(out, svc)
	}
	return strings.Join(out, ":")
}

// talkBackState is what the accessibility manager says: whether TalkBack is
// bound, and whether touch exploration is on.
func (a *ADB) talkBackState(ctx context.Context) (bound, exploring bool, err error) {
	out, err := a.Shell(ctx, "dumpsys", "accessibility")
	if err != nil {
		return false, false, err
	}
	s := string(out)
	if i := strings.Index(s, "Bound services:{"); i >= 0 {
		rest := s[i:]
		if j := strings.Index(rest, "Enabled services"); j >= 0 {
			rest = rest[:j]
		}
		bound = strings.Contains(rest, "label=TalkBack")
	}
	exploring = strings.Contains(s, "touchExplorationEnabled=true")
	return bound, exploring, nil
}

// awaitTalkBack waits until TalkBack is bound with touch exploration on, or
// gone with it off.
func (a *ADB) awaitTalkBack(ctx context.Context, on bool) bool {
	deadline := time.Now().Add(screenReaderWait)
	for {
		bound, exploring, err := a.talkBackState(ctx)
		if err == nil && bound == on && exploring == on {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// setScreenReader turns TalkBack on or off, waits for Android to bind or
// unbind it, and returns how to put both keys back as they were found.
func (a *ADB) setScreenReader(ctx context.Context, on bool) (AXUndo, error) {
	ok, err := a.talkBackInstalled(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "%s", noTalkBack)
	}
	was, err := a.rawGet(ctx, a11yServicesKey)
	if err != nil {
		return nil, err
	}
	wasEnabled, err := a.rawGet(ctx, a11yEnabledKey)
	if err != nil {
		return nil, err
	}
	undo := func(ctx context.Context) error {
		if err := a.rawPut(ctx, a11yServicesKey, was); err != nil {
			return err
		}
		// While TalkBack unbinds the system writes accessibility_enabled
		// itself: on the Pixel 8 Pro it was 1 again after the phone's 0 had
		// been put back (CHALLENGES 348). So it is put back once TalkBack
		// is as found, and read back, three times at most.
		a.awaitTalkBack(ctx, hasService(was, talkBackService))
		for i := 0; i < 3; i++ {
			if err := a.rawPut(ctx, a11yEnabledKey, wasEnabled); err != nil {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
			if got, err := a.rawGet(ctx, a11yEnabledKey); err == nil && got == wasEnabled {
				return nil
			}
		}
		return mobiumerr.New(mobiumerr.NotConfirmed, "accessibility_enabled did not stay at %s after the screen reader was put back", wasEnabled)
	}
	list := withService(was, talkBackService, on)
	if list == "" {
		err = a.rawPut(ctx, a11yServicesKey, "")
	} else {
		err = a.rawPut(ctx, a11yServicesKey, list)
	}
	if err != nil {
		return undo, err
	}
	if on {
		if err := a.rawPut(ctx, a11yEnabledKey, "1"); err != nil {
			return undo, err
		}
	}
	if !a.awaitTalkBack(ctx, on) {
		return undo, mobiumerr.New(mobiumerr.NotConfirmed,
			"wrote TalkBack %s and Android did not %s it within %s", onOff(on),
			map[bool]string{true: "bind", false: "unbind"}[on], screenReaderWait)
	}
	return undo, nil
}
