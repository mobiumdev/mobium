package device

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// A phone's appearance through Xcode 27.1's devicectl: `device info
// appearance` reads it and `device settings appearance` sets it. Measured on
// an iPhone 15 Plus on iOS 27.0.1 (CHALLENGES 451).

// PhoneAppearance is what `devicectl device info appearance` reports.
type PhoneAppearance struct {
	// Style is "light" or "dark".
	Style string
}

// devicectlAppearance mirrors the part of `device info appearance` read here.
type devicectlAppearance struct {
	UserInterfaceStyle string `json:"userInterfaceStyle"`
}

func parsePhoneAppearance(raw json.RawMessage) (PhoneAppearance, error) {
	var a devicectlAppearance
	if err := json.Unmarshal(raw, &a); err != nil {
		return PhoneAppearance{}, fmt.Errorf("parse devicectl appearance: %w", err)
	}
	return PhoneAppearance{Style: strings.ToLower(a.UserInterfaceStyle)}, nil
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
