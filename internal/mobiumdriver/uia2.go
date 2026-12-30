package mobiumdriver

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"math"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// UiAutomator2 is the device-side server, driven directly over HTTP with no
// other process in between. It replaces `uiautomator dump`, which costs a
// couple of seconds per snapshot and cannot type or gesture at all.
const (
	// uia2DevicePort is the port the server listens on inside the device.
	uia2DevicePort = 6790
	// instrumentTarget is the instrumentation that hosts the server.
	instrumentTarget = "io.appium.uiautomator2.server.test/androidx.test.runner.AndroidJUnitRunner"
	// serverReadyTimeout bounds how long to wait for the server to answer
	// /status after instrumentation starts.
	serverReadyTimeout = 45 * time.Second
	// requestTimeout bounds a single HTTP call to the server.
	requestTimeout = 60 * time.Second
	// healthTimeout bounds the readiness ping. It runs against a forwarded
	// local port, so a healthy server answers in about a millisecond.
	healthTimeout = 2 * time.Second
)

// UIA2 drives an Android device through the UiAutomator2 server.
type UIA2 struct {
	adb   *device.ADB
	w3c   *w3cClient
	phone phoneCheck

	mu       sync.Mutex
	port     int
	instrum  *exec.Cmd
	instrLog *device.SyncBuffer
	cancel   context.CancelFunc
	// gray hears an app launched with the gray-box library on.
	gray grayBox
	// windowed is a device whose apps are windows over one another, read
	// every window at once (uitree.MarkWindows).
	windowed bool
	// bars and keyboard are what a car's tree takes as uitree.SystemBars and
	// uitree.KeyboardPackage.
	bars     []string
	keyboard string
	// statusBar is the status bar's height for the rotation in statusBarRot,
	// read once per session and rotation (uitree.Tree.StatusBar).
	statusBar    int
	statusBarRot int
	statusBarSet bool
	// filled is the field SetText last filled without giving it focus, until
	// any input or navigation but a fill or the keyboard. The keyboard calls
	// give it focus first (focusFilled).
	filled filledField
}

type filledField struct {
	el, text string
	// focusWas is the element that had focus before the fill.
	focusWas string
}

// carSystemBars is the package that draws a car's top and bottom bars, on
// the Android Automotive 15 emulator.
var carSystemBars = []string{"com.android.systemui"}

// NewUIA2 prepares a driver. Nothing touches the device until Start.
func NewUIA2(adb *device.ADB) *UIA2 {
	u := &UIA2{adb: adb, w3c: newW3CClient(requestTimeout)}
	u.w3c.lost = adb.Lost
	return u
}

func (u *UIA2) Name() string { return "android/uiautomator2" }

// Start installs the server if needed, launches it, forwards a port and opens
// a session. It is safe to call on an already-started driver.
func (u *UIA2) Start(ctx context.Context, progress func(string)) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, sid := u.w3c.endpoint(); sid != "" {
		return nil
	}

	unlocked, err := u.adb.EnsureStorageUnlocked(ctx)
	if err != nil {
		return err
	}
	if unlocked && progress != nil {
		progress("unlocked the emulator's storage with mobium's PIN " + device.MobiumPIN +
			", which it had not been since it started; its lock screen stays up")
	}
	if err := u.adb.EnsureUIA2Installed(ctx, progress); err != nil {
		return err
	}
	// A server already running here was left by a daemon that died without
	// tearing down — killed, or crashed. Starting the instrumentation again
	// does replace it, but not at once: the old one went on answering its
	// port for a moment, the new session opened on it, and the next call
	// read EOF as it went — 2 calls in 15 straight after a kill -9, on an
	// Android 15 emulator. Stopped first, as teardown stops it, the session
	// opens on the server this call started. Its forward would otherwise
	// stay until adb restarted. Neither is fatal: nothing running is the
	// ordinary case.
	u.adb.StopUIA2(ctx)
	_, _ = u.adb.RemoveForwardsTo(ctx, uia2DevicePort)

	// The instrumentation must outlive this call, so it gets its own context
	// rather than the per-command one.
	runCtx, cancel := context.WithCancel(context.Background())
	// DISABLE_SUPPRESS_ACCESSIBILITY_SERVICES opens the server's UiAutomation
	// connection without silencing every other accessibility service, so
	// TalkBack keeps running through a session. It is an instrumentation
	// argument, read once when the server starts: the server accepts a
	// disableSuppressAccessibilityService setting and goes on unbinding them.
	// CHALLENGES 208.
	cmd, log, err := u.adb.Start(runCtx, "shell", "am", "instrument", "-w",
		"-e", "disableAnalytics", "true",
		"-e", "DISABLE_SUPPRESS_ACCESSIBILITY_SERVICES", "true",
		instrumentTarget)
	if err != nil {
		cancel()
		return err
	}
	u.instrum, u.instrLog, u.cancel = cmd, log, cancel

	port, err := u.adb.Forward(ctx, uia2DevicePort)
	if err != nil {
		u.teardownLocked(ctx)
		return fmt.Errorf("forward UiAutomator2 port: %w", err)
	}
	u.port = port
	u.w3c.setBase(fmt.Sprintf("http://127.0.0.1:%d", port))

	if progress != nil {
		progress("waiting for the UiAutomator2 server to start")
	}
	if err := u.waitReady(ctx); err != nil {
		u.teardownLocked(ctx)
		return err
	}
	if err := u.w3c.openSession(ctx, nil); err != nil {
		u.teardownLocked(ctx)
		return err
	}
	horizon, err := u.adb.HorizonOS(ctx)
	if err != nil {
		u.teardownLocked(ctx)
		return err
	}
	car, err := u.adb.Automotive(ctx)
	if err != nil {
		u.teardownLocked(ctx)
		return err
	}
	u.windowed = horizon || car
	u.bars, u.keyboard = nil, ""
	u.statusBarSet = false
	if car {
		u.bars, u.keyboard = carSystemBars, u.adb.InputMethodPackage(ctx)
	}
	if err := u.configure(ctx); err != nil {
		u.teardownLocked(ctx)
		return err
	}
	// Anything else that attaches to the device-side server invalidates this
	// session; recover rather than failing every later command — with the
	// idle wait capped again, since a new session starts from the default.
	u.w3c.reopen = func(ctx context.Context) error {
		if err := u.w3c.openSession(ctx, nil); err != nil {
			return err
		}
		return u.configure(ctx)
	}
	return nil
}

// idleWaitCap is how long UiAutomator2 may wait for the app to go idle
// before a read, in milliseconds.
//
// The server's default is 10000: on a screen that animates, every read
// blocked until the animation ended — MobiumApp's three-second confetti took
// 3.73s to read and was always read as over, and a find during a slower burst
// took 11s. Zero, which is how WebDriverAgent behaves, broke launch instead:
// a tap right after one landed on a row still moving into place, reaching
// its screen 1 time in 5. Measured on a Pixel 7 AVD, 500 did both — 5 of 5
// after launch, and reads mid-burst in 1.3–1.7s that saw it falling
// (CHALLENGES 109).
const idleWaitCap = 500

// listenForToasts is UiAutomator2's notification listener, which records
// toasts for a client that asserts on them. Mobium never asks for them, and
// while the listener runs, every read of the screen fails with "Cannot set
// AccessibilityNodeInfo's field 'mSealed'" for as long as a system toast is
// up: one toast held a read for 3.6s, five queued outlasted the six-second
// retry, on a Pixel 7 AVD and a Pixel 8 Pro alike. With it off, the read
// after five toasts took 0.6s and saw the app beneath them (CHALLENGES 254).
const listenForToasts = false

var textEntrySettings = []string{"includeA11yActionsInPageSource", "disableIdLocatorAutocompletion"}

// configure sets the server's idle wait to idleWaitCap and turns its toast
// listener off, and on a device whose apps are windows over one another has
// it read every window, and confirms each by reading it back. It also has the
// server list each node's actions, which SetText reads, and look an id up as
// given, which elementFor needs (CHALLENGES 509).
func (u *UIA2) configure(ctx context.Context) error {
	path := u.w3c.sessionPath("/appium/settings")
	settings := map[string]interface{}{
		"waitForIdleTimeout":         idleWaitCap,
		"enableNotificationListener": listenForToasts,
	}
	for _, name := range textEntrySettings {
		settings[name] = true
	}
	if u.windowed {
		settings["enableMultiWindows"] = true
	}
	if err := u.w3c.do(ctx, http.MethodPost, path, map[string]interface{}{
		"settings": settings,
	}, nil); err != nil {
		return fmt.Errorf("configure the UiAutomator2 server: %w", err)
	}
	var got struct {
		Value map[string]interface{} `json:"value"`
	}
	if err := u.w3c.do(ctx, http.MethodGet, path, nil, &got); err != nil {
		return fmt.Errorf("read back the UiAutomator2 server's settings: %w", err)
	}
	if v, ok := got.Value["waitForIdleTimeout"].(float64); !ok || v != idleWaitCap {
		return mobiumerr.New(mobiumerr.NotConfirmed, "UiAutomator2 accepted waitForIdleTimeout %d and reads back %v",
			idleWaitCap, got.Value["waitForIdleTimeout"])
	}
	if got.Value["enableNotificationListener"] != interface{}(listenForToasts) {
		return mobiumerr.New(mobiumerr.NotConfirmed, "UiAutomator2 accepted enableNotificationListener %v and reads back %v",
			listenForToasts, got.Value["enableNotificationListener"])
	}
	for _, name := range textEntrySettings {
		if got.Value[name] != interface{}(true) {
			return mobiumerr.New(mobiumerr.NotConfirmed, "UiAutomator2 accepted %s true and reads back %v",
				name, got.Value[name])
		}
	}
	if u.windowed && got.Value["enableMultiWindows"] != interface{}(true) {
		return mobiumerr.New(mobiumerr.NotConfirmed, "UiAutomator2 accepted enableMultiWindows true and reads back %v",
			got.Value["enableMultiWindows"])
	}
	return nil
}

// waitReady polls /status until the server answers.
func (u *UIA2) waitReady(ctx context.Context) error {
	deadline := time.Now().Add(serverReadyTimeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if u.w3c.ready(ctx) {
			return nil
		}
		// The instrumentation exiting means the server will never come up;
		// its output is the only place the reason appears.
		if u.instrum != nil && u.instrum.ProcessState != nil {
			return mobiumerr.New(mobiumerr.DeviceServer, "the UiAutomator2 server exited during startup:\n%s",
				strings.TrimSpace(u.instrLog.String()))
		}
		time.Sleep(150 * time.Millisecond)
	}
	return mobiumerr.New(mobiumerr.Timeout, "the UiAutomator2 server did not become ready within %s:\n%s",
		serverReadyTimeout, strings.TrimSpace(u.instrLog.String()))
}

// Healthy reports whether the server is still answering on this session.
//
// Emulator serials are reused across restarts, so a cached session can outlive
// the device it was made for.
func (u *UIA2) Healthy(ctx context.Context) bool {
	base, sid := u.w3c.endpoint()
	if base == "" || sid == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	return u.w3c.ready(ctx)
}

// Close ends the session and stops the server.
func (u *UIA2) Close() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	u.teardownLocked(ctx)
	return nil
}

func (u *UIA2) teardownLocked(ctx context.Context) {
	u.w3c.closeSession(ctx)
	u.gray.close()
	if u.port != 0 {
		u.adb.RemoveForward(ctx, u.port)
		u.port = 0
	}
	// Before the host is canceled: see StopUIA2 for the crash report the
	// other order leaves on the device.
	if u.instrum != nil {
		u.adb.StopUIA2(ctx)
	}
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
	if u.instrum != nil {
		u.instrum.Wait()
		u.instrum = nil
	}
	u.w3c.setBase("")
}

// transientSnapshot reports whether a failed hierarchy read is worth retrying.
//
// Reading the tree while the screen is mid-animation fails with "Cannot set
// AccessibilityNodeInfo's field 'mSealed' to 'true'" — accessibility nodes are
// being recycled underneath the read. It is not a state anyone can wait out
// deliberately, because the caller has no way to know an animation is running;
// it simply succeeds a moment later. Found by opening the notification shade
// and mapping immediately, which is exactly what a caller does.
//
// The dump backend has always retried its own transient failure ("null root
// node"); this one had no equivalent, so the error reached the user looking
// like a broken device.
func transientSnapshot(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, marker := range []string{
		"mSealed",                    // nodes recycled mid-read, during an animation
		"AccessibilityNodeInfo",      // the same family of failure
		"UiAutomation not connected", // the service is still coming up
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// Snapshot fetches and parses the UI hierarchy.
func (u *UIA2) Snapshot(ctx context.Context) (*uitree.Tree, error) {
	xml, err := u.source(ctx)
	if err != nil {
		return nil, err
	}
	tree, err := uitree.ParseAndroid([]byte(xml))
	if err != nil {
		return nil, err
	}
	if u.windowed {
		tree.MarkWindows()
		tree.SystemBars, tree.KeyboardPackage = u.bars, u.keyboard
	} else {
		tree.StatusBar = u.statusBarHeight(ctx, tree.Rotation)
	}
	return hideTree(tree, u.phone.is(ctx, u.adb), androidPrivate, false), nil
}

// statusBarHeight is the status bar's height for rotation, or 0 when the
// server does not say. A failed read is kept too, so it costs one request.
func (u *UIA2) statusBarHeight(ctx context.Context, rotation int) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.statusBarSet || u.statusBarRot != rotation {
		h, err := u.w3c.statusBarHeight(ctx)
		if err != nil {
			h = 0
		}
		u.statusBar, u.statusBarRot, u.statusBarSet = h, rotation, true
	}
	return u.statusBar
}

// Source is the hierarchy as the UiAutomator2 server sent it, in pixels.
func (u *UIA2) Source(ctx context.Context) (Source, error) {
	xml, err := u.source(ctx)
	if err != nil {
		return Source{}, err
	}
	return hideSource(Source{XML: []byte(xml), Units: UnitsPixels}, u.phone.is(ctx, u.adb), androidPrivateElement, false)
}

// source fetches the hierarchy, retrying the failures that mean "the screen
// was moving" rather than "the screen cannot be read".
func (u *UIA2) source(ctx context.Context) (string, error) {
	deadline := time.Now().Add(uia2MovingScreenBudget)
	var lastErr error
	for attempt := 1; ; attempt++ {
		xml, err := u.w3c.source(ctx)
		if err == nil {
			return xml, nil
		}
		lastErr = err
		if !transientSnapshot(err) {
			return "", err
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("could not read the UI hierarchy after %d attempts over %s, "+
				"each failing while the screen was changing: %w", attempt, uia2MovingScreenBudget, lastErr)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(uia2RetryDelay):
		}
	}
}

// uia2MovingScreenBudget is how long a read keeps retrying the failures that
// mean the screen was changing, and uia2RetryDelay how far apart.
//
// Three tries 700ms apart were enough while UiAutomator2 waited up to 10s
// for the app to go idle before every read; with that capped at half a second
// (CHALLENGES 109) a read lands in the motion itself, and on a Pixel 8 Pro a
// pager still coasting after a swipe failed all three. A budget in time, not
// a count, is what the motion is measured in; only these failures are
// retried, and every other one still surfaces at once (CHALLENGES 51).
const (
	uia2MovingScreenBudget = 6 * time.Second
	uia2RetryDelay         = 300 * time.Millisecond
)

// Screenshot captures the screen as PNG.
//
// This goes through adb rather than the server's own /screenshot endpoint,
// which was measured at 0.67s against 0.13s for `adb exec-out screencap`: the
// server base64s the image through HTTP, while adb streams the bytes. The
// server endpoint remains the fallback for a device where screencap fails.
func (u *UIA2) Screenshot(ctx context.Context) ([]byte, error) {
	if u.phone.is(ctx, u.adb) {
		return maskShot(ctx, u.Snapshot, u.screenshot)
	}
	return u.screenshot(ctx)
}

func (u *UIA2) screenshot(ctx context.Context) ([]byte, error) {
	out, err := u.adb.ExecOut(ctx, "screencap", "-p")
	if err == nil {
		if png, ok := pngIn(out); ok {
			return png, nil
		}
	}
	return u.screenshotViaServer(ctx)
}

func (u *UIA2) screenshotViaServer(ctx context.Context) ([]byte, error) {
	var resp struct {
		Value string `json:"value"`
	}
	if err := u.w3c.do(ctx, http.MethodGet, u.w3c.sessionPath("/screenshot"), nil, &resp); err != nil {
		return nil, err
	}
	png, err := base64.StdEncoding.DecodeString(resp.Value)
	if err != nil {
		return nil, fmt.Errorf("decode screenshot: %w", err)
	}
	if !bytes.HasPrefix(png, pngMagic) {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "screenshot is %d bytes that are not a PNG", len(png))
	}
	return png, nil
}

// Tap touches a point using a W3C pointer action.
func (u *UIA2) Tap(ctx context.Context, x, y int) error {
	u.filled = filledField{}
	return u.w3c.pointerSequence(ctx, tapActions(x, y))
}

// LongPress holds a point down.
func (u *UIA2) LongPress(ctx context.Context, x, y int, d time.Duration) error {
	u.filled = filledField{}
	return u.w3c.pointerSequence(ctx, pressActions(x, y, d))
}

// Swipe drags from one point to another over the given duration.
func (u *UIA2) Swipe(ctx context.Context, x1, y1, x2, y2 int, d time.Duration) error {
	u.filled = filledField{}
	return u.w3c.pointerSequence(ctx, dragActions(x1, y1, x2, y2, d))
}

// SetSliderPosition moves a seek bar by touching its track at the position,
// as a person does: a seek bar jumps to where it is touched. Not through
// UiAutomator2's set-value, which sets progress in the bar's own units —
// "8" was Volume 80 and "0.8" was 0 on the Pixel 8 Pro — with no way to
// learn the bar's maximum short of moving it to its end. Touched, 0.2, 0.5
// and 0.8 of the Volume bar read 20, 50 and 80. The track is inset from the
// bar by 16dp at each end, Android's own padding: without it, the
// continuous Balance read 0.23 for 0.25 and 0.77 for 0.75. CHALLENGES 227.
//
// A thumb of a two-thumb slider is dragged instead (range.go): Material's
// RangeSlider reports each thumb as a seek bar the size of the thumb, so a
// touch inside it moved nothing, and a touch on the track moves whichever
// thumb is nearer — at 0.5 of a full range, the two were 502 and 503 pixels
// away. Measured on Morpho Market's price range, Compose Material 3, on the
// Android 15 emulator.
func (u *UIA2) SetSliderPosition(ctx context.Context, n *uitree.Node, position float64) error {
	if position < 0 || position > 1 {
		return mobiumerr.New(mobiumerr.InvalidArgument, "a slider position is from 0 to 1, not %g", position)
	}
	if _, _, ok := uitree.RangeThumb(n); ok {
		return dragThumb(ctx, n, position, thumbDrive{
			inset: func(*uitree.Node) int { return u.dp(ctx, rangeTrackInsetDp) },
			slop:  u.dp(ctx, touchSlopDp), edge: u.dp(ctx, edgeGestureDp), maxGain: u.thumbMaxGain(),
			drag: func(x1, y1, x2, y2 int) error {
				return u.w3c.pointerSequence(ctx, thumbDrag(x1, y1, x2, y2))
			},
			snapshot: u.Snapshot,
		})
	}
	x, y := sliderTouch(n.Bounds, u.dp(ctx, 16), position)
	return u.Tap(ctx, x, y)
}

// thumbMaxGain is how far a drag may carry a thumb for each pixel of
// finger before a drag has shown it: on Horizon OS a Compose app's panel,
// drawn 2.48 times its size, magnified drags by about that (CHALLENGES 367).
func (u *UIA2) thumbMaxGain() float64 {
	if u.windowed {
		return 3
	}
	return 1
}

// sliderTouch is the point on a seek bar's track at position, the track
// being the bar less inset at each end — no more than a quarter of the bar
// — and never the bar's last pixel, which takes no touch: a tap there left
// Volume where it was.
func sliderTouch(b uitree.Rect, inset int, position float64) (int, int) {
	if 4*inset > b.Width() {
		inset = b.Width() / 4
	}
	x := b.X1 + inset + int(math.Round(position*float64(b.Width()-2*inset)))
	x = max(b.X1+1, min(x, b.X2-2))
	_, y := b.Center()
	return x, y
}

// dp is n density-independent pixels in this device's pixels, from `wm
// density` (the override when there is one), or n itself if it cannot be read.
func (u *UIA2) dp(ctx context.Context, n int) int {
	out, err := u.adb.Shell(ctx, "wm", "density")
	if err != nil {
		return n
	}
	dpi := 0
	for _, m := range densityLine.FindAllStringSubmatch(string(out), -1) {
		if v, err := strconv.Atoi(m[1]); err == nil {
			dpi = v // the override comes after the physical density
		}
	}
	if dpi <= 0 {
		return n
	}
	return int(math.Round(float64(n) * float64(dpi) / 160))
}

var densityLine = regexp.MustCompile(`density:\s*(\d+)`)

// SetText types into the element a node names.
//
// The node is located server-side by its resource-id, or by an XPath rebuilt
// from its position in the snapshot it came from, so the value goes to the
// element the caller resolved rather than to whatever currently holds focus.
//
// A virtual field — one an accessibility provider made up, as Flutter's
// are — that does not have focus is clicked first, as a person taps a field
// before typing. Flutter offers a field's set-text action only while it has
// focus: unfocused, the value went nowhere, the tree still read it back, and
// the app's own field stayed empty (CHALLENGES 206). A real EditText takes
// text unfocused, and is not clicked: a click starts an autofill session,
// and on a phone with a password manager every login then ended in an offer
// to save the password. Nor is a virtual field that offers set-text without
// focus, as Compose's does (CHALLENGES 509).
//
// The click raises the soft keyboard where there was none, and on the next
// tap the keyboard covered the button below the field, which no typing had
// done before. So a keyboard the click brought up is put away again: the
// screen is left as the caller had it, with the text in the field.
func (u *UIA2) SetText(ctx context.Context, n *uitree.Node, text string) error {
	elID, err := u.elementFor(ctx, n)
	if err != nil {
		return err
	}
	u.filled = filledField{}
	if n.Focused || !n.Virtual {
		return u.replaceText(ctx, elID, text)
	}
	if n.TakesText {
		f := filledField{el: elID, text: text}
		if inSnapshot(n, func(at *uitree.Node) bool { return at.Focused }) > 0 {
			f.focusWas = u.focusedElement(ctx)
		}
		if err := u.replaceText(ctx, elID, text); err != nil {
			return err
		}
		u.filled = f
		return nil
	}
	return u.withFocus(ctx, elID, func() error { return u.replaceText(ctx, elID, text) })
}

// replaceText sets a field's whole text. Not asked to replace, the server adds
// to what the field held, unless the field still shows it just after being
// cleared (CHALLENGES 514).
func (u *UIA2) replaceText(ctx context.Context, elID, text string) error {
	return u.w3c.do(ctx, http.MethodPost, u.w3c.sessionPath("/element/"+elID+"/value"),
		map[string]interface{}{"text": text, "replace": true}, nil)
}

// withFocus clicks a field to give it focus, runs do, and puts away a
// keyboard the click raised.
func (u *UIA2) withFocus(ctx context.Context, elID string, do func() error) error {
	keyboardWasUp := true
	if u.adb != nil {
		keyboardWasUp, _ = u.adb.KeyboardShown(ctx)
	}
	if err := u.w3c.do(ctx, http.MethodPost, u.w3c.sessionPath("/element/"+elID+"/click"), map[string]interface{}{}, nil); err != nil {
		return err
	}
	if err := do(); err != nil {
		return err
	}
	if !keyboardWasUp {
		u.putKeyboardAway(ctx)
	}
	return nil
}

// focusFilled gives focus to the field SetText filled without it, so that a
// key or text sent after a fill reaches that field (CHALLENGES 509). Not when
// the app has moved focus on since, as a one-time code's boxes do. The text is
// set again because the click puts the cursor where it lands, mid-text.
func (u *UIA2) focusFilled(ctx context.Context) error {
	f := u.filled
	if f.el == "" {
		return nil
	}
	u.filled = filledField{}
	var now string
	// Focus in transit reads as none; give it a moment to land.
	for i := 0; i < 3 && now == ""; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
		now = u.focusedElement(ctx)
	}
	if now != "" && now != f.focusWas {
		return nil
	}
	err := u.withFocus(ctx, f.el, func() error { return u.replaceText(ctx, f.el, f.text) })
	if mobiumerr.CodeOf(err) == mobiumerr.NoSuchElement || staleApp(err) {
		return nil // it has left the screen
	}
	return err
}

// focusedElement is the element with focus, or "".
func (u *UIA2) focusedElement(ctx context.Context) string {
	id, err := u.w3c.activeElement(ctx)
	if err != nil {
		return ""
	}
	if focused, _ := u.w3c.elementAttribute(ctx, id, "focused"); focused != "true" {
		return ""
	}
	return id
}

// putKeyboardAway hides a keyboard that a focusing click raised, giving it
// half a second to arrive; with a hardware keyboard it never does. Not being
// able to hide it is not a failure to type, and the keyboard check before the
// next tap still asks about it.
func (u *UIA2) putKeyboardAway(ctx context.Context) {
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		if up, err := u.adb.KeyboardShown(ctx); err == nil && up {
			_ = u.HideKeyboard(ctx)
			return
		}
		if time.Now().After(deadline) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Clear empties a text field.
func (u *UIA2) Clear(ctx context.Context, n *uitree.Node) error {
	elID, err := u.elementFor(ctx, n)
	if err != nil {
		return err
	}
	return u.w3c.clearElement(ctx, elID)
}

func (u *UIA2) elementFor(ctx context.Context, n *uitree.Node) (string, error) {
	// The server answers an id with its first match, so an id several nodes
	// share, as a list's rows do, cannot say which one is meant.
	if n.TestID != "" && inSnapshot(n, func(at *uitree.Node) bool { return at.TestID == n.TestID }) == 1 {
		if id, err := u.w3c.findElement(ctx, "id", n.TestID); err == nil {
			return id, nil
		}
		// Falling through to the position is not a guess: it is the same
		// lookup used for every node with no resource-id at all, against
		// the snapshot the caller already resolved. See CHALLENGES 55.
	}
	return u.w3c.findElement(ctx, "xpath", xpathFor(n))
}

// inSnapshot counts the nodes of n's snapshot that match.
func inSnapshot(n *uitree.Node, match func(*uitree.Node) bool) int {
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	found := 0
	var count func(*uitree.Node)
	count = func(at *uitree.Node) {
		if match(at) {
			found++
		}
		for _, c := range at.Children {
			count(c)
		}
	}
	count(root)
	return found
}

// xpathFor rebuilds an absolute XPath from a node's sibling path. Our paths
// are 0-based and XPath positions are 1-based.
func xpathFor(n *uitree.Node) string {
	if n.Path == "" {
		return "/hierarchy"
	}
	var sb strings.Builder
	sb.WriteString("/hierarchy")
	for _, seg := range strings.Split(n.Path, "/") {
		idx := 0
		fmt.Sscanf(seg, "%d", &idx)
		fmt.Fprintf(&sb, "/*[%d]", idx+1)
	}
	return sb.String()
}

// Launch brings an app to the foreground by package name.
func (u *UIA2) Launch(ctx context.Context, appID string) error {
	u.filled = filledField{}
	u.gray.off()
	return u.adb.LaunchApp(ctx, appID)
}

// Terminate force-stops an app.
func (u *UIA2) Terminate(ctx context.Context, appID string) error {
	u.filled = filledField{}
	return u.adb.TerminateApp(ctx, appID)
}

// Install adds an APK.
func (u *UIA2) Install(ctx context.Context, path string) error {
	return u.adb.InstallApp(ctx, path)
}

// InstallGranting adds an APK, granting every runtime permission or none.
func (u *UIA2) InstallGranting(ctx context.Context, path string, grantAll bool) error {
	return u.adb.InstallAppGranting(ctx, path, grantAll)
}

// OpenURL opens a URL or deep link.
func (u *UIA2) OpenURL(ctx context.Context, url string) error {
	u.filled = filledField{}
	return u.adb.OpenURL(ctx, url)
}

// OpenURLIn gives a link to one app.
func (u *UIA2) OpenURLIn(ctx context.Context, url, appID string) error {
	u.filled = filledField{}
	return u.adb.OpenURLIn(ctx, url, appID)
}

// SetPermission grants or revokes one runtime permission.
func (u *UIA2) SetPermission(ctx context.Context, appID, permission string, grant bool) error {
	return u.adb.SetPermission(ctx, appID, permission, grant)
}

// ResetPermissions reverts runtime permissions to asking. With an app, that
// app's alone — revoked, and the person's answers cleared (see
// device.ADB.ResetAppPermissions); without one, every app's, which is what
// `pm reset-permissions` does and the only form it has.
func (u *UIA2) ResetPermissions(ctx context.Context, appID string) error {
	if appID != "" {
		_, err := u.adb.ResetAppPermissions(ctx, appID)
		return err
	}
	return u.adb.ResetPermissions(ctx)
}

// ResetAppPermissions resets one app's, and says what it left as it was.
func (u *UIA2) ResetAppPermissions(ctx context.Context, appID string) (device.PermissionReset, error) {
	return u.adb.ResetAppPermissions(ctx, appID)
}

// PermissionState reports what the app declares and what it has.
func (u *UIA2) PermissionState(ctx context.Context, appID string) (map[string]bool, error) {
	return u.adb.RuntimePermissions(ctx, appID)
}

// Appearance reports whether the device is in dark mode.
func (u *UIA2) Appearance(ctx context.Context) (string, error) {
	night, err := u.adb.NightMode(ctx)
	if err != nil {
		return "", err
	}
	return nightToAppearance(night), nil
}

// SetAppearance switches the device between light and dark.
func (u *UIA2) SetAppearance(ctx context.Context, mode string) error {
	night, err := appearanceToNight(mode)
	if err != nil {
		return err
	}
	return u.adb.SetNightMode(ctx, night)
}

// ListApps reports installed packages.
func (u *UIA2) ListApps(ctx context.Context, includeSystem bool) ([]device.InstalledApp, error) {
	return u.adb.ListPackages(ctx, includeSystem)
}

// UploadFile puts a file in the Download folder; Android has one, for every app.
func (u *UIA2) UploadFile(ctx context.Context, local, name, _ string) (device.Transfer, error) {
	return u.adb.UploadFile(ctx, local, name)
}

// DownloadFile copies a file from the Download folder.
func (u *UIA2) DownloadFile(ctx context.Context, name, _ string, local string) (device.Transfer, error) {
	return u.adb.DownloadFile(ctx, name, local)
}

// PushPath copies to a shell path, or with an app into its private data.
func (u *UIA2) PushPath(ctx context.Context, local, devicePath, appID string) (device.Transfer, error) {
	if appID != "" {
		return u.adb.PushAppPath(ctx, appID, local, devicePath)
	}
	return u.adb.PushPath(ctx, local, devicePath)
}

// PullPath copies from a shell path, or with an app from its private data.
func (u *UIA2) PullPath(ctx context.Context, devicePath, appID, local string) (device.Transfer, error) {
	if appID != "" {
		return u.adb.PullAppPath(ctx, appID, devicePath, local)
	}
	return u.adb.PullPath(ctx, devicePath, local)
}

// ListFiles lists the Download folder.
func (u *UIA2) ListFiles(ctx context.Context, _ string) ([]device.DeviceFile, error) {
	return u.adb.ListFiles(ctx)
}

// ClearData deletes a package's data.
func (u *UIA2) ClearData(ctx context.Context, appID string) (device.ClearedData, error) {
	u.filled = filledField{}
	return u.adb.ClearAppData(ctx, appID)
}

// Uninstall removes a package.
func (u *UIA2) Uninstall(ctx context.Context, appID string) error {
	return u.adb.UninstallApp(ctx, appID)
}
