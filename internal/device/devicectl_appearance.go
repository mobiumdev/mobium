package device

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// A phone's appearance through Xcode 27.1's devicectl: `device info
// appearance` reads it and `device settings appearance` sets it. Measured on
// an iPhone 15 Plus on iOS 27.0.1 (CHALLENGES 451, 452).

// PhoneAppearance is what `devicectl device info appearance` reports.
// A switch is nil, and TextSize empty, when it is missing or in a form not
// read here.
type PhoneAppearance struct {
	// Style is "light" or "dark".
	Style              string
	ReduceMotion       *bool
	ReduceTransparency *bool
	IncreaseContrast   *bool
	LargerSizes        *bool
	// TextSize is one of IOSTextSizes.
	TextSize string
}

// devicectlAppearance mirrors the part of `device info appearance` read
// here. The switches were seen as `reduceMotion.enabled`; the shapes of
// increaseContrast and textSize were not, so each is read in any of the
// forms a switch or a category can take.
type devicectlAppearance struct {
	UserInterfaceStyle string          `json:"userInterfaceStyle"`
	ReduceMotion       json.RawMessage `json:"reduceMotion"`
	ReduceTransparency json.RawMessage `json:"reduceTransparency"`
	IncreaseContrast   json.RawMessage `json:"increaseContrast"`
	LargerSizes        json.RawMessage `json:"largerAccessibilitySizesEnabled"`
	TextSize           json.RawMessage `json:"textSize"`
}

func parsePhoneAppearance(raw json.RawMessage) (PhoneAppearance, error) {
	var a devicectlAppearance
	if err := json.Unmarshal(raw, &a); err != nil {
		return PhoneAppearance{}, mobiumerr.New(mobiumerr.DeviceServer, "parse devicectl appearance: %w", err)
	}
	return PhoneAppearance{
		Style:              strings.ToLower(a.UserInterfaceStyle),
		ReduceMotion:       switchOf(a.ReduceMotion),
		ReduceTransparency: switchOf(a.ReduceTransparency),
		IncreaseContrast:   switchOf(a.IncreaseContrast),
		LargerSizes:        switchOf(a.LargerSizes),
		TextSize:           textSizeOf(a.TextSize),
	}, nil
}

// switchOf reads a switch given as a bool, {"enabled": bool}, or a word.
func switchOf(raw json.RawMessage) *bool {
	if len(raw) == 0 {
		return nil
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return &b
	}
	var obj struct {
		Enabled *bool `json:"enabled"`
	}
	if json.Unmarshal(raw, &obj) == nil && obj.Enabled != nil {
		return obj.Enabled
	}
	var word string
	if json.Unmarshal(raw, &word) == nil {
		switch strings.ToLower(word) {
		case "on", "enabled", "true", "yes":
			b = true
			return &b
		case "off", "disabled", "false", "no":
			return &b
		}
	}
	return nil
}

// textSizes maps a category, squeezed, to its name in IOSTextSizes: by the
// name devicectl's --text-size takes, its short form, or UIKit's.
var textSizes = func() map[string]string {
	short := []string{"xs", "s", "m", "l", "xl", "xxl", "xxxl", "am", "al", "axl", "axxl", "axxxl"}
	m := map[string]string{}
	for i, name := range IOSTextSizes {
		m[squeeze(name)] = name
		m[short[i]] = name
		if strings.HasPrefix(short[i], "a") {
			m["accessibility"+short[i][1:]] = name
		}
	}
	return m
}()

func squeeze(s string) string {
	s = strings.ToLower(s)
	s = strings.TrimPrefix(s, "uictcontentsizecategory")
	s = strings.TrimPrefix(s, "uicontentsizecategory")
	return strings.NewReplacer("-", "", "_", "", " ", "").Replace(s)
}

// textSizeOf reads a category given as a string, or returns "".
func textSizeOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return textSizes[squeeze(s)]
}

// Appearance reads the phone's appearance settings.
func (d *Devicectl) Appearance(ctx context.Context) (PhoneAppearance, error) {
	raw, err := d.run(ctx, "device", "info", "appearance", "--device", d.Phone.UDID)
	if err != nil {
		return PhoneAppearance{}, err
	}
	return parsePhoneAppearance(raw)
}

// SetAppearance passes options to `devicectl device settings appearance`,
// such as "--mode", "dark".
func (d *Devicectl) SetAppearance(ctx context.Context, opts ...string) error {
	if len(opts) == 0 {
		return mobiumerr.New(mobiumerr.Internal, "an appearance change with nothing to change")
	}
	args := append([]string{"device", "settings", "appearance", "--device", d.Phone.UDID}, opts...)
	_, err := d.run(ctx, args...)
	return err
}
