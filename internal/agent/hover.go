package agent

import (
	"context"
	"fmt"

	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// hasMouse reports whether the driver acts with a mouse, so a press there is
// a click and not a tap.
func hasMouse(d mobiumdriver.Driver) bool {
	_, ok := d.(mobiumdriver.RightTapper)
	return ok
}

// hover is app_hover: rest the pointer on something without pressing it.
func (h *Handlers) hover(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.hoverOn(ctx, s, args)
}

// hoverOn is app_hover once the device is resolved.
//
// It confirms that the pointer is on the target and stayed there. What the
// app shows for it is the app's own state, and stays until the pointer moves.
func (h *Handlers) hoverOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	target := stringArg(args, "target")
	x, hasX := intArg(args, "x")
	y, hasY := intArg(args, "y")
	switch {
	case target != "" && (hasX || hasY):
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "give either target or x/y, not both")
	case target == "" && !(hasX && hasY):
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "app_hover needs a target (\"@e5\" or \"text=Help\") or both x and y")
	}
	hv, ok := s.driver.(mobiumdriver.Hoverer)
	if !ok {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "a hover is a desktop's: a touch screen has no pointer to rest on something").
			WithRemedy("app_long_press shows on a phone what some apps show on hover")
	}
	if target == "" {
		if err := hv.Hover(ctx, x, y); err != nil {
			return nil, err
		}
		return Result(fmt.Sprintf("hovering at (%d, %d)", x, y), ActionView{Action: "hover", X: x, Y: y}), nil
	}
	_, aim, err := h.resolveAim(ctx, s, target)
	if err != nil {
		return nil, err
	}
	if err := hv.Hover(ctx, aim.X, aim.Y); err != nil {
		return nil, err
	}
	note, cover := aimNote(aim)
	return Result(fmt.Sprintf("hovering over %s at (%d, %d)%s", target, aim.X, aim.Y, note),
		ActionView{Action: "hover", Target: target, X: aim.X, Y: aim.Y, Cover: cover}), nil
}
