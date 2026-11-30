package mobiumdriver

import (
	"context"
	"fmt"
	"strings"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// PickerWheels is implemented by backends that can turn a picker wheel to
// one of its values. An iOS wheel is adjustable, and neither typed into nor
// dragged like a slider: WebDriverAgent turns it when sent the value
// (CHALLENGES 423).
type PickerWheels interface {
	SetPickerWheel(ctx context.Context, n *uitree.Node, value string) error
}

// AsPickerWheels returns the driver's picker wheel support, if it has any.
func AsPickerWheels(d Driver) (PickerWheels, bool) {
	p, ok := d.(PickerWheels)
	return p, ok && has(d, CapText)
}

// SetPickerWheel turns the wheel to value, and reads the value it then
// shows back.
func (w *WDA) SetPickerWheel(ctx context.Context, n *uitree.Node, value string) error {
	id, err := w.elementFor(ctx, n)
	if err != nil {
		return err
	}
	setErr := w.w3c.setElementValue(ctx, id, value)
	got, err := w.w3c.elementValue(ctx, id)
	if err != nil {
		return mobiumerr.New(mobiumerr.NotConfirmed, "turned the picker wheel toward %q and could not read "+
			"what it shows: %v", value, err)
	}
	if got == value {
		return nil
	}
	if setErr != nil {
		return mobiumerr.New(mobiumerr.InvalidArgument, "the picker wheel did not turn to %q, and shows %q: %v",
			value, got, setErr)
	}
	// WebDriverAgent answers success for a value the wheel does not have,
	// and leaves it where it was; only the read back tells.
	if strings.EqualFold(got, value) {
		return mobiumerr.New(mobiumerr.NotConfirmed, "the picker wheel did not turn to %q, and shows %q: "+
			"a value matches exactly, case and all", value, got).
			WithRemedy(fmt.Sprintf("app_fill with %q", got))
	}
	return mobiumerr.New(mobiumerr.NotConfirmed, "the picker wheel did not turn to %q, and shows %q: it has no "+
		"such value, or WebDriverAgent could not reach it", value, got).
		WithRemedy("app_fill with a value exactly as the wheel shows its values; app_map lists the one it is at")
}
