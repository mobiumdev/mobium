package agent

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// openDriver is a device whose foreground app changes a little while after a
// URL is dispatched, which is what `am start` actually does: it returns once
// the intent is sent, not once the app is on screen.
type openDriver struct {
	fakeDriver
	pkg      string
	opened   bool
	openedAt time.Time
	// appears is how long the new app takes to reach the foreground.
	appears time.Duration
	// becomes is the package that eventually shows up; empty means the URL
	// changes nothing at all.
	becomes string
	// transition, when set, is what the first app shows after the open and
	// before the new app appears — its screen changing on the way out.
	transition string
}

func (d *openDriver) Snapshot(ctx context.Context) (*uitree.Tree, error) {
	pkg, text := d.pkg, d.pkg
	if d.opened && d.transition != "" {
		text = d.transition
	}
	if d.opened && d.becomes != "" && time.Since(d.openedAt) >= d.appears {
		pkg, text = d.becomes, d.becomes
	}
	xml := fmt.Sprintf(`<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation="0">`+
		`<node index="0" package="%s" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]">`+
		`<node index="0" text="%s" class="android.widget.TextView" bounds="[0,0][500,100]" />`+
		`</node></hierarchy>`, pkg, text)
	return uitree.ParseAndroid([]byte(xml))
}

func (d *openDriver) Launch(ctx context.Context, app string) error    { return nil }
func (d *openDriver) Terminate(ctx context.Context, app string) error { return nil }
func (d *openDriver) Install(ctx context.Context, path string) error  { return nil }
func (d *openDriver) OpenURL(ctx context.Context, url string) error {
	d.opened, d.openedAt = true, time.Now()
	return nil
}

var _ mobiumdriver.AppControl = (*openDriver)(nil)

func withOpener(t *testing.T, d *openDriver) (*Handlers, *session) {
	t.Helper()
	h := NewHandlers()
	h.implicitWait = 0
	h.settleWindow = 0
	h.linkHandler = func(context.Context, *session, string) (string, error) { return "", nil }
	s := &session{dev: fakeDevice(), driver: d, backend: BackendDump}
	h.sessions["fake"] = s
	return h, s
}

func openURL(h *Handlers, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return h.openURLOn(ctx, s, args)
}

func TestOpenURLWaitsForTheAppToReachTheForeground(t *testing.T) {
	// Found on the emulator: opening a link and immediately asking what was
	// in the foreground answered with the *previous* app, because am start
	// returns when the intent is dispatched rather than when the app is up.
	d := &openDriver{pkg: "com.launcher", becomes: "com.android.chrome", appears: 300 * time.Millisecond}
	h, sess := withOpener(t, d)

	res, err := openURL(h, sess, map[string]interface{}{"url": "https://example.com"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	view := res.StructuredContent.(OpenURLView)
	if view.App != "com.android.chrome" {
		t.Errorf("reported app %q; it returned before the app was on screen", view.App)
	}
}

func TestOpenURLDoesNotWaitTheWholeBudget(t *testing.T) {
	// An app that arrives quickly must not cost the full settle window.
	d := &openDriver{pkg: "com.launcher", becomes: "com.android.chrome", appears: 50 * time.Millisecond}
	h, sess := withOpener(t, d)

	started := time.Now()
	if _, err := openURL(h, sess, map[string]interface{}{"url": "https://example.com"}); err != nil {
		t.Fatalf("open: %v", err)
	}
	if took := time.Since(started); took > settleAfterStart/2 {
		t.Errorf("took %s of a %s budget for an app that appeared immediately", took, settleAfterStart)
	}
}

func TestOpenURLWaitsPastTheFirstAppLeaving(t *testing.T) {
	// Measured on an iPhone 17 Pro simulator: the app a link is opened over
	// changes its screen on the way out, and Safari arrives 500-900ms later.
	// Taking the first change as the answer reported the app being left.
	d := &openDriver{pkg: "dev.mobium.mobiumapp", transition: "leaving",
		becomes: "com.apple.mobilesafari", appears: 700 * time.Millisecond}
	h, sess := withOpener(t, d)
	res, err := openURL(h, sess, map[string]interface{}{"url": "https://example.com"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got := res.StructuredContent.(OpenURLView).App; got != "com.apple.mobilesafari" {
		t.Errorf("reported %q, the app being left; want the one the link opened", got)
	}
}

func TestADeepLinkIntoTheSameAppStillLands(t *testing.T) {
	// A link that opens a new screen in the app already in front changes the
	// screen and not the app. It must still be answered, once it has settled.
	d := &openDriver{pkg: "com.example.shop", transition: "product page"}
	h, sess := withOpener(t, d)
	started := time.Now()
	res, err := openURL(h, sess, map[string]interface{}{"url": "shop://product/42"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got := res.StructuredContent.(OpenURLView).App; got != "com.example.shop" {
		t.Errorf("app = %q, want the app it landed in", got)
	}
	if took := time.Since(started); took >= settleAfterStart {
		t.Errorf("took the whole %s budget; a settled deep link should end the wait", took)
	}
}

func TestOpenURLThatChangesNothingIsNotAnError(t *testing.T) {
	// Verified on the emulator against Chrome sitting on its first-run
	// dialog: the hierarchy was byte-identical before and after. A link that
	// visibly does nothing is not a failure, it is just a link.
	d := &openDriver{pkg: "com.android.chrome"}
	h, sess := withOpener(t, d)

	res, err := openURL(h, sess, map[string]interface{}{"url": "https://example.org"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got := res.StructuredContent.(OpenURLView).App; got != "com.android.chrome" {
		t.Errorf("app = %q, want the app that was already there", got)
	}
}

func TestOpenURLSettleStaysWithinTheCallBudget(t *testing.T) {
	if settleAfterStart >= callTimeout {
		t.Errorf("settleAfterStart (%s) is not under callTimeout (%s)", settleAfterStart, callTimeout)
	}
}

func launchOn(h *Handlers, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return h.launchAppOn(ctx, s, args)
}

func TestLaunchWaitsForTheAppToBeInFront(t *testing.T) {
	// Found through the Python client: launching Settings over a running
	// Chrome and immediately asking what was in the foreground answered
	// "chrome", because am start returns before the app is on screen.
	d := &openDriver{pkg: "com.android.chrome", becomes: "com.android.settings",
		appears: 300 * time.Millisecond}
	h, sess := withOpener(t, d)
	// Launch on this fake moves the app immediately; make it behave like the
	// device, where the switch trails the call.
	d.opened, d.openedAt = true, time.Now()

	res, err := launchOn(h, sess, map[string]interface{}{"app": "com.android.settings"})
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	if got := textOf(res); !strings.Contains(got, "launched com.android.settings") ||
		strings.Contains(got, "in the foreground") {
		t.Errorf("result %q; it returned before the app was in front", got)
	}
}

func TestLaunchSaysWhenSomethingElseIsInFront(t *testing.T) {
	// A launch that is accepted while a permission dialog or a chooser takes
	// the screen should say so, not report plain success.
	d := &openDriver{pkg: "com.android.permissioncontroller"}
	h, sess := withOpener(t, d)

	res, err := launchOn(h, sess, map[string]interface{}{"app": "com.example.shop"})
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	got := textOf(res)
	if !strings.Contains(got, "com.android.permissioncontroller") {
		t.Errorf("result %q does not say what is actually on screen", got)
	}
}

// textOf is the prose half of a tool result, which is what a CLI user reads.
func textOf(res *ToolsCallResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		b.WriteString(c.Text)
	}
	return b.String()
}

// blankLaunchDriver is an iOS app that is in front at once and draws its
// first screen only after a few reads, as MobiumApp did for 1.5 s on an
// Intel Mac (mobiumdev/mobium#320).
type blankLaunchDriver struct {
	fakeDriver
	t     *testing.T
	blank int
	reads int
}

func (d *blankLaunchDriver) Snapshot(ctx context.Context) (*uitree.Tree, error) {
	d.reads++
	if d.reads <= d.blank {
		return screen(d.t, ""), nil
	}
	return screen(d.t, "Login Demo"), nil
}

func (d *blankLaunchDriver) ForegroundApp(ctx context.Context) (string, error) {
	return "dev.mobium.mobiumapp", nil
}
func (d *blankLaunchDriver) Launch(ctx context.Context, app string) error    { return nil }
func (d *blankLaunchDriver) Terminate(ctx context.Context, app string) error { return nil }
func (d *blankLaunchDriver) Install(ctx context.Context, path string) error  { return nil }
func (d *blankLaunchDriver) OpenURL(ctx context.Context, url string) error   { return nil }

// A launch on iOS returns once the app has drawn something to act on, not
// when it is merely in front; one that never draws says so.
func TestALaunchWaitsForTheAppToDraw(t *testing.T) {
	defer func(w time.Duration) { drawnWait = w }(drawnWait)
	drawnWait = 600 * time.Millisecond
	launch := func(blank int) (*ToolsCallResult, *blankLaunchDriver) {
		d := &blankLaunchDriver{t: t, blank: blank}
		h := NewHandlers()
		s := &session{dev: fakeDevice(), driver: d}
		res, err := launchOn(h, s, map[string]interface{}{"app": "dev.mobium.mobiumapp"})
		if err != nil {
			t.Fatalf("launch: %v", err)
		}
		return res, d
	}

	res, d := launch(3)
	if d.reads < 4 || res.StructuredContent.(AppView).NotDrawn || strings.Contains(textOf(res), "drawn nothing") {
		t.Errorf("drawn after 3 blank reads: %d reads, %q", d.reads, textOf(res))
	}

	res, _ = launch(1000)
	if !res.StructuredContent.(AppView).NotDrawn || !strings.Contains(textOf(res), "has drawn nothing to act on") {
		t.Errorf("never drawn: %q", textOf(res))
	}
}

// grantDriver installs as Android does: granting every permission, or none.
type grantDriver struct {
	openDriver
	granted []bool
}

func (d *grantDriver) InstallGranting(ctx context.Context, path string, grantAll bool) error {
	d.granted = append(d.granted, grantAll)
	return nil
}

var _ mobiumdriver.GrantingInstaller = (*grantDriver)(nil)

func installOn(t *testing.T, d mobiumdriver.Driver, backend Backend, args map[string]interface{}) (*ToolsCallResult, error) {
	t.Helper()
	apk := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(apk, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	args["path"] = apk
	h := NewHandlers()
	s := &session{dev: fakeDevice(), driver: d, backend: backend}
	h.sessions["fake"] = s
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return h.installAppOn(ctx, s, args)
}

// TestInstallSaysWhatItGranted: Android's install grants every runtime
// permission unless told not to, and the answer says which (CHALLENGES 421).
func TestInstallSaysWhatItGranted(t *testing.T) {
	for _, tc := range []struct {
		args map[string]interface{}
		want bool
	}{
		{map[string]interface{}{}, true},
		{map[string]interface{}{"grant": true}, true},
		{map[string]interface{}{"grant": false}, false},
	} {
		d := &grantDriver{}
		res, err := installOn(t, d, BackendUIA2, tc.args)
		if err != nil {
			t.Fatal(err)
		}
		v, _ := res.StructuredContent.(InstallView)
		if len(d.granted) != 1 || d.granted[0] != tc.want || v.GrantedAll == nil || *v.GrantedAll != tc.want {
			t.Errorf("%v: installed granting %v, answered %+v (%q)", tc.args, d.granted, v.GrantedAll, textOf(res))
		}
		if tc.want && !strings.Contains(textOf(res), "every runtime permission granted") {
			t.Errorf("%v: the answer does not say it granted: %q", tc.args, textOf(res))
		}
	}
}

// slowInstallDriver installs until it is told to finish.
type slowInstallDriver struct {
	openDriver
	finish chan struct{}
}

func (d *slowInstallDriver) InstallGranting(ctx context.Context, path string, grantAll bool) error {
	select {
	case <-d.finish:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// TestInstallReportsProgress: a long install says it is still going, which is
// what keeps the client waiting past 120 seconds (CHALLENGES 546).
func TestInstallReportsProgress(t *testing.T) {
	old := slowHeartbeat
	slowHeartbeat = 5 * time.Millisecond
	t.Cleanup(func() { slowHeartbeat = old })

	apk := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(apk, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := &slowInstallDriver{finish: make(chan struct{})}
	h := NewHandlers()
	notices := 0
	h.SetProgress(func(m string) {
		if !strings.HasPrefix(m, "installing app.apk: ") {
			t.Errorf("notice %q", m)
		}
		if notices++; notices == 2 {
			close(d.finish)
		}
	})
	s := &session{dev: fakeDevice(), driver: d, backend: BackendUIA2}
	h.sessions["fake"] = s
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := h.installAppOn(ctx, s, map[string]interface{}{"path": apk}); err != nil {
		t.Fatalf("after %d notices: %v", notices, err)
	}
}

// TestInstallGrantRefusedWhereNothingIsGranted: an iOS install grants
// nothing, so asking it to grant is refused rather than ignored.
func TestInstallGrantRefusedWhereNothingIsGranted(t *testing.T) {
	if _, err := installOn(t, &openDriver{}, BackendWDA, map[string]interface{}{"grant": true}); mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("grant=true on iOS: %v", err)
	}
	res, err := installOn(t, &openDriver{}, BackendWDA, map[string]interface{}{})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := res.StructuredContent.(InstallView); v.GrantedAll == nil || *v.GrantedAll {
		t.Errorf("an iOS install answered granted_all %+v", v.GrantedAll)
	}
}

// bundleDriver records the path it was asked to install, and whether an
// app's Info.plist was there to install.
type bundleDriver struct {
	openDriver
	path  string
	found bool
}

func (d *bundleDriver) Install(ctx context.Context, path string) error {
	d.path = path
	_, err := os.Stat(filepath.Join(path, "Info.plist"))
	d.found = err == nil
	return nil
}

// TestInstallUnpacksAnIOSAppZip: on iOS, the .app inside a .zip is what is
// installed, since neither simctl nor devicectl installs the zip itself
// (CHALLENGES 486). Android is handed the file as it is.
func TestInstallUnpacksAnIOSAppZip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "MorphoMarket-ios-simulator.zip")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	out, _ := w.Create("Morpho Market.app/Info.plist")
	_, _ = out.Write([]byte("plist"))
	_ = w.Close()
	f.Close()

	call := func(backend Backend) (*bundleDriver, *ToolsCallResult, error) {
		d := &bundleDriver{}
		h := NewHandlers()
		s := &session{dev: fakeDevice(), driver: d, backend: backend}
		h.sessions["fake"] = s
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		res, err := h.installAppOn(ctx, s, map[string]interface{}{"path": src})
		return d, res, err
	}

	d, res, err := call(BackendWDA)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(d.path) != "Morpho Market.app" || !d.found {
		t.Errorf("iOS installed %q (app found: %v)", d.path, d.found)
	}
	if !strings.Contains(textOf(res), "Morpho Market.app, from MorphoMarket-ios-simulator.zip") {
		t.Errorf("the answer does not say what was installed: %q", textOf(res))
	}
	if _, err := os.Stat(d.path); !os.IsNotExist(err) {
		t.Errorf("the unpacked app was left at %s", d.path)
	}

	d, _, err = call(BackendUIA2)
	if err != nil {
		t.Fatal(err)
	}
	if d.path != src {
		t.Errorf("Android was handed %q, not the file", d.path)
	}
}

// optionDriver launches with options, recording them and answering timing.
type optionDriver struct {
	openDriver
	got    []mobiumdriver.LaunchOptions
	timing *device.LaunchTiming
}

func (d *optionDriver) LaunchOptions(ctx context.Context, app string, o mobiumdriver.LaunchOptions) (*device.LaunchTiming, error) {
	d.got = append(d.got, o)
	return d.timing, nil
}

// TestLaunchOptionsReachTheDriver: launch options are parsed and handed to
// the driver whole; a timed launch's state and time reach the answer; and
// options that cannot be what they say are refused before anything starts.
func TestLaunchOptionsReachTheDriver(t *testing.T) {
	run := func(args map[string]interface{}) (*optionDriver, *ToolsCallResult, error) {
		d := &optionDriver{openDriver: openDriver{pkg: "com.example.shop"},
			timing: &device.LaunchTiming{State: "COLD", TotalMs: 812, WaitMs: 815}}
		h := NewHandlers()
		h.implicitWait, h.settleWindow = 0, 0
		s := &session{dev: fakeDevice(), driver: d, backend: BackendDump}
		args["app"] = "com.example.shop"
		res, err := h.launchAppOn(context.Background(), s, args)
		return d, res, err
	}
	d, res, err := run(map[string]interface{}{
		"activity": ".CartActivity", "timed": true, "fresh": true,
		"extras": map[string]interface{}{"items": float64(3), "beta": true},
	})
	if err != nil || len(d.got) != 1 {
		t.Fatalf("%v, %v", err, d.got)
	}
	o := d.got[0]
	if o.Activity != ".CartActivity" || !o.Timed || !o.Fresh || o.Extras["items"] != float64(3) || o.Extras["beta"] != true {
		t.Errorf("the driver got %+v", o)
	}
	v, _ := res.StructuredContent.(AppView)
	if v.LaunchState != "COLD" || v.LaunchMs != 812 || !strings.Contains(textOf(res), "812 ms") {
		t.Errorf("the answer: %+v, %q", v, textOf(res))
	}

	d, _, err = run(map[string]interface{}{"arguments": []interface{}{"-UseStagingAPI"},
		"environment": map[string]interface{}{"API_URL": "http://localhost:8080"}})
	if err != nil || len(d.got) != 1 || d.got[0].Arguments[0] != "-UseStagingAPI" || d.got[0].Environment["API_URL"] == "" {
		t.Errorf("arguments and environment: %v, %+v", err, d.got)
	}

	for _, bad := range []map[string]interface{}{
		{"arguments": "-x"},
		{"arguments": []interface{}{1}},
		{"environment": map[string]interface{}{"N": float64(1)}},
		{"extras": "x"},
		{"extras": map[string]interface{}{"a": "b"}, "gray_box": true},
	} {
		d, _, err := run(bad)
		if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument || len(d.got) != 0 {
			t.Errorf("%v: %v, launched %v", bad, err, d.got)
		}
	}

	// No options: the plain launch, as before.
	d, _, err = run(map[string]interface{}{})
	if err != nil || len(d.got) != 0 {
		t.Errorf("a plain launch went through the options: %v, %v", err, d.got)
	}
}

// coldDriver is an iOS cold start: the tree shows SpringBoard until the app's
// own state has been asked, which says state; then it shows the app.
type coldDriver struct {
	openDriver
	state string
	asked bool
	reads int
}

func (d *coldDriver) ForegroundApp(ctx context.Context) (string, error) {
	d.reads++
	if d.asked && d.state == device.AppForeground {
		return "com.apple.MobileAddressBook", nil
	}
	return "com.apple.springboard", nil
}
func (d *coldDriver) AppState(ctx context.Context, appID string) (device.AppState, error) {
	d.asked = true
	return device.AppState{State: d.state}, nil
}
func (d *coldDriver) Background(ctx context.Context, appID string, t time.Duration) error { return nil }

// TestLaunchWaitsForAColdStartTheSystemReports: on an iOS simulator Contacts
// was in front by its own state at 1.8 s and in the tree only at 3.2 s, past
// the wait, and launch said SpringBoard was in front. While the app's state
// says foreground the tree is waited for; an app that is not in front is
// answered when the wait ends, with no more (CHALLENGES 431).
func TestLaunchWaitsForAColdStartTheSystemReports(t *testing.T) {
	oldSettle, oldCold := settleAfterStart, coldStartWait
	settleAfterStart, coldStartWait = 200*time.Millisecond, 2*time.Second
	defer func() { settleAfterStart, coldStartWait = oldSettle, oldCold }()

	h := NewHandlers()
	want := "com.apple.MobileAddressBook"
	d := &coldDriver{state: device.AppForeground}
	if got := h.awaitForeground(context.Background(), &session{dev: fakeDevice(), driver: d}, want, "", ""); got != want {
		t.Errorf("a cold start the system says is in front read as %q", got)
	}

	d = &coldDriver{state: device.AppBackground}
	start := time.Now()
	if got := h.awaitForeground(context.Background(), &session{dev: fakeDevice(), driver: d}, want, "", ""); got != "com.apple.springboard" {
		t.Errorf("an app not in front read as %q", got)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("an app not in front was waited for %s", took)
	}
}

// A link the app in front handles, which changes nothing on screen: Morpho
// Market's bug switch. Every open waited the whole settleAfterStart for
// another app that could not come, 3.1 s a link on the Android 17 emulator.
// CHALLENGES 436.
func TestALinkIntoTheAppInFrontThatShowsNothingWaitsOnlyTheQuietBound(t *testing.T) {
	d := &openDriver{pkg: "dev.mobium.shop"}
	h, sess := withOpener(t, d)
	h.linkHandler = func(context.Context, *session, string) (string, error) { return "dev.mobium.shop", nil }
	started := time.Now()
	res, err := openURL(h, sess, map[string]interface{}{"url": "mobiumshop://bugs?on=round-down"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got := res.StructuredContent.(OpenURLView).App; got != "dev.mobium.shop" {
		t.Errorf("app = %q", got)
	}
	if took := time.Since(started); took >= settleAfterStart || took < sameAppLinkQuiet {
		t.Errorf("took %s; want the quiet bound, %s, not the %s budget", took, sameAppLinkQuiet, settleAfterStart)
	}
}

// One whose screen changes answers at the change, without the hold that
// tells a deep link from an app on its way out.
func TestALinkIntoTheAppInFrontAnswersAtTheChange(t *testing.T) {
	d := &openDriver{pkg: "dev.mobium.shop", transition: "empty cart"}
	h, sess := withOpener(t, d)
	h.linkHandler = func(context.Context, *session, string) (string, error) { return "dev.mobium.shop", nil }
	started := time.Now()
	if _, err := openURL(h, sess, map[string]interface{}{"url": "mobiumshop://reset"}); err != nil {
		t.Fatalf("open: %v", err)
	}
	if took := time.Since(started); took >= sameAppSettle {
		t.Errorf("took %s; a changed screen in the app in front needs no %s hold", took, sameAppSettle)
	}
}

// A link another app handles keeps the full wait: the app it opens arrives
// after the one it leaves has changed its screen.
func TestALinkIntoAnotherAppStillWaitsForIt(t *testing.T) {
	d := &openDriver{pkg: "dev.mobium.mobiumapp", transition: "leaving",
		becomes: "com.android.chrome", appears: 700 * time.Millisecond}
	h, sess := withOpener(t, d)
	h.linkHandler = func(context.Context, *session, string) (string, error) { return "com.android.chrome", nil }
	res, err := openURL(h, sess, map[string]interface{}{"url": "https://example.com"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got := res.StructuredContent.(OpenURLView).App; got != "com.android.chrome" {
		t.Errorf("reported %q; want the app the link opened", got)
	}
}

// targetDriver can give a link to one app; the app named comes forward.
type targetDriver struct {
	openDriver
	gaveTo string
	// stays, when set, keeps the first app in front: the link was given and
	// nothing came forward.
	stays bool
}

func (d *targetDriver) OpenURLIn(ctx context.Context, url, app string) error {
	d.gaveTo = app
	d.opened, d.openedAt = true, time.Now()
	if !d.stays {
		d.becomes = app
	}
	return nil
}

func TestOpenURLGivesTheLinkToTheNamedApp(t *testing.T) {
	for _, c := range []struct {
		backend Backend
		url     string
		note    bool
	}{
		{BackendDump, "https://example.com/cart", false},
		{BackendWDA, "https://example.com/cart", true},
		{BackendWDA, "shop://cart", false},
	} {
		d := &targetDriver{openDriver: openDriver{pkg: "com.launcher"}}
		h, s := withOpener(t, &d.openDriver)
		s.driver, s.backend = d, c.backend
		res, err := openURL(h, s, map[string]interface{}{"url": c.url, "app": "com.example.shop"})
		if err != nil {
			t.Fatalf("%s %s: %v", c.backend, c.url, err)
		}
		if d.gaveTo != "com.example.shop" {
			t.Errorf("%s %s: the link went to %q", c.backend, c.url, d.gaveTo)
		}
		if got := res.StructuredContent.(OpenURLView).App; got != "com.example.shop" {
			t.Errorf("%s %s: reported %q in front", c.backend, c.url, got)
		}
		if got := strings.Contains(textOf(res), "not as a universal link"); got != c.note {
			t.Errorf("%s %s: %q, want the universal-link note %v", c.backend, c.url, textOf(res), c.note)
		}
	}
}

func TestOpenURLSaysWhenTheNamedAppDidNotComeForward(t *testing.T) {
	d := &targetDriver{openDriver: openDriver{pkg: "com.launcher"}, stays: true}
	h, s := withOpener(t, &d.openDriver)
	s.driver = d
	_, err := openURL(h, s, map[string]interface{}{"url": "shop://cart", "app": "com.example.shop"})
	if mobiumerr.CodeOf(err) != mobiumerr.NotConfirmed {
		t.Errorf("got %v, want not_confirmed", err)
	}
}

func TestOpenURLRefusesAnAppADriverCannotTarget(t *testing.T) {
	d := &openDriver{pkg: "com.launcher"}
	h, s := withOpener(t, d)
	_, err := openURL(h, s, map[string]interface{}{"url": "shop://cart", "app": "com.example.shop"})
	if mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("got %v, want unsupported", err)
	}
	if d.opened {
		t.Error("the link was opened anyway, where the device chose")
	}
}

func TestOpenURLGivesALinkToTheAppItsRuleNames(t *testing.T) {
	d := &targetDriver{openDriver: openDriver{pkg: "com.launcher"}}
	h, s := withOpener(t, &d.openDriver)
	s.driver = d
	rules, _ := ParseLinkRules([]string{"shop://*=com.example.shop"})
	h.policy = Policy{AllowLinks: rules}
	res, err := openURL(h, s, map[string]interface{}{"url": "shop://cart"})
	if err != nil {
		t.Fatal(err)
	}
	if d.gaveTo != "com.example.shop" || !strings.Contains(textOf(res), "link rule shop://*=com.example.shop") {
		t.Errorf("went to %q: %q", d.gaveTo, textOf(res))
	}
	d2 := &targetDriver{openDriver: openDriver{pkg: "com.launcher", becomes: "com.android.chrome"}}
	h2, s2 := withOpener(t, &d2.openDriver)
	s2.driver = d2
	h2.policy = Policy{AllowLinks: rules}
	if _, err := openURL(h2, s2, map[string]interface{}{"url": "https://example.com"}); err != nil || d2.gaveTo != "" {
		t.Errorf("a link no rule matches was given to %q (%v)", d2.gaveTo, err)
	}
}
