package agent

import (
	"fmt"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// launchOptions reads app_launch's options, and reports whether any was
// given.
func launchOptions(args map[string]interface{}) (mobiumdriver.LaunchOptions, bool, error) {
	o := mobiumdriver.LaunchOptions{
		Fresh:    boolArg(args, "fresh"),
		Activity: stringArg(args, "activity"),
		Action:   stringArg(args, "action"),
		Data:     stringArg(args, "data"),
		Timed:    boolArg(args, "timed"),
	}
	if raw, ok := args["arguments"]; ok {
		list, ok := raw.([]interface{})
		if !ok {
			return o, false, mobiumerr.New(mobiumerr.InvalidArgument, "arguments is a list of strings")
		}
		for _, a := range list {
			s, ok := a.(string)
			if !ok {
				return o, false, mobiumerr.New(mobiumerr.InvalidArgument, "arguments is a list of strings, "+
					"and holds %v", a)
			}
			o.Arguments = append(o.Arguments, s)
		}
	}
	if raw, ok := args["environment"]; ok {
		m, ok := raw.(map[string]interface{})
		if !ok {
			return o, false, mobiumerr.New(mobiumerr.InvalidArgument, "environment is an object of strings")
		}
		o.Environment = map[string]string{}
		for k, v := range m {
			s, ok := v.(string)
			if !ok {
				return o, false, mobiumerr.New(mobiumerr.InvalidArgument, "environment %q is %v, not a string", k, v)
			}
			o.Environment[k] = s
		}
	}
	if raw, ok := args["extras"]; ok {
		m, ok := raw.(map[string]interface{})
		if !ok {
			return o, false, mobiumerr.New(mobiumerr.InvalidArgument, "extras is an object")
		}
		o.Extras = m
	}
	given := o.Fresh || o.Timed || o.Activity != "" || o.Action != "" || o.Data != "" ||
		len(o.Arguments) > 0 || len(o.Environment) > 0 || len(o.Extras) > 0
	return o, given, nil
}

// timingNote says how long a timed launch took to draw.
func timingNote(t *device.LaunchTiming) string {
	if t == nil {
		return ""
	}
	if t.State == device.LaunchInFront {
		return ", which was already in front: nothing started, so nothing was timed (fresh times a cold start)"
	}
	return fmt.Sprintf(", a %s start that drew its first frame in %d ms", t.State, t.TotalMs)
}
