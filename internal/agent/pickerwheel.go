package agent

import (
	"context"
	"fmt"

	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// turnPickerWheel is app_fill on one wheel of an iOS picker: it turns to the
// value given, confirmed by reading the value it then shows. app_type, which
// adds to a field, has nothing to add to on a wheel (CHALLENGES 423).
func (h *Handlers) turnPickerWheel(ctx context.Context, s *session, target string, node *uitree.Node, value string,
	replace bool) (*ToolsCallResult, error) {
	if !replace {
		return nil, failedCheck(mobiumerr.InvalidArgument, target, checkEditable, "it is a picker wheel, not a text field",
			"app_fill turns a picker wheel to one of its values").
			WithRemedy("app_fill with the value to turn it to, as the wheel shows it")
	}
	if value == "" {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "a picker wheel cannot be cleared; "+
			"app_fill needs the value to turn it to, as the wheel shows it")
	}
	wheel, ok := mobiumdriver.AsPickerWheels(s.driver)
	if !ok {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "the %s backend cannot turn a picker wheel", s.backend)
	}
	if err := wheel.SetPickerWheel(ctx, node, value); err != nil {
		return nil, err
	}
	delete(h.refs, s.dev.Serial)
	return Result(fmt.Sprintf("turned %s to %s", target, value),
		ActionView{Action: "fill", Target: target}), nil
}
