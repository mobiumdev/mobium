package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mobiumdev/mobium/internal/claim"
	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/uitree"
	"github.com/mobiumdev/mobium/internal/webview"
)

// callTimeout bounds one tool call.
//
// It has to cover the one-time setup a first call may trigger — downloading
// and installing a device-side server, launching it, waiting for it to answer
// — and still leave room for the work itself. It must therefore stay
// comfortably above every readiness timeout in internal/mobiumdriver; a guard test
// asserts that ordering, because when the two were equal the first call after
// a daemon restart died with "context deadline exceeded" having done nothing
// wrong.
const callTimeout = 240 * time.Second

// refTable is one screen's worth of refs, held in memory by the daemon.
//
// Step 1 persisted this to disk because each CLI invocation was its own
// process. The daemon outlives a command, so the table lives here instead —
// which is also where a UiAutomator2 or WebDriverAgent session will live.
type refTable struct {
	entries map[string]uitree.Locator
	// seen is what each ref was when the map was taken: what it said and
	// where it was. A ref resolves by its locator, and after the screen
	// changed that locator can find another element — home's "Login Demo"
	// and the Login screen's "Log In" share a test id in MobiumApp, and a ref
	// for the first pressed the second, reporting success.
	seen map[string]refSeen
	// web holds refs taken inside a WebView, which resolve by re-running the
	// page map rather than against a native snapshot.
	web   map[string]webRef
	lines []string
	taken time.Time
}

// Handlers executes tools. One instance is shared by the daemon and the MCP
// server; the daemon serializes access, and the mutex here covers the direct
// in-process path the CLI uses when no daemon is wanted.
type Handlers struct {
	mu sync.Mutex

	// linkHandler names the app a link would open in before it opens, ""
	// where that cannot be known; replaced in tests.
	linkHandler func(ctx context.Context, s *session, url string) (string, error)

	// refs are per device serial: two emulators must not share a ref table.
	refs map[string]*refTable

	// lastMaps is each device's latest native map, what map --diff compares
	// with. Unlike refs it survives an action: showing what the action did
	// is its whole purpose.
	lastMaps map[string]*lastMap

	// sessions caches one driver per device so a UiAutomator2 server is
	// started once rather than per command.
	sessions map[string]*session
	// heldTraces are traces whose session was replaced, by serial, until a
	// session opens on that device again. A trace is the caller's: a Fire
	// TV whose Wi-Fi link dropped mid-recording had its session replaced,
	// and the trace went with it — the stop that followed found none.
	heldTraces map[string]*sessionTrace
	// heldRecordings are a simulator's recordings whose session was replaced,
	// by serial, still recording, until a session opens there again.
	heldRecordings map[string]device.Recording

	// policy is what whoever started Mobium allows (policy.go): read-only,
	// an app list. Every dispatch is held to it.
	policy Policy
	// limits is policy again, for a stateless call, which never waits for
	// the lock policy is read under.
	limits atomic.Pointer[Policy]
	// callPolicy is the running call's own (MetaPolicy), narrowing policy
	// for that call alone.
	callPolicy Policy
	// markDeviceText adds device_text to answers carrying the app's words
	// (provenance.go).
	markDeviceText bool

	// defaultDevice is the device a call that names none goes to, set from
	// the command line. Under mobium mcp, Policy.Device also refuses a call
	// that names another.
	defaultDevice string

	// backend selects the Android driver implementation.
	backend Backend

	// implicitWait is how long an action retries to resolve its target
	// before failing. A field rather than a constant so tests can turn it
	// off and not pay for it.
	implicitWait time.Duration

	// settleWindow is how long an element's rectangle must hold still before
	// it is acted on, and settleTimeout bounds the wait for that. Zero
	// settleWindow disables the check.
	settleWindow  time.Duration
	settleTimeout time.Duration

	// lightAbove is how slow a session's last full read must have been for
	// an action to try a light one first; see lightReadAbove.
	lightAbove time.Duration

	// progress reports slow one-time work (downloading and installing the
	// UiAutomator2 server) so a first run does not look like a hang.
	progress func(string)

	// callParent, when set, is the parent of the next call's context: the
	// daemon cancels it when the client that asked goes away (SetCallParent).
	callParent context.Context

	// dialogRules are the declared answers to dialogs, by device serial —
	// kept here rather than on a session so they outlive one being
	// restarted. handled is what they answered during the current call,
	// reported in its result; Call holds mu, so there is one call at a time.
	dialogRules map[string][]dialogRule
	// netBaseline is each device's network before app_network first changed
	// it, which the end of the session puts back.
	netBaseline map[string]networkBaseline
	handled     []HandledDialog
	// idled is what the gray box waited for during the current call, and
	// prevCall the call before it, which a gray-box wait counts its grace
	// from (graybox.go).
	idled    []device.IdleWait
	prevCall device.Previous
	// started and calls are what the policy's budget is spent against.
	started time.Time
	calls   int
}

// NewHandlers creates the tool layer.
func NewHandlers() *Handlers {
	return &Handlers{
		policy:         PolicyFromEnv(),
		started:        time.Now(),
		markDeviceText: markDeviceTextFromEnv(),
		refs:           map[string]*refTable{},
		lastMaps:       map[string]*lastMap{},
		sessions:       map[string]*session{},
		heldTraces:     map[string]*sessionTrace{},
		heldRecordings: map[string]device.Recording{},
		dialogRules:    map[string][]dialogRule{},
		netBaseline:    map[string]networkBaseline{},
		backend:        DefaultBackend,
		linkHandler:    deviceLinkHandler,
		implicitWait:   implicitWait,
		settleWindow:   settleWindowFromEnv(),
		lightAbove:     lightAboveFromEnv(),
		settleTimeout:  settleTimeout,
	}
}

// SetBackend chooses the Android driver implementation for calls that do not
// name one.
func (h *Handlers) SetBackend(b Backend) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if b != h.backend {
		// Cached sessions belong to the old backend.
		h.closeSessions()
		h.backend = b
	}
}

// SetProgress installs a callback for slow one-time setup.
func (h *Handlers) SetProgress(fn func(string)) {
	h.mu.Lock()
	h.progress = fn
	h.mu.Unlock()
}

// SetCallParent makes ctx the parent of each call's context until it is set
// again; context.Background() is none. The daemon sets the one its client's connection
// cancels: Ctrl-C ended `mobium wait` while the daemon went on waiting, and
// answered nothing else until the wait ran out (CHALLENGES 375).
func (h *Handlers) SetCallParent(ctx context.Context) {
	h.mu.Lock()
	h.callParent = ctx
	h.mu.Unlock()
}

// Recording reports whether anything is being recorded — an audio capture,
// a screen recording, a trace — which a daemon's idle timer must count as
// use: one with no calls for its timeout shut down under a capture and
// lost it, though a capture longer than the timeout is a normal one.
// CHALLENGES 282.
func (h *Handlers) Recording() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.heldTraces) > 0 {
		return true
	}
	// A screen recording counts until its limit, as a capture does.
	for _, r := range h.heldRecordings {
		if time.Since(r.Started()) < MaxScreenRecording {
			return true
		}
	}
	for _, s := range h.sessions {
		// A capture counts until it is full: one left running is not a
		// reason to keep the daemon up for ever.
		if s.audio != nil && time.Since(s.audio.Started()) < device.MaxAudioCapture {
			return true
		}
		if s.recording != nil && time.Since(s.recording.Started()) < MaxScreenRecording {
			return true
		}
		if s.trace != nil {
			return true
		}
	}
	return false
}

// Close stops every device-side server the handlers started.
func (h *Handlers) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Shutting down ends every session, so each stops what its start
	// launched, as app_session end does. Not in closeSessions: switching
	// drivers closes sessions too, and is not the end of anything.
	for _, s := range h.sessions {
		_, _ = h.stopLaunched(s)
		h.restoreNetwork(s)
	}
	h.closeSessions()
}

// settleWindowFromEnv reads MOBIUM_SETTLE_MS.
//
// The stable-bounds check costs a snapshot per action, which is nothing on
// UiAutomator2 and about two seconds on the dump backend. Somewhere between
// those a caller stops wanting it, so there has to be a way to say so — and
// an environment variable rather than a flag because the daemon, the MCP
// server and every client have to be able to agree on it.
//
// Unset means the default. "0" turns the check off.
// lightAboveFromEnv reads MOBIUM_LIGHT_READ_MS, which moves the line above
// which an action tries a light read. 0 tries it on every action, which is
// how a check holds it to the same answers on a small screen; a typo keeps
// the default.
func lightAboveFromEnv() time.Duration {
	raw, ok := os.LookupEnv("MOBIUM_LIGHT_READ_MS")
	if !ok {
		return lightReadAbove
	}
	ms, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || ms < 0 {
		return lightReadAbove
	}
	return time.Duration(ms) * time.Millisecond
}

func settleWindowFromEnv() time.Duration {
	raw, ok := os.LookupEnv("MOBIUM_SETTLE_MS")
	if !ok {
		return settleWindow
	}
	ms, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || ms < 0 {
		// A typo here would silently change how every action behaves, so it
		// is louder to keep the default than to guess at what was meant.
		return settleWindow
	}
	return time.Duration(ms) * time.Millisecond
}

// statelessTools touch no handler state and no device: they read a file and,
// for a check, ask a model. They run outside the lock every other call takes,
// with a deadline of their own: a check on a local model thought for five
// minutes, held the lock throughout so every other call waited behind it,
// and was cut off by the device deadline at four.
var statelessTools = map[string]bool{"app_check": true, "app_recording": true, "app_verdict": true}

// statelessTimeout bounds a stateless call: a check's whole conversation.
const statelessTimeout = 30 * time.Minute

// Stateless reports a tool that runs outside the handlers' lock.
func Stateless(name string) bool { return statelessTools[name] }

// StatelessRequest reports a tools/call of a stateless tool, which a front
// door may run beside other calls rather than after them.
func StatelessRequest(req Request) bool {
	if req.Method != "tools/call" {
		return false
	}
	var p ToolsCallParams
	return json.Unmarshal(req.Params, &p) == nil && Stateless(p.Name)
}

func (h *Handlers) callStateless(name string, args map[string]interface{}, notify func(string)) (*ToolsCallResult, error) {
	ctx, cancel := context.WithTimeout(claim.WithProgress(context.Background(), notify), statelessTimeout)
	defer cancel()
	switch name {
	case "app_check":
		return h.claimCheck(ctx, args)
	case "app_recording":
		return h.recording(ctx, args)
	case "app_verdict":
		return h.verdict(ctx, args)
	}
	return nil, mobiumerr.New(mobiumerr.Internal, "%s is not a stateless tool", name)
}

// Call dispatches a tool by name.
func (h *Handlers) Call(name string, args map[string]interface{}) (*ToolsCallResult, error) {
	return h.CallMeta(name, args, nil)
}

// CallMeta is Call with the request's _meta, which says how the call is to
// be treated rather than what the tool is to do (MetaUntraced).
func (h *Handlers) CallMeta(name string, args, meta map[string]interface{}) (*ToolsCallResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	// A batch has no deadline of its own: each of its steps has the whole
	// call timeout, as it would called alone.
	parent := h.callParent
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	if name != "app_batch" {
		ctx, cancel = context.WithTimeout(ctx, callTimeout)
	}
	defer cancel()

	h.handled = nil
	h.idled = nil
	h.callPolicy = policyOfMeta(meta)
	callStart := time.Now()
	defer func() {
		h.prevCall = device.Previous{Start: callStart, End: time.Now(), Acted: !IsReadCall(name, args)}
	}()
	// While a device has a trace running, each call on it is recorded, and
	// the screen after it (app_trace).
	if untraced, _ := meta[MetaUntraced].(bool); name != "app_trace" && !untraced {
		if s := h.tracedSession(args); s != nil {
			t := s.trace
			id := traceBefore(t, name, args, meta[MetaExpect])
			res, err := h.callTool(ctx, name, args)
			res, err = h.reportIdle(h.reportHandled(res, err))
			// A call that ended the session ended the trace with it.
			if s.trace == t {
				h.traceAfter(s, t, id, !IsReadCall(name, args), res, err)
			}
			return res, err
		}
	}
	res, err := h.callTool(ctx, name, args)
	return h.reportIdle(h.reportHandled(res, err))
}

// dispatch runs one tool by name, if the policy allows it. A batch is held
// to the policy step by step, since each step comes back through here.
func (h *Handlers) callTool(ctx context.Context, name string, args map[string]interface{}) (*ToolsCallResult, error) {
	res, err := h.dispatch(ctx, name, args)
	return res, h.lockedFailure(ctx, name, args, err)
}

// lockedFailure names the lock when a tool failed for want of a screen to read:
// the read blames a changing screen. CHALLENGES 389.
func (h *Handlers) lockedFailure(ctx context.Context, name string, args map[string]interface{}, err error) error {
	if code := mobiumerr.CodeOf(err); code != mobiumerr.Unclassified && code != mobiumerr.DeviceServer {
		return err
	}
	switch name {
	case "app_lock", "app_session", "app_shutdown", "app_boot", "app_batch":
		return err
	}
	serial := stringArg(args, "device")
	if serial == "" {
		serial = h.defaultDevice
	}
	var open *session
	for _, s := range h.sessions {
		if serial != "" && s.dev.Serial != serial {
			continue
		}
		if open != nil {
			return err
		}
		open = s
	}
	if open == nil {
		return err
	}
	return h.lockedRead(ctx, open, err)
}

func (h *Handlers) dispatch(ctx context.Context, name string, args map[string]interface{}) (*ToolsCallResult, error) {
	if err := h.spend(name); err != nil {
		return nil, err
	}
	if err := h.permitCall(ctx, name, args); err != nil {
		return nil, err
	}
	switch name {
	case "app_devices":
		return h.devices(ctx)
	case "app_boot":
		return h.boot(ctx, args)
	case "app_shutdown":
		return h.shutdown(ctx, args)
	case "app_map":
		return h.mapScreen(ctx, args)
	case "app_tap":
		return h.tap(ctx, args)
	case "app_text":
		return h.text(ctx, args)
	case "app_screenshot":
		return h.screenshot(ctx, args)
	case "app_find":
		return h.find(ctx, args)
	case "app_type":
		return h.typeText(ctx, args, false)
	case "app_fill":
		return h.typeText(ctx, args, true)
	case "app_swipe":
		return h.swipe(ctx, args)
	case "app_long_press":
		return h.longPress(ctx, args)
	case "app_drag":
		return h.drag(ctx, args)
	case "app_hover":
		return h.hover(ctx, args)
	case "app_contexts":
		return h.contexts(ctx, args)
	case "app_context":
		return h.switchContext(ctx, args)
	case "app_launch":
		return h.launchApp(ctx, args)
	case "app_terminate":
		return h.terminateApp(ctx, args)
	case "app_install":
		return h.installApp(ctx, args)
	case "app_upload":
		return h.upload(ctx, args)
	case "app_download":
		return h.download(ctx, args)
	case "app_open_url":
		return h.openURL(ctx, args)
	case "app_current":
		return h.currentApp(ctx, args)
	case "app_wait_for":
		return h.waitFor(ctx, args)
	case "app_scroll_to":
		return h.scrollTo(ctx, args)
	case "app_grant":
		return h.grantPermissions(ctx, args)
	case "app_revoke":
		return h.revokePermissions(ctx, args)
	case "app_reset_permissions":
		return h.resetPermissions(ctx, args)
	case "app_appearance":
		return h.appearance(ctx, args)
	case "app_accessibility":
		return h.accessibility(ctx, args)
	case "app_orientation":
		return h.orientation(ctx, args)
	case "app_screen":
		return h.screen(ctx, args)
	case "app_locale":
		return h.locale(ctx, args)
	case "app_press":
		return h.press(ctx, args)
	case "app_lock":
		return h.lock(ctx, args)
	case "app_session":
		return h.sessionTool(ctx, args)
	case "app_call":
		return h.call(ctx, args)
	case "app_sms":
		return h.sms(ctx, args)
	case "app_timezone":
		return h.timezone(ctx, args)
	case "app_location":
		return h.location(ctx, args)
	case "app_clipboard":
		return h.clipboard(ctx, args)
	case "app_alert":
		return h.alert(ctx, args)
	case "app_set":
		return h.check(ctx, args)
	case "app_zoom":
		return h.zoom(ctx, args)
	case "app_rotate":
		return h.rotate(ctx, args)
	case "app_press_tap":
		return h.pressTap(ctx, args)
	case "app_press_drag":
		return h.pressDrag(ctx, args)
	case "app_notifications":
		return h.notifications(ctx, args)
	case "app_toasts":
		return h.toasts(ctx, args)
	case "app_logs":
		return h.consoleLogs(ctx, args)
	case "app_crashes":
		return h.crashes(ctx, args)
	case "app_keyboard":
		return h.keyboard(ctx, args)
	case "app_record":
		return h.record(ctx, args)
	case "app_audio":
		return h.audioCapture(ctx, args)
	case "app_trace":
		return h.traceTool(ctx, args)
	case "app_eval":
		return h.evalPage(ctx, args)
	case "app_cookies":
		return h.cookiesTool(ctx, args)
	case "app_storage":
		return h.storageTool(ctx, args)
	case "app_list_apps":
		return h.listApps(ctx, args)
	case "app_uninstall":
		return h.uninstallApp(ctx, args)
	case "app_clear_data":
		return h.clearData(ctx, args)
	case "app_source":
		return h.source(ctx, args)
	case "app_dialogs":
		return h.dialogs(ctx, args)
	case "app_doctor":
		return h.doctor(ctx, args)
	case "app_check":
		return h.claimCheck(ctx, args)
	case "app_recording":
		return h.recording(ctx, args)
	case "app_verdict":
		return h.verdict(ctx, args)
	case "app_batch":
		return h.batch(ctx, args)
	case "app_battery":
		return h.battery(ctx, args)
	case "app_time":
		return h.deviceTime(ctx, args)
	case "app_shake":
		return h.shake(ctx, args)
	case "app_biometric":
		return h.biometric(ctx, args)
	case "app_hit_test":
		return h.hitTest(ctx, args)
	case "app_hook":
		return h.hook(ctx, args)
	case "app_audit":
		return h.audit(ctx, args)
	case "app_assistant":
		return h.assistant(ctx, args)
	case "app_speech":
		return h.speech(ctx, args)
	case "app_network":
		return h.network(ctx, args)
	case "app_state":
		return h.appState(ctx, args)
	case "app_background":
		return h.background(ctx, args)
	default:
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "unknown tool %q (have: %s)", name, strings.Join(ToolNames(), ", "))
	}
}

// session resolves the device a call targets and returns its cached driver.
func (h *Handlers) session(ctx context.Context, args map[string]interface{}) (*device.Device, mobiumdriver.Driver, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, nil, err
	}
	return s.dev, s.driver, nil
}

// SetDefaultDevice pins calls that do not name a device.
func (h *Handlers) SetDefaultDevice(serial string) {
	h.mu.Lock()
	h.defaultDevice = serial
	h.mu.Unlock()
}

// devices lists both platforms. Either toolchain being absent is normal — most
// machines have one — so a missing adb or Xcode is reported as a note beneath
// the devices that were found, not as a failure.
func (h *Handlers) devices(ctx context.Context) (*ToolsCallResult, error) {
	var lines, notes []string
	view := DevicesView{Devices: []DeviceView{}}

	androids, err := device.Devices(ctx)
	if err != nil {
		notes = append(notes, "Android: "+err.Error())
	}
	for _, d := range androids {
		kind := "device"
		if d.Emulator {
			kind = "emulator"
		}
		line := fmt.Sprintf("%-38s %-10s (android %s", d.Serial, d.State, kind)
		if d.Model != "" {
			line += ", model: " + d.Model
		}
		// The navigation mode decides what an edge swipe is, so it is worth
		// one read per ready device. docs/BACK.md.
		nav, osv := "", ""
		if d.State == "device" {
			if adb, err := device.New(d.Serial); err == nil {
				nav, _ = adb.NavigationMode(ctx)
				// Which Android it runs, as an iOS device's runtime says
				// which iOS (CHALLENGES 304).
				osv, _ = adb.OSVersion(ctx)
			}
		}
		if osv != "" {
			line += ", " + osv
		}
		if nav != "" {
			line += ", navigation: " + nav
		}
		lines = append(lines, line+")")
		view.Devices = append(view.Devices, DeviceView{
			ID: d.Serial, Platform: "android", State: d.State,
			Model: d.Model, Runtime: osv, Emulator: d.Emulator, Navigation: nav,
		})
	}

	sims, err := device.Simulators(ctx)
	if err != nil {
		notes = append(notes, "iOS: "+err.Error())
	}
	for _, sim := range sims {
		// An Apple TV is driven by the same backend, so its platform on
		// the wire stays "ios"; the line says what it is.
		kind := "ios simulator"
		if sim.TV() {
			kind = "apple tv simulator"
		}
		lines = append(lines, fmt.Sprintf("%-38s %-10s (%s, %s, %s)",
			sim.UDID, strings.ToLower(sim.State), kind, sim.Name, sim.Runtime))
		view.Devices = append(view.Devices, DeviceView{
			ID: sim.UDID, Platform: "ios", State: strings.ToLower(sim.State),
			Model: sim.Name, Runtime: sim.Runtime, Emulator: true,
		})
	}

	// A Mac without devicectl simply lists no phones; the simulators above
	// already said whether Xcode is there at all. Any other failure is
	// said: a list that did not parse showed no iPhone (CHALLENGES 478).
	phones, err := device.Phones(ctx)
	if err != nil && mobiumerr.CodeOf(err) != mobiumerr.ToolchainMissing {
		notes = append(notes, "iPhones could not be listed: "+err.Error())
	}
	for _, p := range phones {
		state := "connected"
		if !p.Connected() {
			state = "offline"
		}
		line := fmt.Sprintf("%-38s %-10s (ios device, %s, %s, iOS %s", p.UDID, state,
			p.Name, p.Model, p.OSVersion)
		if p.Connected() {
			if err := p.Usable(); err != nil {
				line += " — not ready: " + err.Error()
			}
		}
		lines = append(lines, line+")")
		// The model, never the name: a phone's name is its owner's —
		// "<somebody>'s iPhone" — and this view reaches every grid user's
		// `grid status` and every client. The CLI line above keeps the name
		// for the person at this machine.
		view.Devices = append(view.Devices, DeviceView{
			ID: p.UDID, Platform: "ios", State: state,
			Model: p.Model, Runtime: "iOS " + p.OSVersion,
		})
	}
	if state, ok := mobiumdriver.MacState(); ok {
		note := "this Mac, driven through Accessibility with its real pointer and keyboard"
		lines = append(lines, fmt.Sprintf("%-38s %-10s (macos, %s)", macSerial, state, note))
		view.Devices = append(view.Devices, DeviceView{ID: macSerial, Platform: "macos", State: state, Model: "Mac"})
	}
	if state, ok := mobiumdriver.WindowsState(); ok {
		note := "this computer, driven through UI Automation with its real pointer and keyboard"
		if state == "no desktop" {
			note = "no unlocked desktop can be reached from here"
		}
		lines = append(lines, fmt.Sprintf("%-38s %-10s (windows, %s)", windowsSerial, state, note))
		view.Devices = append(view.Devices, DeviceView{ID: windowsSerial, Platform: "windows", State: state, Model: "Windows PC"})
	}
	view.Notes = notes

	if len(lines) == 0 {
		msg := noDevices(runtime.GOOS)
		if len(notes) > 0 {
			msg += "\n\n" + strings.Join(notes, "\n")
		}
		return Result(msg, view), nil
	}
	out := strings.Join(lines, "\n")
	if len(notes) > 0 {
		out += "\n\n" + strings.Join(notes, "\n")
	}
	return Result(out, view), nil
}

// noDevices is what devices says when it lists none. An iOS simulator needs a
// Mac, so elsewhere it is not offered: on Windows the line said to start one,
// and the note under it said it could not be done there (2026-10-27).
func noDevices(goos string) string {
	if goos == "darwin" {
		return "No devices found. Start an Android emulator or an iOS simulator, then try again."
	}
	return "No devices found. Start an Android emulator or connect an Android phone, then try again."
}

func (h *Handlers) mapScreen(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	diff := boolArg(args, "diff")
	if s.web != nil {
		if diff {
			return nil, mobiumerr.New(mobiumerr.Unsupported, "map --diff compares native maps; a WebView's map "+
				"is not kept to compare with").WithRemedy("app_context NATIVE_APP, then app_map with diff")
		}
		return h.mapWeb(ctx, s)
	}
	dev, driver := s.dev, s.driver
	tree, err := driver.Snapshot(ctx)
	if err != nil {
		return nil, h.lockedRead(ctx, s, err)
	}
	h.nameWebControls(ctx, s, tree)

	entries := tree.Map()
	table := &refTable{entries: map[string]uitree.Locator{}, taken: time.Now()}
	view := MapView{Elements: []ElementView{}, Context: webview.NativeContext, Device: dev.Serial}
	for _, e := range entries {
		table.add(e)
		view.Elements = append(view.Elements, elementView(e))
	}
	h.refs[dev.Serial] = table
	prev := h.lastMaps[dev.Serial]
	h.lastMaps[dev.Serial] = &lastMap{elements: view.Elements, taken: table.taken}

	// A popover hides everything behind it, so a map with one up is short or
	// empty for a reason the caller cannot see from the list alone.
	// The notes go in the structured answer as well as the text: an MCP
	// client may hand its model only the structured one — Claude Code does
	// — and a note in the text alone never reached an agent (CHALLENGES 303).
	for _, note := range []string{popoverNote(tree), inferredNote(tree), h.lockedNote(ctx, s, tree), loadingNote(tree), hiddenNote(tree)} {
		if note != "" {
			view.Notes = append(view.Notes, note)
		}
	}
	withNote := func(text string) string {
		for _, note := range view.Notes {
			text += "\n" + note
		}
		return text
	}
	if diff {
		if prev == nil {
			// Compared with nothing, everything appeared: a client reading
			// only the diff still learns the screen.
			view.Diff = &MapDiffView{First: true, Added: view.Elements, Removed: []ElementView{},
				Changed: []ChangeView{}}
			whole := strings.Join(table.lines, "\n")
			if whole == "" {
				whole = "No actionable elements found"
			}
			return Result(withNote("no earlier map of this device to compare with, so here is all of it:\n"+whole), view), nil
		}
		d := diffMaps(prev.elements, view.Elements)
		d.Since = prev.taken
		view.Diff = &d
		return Result(withNote(diffText(d, len(view.Elements))), view), nil
	}
	if len(table.lines) == 0 {
		return Result(withNote("No actionable elements found"), view), nil
	}
	return Result(withNote(strings.Join(table.lines, "\n")), view), nil
}

// loadingNote says a list on screen is still loading what follows its last
// row, or "" when none is. Swiped and mapped, a feed loading its next page
// read as ended at row 20 — two agents in three answered 20 for a feed of 60
// — where app_scroll_to waits the indicator out (CHALLENGES 223, 303).
func loadingNote(tree *uitree.Tree) string {
	c := scrollContainer(tree)
	if c == nil || !busyIn(tree, c) {
		return ""
	}
	return "a list on this screen is still loading what follows its last row, so it may not have ended " +
		"where this map does — app_scroll_to waits for it to load, or map again once it has"
}

// furtherNote says a miss may be further down a list, or "" when nothing in
// reach scrolls. Android's tree holds only the rows in view, so a field below
// the fold read as one that did not exist, and an agent gave its task up twice
// (CHALLENGES 523). iOS lists most rows out of view, but not those a table has
// yet to make.
//
// What is behind a dialog, a menu, a popover or another screen is not in
// reach, and the keyboard's own list holds no element of the app. An iOS alert
// keeps its text in a scroll view of its own, and is answered, not scrolled.
// A row that only goes sideways is named as one: app_scroll_to refuses to
// scroll it down (CHALLENGES 358).
func furtherNote(tree *uitree.Tree) string {
	dialog, menu, keyboard := tree.Dialog(), tree.OpenMenu(), tree.Keyboard()
	if dialog != nil && (dialog.Class == "XCUIElementTypeAlert" || dialog.Class == "XCUIElementTypeSheet") {
		return ""
	}
	in := func(n, front *uitree.Node) bool { return n == front || n.Within(front) }
	list, sideways := false, false
	tree.WalkFront(func(n *uitree.Node) bool {
		if !n.Scrollable || n.Bounds.Empty() || tree.CoveredByScreen(n) || keyboard != nil && in(n, keyboard) {
			return true
		}
		for _, front := range []*uitree.Node{dialog, menu} {
			if front != nil && !in(n, front) {
				return true
			}
		}
		if strings.HasSuffix(n.Class, "HorizontalScrollView") {
			sideways = true
		} else {
			list = true
		}
		return true
	})
	switch {
	case list:
		return "a list on this screen scrolls, and what it does not show may not have been searched — " +
			"app_scroll_to with this locator and a direction looks further"
	case sideways:
		return "a row on this screen scrolls sideways, and what it does not show may not have been searched — " +
			"app_scroll_to with this locator and direction right or left looks further"
	}
	return ""
}

// hiddenNote says how much of a real phone's own screen was left out: its
// notifications and system UI are its owner's (CHALLENGES 422).
func hiddenNote(tree *uitree.Tree) string {
	if tree.Hidden == 0 {
		return ""
	}
	return fmt.Sprintf("%d elements of this phone's notifications and system UI are hidden: they are its "+
		"owner's. Run notification flows on an emulator or simulator", tree.Hidden)
}

// lockedNote says a map is of the lock screen, or "" when it is not. On a
// locked iPhone map listed two bare scroll views and nothing else, which
// reads as an odd screen of some app, not as a device to unlock. Asked only
// when the system shell is in front — SpringBoard, or Android's SystemUI,
// which draws its keyguard — so an ordinary map costs nothing; the question
// took about a second on the iPhone 15 Plus.
func (h *Handlers) lockedNote(ctx context.Context, s *session, tree *uitree.Tree) string {
	if pkg := tree.Package(); pkg != springboardBundleID && pkg != "com.android.systemui" {
		return ""
	}
	ctrl, ok := mobiumdriver.AsScreenLock(s.driver)
	if !ok {
		return ""
	}
	if locked, err := ctrl.ScreenLocked(ctx); err != nil || !locked {
		return ""
	}
	return "the device is locked, and this is its lock screen — run `mobium lock unlock` (app_lock with state " +
		"\"unlock\"), which unlocks a device with no PIN, pattern or password and an emulator with mobium's PIN, or unlock it by hand"
}

// lockedRead is the answer for a read of the screen that failed: the device
// being locked when it is, the failure otherwise. An Android screen asleep
// cannot be read — UiAutomator2 waits ten seconds for a window and gives up,
// and the retry blamed "the screen was changing" — so the one question worth
// asking after a failed read is whether there is a screen to read. Asked only
// then, so a read that works costs nothing more.
func (h *Handlers) lockedRead(ctx context.Context, s *session, err error) error {
	if err == nil || ctx.Err() != nil {
		return err
	}
	ctrl, ok := mobiumdriver.AsScreenLock(s.driver)
	if !ok {
		return err
	}
	if locked, lerr := ctrl.ScreenLocked(ctx); lerr != nil || !locked {
		return err
	}
	return mobiumerr.New(mobiumerr.DeviceNotReady, "the screen could not be read because the device is locked — "+
		"run `mobium lock unlock` (app_lock with state \"unlock\"), which unlocks a device with no PIN, pattern "+
		"or password and an emulator with mobium's PIN, or unlock it by hand").WithDetail("read_error", err.Error())
}

// refuseAsleep refuses a touch on a screen that is off, which reaches nothing.
// For a touch at a point, which no read stands in front of. CHALLENGES 389.
func (h *Handlers) refuseAsleep(ctx context.Context, s *session) error {
	sl, ok := mobiumdriver.AsScreenSleeper(s.driver)
	if !ok {
		return nil
	}
	if asleep, err := sl.ScreenAsleep(ctx); err != nil || !asleep {
		return nil
	}
	return mobiumerr.New(mobiumerr.DeviceNotReady, "the screen is off, so a touch reaches nothing — run `mobium "+
		"lock unlock` (app_lock with state \"unlock\"), which wakes it and unlocks a device with no PIN, pattern "+
		"or password and an emulator with mobium's PIN")
}

// lockedOver refuses a target that a lock screen stands in front of.
func lockedOver(loc uitree.Locator) error {
	return mobiumerr.New(mobiumerr.DeviceNotReady, "%s is not on the screen because the device is locked — run "+
		"`mobium lock unlock` (app_lock with state \"unlock\"), which unlocks a device with no PIN, pattern or "+
		"password and an emulator with mobium's PIN, or unlock it by hand", loc)
}

// inferredNote says when which elements are shown was worked out from where
// they are, on a screen too large for iOS to be asked (CHALLENGES 258): an
// element something covers may be listed, and a tap on it is refused by
// what is over it, not by iOS. "" otherwise.
func inferredNote(t *uitree.Tree) string {
	if t == nil || !t.VisibilityInferred {
		return ""
	}
	return fmt.Sprintf("this screen holds %d elements — a long list iOS reports whole, on screen or not — so "+
		"what is shown was worked out from where each element is, not asked of iOS: one that something "+
		"covers may be listed", t.Count())
}

func (h *Handlers) tap(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.tapOn(ctx, s, args)
}

// tapOn is app_tap once the device is resolved. Split out so the retry
// behavior can be tested against a scripted screen without a device.
//
// A double tap is this tool with one argument set, not a tool of its own.
// Everything that makes app_tap what it is — resolving a ref against a fresh
// snapshot, reaching through a WebView, refusing a stale ref rather than
// tapping where it used to be — is identical, and the only difference is
// which driver method receives the same two coordinates. A second tool would
// have been this file again with one line changed.
func (h *Handlers) tapOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	driver := s.driver

	target := stringArg(args, "target")
	x, hasX := intArg(args, "x")
	y, hasY := intArg(args, "y")

	switch {
	case target != "" && (hasX || hasY):
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "give either target or x/y, not both")
	case hasX != hasY:
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "x and y must be given together")
	case target == "" && !hasX:
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "app_tap needs a target (\"@e5\" or \"text=Sign In\") or x and y")
	}

	// An invalid request is refused as one before any capability is asked
	// about — otherwise a backend that cannot double-tap would answer this
	// with its own limitation, which is true and beside the point.
	fingers := intArgOr(args, "fingers", 1)
	if fingers != 1 && boolArg(args, "double") {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "a double tap with several fingers is not supported — "+
			"give double or fingers, not both")
	}
	button := strings.ToLower(strings.TrimSpace(stringArg(args, "button")))
	switch button {
	case "", "left":
	case "right":
		if fingers != 1 || boolArg(args, "double") {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "a right-click is one click: give button right "+
				"without double or fingers")
		}
	default:
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "button is \"left\" or \"right\", got %q", button)
	}

	// touch is the one line that differs, resolved once so every path below
	// reads the same.
	// name is the target's, once it is resolved, so a screen reader's cursor
	// can be checked against it before anything is activated.
	name := ""
	touch := func(ctx context.Context, x, y int) error { return h.touch(ctx, s, x, y, name) }
	verb, action := "tapped", "tap"
	if hasMouse(driver) {
		verb, action = "clicked", "click"
	}
	if boolArg(args, "double") {
		dt, ok := mobiumdriver.AsDoubleTapper(driver)
		if !ok && !s.backend.isBuiltin() {
			return nil, cannotOnDriver(s.backend, "double-tap", mobiumdriver.CapDoubleTap)
		}
		if !ok {
			return nil, mobiumerr.New(mobiumerr.Unsupported, "the %s backend cannot double-tap: it taps through "+
				"one adb call at a time, and nothing there controls the interval "+
				"between two of them — the platform reads taps 40 to 300ms apart as "+
				"one gesture and anything else as two. Switch to --driver uiautomator2",
				s.backend)
		}
		touch = dt.DoubleTap
		verb, action = "double-tapped", "double_tap"
		if hasMouse(driver) {
			verb, action = "double-clicked", "double_click"
		}
	}

	if button == "right" {
		rt, ok := driver.(mobiumdriver.RightTapper)
		if !ok {
			return nil, mobiumerr.New(mobiumerr.Unsupported, "a right-click is a desktop's: a touch screen has one "+
				"kind of touch, and holds it for a context menu").
				WithRemedy("app_long_press opens a context menu on a phone")
		}
		touch = rt.RightTap
		verb, action = "right-clicked", "right_click"
	}

	// Several fingers at once is this tool too, for the reason a double tap
	// is: everything but the touch itself is the same. The fingers land side
	// by side about the point a one-finger tap would have used.
	if fingers != 1 {
		if fingers < 2 || fingers > 5 {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "fingers is how many touch at once, 1 to 5, got %d", fingers)
		}
		mt, ok := mobiumdriver.AsMultiToucher(driver)
		if !ok && !s.backend.isBuiltin() {
			return nil, cannotOnDriver(s.backend, "put several fingers down at once", mobiumdriver.CapMultiTouch)
		}
		if !ok {
			return nil, mobiumerr.New(mobiumerr.Unsupported, "the %s backend cannot put several fingers down at once — "+
				"switch to --driver uiautomator2 on Android, or use an iOS device", s.backend)
		}
		tree, err := driver.Snapshot(ctx)
		if err != nil {
			return nil, err
		}
		width := tree.Root.Bounds.X2 - tree.Root.Bounds.X1
		touch = func(ctx context.Context, x, y int) error {
			return mt.MultiTap(ctx, fingerRow(x, y, fingers, width))
		}
		verb, action = fmt.Sprintf("tapped with %d fingers", fingers), "multi_tap"
	}

	if hasX {
		// A point is waited for as a target is: the gray box does not care
		// how the caller names where the finger goes.
		if err := h.awaitAppIdle(ctx, s, fmt.Sprintf("(%d, %d)", x, y)); err != nil {
			return nil, err
		}
		// A point off the screen touches nothing, and an iPhone simulator
		// answered a tap at (50000, 50000) as done (CHALLENGES 187).
		tree, err := driver.Snapshot(ctx)
		if err != nil {
			if lerr := h.lockedRead(ctx, s, err); mobiumerr.CodeOf(lerr) == mobiumerr.DeviceNotReady {
				return nil, lerr
			}
		}
		if err == nil && tree.Root != nil {
			if b := tree.Root.Bounds; !b.Empty() && (x < b.X1 || y < b.Y1 || x >= b.X2 || y >= b.Y2) {
				return nil, mobiumerr.New(mobiumerr.InvalidArgument, "(%d, %d) is off the screen, which is %s in device "+
					"pixels — a touch there reaches nothing", x, y, b).
					WithRemedy("give a point on the screen, or tap an element by its ref or locator")
			}
		}
		if err := h.refuseAsleep(ctx, s); err != nil {
			return nil, err
		}
		if err := touch(ctx, x, y); err != nil {
			return nil, err
		}
		return Result(fmt.Sprintf("%s (%d, %d)", verb, x, y),
			ActionView{Action: action, X: x, Y: y}), nil
	}

	// A ref taken in a WebView resolves through the page, then is tapped
	// natively: the driver already knows how to touch a point, so none of
	// CDP's input domain is needed.
	if s.web != nil {
		// Only once the page says it can be touched: visible and in view,
		// enabled, still, and not covered — and aimed around a cover over its
		// center (webview.CheckActionable).
		if err := h.awaitAppIdle(ctx, s, target); err != nil {
			return nil, err
		}
		wx, wy, cover, err := h.aimWeb(ctx, s, target)
		if err != nil {
			return nil, err
		}
		if err := touch(ctx, wx, wy); err != nil {
			return nil, err
		}
		note := ""
		if cover != nil {
			note = fmt.Sprintf("; its center is covered by %q, so it was touched at a clear point", cover.Label)
		}
		return Result(fmt.Sprintf("%s %s at (%d, %d) in %s%s", verb, target, wx, wy, s.webCtx, note),
			ActionView{Action: action, Target: target, X: wx, Y: wy, Context: s.webCtx, Cover: cover}), nil
	}

	// Re-snapshot and re-resolve rather than replaying the coordinates the
	// map recorded: the screen moves between calls, and a tap at a stale
	// point silently hits whatever now occupies it.
	//
	// And aim where the touch will reach it: the app may have drawn
	// something over its center (CHALLENGES 115).
	node, aim, err := h.resolveAim(ctx, s, target)
	if err != nil {
		return nil, err
	}
	name = accessibleName(node)
	tx, ty := aim.X, aim.Y
	if err := touch(ctx, tx, ty); err != nil {
		return nil, err
	}
	note, cover := aimNote(aim)
	return Result(fmt.Sprintf("%s %s at (%d, %d)%s", verb, target, tx, ty, note),
		ActionView{Action: action, Target: target, X: tx, Y: ty, Cover: cover}), nil
}

// fingerRow places n fingers side by side about (x, y), a tenth of the screen
// width apart — about 43pt on a phone, about 41dp on Android, so the fingers
// are far enough apart to be separate touches and close enough to land on
// one control. Kept inside the screen: a finger past the edge is not a touch.
func fingerRow(x, y, n, width int) []mobiumdriver.Point {
	gap := width / 10
	if gap < 1 {
		gap = 1
	}
	pts := make([]mobiumdriver.Point, n)
	start := x - gap*(n-1)/2
	for i := range pts {
		px := start + i*gap
		if px < 1 {
			px = 1
		}
		if width > 2 && px > width-2 {
			px = width - 2
		}
		pts[i] = mobiumdriver.Point{X: px, Y: y}
	}
	return pts
}

func (h *Handlers) text(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	if s.web != nil {
		if stringArg(args, "target") != "" {
			return nil, mobiumerr.New(mobiumerr.Unsupported, "app_text with a target is not supported in a WebView yet — "+
				"call it without one for the page text")
		}
		page, err := s.web.Text(ctx)
		if err != nil {
			return nil, err
		}
		return Result(page, TextView{Text: page}), nil
	}
	dev, driver := s.dev, s.driver
	tree, err := driver.Snapshot(ctx)
	if err != nil {
		return nil, h.lockedRead(ctx, s, err)
	}
	h.nameWebControls(ctx, s, tree)

	target := stringArg(args, "target")
	if target == "" {
		all := tree.Text()
		return Result(all, TextView{Text: all}), nil
	}

	loc, err := h.locatorFor(dev.Serial, target)
	if err != nil {
		return nil, err
	}
	node, err := pickToRead(loc, tree)
	if err != nil {
		if matchedNothing(err) && h.lockedNote(ctx, s, tree) != "" {
			return nil, lockedOver(loc)
		}
		// Android leaves out what the keyboard covers, so a label under it
		// is a plain miss there, and "run app_map again" cannot find it;
		// hiding the keyboard can.
		if kb, ok := mobiumdriver.AsKeyboard(s.driver); ok && mobiumerr.CodeOf(err) == mobiumerr.NoSuchElement && !isNearMiss(err) {
			if shown, kerr := kb.KeyboardShown(ctx); kerr == nil && shown {
				return nil, h.missWithKeyboardUp(ctx, s, tree, loc)
			}
		}
		return nil, err
	}
	if err := h.staleRef(dev.Serial, target, node); err != nil {
		return nil, err
	}
	value := node.Text
	// A password field's text is the password, and this value goes straight
	// into a transcript or a log. The length survives so "did my typing land"
	// is still answerable.
	if masked, yes := uitree.Redact(node); yes {
		value = masked
	} else if value == "" {
		value = node.Label
	}
	return Result(value, TextView{Text: value}), nil
}

func (h *Handlers) find(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.findOn(ctx, s, args)
}

// findOn is app_find once the device is resolved.
func (h *Handlers) findOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	dev, driver := s.dev, s.driver
	raw := stringArg(args, "locator")
	if raw == "" {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "app_find needs a locator, e.g. \"text=Sign In\"")
	}
	if s.web != nil {
		return h.findInWeb(ctx, s, raw)
	}
	loc, err := uitree.ParseLocator(raw)
	if err != nil {
		return nil, err
	}
	tree, err := driver.Snapshot(ctx)
	if err != nil {
		return nil, err
	}

	// Report matches using the refs of the current screen, so a find result
	// can be handed straight to app_tap.
	entries := tree.Map()
	table := &refTable{entries: map[string]uitree.Locator{}, taken: time.Now()}
	byNode := map[*uitree.Node]uitree.Entry{}
	for _, e := range entries {
		table.add(e)
		byNode[e.Node] = e
	}
	h.refs[dev.Serial] = table

	var lines []string
	view := MapView{Elements: []ElementView{}, Context: webview.NativeContext, Device: dev.Serial}
	for _, n := range loc.Resolve(tree) {
		if e, ok := byNode[n]; ok {
			lines = append(lines, e.Line())
			view.Elements = append(view.Elements, elementView(e))
			continue
		}
		if e, ok := sameRectEntry(byNode, n); ok {
			lines = append(lines, e.Line())
			view.Elements = append(view.Elements, elementView(e))
			continue
		}
		line, ev := noRefElement(n)
		lines = append(lines, line)
		view.Elements = append(view.Elements, ev)
	}
	if len(lines) == 0 {
		if h.lockedNote(ctx, s, tree) != "" {
			return nil, lockedOver(loc)
		}
		text := fmt.Sprintf("No element matches %s", loc)
		if note := furtherNote(tree); note != "" {
			view.Notes = append(view.Notes, note)
			text += "\n" + note
		}
		return Result(text, view), nil
	}
	return Result(strings.Join(lines, "\n"), view), nil
}

func (h *Handlers) screenshot(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	_, driver, err := h.session(ctx, args)
	if err != nil {
		return nil, err
	}
	png, at, err := pictureOf(ctx, driver)
	if err != nil {
		return nil, err
	}

	path := stringArg(args, "path")
	size := stringArg(args, "size")
	switch size {
	case "":
		// Inline, the image goes to a model, which reads half as well as
		// whole for a quarter of the tokens; a file keeps every pixel.
		size = "half"
		if path != "" {
			size = "full"
		}
	case "half", "full":
	default:
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "size is %q; it is half or full", size)
	}
	note := ""
	if size == "half" {
		half, w, ht, fw, fh, err := halfScreenshot(png)
		if err != nil {
			return nil, err
		}
		png, note = half, HalfScreenshotNote(w, ht, fw, fh, at)
	} else if at != nil {
		note = WindowScreenshotNote(*at)
	}

	if path == "" {
		// No path: hand the image back inline, which is what an MCP client
		// wants. The CLI always passes a path, so a 1.4MB screenshot is not
		// base64'd through the socket for every terminal capture.
		res := &ToolsCallResult{Content: []Content{{Type: "image", MimeType: "image/png",
			Data: base64.StdEncoding.EncodeToString(png)}}}
		if note != "" {
			res.Content = append(res.Content, Content{Type: "text", Text: note})
		}
		// Beside the image and not in a structured answer: a client that shows
		// its model that instead would show neither picture nor note (303).
		if at != nil {
			res.Content[0].Meta = &ContentMeta{WindowAt: at}
		}
		return res, nil
	}

	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(path, png, 0o644); err != nil {
		return nil, fmt.Errorf("write screenshot: %w", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return Result(ScreenshotSavedMessage(abs, len(png), note),
		ScreenshotView{Path: abs, Bytes: len(png), WindowAt: at, Note: note}), nil
}

// locatorFor turns a tool argument into a locator: "@e3" comes from the ref
// table for that device, anything else parses as a locator directly.
func (h *Handlers) locatorFor(serial, target string) (uitree.Locator, error) {
	if !strings.HasPrefix(target, "@") || len(target) < 2 {
		return uitree.ParseLocator(target)
	}
	table, ok := h.refs[serial]
	if !ok {
		return uitree.Locator{}, mobiumerr.New(mobiumerr.InvalidArgument, "no map for %s yet — run app_map first", serial)
	}
	loc, ok := table.entries[target]
	if !ok {
		return uitree.Locator{}, mobiumerr.New(mobiumerr.InvalidArgument, "unknown ref %s — %s", target, knownRefs(table))
	}
	return loc, nil
}

// refSeen is a ref's element as the map saw it.
type refSeen struct {
	name   string
	bounds uitree.Rect
}

// add records one map entry under its ref.
func (t *refTable) add(e uitree.Entry) {
	t.entries[e.Ref] = e.Locator
	t.lines = append(t.lines, e.Line())
	if t.seen == nil {
		t.seen = map[string]refSeen{}
	}
	if e.Node != nil {
		t.seen[e.Ref] = refSeen{name: uitree.Describe(e.Node), bounds: e.Node.Bounds}
	}
}

// staleRef refuses a ref whose locator now finds a different element: one
// that neither says what the mapped one said nor sits where it sat. Either
// alone is allowed — a button's words change as it counts down, and a list
// scrolls — so only both at once count as another element, which is what
// a new screen with a reused id looks like.
func (h *Handlers) staleRef(serial, ref string, node *uitree.Node) error {
	table, ok := h.refs[serial]
	if !ok || !strings.HasPrefix(ref, "@") {
		return nil
	}
	was, ok := table.seen[ref]
	if !ok {
		return nil
	}
	now := uitree.Describe(node)
	if now == was.name || nearlySameRect(was.bounds, node.Bounds) {
		return nil
	}
	return mobiumerr.New(mobiumerr.NoSuchElement, "%s was %q at %s when the map was taken, and its locator now "+
		"finds %q at %s — the screen has changed; run app_map again", ref, was.name, was.bounds, now, node.Bounds).
		WithRemedy("run app_map again, and use the ref it gives").
		WithDetail("ref", ref)
}

// nearlySameRect allows the two pixels a node nested at its parent's bounds
// can be off by (CHALLENGES 176).
func nearlySameRect(a, b uitree.Rect) bool {
	d := func(x, y int) bool { return x-y <= 2 && y-x <= 2 }
	return d(a.X1, b.X1) && d(a.Y1, b.Y1) && d(a.X2, b.X2) && d(a.Y2, b.Y2)
}

func knownRefs(t *refTable) string {
	if len(t.entries) == 0 {
		return "the last map found no elements"
	}
	refs := make([]string, 0, len(t.entries))
	for r := range t.entries {
		refs = append(refs, r)
	}
	sort.Slice(refs, func(i, j int) bool {
		if len(refs[i]) != len(refs[j]) {
			return len(refs[i]) < len(refs[j])
		}
		return refs[i] < refs[j]
	})
	if len(refs) > 12 {
		return fmt.Sprintf("the last map has %d refs, %s through %s",
			len(refs), refs[0], refs[len(refs)-1])
	}
	return "the last map has " + strings.Join(refs, " ")
}

// matchedNothing reports a locator that found nothing on screen, as opposed to
// one that matched too much. The two want opposite responses: nothing found
// may be below the fold and worth scrolling for, while an ambiguous match is
// already on screen twice and scrolling can only make it worse. It was a type
// of its own here before Mobium had error codes; it is the code now, so a client
// can tell the two apart as well.
func matchedNothing(err error) bool {
	if isNearMiss(err) || covered(err) {
		return false
	}
	switch mobiumerr.CodeOf(err) {
	case mobiumerr.NoSuchElement, mobiumerr.ElementNotReachable:
		return true
	}
	return false
}

// covered reports the refusal for a target something is over — a control
// the app drew, a dialog, the keyboard, another screen, Siri's panel — which
// is element_not_reachable with the receivesEvents check, on both platforms.
// It is not a miss: the target is there, and scrolling for it would move
// the screen under a dialog. Until mobiumdev/mobium#318 a dialog, the
// keyboard and the rest were device_not_ready, which also means a frozen
// device, so nothing could tell the two apart by the code.
func covered(err error) bool {
	e, ok := mobiumerr.As(err)
	return ok && e.Code == mobiumerr.ElementNotReachable && e.Details["check"] == checkReceivesEvents
}

// listMoved reports whether a scroll that failed left the screen moved. An
// end-of-list miss says how many swipes moved the list; a list that fits on
// screen takes one swipe that moves nothing. Any other refusal after a swipe
// is taken as moved.
func listMoved(e *mobiumerr.Error, scrolls int) bool {
	if m, ok := e.Details["moved"].(int); ok {
		return m > 0
	}
	return scrolls > 0
}

// The checks an action makes before it touches anything, named as a
// WebView's checks are and as Vibium names them.
const (
	checkVisible        = "visible"
	checkEnabled        = "enabled"
	checkStable         = "stable"
	checkReceivesEvents = "receivesEvents"
	checkEditable       = "editable"
)

// failedCheck is the refusal for a target that failed one of those checks,
// in one shape on native screens and in WebViews: "X failed check C: reason",
// then what to do about it. The check and the reason are in details as well,
// so a client decides by them rather than by the wording. A WebView's
// refusals had this shape from CHALLENGES 118; native ones each had their
// own until 2026-09-28, and the cover's check was spelled receives_events.
func failedCheck(code mobiumerr.Code, target any, check, reason, advice string) *mobiumerr.Error {
	msg := fmt.Sprintf("%s failed check %s: %s", target, check, reason)
	if advice != "" {
		msg += " — " + advice
	}
	return mobiumerr.New(code, "%s", msg).
		WithDetail("check", check).
		WithDetail("reason", reason)
}

// dialogOver is the refusal for a target while a dialog is up. The remedy
// works whatever the dialog says, which matters in a tool that pins apps to
// other languages: answer it, by app_alert or by one of its buttons. Not
// accept or dismiss alone: since CHALLENGES 305 those answer a dialog of one
// or two buttons and refuse three, so a remedy naming only them did not work
// on the location prompt; app_alert's button works on any dialog.
//
// covered says the target was found underneath (iOS keeps it in the tree).
// Otherwise nothing matched at all, and whether the caller meant something
// behind the dialog or misnamed one of its buttons cannot be told from here —
// `label=CANCEL` for a button whose caption is its text read as "under the
// dialog" until this said both.
func dialogOver(dialog string, loc uitree.Locator, covered bool) error {
	dialog = strings.TrimSpace(strings.SplitN(dialog, "\n", 2)[0])
	if covered {
		return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents,
			fmt.Sprintf("a dialog is over the app — %q — and it is underneath", dialog), "answer the dialog first").
			WithRemedy(dialogRemedy).
			WithDetail("locator", loc.String()).
			WithDetail("dialog", dialog)
	}
	return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents,
		fmt.Sprintf("a dialog is over the app — %q — and nothing on it matches", dialog),
		"if the target is behind it, answer the dialog first, and if it is one of the dialog's buttons, take "+
			"its ref from app_map").
		WithRemedy(dialogRemedy).
		WithDetail("locator", loc.String()).
		WithDetail("dialog", dialog)
}

// menuOver refuses a target outside an open Mac menu: a click there only
// closes the menu, and was reported done (CHALLENGES 418). The menu's title
// closes it when clicked again, which a point outside it may not: it can
// lie over another app's window, which a click is refused on.
func menuOver(loc uitree.Locator, menu *uitree.Node) error {
	title, what := "", "a context menu is open"
	if menu.Parent != nil && menu.Parent.Class == "AXMenuBarItem" {
		title = menu.Parent.Label
		what = fmt.Sprintf("the %q menu is open", title)
	}
	if menu.MenuTitle != "" {
		title = menu.MenuTitle
		what = fmt.Sprintf("the %q menu is open", title)
	}
	remedy := "app_tap one of the menu's items from app_map, or app_press keys escape to close it"
	if title != "" {
		remedy += fmt.Sprintf(", or app_tap label=%q", title)
	}
	return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents,
		what+", and a click outside it only closes it", "choose one of its items, or close it first").
		WithRemedy(remedy).
		WithDetail("locator", loc.String()).
		WithDetail("menu", title)
}

// dialogName is what a dialog is called in a refusal: its label, or its first
// words when it has none, as a Mac sheet does not.
func dialogName(d *uitree.Node) string {
	if d.Label != "" {
		return d.Label
	}
	return strings.SplitN(uitree.DialogWords(d), "\n", 2)[0]
}

// screenOver refuses a target on a screen of the app that another screen is
// in front of. There is no dialog to answer, so the remedy is what closes
// the screen in front: one of its own controls, which map lists — or, for
// a menu, which has none and closes when touched outside it, a point
// outside it, found on this screen and offered as such.
func screenOver(loc uitree.Locator, tree *uitree.Tree) error {
	hint := "close the screen in front first"
	remedy := "app_map for the screen in front, and tap its close or cancel control"
	if x, y, ok := tree.OutsidePoint(); ok {
		outside := fmt.Sprintf("a menu or popover has none and closes when touched outside it — "+
			"app_tap at x %d, y %d is outside it on this screen", x, y)
		hint += "; " + outside
		remedy += "; " + outside
	}
	return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents,
		"another screen of the app is in front of it", hint).
		WithRemedy(remedy).
		WithDetail("locator", loc.String()).
		WithDetail("screen", true)
}

// dialogRemedy answers a dialog in the way: app_alert's button presses one of
// its buttons on any dialog, and accept and dismiss answer one of one or two.
const dialogRemedy = "app_alert lists the dialog's buttons; press one with app_alert button, by its caption " +
	"or its position from 1 (accept or dismiss answer a dialog of one or two buttons), or tap one from app_map"

// appDialogOver is dialogOver for a dialog the platform's alert endpoint does
// not know, an app's own. app_alert's accept and dismiss press the buttons
// the platform marks, and this dialog has none it marks, so the remedy names
// only what works: its buttons, by app_alert's button, by ref or by a rule.
//
// On Android it may be a popup menu, which is a window of its own as a
// dialog is and has no answer to give: its items are actions, and tapping
// one is not closing it. Back closes it, and closes a dialog that can be
// canceled; on the Pixel 8 Pro the Clock's overflow menu was refused this
// way with only its items and app_dialogs named, while back closed it and
// left the Clock where it was (CHALLENGES 225). iOS has no back.
func appDialogOver(dialog string, loc uitree.Locator, android bool) error {
	dialog = strings.TrimSpace(strings.SplitN(dialog, "\n", 2)[0])
	advice := "if the target is behind it, answer the dialog first, and if it is one of the dialog's buttons, " +
		"take its ref from app_map"
	remedy := "press one of the dialog's buttons with app_alert button, by its caption or its position from 1, " +
		"or declare an answer with app_dialogs"
	if android {
		advice += "; if it is a menu, app_press back closes it"
		remedy = "app_press back closes a menu, or a dialog that can be canceled; otherwise " + remedy
	}
	return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents,
		fmt.Sprintf("a dialog is over the app — %q — and nothing on it matches", dialog), advice).
		WithRemedy(remedy).
		WithDetail("locator", loc.String()).
		WithDetail("dialog", dialog)
}

// hideKeyboard is the remedy for a target the keyboard covers, in both
// spellings. An iPhone's keyboard has no key that hides it, so enter is named
// too; that is what `app_keyboard` itself says when asked to hide one.
const hideKeyboard = "`mobium keyboard --hide` (app_keyboard with hide); on an iPhone, which has no " +
	"hide key, `mobium keyboard --key enter` (app_keyboard with key \"enter\")"

const hideKeyboardRemedy = "hide the keyboard: app_keyboard with hide, or with key \"enter\" on an iPhone"

// keyboardOver is the refusal for a target the keyboard is over. covered
// says it was found underneath, as on iOS; otherwise it was not found at all
// while the keyboard was up — which is how Android shows the same thing, since
// UiAutomator2 leaves out what the keyboard covers — and the keyboard is only
// the likely reason, so it is said as one.
func keyboardOver(loc uitree.Locator, covered bool) error {
	if covered {
		return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents, "the keyboard is over it",
			"hide it first: "+hideKeyboard).
			WithRemedy(hideKeyboardRemedy).
			WithDetail("locator", loc.String()).
			WithDetail("keyboard", true)
	}
	msg := "no element matches %s, and the keyboard is up — it may be covering it; hide it and try again: " +
		hideKeyboard
	// Still a miss, as it was: nothing matched, and the keyboard is only the
	// likely reason. keyboard says it was up.
	return mobiumerr.New(mobiumerr.NoSuchElement, msg, loc).
		WithRemedy(hideKeyboardRemedy).
		WithDetail("locator", loc.String()).
		WithDetail("keyboard", true)
}

// keyboardSheetOver is keyboardOver for a keyboard whose window takes touches
// all over the screen, not only on its keys.
func keyboardSheetOver(loc uitree.Locator, covered bool) error {
	const over = "the keyboard has something over the whole screen, such as a sheet of its own"
	if covered {
		return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents, over, "hide it first: "+hideKeyboard).
			WithRemedy(hideKeyboardRemedy).
			WithDetail("locator", loc.String()).
			WithDetail("keyboard", true)
	}
	return mobiumerr.New(mobiumerr.NoSuchElement, "no element matches %s, and "+over+" — hide it and try again: "+hideKeyboard, loc).
		WithRemedy(hideKeyboardRemedy).
		WithDetail("locator", loc.String()).
		WithDetail("keyboard", true)
}

// fillsScreen says whether r is nearly all of the screen t was read from. The
// sheet in CHALLENGES 557 filled 94% of it, and the keys 37%.
func fillsScreen(r uitree.Rect, t *uitree.Tree) bool {
	screen := displayOf(t)
	if screen.Empty() {
		return false
	}
	// uiautomator's dump does not give the display, so under a dialog this is
	// the dialog's window, which the keys are wider than.
	screen = uitree.Rect{X2: max(screen.X2, r.X2), Y2: max(screen.Y2, r.Y2)}
	return r.Width()*5 >= screen.Width()*4 && r.Height()*5 >= screen.Height()*4
}

// missWithKeyboardUp is the miss for loc on Android while the keyboard is up.
func (h *Handlers) missWithKeyboardUp(ctx context.Context, s *session, t *uitree.Tree, loc uitree.Locator) error {
	if kr, ok := mobiumdriver.AsKeyboardRegioner(s.driver); ok {
		regions, _ := kr.KeyboardRegions(ctx)
		for _, r := range regions {
			if fillsScreen(r, t) {
				return keyboardSheetOver(loc, false)
			}
		}
	}
	return keyboardOver(loc, false)
}

// nonEditableRoles are the roles that are certainly not a text field. Typing
// into one was passed to the server, which answered UiAutomator2's "invalid
// element state: Cannot set the element to 'hello'" — measured on a Pixel 8
// Pro, typing into a button. Vibium refuses before trying.
var nonEditableRoles = []string{"button", "checkbox", "radio", "switch", "link", "image", "text", "tab"}

// notEditable names the role that makes a node certainly not a text field, or
// "" when it is one or might be. Only certainty refuses: a custom input view
// whose class no table knows is let through for the platform to try, because
// refusing a real field would be worse than one server error. An input or a
// password role wins over everything else, since AutoCompleteTextView is an
// input whose class also ends in TextView.
func notEditable(n *uitree.Node) string {
	if n.Password || uitree.HasRole(n, "input") {
		return ""
	}
	for _, r := range nonEditableRoles {
		// By class, not by clickability: a clickable custom view counts as a
		// button to a locator, and may be exactly the text field it names.
		if uitree.HasClassRole(n, r) {
			return r
		}
	}
	return ""
}

// notEnabled is the refusal for a target that stayed disabled. It is not a
// miss, so nothing scrolls for it, and its remedy works: wait for the app to
// enable it, or do what enables it.
func notEnabled(loc uitree.Locator, waited time.Duration) error {
	return failedCheck(mobiumerr.Timeout, loc, checkEnabled, fmt.Sprintf("it is disabled, and stayed disabled for %s", waited),
		"a disabled control ignores input; do what enables it, or wait for it with app_wait_for and condition \"enabled\"").
		WithRemedy("app_wait_for with condition \"enabled\", or do what enables it first").
		WithDetail("locator", loc.String())
}

// notEnabledInPage is notEnabled for a node of a WebView's page, read from
// the native tree. There a read-only field reports itself exactly as a
// disabled one does, so "do what enables it, or wait" can be a remedy that
// never works — nothing enables a read-only field. Only the page can tell
// the two apart, and in its context app_type says which (CHALLENGES 300).
func notEnabledInPage(loc uitree.Locator, waited time.Duration) error {
	return failedCheck(mobiumerr.Timeout, loc, checkEnabled,
		fmt.Sprintf("the page reports it disabled, and it stayed so for %s", waited),
		"it is part of a WebView's page, where a read-only field reports itself the same way as a disabled "+
			"one; the page tells them apart: switch to the WebView's context and act on its ref there").
		WithRemedy("app_contexts, then app_context with the WebView's name and app_map: app_type on its ref "+
			"there says whether it is read-only or disabled").
		WithDetail("locator", loc.String())
}

// nearMiss is the locator that finds exactly one element by the same words
// under another of text, label and testid, when loc finds none. map prints a
// node's text when it has any, so a field shown as "URL (input)" — its
// placeholder — has no label "URL"; NetNewsWire's Add Feed sheet was refused
// for label=URL, saying the keyboard might be covering a field at the top of
// the screen. A remedy that names the locator that works is one that can.
//
// Failing one, the first that finds several, with how many: a Compose
// button's "+" is its text, twice in a cart, and label=+ was told the screen
// may have changed (CHALLENGES 435).
func nearMiss(loc uitree.Locator, tree *uitree.Tree) (*uitree.Locator, int) {
	kinds := []uitree.Kind{uitree.KindText, uitree.KindLabel, uitree.KindTestID}
	if !slices.Contains(kinds, loc.Kind) || loc.Value == "" {
		return nil, 0
	}
	var many *uitree.Locator
	count := 0
	// Whole words only: "those words are its text" is true of an element whose
	// text is those words, not of one that contains them. MobiumApp's Pager
	// says "Card 8 starts off screen to the right.", and a scroll-to for
	// label=Card 8 — the card itself, off screen — was refused naming that
	// note instead of being scrolled for, on the Pixel 8 Pro (CHALLENGES 226).
	for _, k := range kinds {
		if k == loc.Kind {
			continue
		}
		alt := loc
		alt.Kind = k
		alt.Exact = true
		found := alt.Resolve(tree)
		if len(found) == 1 {
			return &alt, 1
		}
		// Several count only where the tree says what is shown: on a screen
		// iOS reports whole, they may be off it, and scrolling is the answer.
		if shown := countShown(found); shown > 1 && many == nil && !tree.VisibilityInferred {
			many, count = &alt, shown
		}
	}
	return many, count
}

func countShown(ns []*uitree.Node) int {
	n := 0
	for _, m := range ns {
		if m.Displayed && !m.Bounds.Empty() {
			n++
		}
	}
	return n
}

// isNearMiss reports a miss that nearMiss explained: the element is on
// screen under other words, so neither scrolling nor the keyboard is why.
func isNearMiss(err error) bool {
	var e *mobiumerr.Error
	if !errors.As(err, &e) {
		return false
	}
	_, ok := e.Details["near_miss"]
	return ok
}

// notShownOnHugeScreen is the refusal for a target an action would have
// scrolled to, on a screen whose visibility was worked out from geometry.
func notShownOnHugeScreen(loc uitree.Locator, tree *uitree.Tree, resolveErr error) error {
	why := "it is not on screen where nothing covers it"
	code := mobiumerr.ElementNotReachable
	if resolveErr != nil && matchedNothing(resolveErr) {
		why, code = "nothing on screen matches it", mobiumerr.NoSuchElement
	}
	return failedCheck(code, loc, checkVisible,
		fmt.Sprintf("%s, and this screen holds %d elements — a long list iOS reports whole — so where one off "+
			"the screen is cannot be known, and an action does not scroll for it", why, tree.Count()),
		"swipe the list with app_swipe until app_map shows it, then act on it, or use app_scroll_to with a direction").
		WithRemedy("app_swipe, or app_scroll_to with a direction, then act on what app_map shows").
		WithDetail("locator", loc.String())
}

// pickOne resolves a locator to exactly one node, refusing an ambiguous match
// rather than guessing which element the caller meant. On a screen whose
// visibility was worked out from geometry it matches only what is shown: an
// element off such a screen is reported where it is not, the texts of an
// off-screen row near the top of the screen (CHALLENGES 258).
func pickOne(loc uitree.Locator, tree *uitree.Tree) (*uitree.Node, error) {
	matches := loc.Resolve(tree)
	if tree != nil && tree.VisibilityInferred {
		shown := matches[:0:0]
		for _, m := range matches {
			if m.Displayed {
				shown = append(shown, m)
			}
		}
		matches = shown
	}
	switch len(matches) {
	case 0:
		if alt, n := nearMiss(loc, tree); alt != nil && n > 1 {
			first := *alt
			if first.Nth == 0 {
				first.Nth = 1
			}
			return nil, mobiumerr.New(mobiumerr.NoSuchElement, "no element matches %s, but %s matches %d: those words are "+
				"their %s, not their %s — map prints an element's text when it has any",
				loc, alt, n, alt.Kind, loc.Kind).
				WithRemedy("tell them apart: "+first.String()+" is the first shown, \"within\" names a row, or use a ref from app_map").
				WithDetail("locator", loc.String()).
				WithDetail("near_miss", alt.String())
		} else if alt != nil {
			return nil, mobiumerr.New(mobiumerr.NoSuchElement, "no element matches %s, but %s does: those words are "+
				"its %s, not its %s — map prints an element's text when it has any, and a field's placeholder is its text",
				loc, alt, alt.Kind, loc.Kind).
				WithRemedy("use "+alt.String()+", or the element's ref from app_map").
				WithDetail("locator", loc.String()).
				WithDetail("near_miss", alt.String())
		}
		return nil, mobiumerr.New(mobiumerr.NoSuchElement, "no element matches %s on the current screen — "+
			"the screen may have changed, run app_map again", loc).
			WithRemedy("run app_map again, or app_scroll_to if it may be off screen").
			WithDetail("locator", loc.String())
	case 1:
		// An element with no bounds is off screen, which is the same answer
		// as "not here yet" and wants the same response: scroll. A real
		// iPhone reports an off-screen table row's button at 0,0 with no
		// size while the cell around it keeps its real frame, so refusing
		// here stopped scroll-to before its first swipe — iPhone 15 Plus,
		// iOS 26.6.2, Settings > General.
		// Under a dialog is not reachable either, and not something to scroll
		// for: the tap lands on the dialog. iOS keeps the covered screen in
		// the tree, so this is the only way a locator finds out.
		if d := tree.Dialog(); d != nil && !matches[0].Within(d) {
			return nil, dialogOver(dialogName(d), loc, true)
		}
		if m := tree.OpenMenu(); m != nil && !uitree.InMenuBar(matches[0]) && !matches[0].Within(m) {
			return nil, menuOver(loc, m)
		}
		// The keyboard is the same case one layer over: on iOS what it covers
		// stays in the tree, marked not visible, and a locator resolved it —
		// so a tap landed on a key and reported success. Refused only where
		// scrolling cannot help: a target its scroll container is not showing
		// is brought into view instead, which is what a form that moves out
		// of the keyboard's way relies on — MobiumApp's Log In, below a
		// scroll view shrunk above the keyboard, was refused until this.
		// Not the field an Apple TV's keyboard is editing, which sits under
		// its keys and is typed into through them (CHALLENGES 333).
		if k := tree.Keyboard(); k != nil && !matches[0].Within(k) && k.Bounds.Covers(matches[0]) &&
			!tree.EditedByKeyboard(matches[0]) {
			if c, v := viewOf(tree, matches[0]); c == nil || inView(v, matches[0].Bounds) {
				return nil, keyboardOver(loc, true)
			}
		}
		// And under a screen the app put in front itself — a full-screen
		// viewer, a sheet — which is no Alert or Sheet to Dialog. Asked
		// after the keyboard: with the keyboard up SwiftUI reports a
		// screen-sized view around a page's content as not visible, and a
		// button under the keys was blamed on "another screen of the app",
		// a remedy — close it — with nothing to close. CHALLENGES 325.
		if tree.CoveredByScreen(matches[0]) {
			return nil, screenOver(loc, tree)
		}
		if matches[0].Bounds.Empty() {
			return nil, failedCheck(mobiumerr.ElementNotReachable, loc, checkVisible,
				"it is in the hierarchy but not on screen", "app_scroll_to with a direction brings it into view").
				WithRemedy("app_scroll_to with a direction").
				WithDetail("locator", loc.String())
		}
		return matches[0], nil
	default:
		return nil, ambiguous(loc, matches)
	}
}

// ambiguous is the refusal for a locator that matches several elements,
// with a remedy that can work. A role narrows it only where the matches
// differ by role: on an iPad, Pocket Casts' onboarding is a sheet over
// Discover, and label=Technology matched the topic's button and Discover's
// category button behind the sheet, both buttons — so "append ,role=button"
// was advice that changed nothing. What differs there is that iOS reports
// one of them hidden, and map lists only the one shown, so its ref is the
// way in. CHALLENGES 242.
func ambiguous(loc uitree.Locator, matches []*uitree.Node) error {
	roles := map[string]bool{}
	hidden := 0
	for _, m := range matches {
		if r := uitree.RoleOf(m); r != "" {
			roles[r] = true
		}
		if !m.Displayed {
			hidden++
		}
	}
	hint := "use a ref from app_map"
	// A ref is only for what map lists, which is what is shown. With none
	// of the matches on screen — label=Ray Charles on Kiwix's catalog
	// matched three cards further down, the very case app_scroll_to is for —
	// map has no ref to give, and the advice could only loop. CHALLENGES 245.
	if hidden == len(matches) {
		hint = "make it name only one — more of its words, or the whole of them — since none of them is on screen " +
			"for app_map to give a ref"
	} else if loc.Nth == 0 {
		// A ref does not outlive the screen, so a script needs a locator
		// that names one (CHALLENGES 435).
		first := loc
		first.Nth = 1
		hint += `; in a script, ` + first.String() + ` is the first shown, and "within" names a row`
	}
	if loc.Kind != uitree.KindRole && loc.Role == "" && len(roles) > 1 {
		names := make([]string, 0, len(roles))
		for r := range roles {
			names = append(names, r)
		}
		sort.Strings(names)
		hint = fmt.Sprintf(`narrow it by appending ",role=" and one of %s, or `, strings.Join(names, ", ")) + hint
	}
	why := ""
	if hidden > 0 && hidden < len(matches) {
		why = fmt.Sprintf(" (%d of them iOS reports hidden — behind a sheet or another screen, or off screen — and app_map "+
			"lists only what is shown)", hidden)
	}
	return mobiumerr.New(mobiumerr.AmbiguousLocator, "%s matches %d elements%s — %s", loc, len(matches), why, hint).
		WithRemedy(hint).
		WithDetail("locator", loc.String()).
		WithDetail("matches", len(matches))
}

// pickToRead resolves a locator to exactly one node for reading it. What a
// touch must be refused for — a dialog or the keyboard over it, no bounds on
// screen — does not stop a read: the text is in the hierarchy either way.
// Reading the label under an iPhone's number pad was refused as "the
// keyboard is over it" while the text was right there (CHALLENGES 184).
func pickToRead(loc uitree.Locator, tree *uitree.Tree) (*uitree.Node, error) {
	if matches := loc.Resolve(tree); len(matches) == 1 {
		return matches[0], nil
	}
	// None, or several: pickOne says which, with its remedies.
	return pickOne(loc, tree)
}

func stringArg(args map[string]interface{}, key string) string {
	if v, ok := args[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// intArg reads a numeric argument. JSON numbers arrive as float64 over the
// wire and as int from the CLI, so both are accepted.
func intArg(args map[string]interface{}, key string) (int, bool) {
	switch v := args[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	}
	return 0, false
}

// floatArg reads a coordinate. JSON numbers arrive as float64 over the wire,
// as int from a CLI flag when the value happens to be whole, and as a string
// from a client that hand-writes its JSON — .NET and Java both do.
func floatArg(args map[string]interface{}, key string) (float64, error) {
	switch v := args[key].(type) {
	case float64:
		return v, nil
	case int:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0, mobiumerr.New(mobiumerr.InvalidArgument, "%s must be a number, got %q", key, v)
		}
		return f, nil
	}
	return 0, mobiumerr.New(mobiumerr.InvalidArgument, "%s must be a number", key)
}

// resolveNode re-snapshots and resolves a target to exactly one node. Every
// action goes through this: acting on a node from an older snapshot is how a
// gesture lands on whatever has since moved into its place.
//
// It retries for h.implicitWait, because the two ways resolution fails are
// both usually transient. "No match" is a screen that has not finished
// arriving. "Matches 2 elements" is more surprising, but during a transition
// the outgoing and incoming screens are genuinely both in the hierarchy, and
// a locator that is unique on either one matches twice for those few frames.
// Retrying both is what lets a caller tap straight after an action instead of
// sleeping first; the cost is that a locator that really is ambiguous takes
// the full implicit wait before saying so.
//
// An unresolvable ref is not retried: that is a mistake in the call, not a
// screen that has yet to settle.
func (h *Handlers) resolveNode(ctx context.Context, s *session, target string) (*uitree.Node, *uitree.Tree, error) {
	// An app launched with gray_box says when it is busy; its target is
	// found on the screen its work produced.
	if err := h.awaitAppIdle(ctx, s, target); err != nil {
		return nil, nil, err
	}
	// A dialog in the way is refused below; a declared rule for it answers
	// it instead, and the target is resolved again. Bounded, because a rule
	// whose button raises another dialog must not loop forever.
	waitedForSiri := false
	for i := 0; ; i++ {
		n, t, err := h.resolveNodeOnce(ctx, s, target)
		if err == nil {
			if kerr := h.keyboardOverTarget(ctx, s, n, t, target); kerr != nil {
				return nil, nil, kerr
			}
			if cerr := h.waitOutClipboardPreview(ctx, s, n, target); cerr != nil {
				return nil, nil, cerr
			}
			return n, t, nil
		}
		// Siri's panel closes by itself, so it is waited for once, as the
		// clipboard's preview is, and the target resolved again.
		if siriInTheWay(err) && !waitedForSiri {
			waitedForSiri = true
			gone, werr := h.waitOutSiri(ctx, s)
			if werr != nil {
				return nil, nil, werr
			}
			if gone {
				continue
			}
			loc, lerr := h.locatorFor(s.dev.Serial, target)
			if lerr != nil {
				loc = uitree.Locator{Kind: uitree.KindText, Value: target}
			}
			return nil, nil, siriOver(loc, siriPanelTimeout)
		}
		if i >= maxDialogsPerCall || !dialogInTheWay(err) {
			return n, t, forRemote(s, err)
		}
		handled, herr := h.answerByRule(ctx, s)
		if herr != nil {
			return nil, nil, herr
		}
		if !handled {
			return nil, nil, forRemote(s, err)
		}
	}
}

// keyboardOverTarget refuses a target the Android keyboard covers. The
// keyboard is another window there, missing from the tree an action resolves
// against, and what it covers depends on its mode: the full keyboard, or with
// a hardware keyboard attached only Gboard's floating toolbar at the left
// edge. Its touchable region says which, and costs a dumpsys, so it is asked
// only while something on screen has focus. iOS is answered in pickOne, from
// the keyboard node in its own tree.
func (h *Handlers) keyboardOverTarget(ctx context.Context, s *session, n *uitree.Node, t *uitree.Tree, target string) error {
	kr, ok := mobiumdriver.AsKeyboardRegioner(s.driver)
	if !ok || n == nil || t == nil {
		return nil
	}
	focused := false
	t.WalkFront(func(x *uitree.Node) bool {
		if x.Focused {
			focused = true
		}
		return !focused
	})
	if !focused {
		return nil
	}
	regions, err := kr.KeyboardRegions(ctx)
	if err != nil {
		return nil // not knowing is not a reason to refuse
	}
	for _, r := range regions {
		if r.Covers(n) {
			loc, lerr := h.locatorFor(s.dev.Serial, target)
			if lerr != nil {
				loc = uitree.Locator{Kind: uitree.KindText, Value: target}
			}
			if fillsScreen(r, t) {
				return keyboardSheetOver(loc, true)
			}
			return keyboardOver(loc, true)
		}
	}
	return nil
}

// clipboardPreviewPoll is how often a target under the clipboard's preview
// looks again to see whether it has gone, and clipboardPreviewTimeout how
// long it waits: its own budget, like settleTimeout's, because the preview
// stays about seven seconds and an action's implicit wait is two. A
// variable so a test can shorten it.
const clipboardPreviewPoll = 300 * time.Millisecond

var clipboardPreviewTimeout = 10 * time.Second

// waitOutClipboardPreview waits, up to clipboardPreviewTimeout, for Android's
// clipboard preview to leave a target it covers. It is another window, so
// the tree says nothing of it, and a tap under it lands on it — on its share
// chip, Quick Share opened. It goes by itself in about seven seconds and
// nothing but time closes it, so this waits as for a target still moving,
// rather than refusing at once as for the keyboard, which stays until
// hidden. CHALLENGES 113.
func (h *Handlers) waitOutClipboardPreview(ctx context.Context, s *session, n *uitree.Node, target string) error {
	cp, ok := mobiumdriver.AsClipboardPreviewer(s.driver)
	if !ok || n == nil {
		return nil
	}
	deadline := time.Now().Add(clipboardPreviewTimeout)
	for {
		regions, err := cp.ClipboardPreviewRegions(ctx)
		if err != nil {
			return nil // not knowing is not a reason to refuse
		}
		covered := false
		for _, r := range regions {
			if r.Covers(n) {
				covered = true
			}
		}
		if !covered {
			return nil
		}
		if !time.Now().Before(deadline) {
			loc, lerr := h.locatorFor(s.dev.Serial, target)
			if lerr != nil {
				loc = uitree.Locator{Kind: uitree.KindText, Value: target}
			}
			return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents,
				fmt.Sprintf("Android's clipboard preview is over it, and was still there after %s", clipboardPreviewTimeout),
				"it closes by itself a few seconds after the clipboard is written, and back does not close it").
				WithRemedy("wait a few seconds and try again").
				WithDetail("locator", loc.String()).
				WithDetail("clipboard_preview", true)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(clipboardPreviewPoll):
		}
	}
}

// siriPanelPoll is how often a target behind Siri's panel looks again, and
// siriPanelTimeout how long it waits: its own budget, since the panel stayed
// 8.2 to 8.3 seconds after "What time is it", three times in three, and an
// action's implicit wait is two. A variable so a test can shorten it.
const siriPanelPoll = 300 * time.Millisecond

var siriPanelTimeout = 12 * time.Second

// waitOutSiri waits, up to siriPanelTimeout, for Siri's panel to go, and
// reports whether it went. A read that fails is not taken as gone.
func (h *Handlers) waitOutSiri(ctx context.Context, s *session) (bool, error) {
	deadline := time.Now().Add(siriPanelTimeout)
	for {
		if t, err := s.driver.Snapshot(ctx); err == nil && !uitree.SiriPanel(t) {
			return true, nil
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(siriPanelPoll):
		}
	}
}

// siriOver is the refusal for a target behind Siri's panel: it names Siri,
// where it used to say only that nothing matched and to map again, which
// cannot help while the panel is up. waited is how long it was waited for,
// zero before the wait.
func siriOver(loc uitree.Locator, waited time.Duration) error {
	msg := "Siri's panel is in front of the app, and nothing on it matches; it closes by itself " +
		"about eight seconds after Siri answers"
	remedy := "wait for Siri's panel to close, or close it with app_press home, which brings the app back, then try again"
	if waited > 0 {
		// A panel that outlasts the wait is one that will not go: on a
		// simulator a typed request draws nothing, answers nothing and
		// leaves the panel in front for good, and waiting again is a remedy
		// that cannot work. Home closes it and the app comes back
		// (CHALLENGES 351).
		msg += fmt.Sprintf(", and was still there after %s", waited)
		remedy = "close Siri's panel with app_press home, which brings the app back, then try again"
	}
	return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents, msg, "").
		WithRemedy(remedy).
		WithDetail("locator", loc.String()).
		WithDetail("siri", true)
}

// assistantOver is the refusal for a target behind Gemini's or Google
// Assistant's overlay. It used to say only that nothing matched and to map
// again, which cannot help while the overlay is up — and it does not go by
// itself, so nothing waits for it.
func assistantOver(name string, loc uitree.Locator) error {
	return failedCheck(mobiumerr.ElementNotReachable, loc, checkReceivesEvents,
		name+" is open over the app, and nothing on it matches; it stays until it is closed",
		"app_press back closes it — a second time if the first only hid its keyboard — then try again").
		WithRemedy("app_press back closes it — a second time if the first only hid its keyboard (CHALLENGES 471) — then try again").
		WithDetail("locator", loc.String()).
		WithDetail("assistant", name)
}

// siriInTheWay reports the refusal siriOver makes, which resolveNode waits on.
func siriInTheWay(err error) bool {
	e, ok := mobiumerr.As(err)
	return ok && e.Code == mobiumerr.ElementNotReachable && e.Details["siri"] != nil
}

// keyboardArrived reads the screen again while it holds a keyboard below
// the screen, for up to keyboardArrival, and returns the last read. One that
// stays there is a hardware keyboard's, and is not waited for again in the
// session (CHALLENGES 463).
func (h *Handlers) keyboardArrived(ctx context.Context, s *session, t *uitree.Tree) (*uitree.Tree, error) {
	if s.keyboardParked || !t.KeyboardBelowScreen() {
		return t, nil
	}
	by := time.Now().Add(keyboardArrival)
	for time.Now().Before(by) {
		select {
		case <-ctx.Done():
			return t, ctx.Err()
		case <-time.After(pollInterval):
		}
		next, err := s.driver.Snapshot(ctx)
		if err != nil {
			continue
		}
		t = next
		if !t.KeyboardBelowScreen() {
			return t, nil
		}
	}
	s.keyboardParked = true
	return t, nil
}

// resolveNodeOnce is resolveNode without the dialog rules.
func (h *Handlers) resolveNodeOnce(ctx context.Context, s *session, target string) (*uitree.Node, *uitree.Tree, error) {
	loc, err := h.locatorFor(s.dev.Serial, target)
	if err != nil {
		return nil, nil, err
	}

	var node *uitree.Node
	var tree *uitree.Tree
	// resolveErr is the last reason the locator did not resolve, kept so a
	// timeout reports it rather than a generic one.
	var resolveErr error
	// readTook is how long the last read of the screen took, which settle
	// counts toward its window.
	var readTook time.Duration
	// readFailed is whether the last attempt could not read the screen at
	// all, which on a locked device is the lock's doing (lockedRead).
	var readFailed bool

	if n, t, took, ok := h.lightResolve(ctx, s, loc, target); ok {
		return h.settle(ctx, s, loc, n, t, took)
	}

	err = pollUntil(ctx, h.implicitWait, func(ctx context.Context) (bool, error) {
		readAt := time.Now()
		t, err := s.driver.Snapshot(ctx)
		readTook = time.Since(readAt)
		if err == nil {
			s.fullReadTook = readTook
			h.nameWebControls(ctx, s, t)
		}
		if err != nil {
			// Not fatal. UiAutomator2 fails to read the hierarchy while the
			// screen is animating — "Cannot set AccessibilityNodeInfo's field
			// 'mSealed' to 'true'" — and reproducibly succeeds a moment
			// later. Treating a snapshot error as final turned a hiccup into
			// a failed action; the reason is kept so a real outage still says
			// what it was.
			resolveErr, readFailed = err, true
			return false, nil
		}
		t, err = h.keyboardArrived(ctx, s, t)
		if err != nil {
			return false, err
		}
		readFailed = false
		tree = t
		node, resolveErr = pickOne(loc, t)
		// Not waited for: a ref's element does not come back once its
		// screen has gone.
		if resolveErr == nil {
			if err := h.staleRef(s.dev.Serial, target, node); err != nil {
				return false, err
			}
		}
		// Enabled is part of being actionable, as it is in Vibium: a
		// disabled control ignores a tap, which then reports
		// success for nothing. Waited for within the same budget, since a
		// button the app is about to enable is the ordinary case.
		if resolveErr == nil && !node.Enabled {
			if inWebView(node) {
				resolveErr = notEnabledInPage(loc, h.implicitWait)
			} else {
				resolveErr = notEnabled(loc, h.implicitWait)
			}
			return false, nil
		}
		return resolveErr == nil, nil
	})
	switch {
	case err != nil && !errors.Is(err, errPollTimeout):
		return nil, nil, err

	case err != nil:
		if readFailed {
			return nil, nil, h.lockedRead(ctx, s, resolveErr)
		}
		// Nothing matched. It may simply be below the fold, so scrolling is
		// worth a try — but only for a miss: a locator that already matches
		// twice is on screen twice, and scrolling can only make it worse
		// while leaving the list somewhere else.
		if !matchedNothing(resolveErr) {
			return nil, nil, resolveErr
		}
		// On Android, and under SpringBoard's prompts on iOS, the hierarchy
		// is the dialog's window alone, so what it covers is simply not
		// found — and "run app_map again", or a scroll, is the wrong answer
		// to that. One question, asked only on a miss: is something asking?
		if a, ok := mobiumdriver.AsAlerts(s.driver); ok {
			if text, aerr := a.AlertText(ctx); aerr == nil {
				return nil, nil, dialogOver(text, loc, false)
			}
		}
		// Siri's panel, which is SpringBoard's and no alert, so the target is
		// not found and a scroll would swipe Siri's panel; it goes by itself,
		// and resolveNode waits for it (CHALLENGES 349).
		if uitree.SiriPanel(tree) {
			return nil, nil, siriOver(loc, 0)
		}
		// Gemini's or Google Assistant's overlay, the same on Android, except
		// that it stays until closed: refused at once, naming it and back,
		// which closes it (CHALLENGES 350).
		if name := uitree.AssistantOverlay(tree); name != "" {
			return nil, nil, assistantOver(name, loc)
		}
		// An app's own dialog, which the platform's alert endpoint does not
		// know: a Jetpack Compose dialog is a window of its own that the
		// hierarchy holds alone (CHALLENGES 177).
		if text := appDialogText(tree); text != "" {
			return nil, nil, appDialogOver(text, loc, tree.Root != nil && !uitree.IsIOS(tree.Root))
		}
		// The lock screen, which holds nothing of the app. CHALLENGES 389.
		if tree != nil && h.lockedNote(ctx, s, tree) != "" {
			return nil, nil, lockedOver(loc)
		}

	default:
		// It resolved, which is not the same as being reachable. A row
		// scrolled past the bottom of its list is in the hierarchy with real
		// bounds, and tapping its center would touch a point off screen.
		//
		// The container that matters is the one the element is *inside*. An
		// element with no scrollable ancestor cannot be scrolled to, however
		// many scrollables the screen has elsewhere.
		container := scrollContainerOf(node)
		// Nor is being inside a container that is on screen the same as being
		// on screen. A link in Wikipedia's feed on an iPhone 15 Plus, its
		// center at y=2833 on a screen 2796 tall, had no scrolling ancestor
		// in the tree, and was tapped there and reported done (CHALLENGES
		// 190). It was the hidden rest of an extract its card clips, which
		// no scroll brings into view — swiping for it ran a call out of
		// time — so with nothing around it that scrolls, it is refused.
		if on, _ := centerOnScreen(tree, node); !on && container == nil {
			return nil, nil, failedCheck(mobiumerr.ElementNotReachable, loc, checkVisible,
				fmt.Sprintf("its center is off the screen, at %d,%d, and nothing it is inside scrolls",
					(node.Bounds.X1+node.Bounds.X2)/2, (node.Bounds.Y1+node.Bounds.Y2)/2),
				"scroll the screen to it with app_scroll_to or app_swipe, then act on it").
				WithRemedy("app_scroll_to with a direction, or app_swipe, then act on it").
				WithDetail("locator", loc.String()).
				WithDetail("screen", displayOf(tree).String())
		}
		// A node the platform says is not shown is scrolled to, whatever its
		// bounds say (CHALLENGES 424).
		if container == nil || node.Displayed && inView(tree.Viewport(container), node.Bounds) {
			return h.settle(ctx, s, loc, node, tree, readTook)
		}
	}

	// Not on a screen too large for iOS to say what is shown (CHALLENGES
	// 258): there, where an element off the screen is reported is not where
	// it is, and a tap on Pocket Casts' "Search episodes", under the tab bar,
	// swiped Radiolab's episode list to its end and on, steering by it. The
	// caller swipes, and acts on what map shows.
	if tree != nil && tree.VisibilityInferred {
		return nil, nil, notShownOnHugeScreen(loc, tree, resolveErr)
	}

	// Scrolling changes the screen on the way to succeeding or failing: a tap
	// for something that exists nowhere leaves the list scrolled. Bounded by
	// maxScrolls, and skipped on a screen with nothing scrollable, so an
	// ordinary miss stays cheap.
	// From the screen just read: reading it again cost 0.65 s on an iOS
	// simulator, a tenth of a second after this read.
	n, t, scrolls, serr := h.scrollIntoViewFrom(ctx, s, tree, loc, "down", true, h.refName(s.dev.Serial, target))
	if serr != nil {
		if resolveErr != nil {
			// Android leaves out what the keyboard covers, so a target under
			// it is a plain miss there; say the keyboard is up when it is.
			// Not iOS, whose tree holds the keyboard and refuses a target
			// under it before here: asking cost 0.54 s a miss there.
			android := tree == nil || tree.Root == nil || !uitree.IsIOS(tree.Root)
			if kb, ok := mobiumdriver.AsKeyboard(s.driver); ok && android && mobiumerr.CodeOf(resolveErr) == mobiumerr.NoSuchElement && !isNearMiss(resolveErr) {
				if shown, kerr := kb.KeyboardShown(ctx); kerr == nil && shown {
					return nil, nil, h.missWithKeyboardUp(ctx, s, tree, loc)
				}
			}
			// The search moved the list, so the miss says how far, and the
			// next locator that counts what is shown counts other rows.
			// mobiumdev/mobium#324.
			if e, ok := mobiumerr.As(serr); ok && listMoved(e, scrolls) {
				if e.Remedy == "" {
					e = e.WithRemedy("the list was left where the search ended: app_scroll_to with direction " +
						"up, or app_swipe, to go back, then app_map")
				}
				return nil, nil, e.WithDetail("locator", loc.String())
			}
			return nil, nil, resolveErr
		}
		return nil, nil, serr
	}
	// A list that has just been scrolled is the most likely thing on any
	// screen to still be moving, so it waits the whole window.
	if err := h.sameAfterScroll(s.dev.Serial, target, n); err != nil {
		return nil, nil, err
	}
	// From here the element is the one the scroll found, not whatever the
	// ref's old position now holds: settle re-resolves its locator while it
	// waits, and with the ref's, after a carousel paged to Freakonomics
	// Radio, it tapped the position the row had left — off the screen, at
	// x 575 of 402 points — and reported done. CHALLENGES 267.
	if strings.HasPrefix(target, "@") {
		loc = uitree.Derive(n, t)
	}
	return h.settle(ctx, s, loc, n, t, 0)
}

// sameAfterScroll refuses a ref that, once its list has scrolled, finds an
// element other than the one map named. A ref with no words of its own is
// a position in the tree, and a list reuses its cells: after a sideways
// nudge in Pocket Casts' Discover carousel, the ref map gave Freakonomics
// Radio found the cell now showing Revisionist History, and the tap opened
// it and reported done. staleRef lets a ref through whose position is
// unchanged, for an element whose own text moves; after a scroll a reused
// cell sits where the old one was, so only the name is evidence. CHALLENGES
// 261.
func (h *Handlers) sameAfterScroll(serial, ref string, node *uitree.Node) error {
	table, ok := h.refs[serial]
	if !ok || !strings.HasPrefix(ref, "@") {
		return nil
	}
	was, ok := table.seen[ref]
	if !ok {
		return nil
	}
	if now := uitree.Describe(node); now != was.name {
		return mobiumerr.New(mobiumerr.NoSuchElement, "%s was %q when the map was taken; its list scrolled to bring "+
			"it into view, and its locator now finds %q — a list reuses its rows, so a ref that names a position "+
			"finds whatever moved into it", ref, was.name, now).
			WithRemedy("run app_map again, and use the ref it gives").
			WithDetail("ref", ref)
	}
	return nil
}

// settle waits until the element's rectangle stops moving.
//
// Resolving an element and finding it enabled says nothing about whether it
// is where it will be in a moment. A row sliding in, a sheet still animating
// up, a list finishing a fling — all of them resolve cleanly and report
// bounds that are already stale by the time the tap lands. This is the last
// piece of actionability, and the one Mobium was
// missing.
//
// It costs one extra snapshot and one settleWindow per action: about 140ms on
// UiAutomator2, where a snapshot is 0.04s, and about two seconds on the dump
// backend, where a snapshot is 1.96s. That is the price of not tapping a
// moving target, and h.settleWindow of zero turns it off for a caller who
// would rather have the speed.
//
// The window is the time between two readings, and a reading that takes
// longer than the window already spans it: an iPhone's read of even a small
// screen took 167-194ms, so the two were 100ms further apart than asked, for
// nothing. lastRead, how long the reading that found node took, is counted
// toward the window, and only the rest is waited. And where the driver can
// read the one element instead of the screen — WebDriverAgent, by a test id
// or a label unique on screen — the second reading is that, and only an
// exact match is taken from it: anything else reads the screen as before.
func (h *Handlers) settle(ctx context.Context, s *session, loc uitree.Locator,
	node *uitree.Node, tree *uitree.Tree, lastRead time.Duration) (*uitree.Node, *uitree.Tree, error) {

	if h.settleWindow <= 0 {
		return node, tree, nil
	}
	deadline := time.Now().Add(h.settleTimeout)
	was := node.Bounds
	askedDialog := false

	wait := h.settleWindow - lastRead
	if b, ok := mobiumdriver.AsElementBounder(s.driver); ok {
		if wait > 0 {
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		readAt := time.Now()
		r, read, err := b.ElementBounds(ctx, node, tree)
		if err == nil && read && r == was {
			return node, tree, nil
		}
		// Moved, or not readable that way: the screen decides, as before.
		wait = h.settleWindow - time.Since(readAt)
	}

	for {
		if wait > 0 {
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		readAt := time.Now()
		t, err := s.driver.Snapshot(ctx)
		wait = h.settleWindow - time.Since(readAt)
		if err != nil {
			// Same hiccup as in resolveNode, and settling is more exposed to
			// it: this is the snapshot taken *because* something might be
			// moving, which is exactly when the hierarchy is unreadable.
			if time.Now().After(deadline) {
				return nil, nil, h.lockedRead(ctx, s, err)
			}
			continue
		}
		// Named as resolution named it, or what it found is not found again.
		h.nameWebControls(ctx, s, t)
		n, perr := pickOne(loc, t)
		if perr != nil {
			// It resolved a moment ago and does not now. On Android that is
			// how a dialog arriving looks — the hierarchy becomes its window
			// alone — and only resolution asked for one, so a rule for it
			// was never consulted and the tap failed in 0.7 s
			// (mobiumdev/mobium#316). Asked once: a dialog is refused as in
			// the way, which resolveNode answers by rule; a target back on
			// screen settles again. Otherwise something is still changing,
			// and the resolution error is the honest report.
			if matchedNothing(perr) && !askedDialog {
				askedDialog = true
				back, derr := h.dialogArriving(ctx, s, loc)
				if derr != nil {
					return nil, nil, derr
				}
				if back != nil {
					was, wait = back.Bounds, h.settleWindow
					continue
				}
			}
			return nil, nil, perr
		}
		if n.Bounds == was {
			return n, t, nil
		}
		if time.Now().After(deadline) {
			return nil, nil, failedCheck(mobiumerr.Timeout, loc, checkStable,
				fmt.Sprintf("it is still moving after %s — it was at %s and is now at %s", h.settleTimeout, was, n.Bounds),
				"something on this screen animates continuously, so act on it with app_tap x/y if that is expected").
				WithDetail("locator", loc.String())
		}
		was = n.Bounds
	}
}

// dialogArriving watches, for the action's wait, a screen that has just lost
// its target: a dialog that comes up is refused as in the way, as resolution
// refuses one; the target back on screen is returned, and settling goes on;
// neither returns nothing, and the caller reports the miss. It never
// scrolls: the screen may be another one by now.
func (h *Handlers) dialogArriving(ctx context.Context, s *session, loc uitree.Locator) (*uitree.Node, error) {
	deadline := time.Now().Add(h.implicitWait)
	for {
		if a, ok := mobiumdriver.AsAlerts(s.driver); ok {
			if text, err := a.AlertText(ctx); err == nil {
				return nil, dialogOver(text, loc, false)
			}
		}
		if t, err := s.driver.Snapshot(ctx); err == nil {
			if text := appDialogText(t); text != "" {
				return nil, appDialogOver(text, loc, t.Root != nil && !uitree.IsIOS(t.Root))
			}
			h.nameWebControls(ctx, s, t)
			if n, perr := pickOne(loc, t); perr == nil {
				return n, nil
			}
		}
		if time.Now().After(deadline) {
			return nil, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// lightReadAbove is how slow a session's last full read must have been for
// an action to try a light one first. A light read and the one element's
// visibility cost more than a small screen's full read — 26ms and 29ms
// against 42ms for MobiumApp's Layout Demo on a simulator — and far less
// than a large one's: 110ms and 124ms against 426ms for Settings, and on an
// iPhone 15 Plus 0.29s against 1.81s.
const lightReadAbove = 250 * time.Millisecond

// lightResolve resolves a locator on a read without visible, and answers
// only when that read decides the action exactly as a full one would: no
// dialog or keyboard on screen, one enabled match inside its scroll
// container, nothing drawn over it, and the element itself visible when
// asked alone. A light read takes every element as shown, so it can only
// add matches and covers, never remove them; with none added, and the one
// element confirmed, the full read would say the same. Anything else
// returns false, and the screen is read in full as before.
func (h *Handlers) lightResolve(ctx context.Context, s *session, loc uitree.Locator,
	target string) (*uitree.Node, *uitree.Tree, time.Duration, bool) {

	lr, ok := mobiumdriver.AsLightReader(s.driver)
	if !ok || s.fullReadTook < h.lightAbove {
		return nil, nil, 0, false
	}
	readAt := time.Now()
	t, ok, err := lr.LightSnapshot(ctx)
	took := time.Since(readAt)
	if err != nil || !ok || hasDialogOrKeyboard(t) || (t.KeyboardBelowScreen() && !s.keyboardParked) {
		return nil, nil, 0, false
	}
	n, err := pickOne(loc, t)
	if err != nil || !n.Enabled || h.staleRef(s.dev.Serial, target, n) != nil {
		return nil, nil, 0, false
	}
	if c, v := viewOf(t, n); c != nil && !inView(v, n.Bounds) {
		return nil, nil, 0, false
	}
	if on, _ := centerOnScreen(t, n); !on {
		return nil, nil, 0, false
	}
	if aim := t.AimAt(n); aim.Moved || aim.Blocker != nil || aim.Over != nil {
		return nil, nil, 0, false
	}
	if visible, asked, err := lr.ElementVisible(ctx, n, t); err != nil || !asked || !visible {
		return nil, nil, 0, false
	}
	return n, t, took, true
}

// displayOf is the screen a tree was read from, as centerOnScreen takes it.
// The refusal it leads to carries it, since which screen was used is the
// first question when an element in plain sight is called off it.
func displayOf(t *uitree.Tree) uitree.Rect {
	if t == nil || t.Root == nil {
		return uitree.Rect{}
	}
	// The display, where the source gives it: UiAutomator2's hierarchy has
	// no bounds of its own, and its first window is not the screen when a
	// popup is up — the hierarchy is a Compose DropdownMenu's window alone.
	// CHALLENGES 326.
	screen := t.ScreenOf(uitree.Rect{})
	if screen.Empty() && len(t.Root.Children) > 0 {
		screen = t.Root.Children[0].Bounds
	}
	return screen
}

// centerOnScreen says whether a node's center is on the screen a tree was
// read from, and if not, whether it lies above it. The screen is the
// display the source names, else the root's rectangle, else its first
// child's, as an iOS hierarchy's does; with none known, a node counts as on
// it.
func centerOnScreen(t *uitree.Tree, n *uitree.Node) (on, above bool) {
	if t == nil || t.Root == nil {
		return true, false
	}
	// The display, where the source gives it: UiAutomator2's hierarchy has
	// no bounds of its own, and its first window is not the screen when a
	// popup is up — a Compose DropdownMenu's window was taken for it, and
	// an item of the open menu, on screen, was refused as off it.
	// CHALLENGES 326.
	screen := displayOf(t)
	if screen.Empty() {
		return true, false
	}
	x, y := (n.Bounds.X1+n.Bounds.X2)/2, (n.Bounds.Y1+n.Bounds.Y2)/2
	if len(t.Displays) > 0 {
		return t.OnScreen(x, y), y < t.ScreenOf(n.Bounds).Y1
	}
	if x >= screen.X1 && x < screen.X2 && y >= screen.Y1 && y < screen.Y2 {
		return true, false
	}
	return false, y < screen.Y1
}

// hasDialogOrKeyboard says whether a read holds anything whose visibility
// the action's own checks turn on.
func hasDialogOrKeyboard(t *uitree.Tree) bool {
	found := false
	t.WalkFront(func(n *uitree.Node) bool {
		switch n.Class {
		case "XCUIElementTypeAlert", "XCUIElementTypeSheet", "XCUIElementTypeKeyboard", "XCUIElementTypePopover":
			found = true
		}
		return !found
	})
	return found
}

// typeText puts text into a specific element: after what it holds for
// app_type, in place of it for app_fill.
func (h *Handlers) typeText(ctx context.Context, args map[string]interface{}, replace bool) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.typeTextOn(ctx, s, args, replace)
}

// typeTextOn is app_type, or app_fill with replace, once the device is
// resolved. The two differ only in whether the field is cleared first, so
// they are one implementation, and every refusal is the same for both.
func (h *Handlers) typeTextOn(ctx context.Context, s *session, args map[string]interface{}, replace bool) (*ToolsCallResult, error) {
	// Inside a WebView the page takes the text itself (webType), so no
	// native text entry is needed — and the native ref table is the wrong
	// place to look a web ref up: it answered "unknown ref @e1 — the last map
	// found no elements" for a field the page's map had just listed.
	tool := "app_type"
	if replace {
		tool = "app_fill"
	}
	if s.web != nil {
		target := stringArg(args, "target")
		text, hasText := args["text"].(string)
		if target == "" || !hasText {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "%s needs a target (a @ref from app_map) and text", tool)
		}
		return h.webType(ctx, s, target, text, replace)
	}
	typer, ok := mobiumdriver.AsTextEntry(s.driver)
	if !ok && !s.backend.isBuiltin() {
		return nil, cannotOnDriver(s.backend, "type into an element", mobiumdriver.CapText)
	}
	if !ok {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "the %s backend cannot type into an element — "+
			"use the uiautomator2 backend (`--driver uiautomator2`, the default)", s.backend)
	}

	target := stringArg(args, "target")
	if target == "" {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "%s needs a target (\"@e3\" or \"testid=search\")", tool)
	}
	text, hasText := args["text"].(string)
	if !hasText {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "%s needs text (pass \"\" to clear the field)", tool)
	}

	node, _, err := h.resolveNode(ctx, s, target)
	if err != nil {
		return nil, err
	}
	// A slider is filled with a position, and not typed into — a thumb of a
	// slider with two too, which an iOS app draws as adjustable elements.
	_, _, thumb := uitree.RangeThumb(node)
	if uitree.HasClassRole(node, "slider") || thumb {
		// A page's range, drawn by its WebView, is moved through the page
		// when the page can be reached, which knows its min, max and step
		// and lands exactly; natively only when it cannot (CHALLENGES 319).
		if replace && inWebView(node) {
			if res, ok, err := h.typeThroughPage(ctx, s, target, node, text, replace); ok {
				return res, err
			}
		}
		if !replace {
			return nil, failedCheck(mobiumerr.InvalidArgument, target, checkEditable, "it is a slider, not a text field",
				"app_fill moves a slider to a position from 0 to 1").
				WithRemedy("app_fill with a position from 0 (the start of its track) to 1 (the end)")
		}
		// A slider is dragged along its track, so a control over it is
		// refused, not aimed around as a tap's is (CHALLENGES 481).
		start := time.Now()
		_, aim, err := h.resolveAim(ctx, s, target)
		if err != nil {
			return nil, err
		}
		if aim.Moved && aim.CenterCover != nil && uitree.Actionable(aim.CenterCover) {
			return nil, h.coveredBy(s, target, aim.CenterCover, time.Since(start))
		}
		return h.setSlider(ctx, s, target, node, text)
	}
	// A picker wheel is turned to one of its values (CHALLENGES 423).
	if uitree.IsPickerWheel(node) {
		return h.turnPickerWheel(ctx, s, target, node, text, replace)
	}
	// An adjustable element is not a slider WebDriverAgent can move: its
	// set-value adjusts only its Slider type, and types into anything else.
	// A drag from the thumb moves one as a finger does — Pocket Casts'
	// scrubber went from six seconds to thirty-nine — and the value it then
	// reports is in map. CHALLENGES 234.
	if uitree.HasClassRole(node, "adjustable") {
		return nil, failedCheck(mobiumerr.InvalidArgument, target, checkEditable,
			"it is an adjustable control, not a text field, and not a slider app_fill can move to a position",
			"drag it from its thumb with app_swipe and exact coordinates, as a finger would; app_map then shows the value it reports").
			WithRemedy("app_swipe from its thumb along its track, with x1, y1, x2, y2; then app_map to read its value")
	}
	if role := notEditable(node); role != "" {
		return nil, failedCheck(mobiumerr.InvalidArgument, target, checkEditable,
			fmt.Sprintf("it is a %s, not a text field", role), "app_type types into a field; to press it, use app_tap").
			WithRemedy("app_tap for a " + role + "; app_type for a text field")
	}
	// Part of a WebView's page, the text goes in through the page when the
	// page can be reached, which asks it whether a person could type there
	// (CHALLENGES 301); natively only when it cannot.
	if inWebView(node) {
		if res, ok, err := h.typeThroughPage(ctx, s, target, node, text, replace); ok {
			return res, err
		}
	}

	if text == "" {
		if err := typer.Clear(ctx, node); err != nil {
			return nil, err
		}
		return Result(fmt.Sprintf("cleared %s", target),
			EntryView{Action: "clear", Target: target}), nil
	}
	// app_type adds to what the field holds, as Vibium's type does; app_fill
	// replaces it. Neither platform can type at the cursor through its
	// server — UiAutomator2 replaces a field whatever it is asked, and
	// WebDriverAgent's read-back retries by clearing — so an append is the
	// field set to what it held plus the text, which SetText then confirms.
	// What it held is read from the node, never its placeholder, which both
	// platforms report where an empty field's text goes.
	want := text
	held := node.Text
	if node.ShowingHint || (node.Hint != "" && held == node.Hint) {
		held = ""
	}
	if !replace {
		if node.Password && held != "" {
			// It cannot be read back, so adding to it would replace it.
			return nil, mobiumerr.New(mobiumerr.Unsupported, "%s is a password field that already holds "+
				"something, which cannot be read back, so app_type cannot add to it — app_fill replaces the "+
				"whole password", target).
				WithRemedy("app_fill to replace the whole password")
		}
		want = held + text
	}
	if replace || held != "" {
		if err := typer.Clear(ctx, node); err != nil {
			return nil, err
		}
	}
	shown := node.Text
	if err := typer.SetText(ctx, node, want); err != nil {
		// What no class table can know, the server can: React Native's
		// buttons are plain ViewGroups, and UiAutomator2 answered typing into
		// one with the W3C code "invalid element state". Decided by the code
		// the server sent, which is kept in details, never by its wording.
		if e, ok := mobiumerr.As(err); ok && e.Details["w3c"] == "invalid element state" {
			return nil, failedCheck(mobiumerr.InvalidArgument, target, checkEditable,
				"the device says it is not a text field", "app_type types into a field, and app_tap presses anything else").
				WithRemedy("app_tap to press it; app_type for a text field").
				WithDetail("w3c", "invalid element state")
		}
		return nil, err
	}
	if node.Password {
		// The caller's own input, but echoing it puts the password into
		// every transcript and log this result reaches — which is what the
		// rule against printing a password field exists to stop.
		return Result(fmt.Sprintf("typed %d characters into %s, a password field — not echoed",
			len([]rune(text)), target), EntryView{Action: "type", Target: target}), nil
	}
	// A driver that read the field back puts on the node what it shows
	// when the app formatted the text as it arrived (CHALLENGES 324): say
	// so, or the next wait for the text as typed fails with no reason.
	if node.Text != shown && node.Text != want {
		return Result(fmt.Sprintf("typed %q into %s, which shows it as %q — the app formats it as it is typed",
			text, target, node.Text), EntryView{Action: "type", Target: target}), nil
	}
	return Result(fmt.Sprintf("typed %q into %s", text, target),
		EntryView{Action: "type", Target: target}), nil
}

// swipeDirections maps a named direction to a drag across the middle of the
// screen, expressed as fractions of its size.
//
// The gesture runs from 70% to 30% rather than edge to edge: a swipe starting
// at the very edge is a system back or notification gesture on modern Android,
// not a scroll of the app's content.
var swipeDirections = map[string][4]float64{
	"up":    {0.5, 0.7, 0.5, 0.3},
	"down":  {0.5, 0.3, 0.5, 0.7},
	"left":  {0.7, 0.5, 0.3, 0.5},
	"right": {0.3, 0.5, 0.7, 0.5},
}

func (h *Handlers) swipe(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	gest, ok := mobiumdriver.AsGesturer(s.driver)
	if !ok {
		return nil, cannot(s, mobiumdriver.CapGestures, "swipe")
	}

	duration := time.Duration(intArgOr(args, "duration_ms", 300)) * time.Millisecond

	// Explicit coordinates win over a direction.
	x1, has1 := intArg(args, "x1")
	y1, has2 := intArg(args, "y1")
	x2, has3 := intArg(args, "x2")
	y2, has4 := intArg(args, "y2")
	if has1 && has2 && has3 && has4 {
		if err := h.awaitAppIdle(ctx, s, fmt.Sprintf("(%d,%d) to (%d,%d)", x1, y1, x2, y2)); err != nil {
			return nil, err
		}
		if err := h.refuseAsleep(ctx, s); err != nil {
			return nil, err
		}
		if err := gest.Swipe(ctx, x1, y1, x2, y2, duration); err != nil {
			return nil, err
		}
		return Result(fmt.Sprintf("swiped (%d,%d) to (%d,%d) over %s", x1, y1, x2, y2, duration),
			ActionView{Action: "swipe", X: x2, Y: y2}), nil
	}

	dir := strings.ToLower(stringArg(args, "direction"))
	frac, ok := swipeDirections[dir]
	if !ok {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "app_swipe needs a direction (up, down, left, right) "+
			"or all four of x1, y1, x2, y2; got direction=%q", dir)
	}

	if target := stringArg(args, "target"); target != "" {
		return h.swipeOn(ctx, s, gest, target, dir, duration)
	}

	if err := h.awaitAppIdle(ctx, s, "a swipe "+dir); err != nil {
		return nil, err
	}
	// Swipe within the screen the device actually reports, not an assumed size.
	tree, err := s.driver.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	sx, sy, ex, ey, err := acrossScreen(ctx, s.driver, tree, frac)
	if err != nil {
		return nil, err
	}

	if err := gest.Swipe(ctx, sx, sy, ex, ey, duration); err != nil {
		return nil, err
	}
	return Result(fmt.Sprintf("swiped %s: (%d,%d) to (%d,%d)", dir, sx, sy, ex, ey),
		ActionView{Action: "swipe", Target: dir, X: ex, Y: ey}), nil
}

// acrossScreen is where a swipe by direction starts and ends: the fractions
// of the screen, or of the part of it clear of the keyboard; on a Mac, of the
// front window, since the middle of the screen may be another app's or, with
// two displays, on the other one (CHALLENGES 542).
func acrossScreen(ctx context.Context, d mobiumdriver.Driver, tree *uitree.Tree, frac [4]float64) (sx, sy, ex, ey int, err error) {
	over := uitree.Rect{X2: tree.Root.Bounds.Width(), Y2: tree.Root.Bounds.Height()}
	if !tree.FrontWindow.Empty() {
		over = tree.FrontWindow
	}
	if over.Empty() {
		return 0, 0, 0, 0, mobiumerr.New(mobiumerr.DeviceServer, "could not determine the screen size to swipe across")
	}
	area, err := clearOfKeyboard(ctx, d, over, tree)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	at := func(fx, fy float64) (int, int) {
		return over.X1 + int(float64(over.Width())*fx), area.Y1 + int(float64(area.Height())*fy)
	}
	sx, sy = at(frac[0], frac[1])
	ex, ey = at(frac[2], frac[3])
	return sx, sy, ex, ey, nil
}

// swipeFrom and swipeTo are where a swipe on an element starts and ends, as
// fractions of the element's extent along the direction it goes: from near
// the far edge, a little over a third of the way back. On NetNewsWire's
// article rows on an iPhone 17 Pro simulator that much revealed the row's
// actions, and a swipe across the whole row performed the first of them —
// starred an article — which is the app's choice, not the caller's. So the
// actions are revealed and then tapped by name.
const swipeFrom, swipeTo = 0.9, 0.5

// swipeOn swipes across target, after the checks a tap makes: it is there,
// enabled and not covered. A row's swipe actions were reachable only by
// coordinates taken from an earlier map, which the screen does not keep.
func (h *Handlers) swipeOn(ctx context.Context, s *session, gest mobiumdriver.Gesturer, target, dir string, duration time.Duration) (*ToolsCallResult, error) {
	if s.web != nil {
		return nil, mobiumerr.New(mobiumerr.Unsupported, "a swipe on an element in a WebView is not built: the "+
			"page decides what a swipe does — switch to NATIVE_APP with app_context, or give x1, y1, x2, y2")
	}
	node, aim, err := h.resolveAim(ctx, s, target)
	if err != nil {
		return nil, err
	}
	root := node
	for root.Parent != nil {
		root = root.Parent
	}
	b, err := clearOfKeyboard(ctx, s.driver, node.Bounds, &uitree.Tree{Root: root})
	if err != nil {
		return nil, err
	}
	if aim.Y < b.Y1 || aim.Y >= b.Y2 {
		aim.Y = (b.Y1 + b.Y2) / 2
	}
	along := func(lo, hi int, f float64) int { return lo + int(float64(hi-lo)*f) }
	sx, sy, ex, ey := aim.X, aim.Y, aim.X, aim.Y
	switch dir {
	case "left":
		sx, ex = along(b.X1, b.X2, swipeFrom), along(b.X1, b.X2, swipeTo)
	case "right":
		sx, ex = along(b.X2, b.X1, swipeFrom), along(b.X2, b.X1, swipeTo)
	case "up":
		sy, ey = along(b.Y1, b.Y2, swipeFrom), along(b.Y1, b.Y2, swipeTo)
	case "down":
		sy, ey = along(b.Y2, b.Y1, swipeFrom), along(b.Y2, b.Y1, swipeTo)
	}
	if err := gest.Swipe(ctx, sx, sy, ex, ey, duration); err != nil {
		return nil, err
	}
	delete(h.refs, s.dev.Serial)
	return Result(fmt.Sprintf("swiped %s %s: (%d,%d) to (%d,%d) — map again to see what it revealed", target, dir, sx, sy, ex, ey),
		ActionView{Action: "swipe", Target: target, X: ex, Y: ey}), nil
}

func (h *Handlers) longPress(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	gest, ok := mobiumdriver.AsGesturer(s.driver)
	if !ok {
		return nil, cannot(s, mobiumdriver.CapGestures, "long-press")
	}
	duration := time.Duration(intArgOr(args, "duration_ms", 800)) * time.Millisecond

	target := stringArg(args, "target")
	if target == "" {
		x, hasX := intArg(args, "x")
		y, hasY := intArg(args, "y")
		if !hasX || !hasY {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "app_long_press needs a target or both x and y")
		}
		if err := h.awaitAppIdle(ctx, s, fmt.Sprintf("(%d, %d)", x, y)); err != nil {
			return nil, err
		}
		if err := h.refuseAsleep(ctx, s); err != nil {
			return nil, err
		}
		if err := gest.LongPress(ctx, x, y, duration); err != nil {
			return nil, err
		}
		return Result(fmt.Sprintf("long-pressed (%d, %d) for %s", x, y, duration),
			ActionView{Action: "long_press", X: x, Y: y}), nil
	}

	_, aim, err := h.resolveAim(ctx, s, target)
	if err != nil {
		return nil, err
	}
	x, y := aim.X, aim.Y
	if err := gest.LongPress(ctx, x, y, duration); err != nil {
		return nil, err
	}
	note, cover := aimNote(aim)
	return Result(fmt.Sprintf("long-pressed %s at (%d, %d) for %s%s", target, x, y, duration, note),
		ActionView{Action: "long_press", Target: target, X: x, Y: y, Cover: cover}), nil
}

func boolArg(args map[string]interface{}, key string) bool {
	v, _ := args[key].(bool)
	return v
}

func intArgOr(args map[string]interface{}, key string, fallback int) int {
	if v, ok := intArg(args, key); ok {
		return v
	}
	return fallback
}
