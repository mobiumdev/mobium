package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// call is app_call: a simulated incoming call.
//
// Interruption is where mobile apps fail and desktop software largely does
// not — a call arriving mid-form, state lost on resume, a callback that never
// fires. None of it can be provoked by tapping, which is why it needs a tool
// at all.
func (h *Handlers) call(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.callOn(ctx, s, args)
}

func (h *Handlers) callOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctrl, ok := mobiumdriver.AsInterruptions(s.driver)
	if !ok {
		return nil, cannot(s, mobiumdriver.CapInterruptions, "simulate calls")
	}

	action := strings.ToLower(strings.TrimSpace(stringArg(args, "action")))
	if action == "" {
		action = mobiumdriver.CallRing
	}
	valid := false
	for _, a := range mobiumdriver.CallActions() {
		if a == action {
			valid = true
			break
		}
	}
	if !valid {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "unknown call action %q (want \"ring\", \"accept\" or \"hang\")", action)
	}

	number := stringArg(args, "number")
	if err := ctrl.Call(ctx, action, number); err != nil {
		return nil, err
	}
	// A call takes over the screen, so nothing from the last map survives it.
	delete(h.refs, s.dev.Serial)

	if number == "" {
		number = "5551234"
	}
	return Result(fmt.Sprintf("%s a call from %s", callVerb(action), number),
		CallView{Action: action, Number: number, Device: s.dev.Serial}), nil
}

func callVerb(action string) string {
	switch action {
	case mobiumdriver.CallAccept:
		return "answered"
	case mobiumdriver.CallHang:
		return "ended"
	}
	return "ringing"
}

// CallView is the result of app_call.
type CallView struct {
	Action string `json:"action"`
	Number string `json:"number"`
	Device string `json:"device"`
}

// sms is app_sms: a simulated incoming text message.
func (h *Handlers) sms(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.smsOn(ctx, s, args)
}

func (h *Handlers) smsOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctrl, ok := mobiumdriver.AsInterruptions(s.driver)
	if !ok {
		return nil, cannot(s, mobiumdriver.CapInterruptions, "simulate messages")
	}
	text := stringArg(args, "text")
	if text == "" {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "app_sms needs the message text")
	}
	from := stringArg(args, "from")
	if err := ctrl.SendSMS(ctx, from, text); err != nil {
		return nil, err
	}
	if from == "" {
		from = "5551234"
	}
	// Delivery is confirmed by the emulator console accepting it; whether the
	// messaging app showed anything is that app's business and is visible in
	// the next map, which is why the refs go.
	delete(h.refs, s.dev.Serial)
	return Result(fmt.Sprintf("delivered a message from %s", from),
		SMSView{From: from, Text: text, Device: s.dev.Serial}), nil
}

// SMSView is the result of app_sms.
type SMSView struct {
	From   string `json:"from"`
	Text   string `json:"text"`
	Device string `json:"device"`
}

// timezone is app_timezone: read or change what time the device thinks it is.
//
// Unlike calls this works on real hardware, and the checklist calls time-based
// interruptions particularly revealing — a clock that jumps a zone mid-session
// breaks scheduling, caching and anything that stored a local timestamp.
func (h *Handlers) timezone(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.timezoneOn(ctx, s, args)
}

func (h *Handlers) timezoneOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctrl, ok := mobiumdriver.AsClock(s.driver)
	if !ok {
		return nil, cannot(s, mobiumdriver.CapClock, "read or change the timezone")
	}

	before, err := ctrl.Timezone(ctx)
	if err != nil {
		return nil, err
	}
	want := strings.TrimSpace(stringArg(args, "timezone"))
	if want == "" {
		return Result(before, TimezoneView{Timezone: before, Device: s.dev.Serial}), nil
	}
	if want == before {
		return Result(fmt.Sprintf("already %s", want),
			TimezoneView{Timezone: want, Device: s.dev.Serial}), nil
	}
	if err := ctrl.SetTimezone(ctx, want); err != nil {
		return nil, err
	}
	delete(h.refs, s.dev.Serial)
	msg := fmt.Sprintf("%s (was %s)", want, before)
	if s.backend == BackendWDA {
		// Said because it is not Android's device-wide change: iOS has none
		// that can be made from outside, so it is the launch environment.
		msg += " — on iOS for the apps Mobium launches in this session, as TZ in their environment; " +
			"the app in front was launched again in it, and setting the device's own zone ends it"
	}
	return Result(msg, TimezoneView{Timezone: want, Previous: before, Device: s.dev.Serial}), nil
}

// TimezoneView is the result of app_timezone.
type TimezoneView struct {
	Timezone string `json:"timezone"`
	Previous string `json:"previous,omitempty"`
	Device   string `json:"device"`
}

// notifications is app_notifications: read the shade, post to it, or open it.
//
// One tool with three jobs because they are the same subject and an agent
// reaches for them together: assert what an app posted, interrupt it with
// something else, then open the shade to tap what arrived.
func (h *Handlers) notifications(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.notificationsOn(ctx, s, args)
}

func (h *Handlers) notificationsOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctrl, ok := mobiumdriver.AsNotifications(s.driver)
	if !ok {
		return nil, cannot(s, mobiumdriver.CapNotifications, "read or post notifications")
	}

	shade := strings.ToLower(strings.TrimSpace(stringArg(args, "shade")))
	switch shade {
	case "", "open", "close":
	default:
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "unknown shade %q (want \"open\" or \"close\")", shade)
	}

	app := strings.TrimSpace(stringArg(args, "app"))
	title := stringArg(args, "title")
	text := stringArg(args, "text")
	posting := text != "" || title != ""
	since, sinceSet := intArg(args, "since_ms")
	waitFor := stringArg(args, "wait_for")
	if (waitFor != "" || sinceSet) && (posting || shade != "") {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "wait_for and since_ms read notifications: "+
			"post or open the shade in a call of its own first")
	}
	// Refused before anything is posted: the read that confirms a post would
	// be refused too. Opening or closing the shade reads nothing.
	private := app == "" && ctrl.PrivateShade(ctx)
	if private && (posting || shade == "") {
		return nil, mobiumdriver.PrivateShadeError()
	}

	if posting {
		if title == "" {
			title = "Mobium"
		}
		tag := stringArg(args, "tag")
		// Confirmed by reading the shade back: `cmd notification post` prints
		// the notification it thinks it built and says nothing about whether
		// the system accepted it.
		if err := ctrl.PostNotification(ctx, tag, title, text); err != nil {
			return nil, err
		}
	}

	if shade != "" {
		if err := ctrl.SetShade(ctx, shade == "open"); err != nil {
			return nil, err
		}
		// The shade covers the app, so nothing from the last map survives it.
		delete(h.refs, s.dev.Serial)
	}

	if private {
		done := map[string]string{"open": "opened", "close": "closed"}[shade]
		return Result("shade "+done+"; pass app to read its notifications",
			NotificationsView{Device: s.dev.Serial}), nil
	}

	view := NotificationsView{Device: s.dev.Serial, App: app}
	// Only Android says when a notification was posted, on its own clock.
	if s.backend != BackendWDA {
		if clock, ok := mobiumdriver.AsDeviceClock(s.driver); ok {
			if now, err := clock.Now(ctx); err == nil {
				view.Now = now.Time.UnixMilli()
			}
		}
	}
	if sinceSet && view.Now == 0 {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "the %s driver does not say when a notification was posted, "+
			"so since_ms cannot be applied", s.backend).
			WithRemedy("wait for text only the new notification holds, with wait_for alone")
	}
	read := func() ([]device.Notification, error) {
		list, err := ctrl.Notifications(ctx, app)
		if err != nil || !sinceSet {
			return list, err
		}
		out := []device.Notification{}
		for _, n := range list {
			if n.Posted >= int64(since) {
				out = append(out, n)
			}
		}
		return out, nil
	}

	if waitFor == "" {
		list, err := read()
		if err != nil {
			return nil, err
		}
		view.Notifications = list
		return Result(notificationLines(list, app), view), nil
	}

	limit := notificationWaitDefault
	if ms, ok := intArg(args, "timeout_ms"); ok {
		if ms < 1 || time.Duration(ms)*time.Millisecond > notificationWaitMax {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "timeout_ms %d is out of range (1 to %d)",
				ms, notificationWaitMax.Milliseconds())
		}
		limit = time.Duration(ms) * time.Millisecond
	}
	start := time.Now()
	var seen []device.Notification
	for {
		list, err := read()
		if err != nil {
			return nil, err
		}
		for _, n := range list {
			if strings.Contains(n.Title, waitFor) || strings.Contains(n.Text, waitFor) {
				view.Notifications = []device.Notification{n}
				view.Waited = int(time.Since(start).Milliseconds())
				return Result(notificationLines(view.Notifications, app), view), nil
			}
		}
		seen = list
		if time.Since(start) >= limit {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(notificationPoll):
		}
	}
	from, newer := "", ""
	if app != "" {
		from = " from " + app
	}
	if sinceSet {
		newer = fmt.Sprintf(" posted since %d", since)
	}
	msg := fmt.Sprintf("no notification%s%s held %q within %s", from, newer, waitFor, limit)
	if len(seen) > 0 {
		msg += "; seen: " + strings.ReplaceAll(notificationLines(seen, app), "\n", "; ")
	}
	return nil, mobiumerr.New(mobiumerr.Timeout, "%s", msg).
		WithRemedy("check the app posted it: notifications that are off for the app, or a channel it may not post to, post nothing")
}

const (
	notificationWaitDefault = 10 * time.Second
	notificationWaitMax     = 120 * time.Second
	notificationPoll        = 250 * time.Millisecond
)

func notificationLines(list []device.Notification, app string) string {
	if len(list) == 0 {
		if app != "" {
			return "no notifications from " + app
		}
		return "no notifications"
	}
	lines := make([]string, 0, len(list))
	for _, n := range list {
		// One line each: a notification's text is the sending app's, and its
		// newline would start a line that reads as another notification
		// (CHALLENGES 378). The view keeps it whole.
		line := n.Package
		if t := uitree.OneLine(n.Title); t != "" {
			line += "  " + t
		}
		if t := uitree.OneLine(n.Text); t != "" {
			line += " — " + t
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// NotificationsView is the result of app_notifications.
type NotificationsView struct {
	Notifications []device.Notification `json:"notifications"`
	Device        string                `json:"device"`
	App           string                `json:"app,omitempty"`
	// Now is the device's clock when it was read, in milliseconds since the
	// epoch, to pass back as since_ms; Android only.
	Now int64 `json:"now_ms,omitempty"`
	// Waited is how long wait_for took to find it, in milliseconds.
	Waited int `json:"waited_ms,omitempty"`
}
