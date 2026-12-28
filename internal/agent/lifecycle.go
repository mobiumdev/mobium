package agent

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// AppView is the result of app_current, app_launch and app_terminate.
type AppView struct {
	App     string `json:"app"`
	Device  string `json:"device"`
	Context string `json:"context,omitempty"`
	// NotDrawn says the app came to the front and had drawn nothing to act
	// on when the launch stopped waiting.
	NotDrawn bool `json:"not_drawn,omitempty"`
	// LaunchState and LaunchMs are a timed launch's: COLD, WARM or HOT,
	// and the time to its first frame, as `am start -W` reports them.
	LaunchState string `json:"launch_state,omitempty"`
	LaunchMs    int    `json:"launch_ms,omitempty"`
}

// InstallView is the result of app_install.
type InstallView struct {
	Path   string `json:"path"`
	Device string `json:"device"`
	// GrantedAll is whether the install granted every runtime permission.
	// Omitted where the backend does not say.
	GrantedAll *bool `json:"granted_all,omitempty"`
}

// OpenURLView is the result of app_open_url.
type OpenURLView struct {
	URL    string `json:"url"`
	Device string `json:"device"`
	// App is what ended up in the foreground, which for a URL is not
	// something the caller can know in advance.
	App string `json:"app,omitempty"`
}

// settleAfterStart bounds the wait for a launch or a link to take effect.
//
// Both `am start` and simctl return once the request is dispatched, not once
// the app is on screen. Verified twice on the emulator: opening a link and
// immediately asking what was in the foreground answered with the previous
// app, and launching Settings over a running Chrome answered "chrome".
// Waiting here rather than making every caller do it is the same bargain as
// the implicit wait on actions.
var settleAfterStart = 3 * time.Second

// coldStartWait is how much longer a launch waits for the tree to show an
// app whose own state already says it is in front.
var coldStartWait = 5 * time.Second

// awaitForeground waits for a start request to visibly take effect, and
// reports the app that ended up in front.
//
// When the caller named the app — a launch — that is what it waits for. A URL
// names no app, so it settles for either sign of movement instead: a
// different app in the foreground, which is the cold start worth waiting for,
// or a different screen in the same app, which is what an in-app deep link
// does and which would otherwise pay the whole timeout for nothing.
//
// A request that changes nothing visible is not a failure, so running out of
// time is not an error. The caller gets whatever is actually in front, which
// is the honest answer either way.
func (h *Handlers) awaitForeground(ctx context.Context, s *session, want, wasApp, wasScreen string) string {
	app := wasApp
	// changed and changedAt track a new screen in the same app, which only
	// counts once it has held still for sameAppSettle: see below.
	changed, changedAt := "", time.Time{}
	// Waiting for a named app needs only which app is in front, which an iOS
	// driver reads at a fraction of a full read's cost.
	if fr, ok := mobiumdriver.AsForegroundReader(s.driver); ok && want != "" {
		poll := func(ctx context.Context) (bool, error) {
			now, err := fr.ForegroundApp(ctx)
			if err != nil {
				return false, nil
			}
			if now != "" {
				app = now
			}
			return now == want, nil
		}
		_ = pollUntil(ctx, settleAfterStart, poll)
		// A cold start on an iOS simulator: the system said Contacts was in
		// front from 1.8 s, and the tree showed SpringBoard until 3.2 s, past
		// the wait. While the app's own state is foreground, the tree is
		// given longer to catch up (CHALLENGES 431).
		if app != want {
			if st, ok := mobiumdriver.AsAppStates(s.driver); ok {
				if a, err := st.AppState(ctx, want); err == nil && a.State == device.AppForeground {
					_ = pollUntil(ctx, coldStartWait, poll)
				}
			}
		}
		return app
	}
	_ = pollUntil(ctx, settleAfterStart, func(ctx context.Context) (bool, error) {
		tree, err := s.driver.Snapshot(ctx)
		if err != nil {
			// The hierarchy is briefly unreadable while an app is starting.
			// That is a reason to look again, not to give up.
			return false, nil
		}
		now := tree.Package()
		if now != "" {
			app = now
		}
		if want != "" {
			return now == want, nil
		}
		if now != "" && now != wasApp {
			return true, nil
		}
		// A new screen in the same app is either a deep link that landed in
		// it or the app on its way out for another one — and the second looks
		// like the first until the other app arrives. Measured on an iPhone 17
		// Pro simulator: opening https://example.com over MobiumApp changed
		// its screen within 400-850ms, the answer was taken from that, and
		// Safari came forward 500-900ms later — so every open-url reported
		// MobiumApp. A deep link's screen holds still; a departing app's does
		// not, or is replaced, so the change only counts once it has held.
		fp := fingerprint(tree.Root)
		if fp == wasScreen {
			changed = ""
			return false, nil
		}
		if fp != changed {
			changed, changedAt = fp, time.Now()
			return false, nil
		}
		return time.Since(changedAt) >= sameAppSettle, nil
	})
	return app
}

// awaitSameAppLink waits for a link into the app already in front: until its
// screen changes and the next read shows the same, or sameAppLinkQuiet
// passes with no change, since a link that switches a setting shows
// nothing. No other app can arrive, so awaitForeground's longer hold, which
// tells a deep link from an app on its way out, is not needed. Morpho
// Market's reset showed a screen between the cart and the empty cart, so
// the first change is not the answer.
func (h *Handlers) awaitSameAppLink(ctx context.Context, s *session, app, wasScreen string) string {
	last, start := "", time.Now()
	_ = pollUntil(ctx, settleAfterStart, func(ctx context.Context) (bool, error) {
		tree, err := s.driver.Snapshot(ctx)
		if err != nil {
			return false, nil
		}
		fp := fingerprint(tree.Root)
		if fp == wasScreen {
			// Nothing yet: a change once begun gets the whole budget to hold.
			return last == "" && time.Since(start) >= sameAppLinkQuiet, nil
		}
		held := fp == last
		last = fp
		return held, nil
	})
	return app
}

// sameAppLinkQuiet is how long a link into the app in front may show
// nothing before open answers.
var sameAppLinkQuiet = 1 * time.Second

// sameAppSettle is how long a new screen in the same app must hold still
// before an open-url decides the link landed there, rather than in an app
// still on its way. Safari arrived at most 900ms after MobiumApp's screen first
// changed; the price is up to this much more wait on a same-app deep link.
const sameAppSettle = 1 * time.Second

// lockedInstead turns "started, but something else is in front" into the
// refusal it is when the device is locked.
//
// Measured on a Pixel 8 Pro with its screen asleep: `am start` succeeded, no
// activity was resumed, the foreground was the lock screen, and the launch
// reported success — its structured result naming the app that was not on
// screen. Every call after it then acted on the lock screen. A phone left
// idle during a run gets there by itself, so this is the ordinary case, not
// an edge; the iPhone met the same thing as defect 80. Only a lock is turned
// into an error: anything else in front — a permission dialog, a chooser —
// is the app's own doing and stays a note.
//
// The remedy works in both cases it can meet: `lock unlock` wakes the screen
// and dismisses a lock with no credential, and says so when there is one.
// Its spelling was checked against the schema — the first draft named a
// `lock off` command and a `locked` argument, neither of which exists.
func (h *Handlers) lockedInstead(ctx context.Context, s *session, did string) error {
	ctrl, ok := mobiumdriver.AsScreenLock(s.driver)
	if !ok {
		return nil
	}
	locked, err := ctrl.ScreenLocked(ctx)
	if err != nil || !locked {
		return nil
	}
	return mobiumerr.New(mobiumerr.DeviceNotReady, "%s, but the device is locked, so it is behind the lock screen "+
		"and nothing after this would reach it — run `mobium lock unlock` (app_lock with state \"unlock\"), which "+
		"unlocks a device with no PIN, pattern or password and an emulator with mobium's PIN, or unlock it by hand", did)
}

// screenNow reads the foreground app and a fingerprint of the screen, so a
// wait afterwards has something to compare against. A device that cannot be
// read right now yields empty strings rather than an error: this is only ever
// used as the "before" half of a comparison.
func (h *Handlers) screenNow(ctx context.Context, s *session) (app, screen string) {
	if tree, err := s.driver.Snapshot(ctx); err == nil {
		return tree.Package(), fingerprint(tree.Root)
	}
	return "", ""
}

// appControl returns the lifecycle interface for a session, or an error naming
// the backend that lacks it.
func (h *Handlers) appControl(s *session) (mobiumdriver.AppControl, error) {
	ctrl, ok := mobiumdriver.AsAppControl(s.driver)
	if !ok {
		return nil, cannot(s, mobiumdriver.CapApps, "manage apps")
	}
	return ctrl, nil
}

// appID reads the package or bundle id an app tool acts on.
func appID(args map[string]interface{}) (string, error) {
	id := stringArg(args, "app")
	if id == "" {
		return "", mobiumerr.New(mobiumerr.InvalidArgument, "this tool needs an app id — a package name on Android "+
			"(\"com.example.shop\") or a bundle id on iOS (\"com.example.Shop\")")
	}
	return id, nil
}

func (h *Handlers) launchApp(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.launchAppOn(ctx, s, args)
}

// launchAppOn is app_launch once the device is resolved.
func (h *Handlers) launchAppOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctrl, err := h.appControl(s)
	if err != nil {
		return nil, err
	}
	id, err := appID(args)
	if err != nil {
		return nil, err
	}

	// Leaving a WebView context attached across an app change would leave the
	// session pointing at a page that is no longer on screen.
	s.closeWeb()

	// No read of the screen before launching: the wait below is for the app
	// named, so what was in front is never compared. It was read anyway, and
	// what is in front before a launch is usually the home screen, whose
	// hierarchy took 4.5s to read on an iPhone 15 Plus — most of a launch
	// that took 5.2s against 2.5s from Settings.

	opts, withOpts, err := launchOptions(args)
	if err != nil {
		return nil, err
	}
	launch := ctrl.Launch
	gray := boolArg(args, "gray_box")
	if withOpts && (gray || boolArg(args, "hit_test")) {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "launch options are not built to go with "+
			"gray_box or hit_test yet — launch with one or the other")
	}
	if gray && boolArg(args, "hit_test") {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "gray_box and hit_test are not built to launch together "+
			"yet — launch with one of them")
	}
	if gray {
		g, ok := mobiumdriver.AsGrayBoxer(s.driver)
		if !ok {
			return nil, cannot(s, mobiumdriver.CapGrayBox, "launch an app with the gray box")
		}
		launch = g.LaunchGrayBox
	}
	if boolArg(args, "hit_test") {
		l, ok := mobiumdriver.AsHitProbeLauncher(s.driver)
		if !ok {
			return nil, cannot(s, mobiumdriver.CapHitTest, "load the hit probe at launch")
		}
		launch = l.LaunchWithHitProbe
	}
	var timing *device.LaunchTiming
	if withOpts {
		l, ok := mobiumdriver.AsOptionLauncher(s.driver)
		if !ok {
			return nil, cannot(s, mobiumdriver.CapApps, "launch an app with options")
		}
		launch = func(ctx context.Context, id string) (err error) {
			timing, err = l.LaunchOptions(ctx, id, opts)
			return err
		}
	}
	if err := launch(ctx, id); err != nil {
		return nil, err
	}
	// A launch invalidates every ref from the previous screen.
	delete(h.refs, s.dev.Serial)

	// Wait for it to actually be in front. Without this, launching an app
	// over a running one and immediately asking what is in the foreground
	// answered with the app being replaced.
	if d, ok := s.driver.(mobiumdriver.AppNamer); ok {
		id = d.AppName(id)
	}
	app := h.awaitForeground(ctx, s, id, "", "")
	if app != id {
		if err := h.lockedInstead(ctx, s, "launched "+id); err != nil {
			return nil, err
		}
	}
	drawn := app != id || h.awaitDrawn(ctx, s)
	msg := fmt.Sprintf("launched %s", id) + timingNote(timing)
	if !drawn {
		msg += fmt.Sprintf(", and it is in front but has drawn nothing to act on after %s; map again in a moment", drawnWait)
	}
	if boolArg(args, "hit_test") {
		msg += ", with the hit probe: every action on an element in it asks UIKit first"
	}
	if gray && app == id {
		heard, err := grayBoxHeard(ctx, s)
		if err != nil {
			return nil, err
		}
		if heard {
			msg += ", with the gray box: every action waits for the app to say it is idle"
		} else {
			msg += ", but " + fmt.Sprintf(grayBoxUnheard, grayBoxAnswer)
		}
	}
	if app != "" && app != id {
		// Worth saying rather than hiding: the launch was accepted but
		// something else is on screen — a permission dialog, a chooser, or an
		// app whose UI runs under a different package.
		msg = fmt.Sprintf("launched %s, but %s is in the foreground", id, app)
		// An app a browser draws is the one case of the last that Android
		// says outright: its task is its own, with the browser's web-app or
		// custom-tab activity on top. CHALLENGES 202, 205.
		if adb, err := h.adbFor(ctx, s); err == nil {
			if hd, ok := adb.HostedInFront(ctx); ok && hd.Owner == id && hd.Host == app {
				article := "a"
				if strings.ContainsRune("aeiou", rune(hd.Kind[0])) {
					article = "an"
				}
				msg = fmt.Sprintf("launched %s, %s %s: its pages are shown by %s, in %s's own task, so %s is what "+
					"reads as in front; its page is a WEBVIEW_%s context", id, article, hd.Kind, app, id, app, app)
			}
		}
	}
	view := AppView{App: id, Device: s.dev.Serial, NotDrawn: !drawn}
	if timing != nil {
		view.LaunchState, view.LaunchMs = timing.State, timing.TotalMs
	}
	return Result(msg, view), nil
}

// awaitDrawn waits, up to settleAfterStart, for the app in front to hold
// something to act on, and reports whether it did. Only for a driver that
// reads which app is in front without reading the screen: on iOS an app is
// in front before it draws, and MobiumApp's first map found nothing for
// 1.5 s on an Intel Mac (mobiumdev/mobium#320). The other drivers waited on
// the screen already. A light read is enough: it can only add elements, and
// a blank screen has none.
// drawnWait bounds awaitDrawn. A variable so a test can shorten it.
var drawnWait = 3 * time.Second

func (h *Handlers) awaitDrawn(ctx context.Context, s *session) bool {
	if _, ok := mobiumdriver.AsForegroundReader(s.driver); !ok {
		return true
	}
	drawn := false
	_ = pollUntil(ctx, drawnWait, func(ctx context.Context) (bool, error) {
		var t *uitree.Tree
		if lr, ok := mobiumdriver.AsLightReader(s.driver); ok {
			if lt, ok, err := lr.LightSnapshot(ctx); err == nil && ok {
				t = lt
			}
		}
		if t == nil {
			ft, err := s.driver.Snapshot(ctx)
			if err != nil {
				return false, nil
			}
			t = ft
		}
		drawn = t != nil && t.Root != nil && hasActionable(t.Root)
		return drawn, nil
	})
	return drawn
}

func hasActionable(n *uitree.Node) bool {
	if uitree.Actionable(n) {
		return true
	}
	for _, c := range n.Children {
		if hasActionable(c) {
			return true
		}
	}
	return false
}

func (h *Handlers) terminateApp(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	ctrl, err := h.appControl(s)
	if err != nil {
		return nil, err
	}
	id, err := appID(args)
	if err != nil {
		return nil, err
	}

	s.closeWeb()
	if err := ctrl.Terminate(ctx, id); err != nil {
		return nil, err
	}
	delete(h.refs, s.dev.Serial)

	return Result(fmt.Sprintf("terminated %s", id),
		AppView{App: id, Device: s.dev.Serial}), nil
}

func (h *Handlers) installApp(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.installAppOn(ctx, s, args)
}

// installAppOn is app_install once the device is resolved.
func (h *Handlers) installAppOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctrl, err := h.appControl(s)
	if err != nil {
		return nil, err
	}

	path := stringArg(args, "path")
	// The app as content, from a caller whose disk is not the daemon's: the
	// CLI and pipe send it in place of the path, a .apk as itself and a .app,
	// which is a directory, as a .tar.gz. Written to a directory of its own
	// and removed after the install either way.
	if content := stringArg(args, "content"); content != "" {
		p, cleanup, err := materializeApp(content, stringArg(args, "name"))
		if err != nil {
			return nil, err
		}
		defer cleanup()
		path = p
	}
	if path == "" {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "app_install needs a path to a .apk or .app")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	// Fail on a missing file here rather than letting adb or simctl report it
	// in their own vocabulary.
	if _, err := os.Stat(abs); err != nil {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "no app bundle at %s", abs)
	}
	bundle, from := abs, ""
	if s.backend == BackendWDA && strings.EqualFold(filepath.Ext(abs), ".zip") {
		app, cleanup, err := device.UnzipApp(abs)
		if err != nil {
			return nil, err
		}
		defer cleanup()
		bundle, from = app, fmt.Sprintf(" (%s, from %s)", filepath.Base(app), filepath.Base(abs))
	}

	defer h.heartbeat("installing "+filepath.Base(abs), slowHeartbeat)()
	_, grantSet := args["grant"]
	view := InstallView{Path: abs, Device: s.dev.Serial}
	if g, ok := mobiumdriver.AsGrantingInstaller(s.driver); ok {
		grantAll := !grantSet || boolArg(args, "grant")
		if err := g.InstallGranting(ctx, bundle, grantAll); err != nil {
			return nil, err
		}
		view.GrantedAll = &grantAll
		if grantAll {
			return Result(fmt.Sprintf("installed %s, every runtime permission granted "+
				"(grant=false installs without, so the app asks)", abs), view), nil
		}
		return Result(fmt.Sprintf("installed %s, granting no permission; a copy installed "+
			"before keeps what it was granted, so uninstall first for a fresh prompt", abs), view), nil
	}
	if grantSet && boolArg(args, "grant") {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "installing on the %s backend grants no "+
			"permissions; install, then grant them with app_grant", s.backend).
			WithRemedy("install without grant, then call app_grant")
	}
	if err := ctrl.Install(ctx, bundle); err != nil {
		return nil, err
	}
	if s.backend == BackendWDA {
		none := false
		view.GrantedAll = &none
	}
	return Result(fmt.Sprintf("installed %s%s", abs, from), view), nil
}

func (h *Handlers) openURL(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.openURLOn(ctx, s, args)
}

// openURLOn is app_open_url once the device is resolved. Split out so the
// wait for the link to take effect can be tested without a device.
func (h *Handlers) openURLOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctrl, err := h.appControl(s)
	if err != nil {
		return nil, err
	}

	url := stringArg(args, "url")
	if url == "" {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "app_open_url needs a url or deep link")
	}

	target := stringArg(args, "app")
	rule := ""
	if target == "" {
		if r, ok := h.policy.Merge(h.callPolicy).linkRule(url); ok {
			target, rule = r.App, r.String()
		}
	}
	var opener mobiumdriver.AppLinkOpener
	if target != "" {
		var ok bool
		if opener, ok = mobiumdriver.AsAppLinkOpener(s.driver); !ok {
			if rule != "" {
				return nil, mobiumerr.New(mobiumerr.Unsupported, "the link rule %s gives %s to one app, and the %s driver cannot", rule, url, s.backend).
					WithRemedy("only whoever starts Mobium can change the link rules")
			}
			return nil, mobiumerr.New(mobiumerr.Unsupported, "the %s driver cannot give a link to one app", s.backend).
				WithRemedy("leave out app to let the device choose")
		}
	}

	s.closeWeb()

	wasApp, wasScreen := h.screenNow(ctx, s)
	before := h.tabsBefore(ctx, s)
	if opener != nil {
		return h.openURLIn(ctx, s, opener, url, target, rule, wasApp, wasScreen, before)
	}
	// A link the app in front handles brings no other app: there is nothing
	// to wait out but its own screen (CHALLENGES 436).
	sameApp := false
	if wasApp != "" && h.linkHandler != nil {
		if pkg, err := h.linkHandler(ctx, s, url); err == nil && pkg == wasApp {
			sameApp = true
		}
	}

	if err := ctrl.OpenURL(ctx, url); err != nil {
		return nil, err
	}
	delete(h.refs, s.dev.Serial)

	var app string
	if sameApp {
		app = h.awaitSameAppLink(ctx, s, wasApp, wasScreen)
	} else {
		app = h.awaitForeground(ctx, s, "", wasApp, wasScreen)
	}
	h.trackOpenedTabs(ctx, s, app, before)
	if app == wasApp {
		if err := h.lockedInstead(ctx, s, "opened "+url); err != nil {
			return nil, err
		}
	}
	msg := fmt.Sprintf("opened %s", url)
	if app != "" && app != wasApp {
		msg += " in " + app
	}
	return Result(msg, OpenURLView{URL: url, Device: s.dev.Serial, App: app}), nil
}

// openURLIn is app_open_url with an app named: the link goes to that app
// only. Its answer says the app came forward, which is all the device
// confirms; whether the app acted on the link is on its screen.
func (h *Handlers) openURLIn(ctx context.Context, s *session, opener mobiumdriver.AppLinkOpener,
	url, target, rule, wasApp, wasScreen string, before map[string]bool) (*ToolsCallResult, error) {
	if err := opener.OpenURLIn(ctx, url, target); err != nil {
		if e, ok := mobiumerr.As(err); ok && rule != "" {
			return nil, e.WithRemedy("the link rule " + rule + " sends it there; only whoever starts Mobium can change the rule (" +
				PolicyEnvAllowLinks + ", or mobium mcp --allow-link)")
		}
		return nil, err
	}
	delete(h.refs, s.dev.Serial)
	var app string
	if target == wasApp {
		app = h.awaitSameAppLink(ctx, s, wasApp, wasScreen)
	} else {
		app = h.awaitForeground(ctx, s, target, wasApp, wasScreen)
	}
	h.trackOpenedTabs(ctx, s, app, before)
	if app != target {
		if err := h.lockedInstead(ctx, s, "gave "+url+" to "+target); err != nil {
			return nil, err
		}
		return nil, mobiumerr.New(mobiumerr.NotConfirmed, "gave %s to %s, but %s is in front", url, target, orNothing(app)).
			WithRemedy("app_current shows what is in front; app_screenshot shows why")
	}
	msg := fmt.Sprintf("gave %s to %s", url, target)
	if s.backend == BackendWDA && webLink(url) {
		msg += " as a URL, not as a universal link"
	}
	if rule != "" {
		msg += " (link rule " + rule + ")"
	}
	return Result(msg, OpenURLView{URL: url, Device: s.dev.Serial, App: app}), nil
}

// webLink is an http or https link, which iOS can hand an app as a
// universal link.
func webLink(url string) bool {
	u := strings.ToLower(url)
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

func orNothing(app string) string {
	if app == "" {
		return "no app"
	}
	return app
}

// currentApp reports the foreground app.
//
// It reads the hierarchy that a snapshot fetches anyway — Android puts the
// package on every node, iOS a bundleId on the application element — so it
// costs no extra device call.
func (h *Handlers) currentApp(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	tree, err := s.driver.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	pkg := tree.Package()
	if pkg == "" {
		return Result("could not determine the foreground app",
			AppView{Device: s.dev.Serial, Context: s.webCtx}), nil
	}
	return Result(pkg, AppView{App: pkg, Device: s.dev.Serial, Context: s.webCtx}), nil
}

// materializeApp writes an app sent as base64 content to a temporary
// directory and returns its path there. name is the file's own name — a .apk,
// or a .app's directory name with .tar.gz appended when it came archived.
func materializeApp(content, name string) (string, func(), error) {
	raw, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return "", nil, mobiumerr.New(mobiumerr.InvalidArgument, "the app's content is not base64: %w", err)
	}
	base := filepath.Base(name)
	if name == "" || base == "." || base == "/" {
		return "", nil, mobiumerr.New(mobiumerr.InvalidArgument, "the app's content came without its file name")
	}
	dir, err := os.MkdirTemp("", "mobium-install-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	file := filepath.Join(dir, base)
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		cleanup()
		return "", nil, err
	}
	if !strings.HasSuffix(base, ".tar.gz") {
		return file, cleanup, nil
	}
	if err := device.UntarGz(file, dir); err != nil {
		cleanup()
		return "", nil, mobiumerr.New(mobiumerr.InvalidArgument, "the app's archive could not be unpacked: %w", err)
	}
	app := filepath.Join(dir, strings.TrimSuffix(base, ".tar.gz"))
	if _, err := os.Stat(app); err != nil {
		cleanup()
		return "", nil, mobiumerr.New(mobiumerr.InvalidArgument, "the app's archive holds no %s", filepath.Base(app))
	}
	return app, cleanup, nil
}
