package mobiumdriver

import (
	"context"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// A phone's accessibility settings that Xcode 27.1's devicectl reads and
// sets, in one call each rather than a visit to Settings (CHALLENGES 452).
// The rest, and these on an older Xcode, go through Settings (wdaaxphone.go).

// phoneAXOptions is each such setting's option to `device settings
// appearance`.
var phoneAXOptions = map[string]string{
	device.AXReduceMotion:       "--reduce-motion",
	device.AXIncreaseContrast:   "--increase-contrast",
	device.AXReduceTransparency: "--reduce-transparency",
	device.AXTextSize:           "--text-size",
}

// phoneAXValue picks a setting out of devicectl's answer, or "" when it is
// missing or in a form not read.
func phoneAXValue(a device.PhoneAppearance, name string) string {
	var sw *bool
	switch name {
	case device.AXReduceMotion:
		sw = a.ReduceMotion
	case device.AXIncreaseContrast:
		sw = a.IncreaseContrast
	case device.AXReduceTransparency:
		sw = a.ReduceTransparency
	case device.AXTextSize:
		return a.TextSize
	}
	if sw == nil {
		return ""
	}
	if *sw {
		return device.AXOn
	}
	return device.AXOff
}

// devicectlAX reports whether a setting is read through devicectl here, and
// its value when it is. A switch devicectl reports in a form not read falls
// back to Settings; a text size has no such route.
func (w *WDA) devicectlAX(ctx context.Context, name string) (string, bool, error) {
	if _, ok := phoneAXOptions[name]; !ok || !w.phone.Supports(ctx, "settings", "appearance") {
		return "", false, nil
	}
	a, err := w.phone.Appearance(ctx)
	if err != nil {
		return "", true, err
	}
	v := phoneAXValue(a, name)
	if v != "" {
		return v, true, nil
	}
	if name == device.AXTextSize {
		return "", true, mobiumerr.New(mobiumerr.Unsupported, "devicectl did not report the text size in a form "+
			"Mobium reads — set it in Settings > Accessibility > Display & Text Size > Larger Text")
	}
	return "", false, nil
}

// setDevicectlAX changes a setting through devicectl and reads it back. The
// undo sets what was found the same way; a text size puts back Larger
// Accessibility Sizes too, which an accessibility size turns on.
func (w *WDA) setDevicectlAX(ctx context.Context, name, value string) (device.AXUndo, error) {
	want := strings.ToLower(strings.TrimSpace(value))
	if name == device.AXTextSize {
		if !knownTextSize(want) {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "text_size is one of %s — got %q",
				strings.Join(device.IOSTextSizes, ", "), value)
		}
	} else if want != device.AXOn && want != device.AXOff {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "%s is a switch: on or off, not %q", name, value)
	}
	found, err := w.phone.Appearance(ctx)
	if err != nil {
		return nil, err
	}
	was := phoneAXValue(found, name)
	if was == "" {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "devicectl did not report %s in a form Mobium reads, so "+
			"it could not be put back", name)
	}
	undoOpts := []string{phoneAXOptions[name], was}
	if name == device.AXTextSize && found.LargerSizes != nil {
		undoOpts = append(undoOpts, "--larger-accessibility-sizes", onOff(*found.LargerSizes))
	}
	axLog(w.phone, "record %s was %s, before setting it %s (devicectl)", name, was, want)
	undo := func(ctx context.Context) error {
		err := w.applyDevicectlAX(ctx, name, was, undoOpts)
		axLog(w.phone, "restore %s to %s (devicectl)%s", name, was, errNote(err))
		return err
	}
	opts := []string{phoneAXOptions[name], want}
	if strings.HasPrefix(want, "accessibility-") {
		opts = append(opts, "--larger-accessibility-sizes", device.AXOn)
	}
	w.axSeen.forget()
	if err := w.applyDevicectlAX(ctx, name, want, opts); err != nil {
		return undo, err
	}
	return undo, nil
}

// applyDevicectlAX passes opts to devicectl and waits for name to read want.
func (w *WDA) applyDevicectlAX(ctx context.Context, name, want string, opts []string) error {
	if err := w.phone.SetAppearance(ctx, opts...); err != nil {
		return err
	}
	deadline := time.Now().Add(phoneSettingWait)
	for {
		a, err := w.phone.Appearance(ctx)
		got := phoneAXValue(a, name)
		if err == nil && got == want {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			if err != nil {
				return err
			}
			return mobiumerr.New(mobiumerr.NotConfirmed, "asked the iPhone for %s %s and it reports %s", name, want, got)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func knownTextSize(s string) bool {
	for _, c := range device.IOSTextSizes {
		if c == s {
			return true
		}
	}
	return false
}

func onOff(b bool) string {
	if b {
		return device.AXOn
	}
	return device.AXOff
}
