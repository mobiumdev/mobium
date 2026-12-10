package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// ToastsView is the result of app_toasts.
type ToastsView struct {
	Toasts []device.Toast `json:"toasts"`
	Device string         `json:"device"`
	App    string         `json:"app,omitempty"`
	// Waited is how long a wait for text took to find it, in milliseconds.
	Waited int `json:"waited_ms,omitempty"`
}

const (
	toastWaitDefault = 5 * time.Second
	toastWaitMax     = 120 * time.Second
	// toastPoll is well under a toast's shortest showing, two seconds; one
	// read of the queue took 0.02s on an Android 17 emulator.
	toastPoll = 100 * time.Millisecond
)

// toasts is app_toasts: read the system toasts on screen, or wait for one.
//
// A system toast is not in the screen's tree, so app_text and app_wait_for
// cannot see it; and it is gone in two to three and a half seconds, so a
// read after the action that raised it is often too late. Given text, this
// waits for a toast holding it.
func (h *Handlers) toasts(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.toastsOn(ctx, s, args)
}

func (h *Handlers) toastsOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctrl, ok := mobiumdriver.AsToasts(s.driver)
	if !ok {
		if err := mobiumdriver.Declined(s.driver, mobiumdriver.CapToasts); err != nil {
			return nil, err
		}
		return nil, mobiumerr.New(mobiumerr.Unsupported, "the %s driver has no system toasts to read: "+
			"they are Android's. A toast an app draws itself is on the screen like any other text", s.backend).
			WithRemedy("read an app's own toast with app_text, or wait for it with app_wait_for")
	}
	app := stringArg(args, "app")
	want := stringArg(args, "text")
	view := ToastsView{Device: s.dev.Serial, App: app}

	if want == "" {
		list, err := ctrl.Toasts(ctx, app)
		if err != nil {
			return nil, err
		}
		view.Toasts = list
		return Result(toastLines(list, app), view), nil
	}

	limit := toastWaitDefault
	if ms, ok := intArg(args, "timeout_ms"); ok {
		if ms < 1 || time.Duration(ms)*time.Millisecond > toastWaitMax {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "timeout_ms %d is out of range (1 to %d)",
				ms, toastWaitMax.Milliseconds())
		}
		limit = time.Duration(ms) * time.Millisecond
	}
	start := time.Now()
	seen := []string{}
	for {
		list, err := ctrl.Toasts(ctx, app)
		if err != nil {
			return nil, err
		}
		for _, t := range list {
			if strings.Contains(t.Text, want) {
				view.Toasts = []device.Toast{t}
				view.Waited = int(time.Since(start).Milliseconds())
				return Result(toastLines(view.Toasts, app), view), nil
			}
			if line := toastLine(t); !slices.Contains(seen, line) {
				seen = append(seen, line)
			}
		}
		if time.Since(start) >= limit {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(toastPoll):
		}
	}
	from := ""
	if app != "" {
		from = " from " + app
	}
	msg := fmt.Sprintf("no toast%s held %q within %s", from, want, limit)
	if len(seen) > 0 {
		msg += "; seen: " + strings.Join(seen, "; ")
	}
	return nil, mobiumerr.New(mobiumerr.Timeout, "%s", msg).
		WithRemedy("call app_toasts straight after the action that raises the toast: a toast is gone in 2 to 3.5s, and a call waits for the one before it on the same device")
}

func toastLine(t device.Toast) string {
	// One line each: the text is the app's, and its newline would start a
	// line that reads as another toast (CHALLENGES 378).
	return t.Package + " — " + uitree.OneLine(t.Text)
}

func toastLines(list []device.Toast, app string) string {
	if len(list) == 0 {
		if app != "" {
			return "no toasts from " + app
		}
		return "no toasts"
	}
	lines := make([]string, 0, len(list))
	for _, t := range list {
		lines = append(lines, toastLine(t))
	}
	return strings.Join(lines, "\n")
}
