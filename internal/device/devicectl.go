package device

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"io"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// A real iPhone is reached through `xcrun devicectl`, Xcode's CoreDevice
// command line, the way a simulator is reached through `simctl`. The two cover
// different ground: devicectl has no screenshot, no privacy database, no
// appearance switch, no pasteboard and no simulated location, and the driver
// declines those on a phone rather than approximating them.
//
// The transport turned out to be the easy part. CoreDevice keeps a tunnel open
// to a paired, connected phone and gives it an IPv6 address — `tunnelIPAddress`
// in `devicectl list devices` — and WebDriverAgent's port is plain HTTP over
// it. No usbmux protocol, no port forwarder. Measured on an iPhone 15 Plus on
// iOS 26.6.2 over USB, where devicectl reports the transport as `wired`.

// Phone is one real iOS device as CoreDevice reports it.
type Phone struct {
	// UDID is the hardware identifier — what xcodebuild's -destination and
	// Finder call the device, and what Mobium uses as its serial.
	UDID string `json:"udid"`
	// Identifier is CoreDevice's own UUID for the pairing.
	Identifier string `json:"identifier"`
	Name       string `json:"name"`
	Model      string `json:"model"`
	OSVersion  string `json:"osVersion"`
	// Transport is `wired` or `localNetwork` while the phone is reachable,
	// and empty when it is only remembered from an earlier pairing.
	Transport     string `json:"transport"`
	TunnelIP      string `json:"tunnelIP"`
	Paired        bool   `json:"paired"`
	DeveloperMode bool   `json:"developerMode"`
	// unsettled is a phone listed before CoreDevice connected to it: Xcode
	// 27 lists one with no reality, model name, Developer Mode or tunnel,
	// so nothing about it can be judged yet (CHALLENGES 342).
	unsettled bool
	// devModeStatus is devicectl's word for Developer Mode, "" when it
	// gave none. Only a word other than "enabled" says it is off
	// (CHALLENGES 477).
	devModeStatus string
}

// Connected reports whether the phone can be driven right now. A phone
// devicectl remembers but cannot reach is listed with no transport; one it
// has not connected to yet, with too little to say.
func (p Phone) Connected() bool { return p.Paired && p.Transport != "" && !p.unsettled }

// Label is how a message names the phone: its model, "iPhone 15 Plus".
// Never its name, which is its owner's — "Lana's iPhone" — and a message
// ends up in logs, CI output and test reports (CHALLENGES 161, 175). Only
// the devices listing, read by the person at the machine, shows the name.
func (p Phone) Label() string {
	if p.Model != "" {
		return p.Model
	}
	return "the iPhone"
}

// Devicectl is a located xcrun, pinned to one phone.
type Devicectl struct {
	Path string
	// Phone is the device as it was when it was selected. TunnelIP can
	// change on reconnect; Refresh reads it again.
	Phone Phone

	hasMu sync.Mutex
	has   map[string]bool
}

// Supports reports whether this Xcode's devicectl has `devicectl device
// <sub...>`, asked once per Devicectl. An unknown subcommand is not an error:
// Xcode 27.1's devicectl printed the nearest parent's help for one and exited
// 0, so the answer is whether the help's USAGE line names the command.
func (d *Devicectl) Supports(ctx context.Context, sub ...string) bool {
	key := strings.Join(sub, " ")
	d.hasMu.Lock()
	defer d.hasMu.Unlock()
	if v, ok := d.has[key]; ok {
		return v
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := append(append([]string{"devicectl", "device"}, sub...), "--help")
	out, _ := exec.CommandContext(ctx, d.Path, args...).Output()
	v := helpNames(out, "devicectl device "+key)
	if ctx.Err() == nil {
		if d.has == nil {
			d.has = map[string]bool{}
		}
		d.has[key] = v
	}
	return v
}

// helpNames reports whether a help text's USAGE line is cmd's own.
func helpNames(help []byte, cmd string) bool {
	for _, line := range strings.Split(string(help), "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "USAGE: "+cmd)
		if ok && (rest == "" || rest[0] == ' ') {
			return true
		}
	}
	return false
}

// NeedsNewer refuses, on a phone, what only Xcode 27.1's devicectl does.
func (d *Devicectl) NeedsNewer(what string, sub ...string) error {
	return mobiumerr.New(mobiumerr.Unsupported, "a real iPhone can %s only through Xcode 27.1's devicectl, and "+
		"the one here has no `devicectl device %s`", what, strings.Join(sub, " ")).
		WithRemedy("install Xcode 27.1 or later, select it with `sudo xcode-select -s /Applications/Xcode.app`, " +
			"and run `mobium daemon stop` so the next session asks again — or use a simulator")
}

// FindDevicectl checks that xcrun can run devicectl. It ships with Xcode 15
// and later, so this fails on an older Xcode and under the Command Line Tools.
func FindDevicectl() (string, error) {
	xcrun, err := FindSimctl()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, xcrun, "devicectl", "--version").Run(); err != nil {
		return "", mobiumerr.New(mobiumerr.ToolchainMissing, "`xcrun devicectl` is unavailable — real iPhones need "+
			"Xcode 15 or later")
	}
	return xcrun, nil
}

// devicectlResult is the envelope every `--json-output -` answer arrives in.
type devicectlResult struct {
	Info struct {
		Outcome string `json:"outcome"`
	} `json:"info"`
	Error *struct {
		Code     int    `json:"code"`
		Domain   string `json:"domain"`
		UserInfo map[string]struct {
			String string `json:"string"`
		} `json:"userInfo"`
	} `json:"error"`
	Result json.RawMessage `json:"result"`
}

// message picks the most readable description out of an NSError-shaped error.
func (r *devicectlResult) message() string {
	if r.Error == nil {
		return ""
	}
	for _, k := range []string{"NSLocalizedDescription", "NSLocalizedFailureReason"} {
		if v, ok := r.Error.UserInfo[k]; ok && v.String != "" {
			return v.String
		}
	}
	return fmt.Sprintf("%s error %d", r.Error.Domain, r.Error.Code)
}

// runDevicectl executes `xcrun devicectl <args> --json-output -` and returns
// the `result` object.
//
// The outcome is read from the JSON rather than trusted from the exit code:
// with `--json-output -` stdout carries only the JSON, the human table goes to
// stderr, and `info.outcome` is the verdict. A launch of an unknown bundle id
// exits 1 with an error object; an uninstall of one exits 0 and says
// "success", which is why UninstallApp checks the app is there first.
func runDevicectl(ctx context.Context, xcrun string, args ...string) (json.RawMessage, error) {
	res, _, err := execDevicectl(ctx, xcrun, nil, false, args...)
	return res, err
}

// execDevicectl is runDevicectl with in on standard input and, with data, the
// JSON written to a file so standard output is the command's own: `device
// pasteboard paste` writes the pasteboard there and refuses `--json-output -`.
func execDevicectl(ctx context.Context, xcrun string, in io.Reader, data bool, args ...string) (json.RawMessage, []byte, error) {
	limit := commandTimeout(args)
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	jsonOut := "-"
	if data {
		f, err := os.CreateTemp("", "mobium-devicectl-*.json")
		if err != nil {
			return nil, nil, mobiumerr.New(mobiumerr.Internal, "a file for devicectl's answer: %w", err)
		}
		f.Close()
		defer os.Remove(f.Name())
		jsonOut = f.Name()
	}
	full := append([]string{"devicectl"}, args...)
	full = append(full, "--json-output", jsonOut)
	cmd := exec.CommandContext(ctx, xcrun, full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin = in
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	what := devicectlWhat(args)
	if ctx.Err() == context.DeadlineExceeded {
		// devicectl waits without a word while the phone asks for its
		// passcode on its own screen (CHALLENGES 474).
		return nil, nil, mobiumerr.New(mobiumerr.Timeout, "%s timed out after %s", what, limit).
			WithRemedy("look at the iPhone: it may be locked, or asking for its passcode for this Mac — " +
				"unlock it or enter the passcode, then try again")
	}
	answer := stdout.Bytes()
	if data {
		answer, _ = os.ReadFile(jsonOut)
	}
	var res devicectlResult
	if err := json.Unmarshal(answer, &res); err != nil {
		if runErr != nil {
			return nil, nil, fmt.Errorf("%s: %w: %s", what, runErr, lastLine(strings.TrimSpace(stderr.String())))
		}
		return nil, nil, fmt.Errorf("%s: unreadable output: %w", what, err)
	}
	if res.Info.Outcome != "success" || runErr != nil {
		msg := res.message()
		if msg == "" {
			msg = lastLine(strings.TrimSpace(stderr.String()))
		}
		e := mobiumerr.New(mobiumerr.DeviceServer, "%s: %s", what, msg)
		// The domain and code are kept, as a device server's W3C code is,
		// so a caller decides by them and never by the wording.
		if res.Error != nil {
			e = e.WithDetail("devicectl_domain", res.Error.Domain).WithDetail("devicectl_code", res.Error.Code)
		}
		return nil, nil, e
	}
	if !data {
		return res.Result, nil, nil
	}
	return res.Result, stdout.Bytes(), nil
}

// devicectlDevices mirrors the part of `devicectl list devices` read here.
// Xcode 27 marks hardwareProperties, deviceProperties and
// connectionProperties deprecated, to be removed, in favor of one
// `properties` dictionary; each field is read from the old place and, when
// that is empty, from the new.
type devicectlDevices struct {
	Devices []struct {
		Properties struct {
			Connection struct {
				PairingState  string `json:"pairingState"`
				TransportType string `json:"transportType"`
				TunnelIPAddr  string `json:"tunnelIPAddressString"`
			} `json:"connection"`
			Hardware struct {
				UDID        string `json:"udid"`
				Platform    string `json:"platform"`
				Reality     string `json:"reality"`
				MarketingNm string `json:"marketingName"`
				ProductType string `json:"productType"`
			} `json:"hardware"`
			Software struct {
				OSVersionNumber struct {
					String string `json:"stringValue"`
				} `json:"osVersionNumber"`
			} `json:"software"`
			State struct {
				Name                string          `json:"name"`
				DeveloperModeStatus json.RawMessage `json:"developerModeStatus"`
			} `json:"state"`
		} `json:"properties"`
		Identifier           string `json:"identifier"`
		ConnectionProperties struct {
			PairingState  string `json:"pairingState"`
			TransportType string `json:"transportType"`
			TunnelIPAddr  string `json:"tunnelIPAddress"`
		} `json:"connectionProperties"`
		DeviceProperties struct {
			Name                string `json:"name"`
			OSVersionNumber     string `json:"osVersionNumber"`
			DeveloperModeStatus string `json:"developerModeStatus"`
		} `json:"deviceProperties"`
		HardwareProperties struct {
			UDID        string `json:"udid"`
			Platform    string `json:"platform"`
			Reality     string `json:"reality"`
			MarketingNm string `json:"marketingName"`
			ProductType string `json:"productType"`
		} `json:"hardwareProperties"`
	} `json:"devices"`
}

// Phones lists real iOS devices CoreDevice knows, connected ones first.
func Phones(ctx context.Context) ([]Phone, error) {
	xcrun, err := FindDevicectl()
	if err != nil {
		return nil, err
	}
	raw, err := runDevicectl(ctx, xcrun, "list", "devices")
	if err != nil {
		return nil, err
	}
	phones, err := parsePhones(raw)
	if err != nil {
		return nil, err
	}
	// A phone CoreDevice has not connected to yet is asked for once, which
	// connects it, as WakeTunnel does, and the list is read again: after
	// Xcode 27.1 was installed the iPhone was listed with no reality and
	// Mobium said no such device, with it paired and on its cable. One that
	// still cannot be reached stays unsettled, and is not connected.
	woke := false
	for _, p := range phones {
		if p.unsettled {
			_, _ = runDevicectl(ctx, xcrun, "device", "info", "details", "--device", p.UDID)
			woke = true
		}
	}
	if !woke {
		return phones, nil
	}
	if raw, err = runDevicectl(ctx, xcrun, "list", "devices"); err != nil {
		return nil, err
	}
	return parsePhones(raw)
}

// statusWord reads a status the new layout gives as an object keyed by it,
// {"enabled": {"mode": 1}} on an iPhone 15 Plus with Xcode 27.1, or as a
// word. Anything else is "".
func statusWord(raw json.RawMessage) string {
	var word string
	if json.Unmarshal(raw, &word) == nil {
		return word
	}
	var keyed map[string]json.RawMessage
	if json.Unmarshal(raw, &keyed) != nil || len(keyed) != 1 {
		return ""
	}
	for k := range keyed {
		return k
	}
	return ""
}

// or is a, or b when a is empty.
func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func parsePhones(raw json.RawMessage) ([]Phone, error) {
	var list devicectlDevices
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "parse devicectl device list: %w", err)
	}
	var out []Phone
	for _, d := range list.Devices {
		hw, nw := d.HardwareProperties, d.Properties.Hardware
		cp, nc := d.ConnectionProperties, d.Properties.Connection
		platform, reality := or(hw.Platform, nw.Platform), or(hw.Reality, nw.Reality)
		// devicectl also lists watches, Vision Pros and paired Macs, and
		// since Xcode 27 simulators too. Only a physical iPhone or iPad is
		// something WebDriverAgent runs on — and one CoreDevice has not
		// connected to yet says nothing of its reality at all.
		if platform != "iOS" || reality != "physical" && reality != "" {
			continue
		}
		devMode := or(d.DeviceProperties.DeveloperModeStatus, statusWord(d.Properties.State.DeveloperModeStatus))
		out = append(out, Phone{
			UDID:          or(hw.UDID, nw.UDID),
			Identifier:    d.Identifier,
			Name:          or(d.DeviceProperties.Name, d.Properties.State.Name),
			Model:         or(or(hw.MarketingNm, nw.MarketingNm), or(hw.ProductType, nw.ProductType)),
			OSVersion:     or(d.DeviceProperties.OSVersionNumber, d.Properties.Software.OSVersionNumber.String),
			Transport:     or(cp.TransportType, nc.TransportType),
			TunnelIP:      or(cp.TunnelIPAddr, nc.TunnelIPAddr),
			Paired:        or(cp.PairingState, nc.PairingState) == "paired",
			DeveloperMode: devMode == "enabled",
			devModeStatus: devMode,
			unsettled:     reality == "",
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Connected() != out[j].Connected() {
			return out[i].Connected()
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Matches reports whether ref names this phone, by UDID, CoreDevice
// identifier or name.
func (p Phone) Matches(ref string) bool {
	return ref == p.UDID || strings.EqualFold(ref, p.Identifier) || strings.EqualFold(ref, p.Name)
}

// NewDevicectl pins the toolchain to one phone.
func NewDevicectl(p Phone) (*Devicectl, error) {
	xcrun, err := FindDevicectl()
	if err != nil {
		return nil, err
	}
	return &Devicectl{Path: xcrun, Phone: p}, nil
}

// Usable explains why a connected phone cannot be driven, or returns nil.
// Each of these fails later with an error naming something else entirely, so
// they are checked up front.
func (p Phone) Usable() error {
	if !p.Paired {
		return mobiumerr.New(mobiumerr.DeviceNotReady, "%s is not paired with this Mac — unlock it, tap Trust This "+
			"Computer, and enter the passcode", p.Label())
	}
	if !p.Connected() {
		return mobiumerr.New(mobiumerr.DeviceNotReady, "%s is paired but not reachable — connect it with a cable "+
			"and unlock it", p.Label())
	}
	if !p.DeveloperMode && p.devModeStatus != "" {
		return mobiumerr.New(mobiumerr.DeviceNotReady, "Developer Mode is off on %s — open Xcode's Devices and "+
			"Simulators window once with the phone connected, then turn it on in "+
			"Settings > Privacy & Security > Developer Mode (the phone restarts)", p.Label())
	}
	return nil
}

func (d *Devicectl) run(ctx context.Context, args ...string) (json.RawMessage, error) {
	return runDevicectl(ctx, d.Path, args...)
}

// Refresh re-reads the phone's state, chiefly its tunnel address, which is
// assigned per connection and can be empty until something asks for it.
func (d *Devicectl) Refresh(ctx context.Context) (Phone, error) {
	phones, err := Phones(ctx)
	if err != nil {
		return d.Phone, err
	}
	for _, p := range phones {
		if p.UDID == d.Phone.UDID {
			d.Phone = p
			return p, nil
		}
	}
	return d.Phone, mobiumerr.New(mobiumerr.NoDevice, "%s is no longer listed by devicectl", d.Phone.Label())
}

// WakeTunnel brings up the CoreDevice tunnel to the phone and returns the
// phone's address on it.
//
// The tunnel exists only while something is asking for the device, and each
// connection gets a new address: measured on the iPhone 15 Plus, it came up
// for `devicectl device info details`, dropped after about 20 seconds idle,
// and came back on a different address. So the address is read just before
// it is needed, and never kept past the connection that gave it.
func (d *Devicectl) WakeTunnel(ctx context.Context) (string, error) {
	if _, err := d.run(ctx, "device", "info", "details", "--device", d.Phone.UDID); err != nil {
		return "", err
	}
	p, err := d.Refresh(ctx)
	if err != nil {
		return "", err
	}
	if p.TunnelIP == "" {
		return "", mobiumerr.New(mobiumerr.DeviceNotReady, "the CoreDevice tunnel to %s did not come up", p.Label()).
			WithRemedy("connect the iPhone by cable, unlocked and trusting this Mac, and run the command again")
	}
	return p.TunnelIP, nil
}

// LaunchApp starts or activates an app. Like `simctl launch`, it returns when
// the launch is dispatched, not when the app is on screen — measured: Calendar
// was reported launched in 0.2s while Settings was still in the foreground.
func (d *Devicectl) LaunchApp(ctx context.Context, bundleID string) error {
	_, err := d.run(ctx, "device", "process", "launch", "--device", d.Phone.UDID, bundleID)
	return err
}

// InstallApp installs a signed .app bundle. An app built for the simulator,
// or signed for a different device, is refused by the phone.
func (d *Devicectl) InstallApp(ctx context.Context, path string) error {
	_, err := d.run(ctx, "device", "install", "app", "--device", d.Phone.UDID, path)
	return err
}

// UninstallApp removes an app.
//
// devicectl reports success, exit 0 and `"outcome": "success"`, for a bundle
// id that is not installed, so that is checked first: the caller confirms the
// app is gone afterwards, which a missing app passes trivially, and Mobium said
// "uninstalled com.example.not.installed" until it did.
func (d *Devicectl) UninstallApp(ctx context.Context, bundleID string) error {
	apps, err := d.ListApps(ctx, true)
	if err != nil {
		return err
	}
	installed := false
	for _, a := range apps {
		if a.ID == bundleID {
			installed = true
			break
		}
	}
	if !installed {
		return mobiumerr.New(mobiumerr.InvalidArgument, "%s is not installed on %s — `mobium apps --system` lists what is",
			bundleID, d.Phone.Label())
	}
	_, err = d.run(ctx, "device", "uninstall", "app", "--device", d.Phone.UDID, bundleID)
	return err
}

// devicectlApps mirrors `devicectl device info apps`.
type devicectlApps struct {
	Apps []struct {
		BundleIdentifier string `json:"bundleIdentifier"`
		Name             string `json:"name"`
		Version          string `json:"version"`
		DefaultApp       bool   `json:"defaultApp"`
		Hidden           bool   `json:"hidden"`
	} `json:"apps"`
}

// ListApps reports installed apps: without includeSystem, the user's — App
// Store apps and anything a developer installed — and with it, Apple's too,
// marked as system.
//
// Always fetched with --include-all-apps and filtered here. devicectl's
// default listing, and --include-removable-apps with it, returned only the 6
// developer-built apps on a phone holding 16 App Store apps; only
// --include-default-apps or --include-all-apps included those, alongside 69
// of Apple's. Measured on an iPhone 15 Plus, iOS 26.6.2.
func (d *Devicectl) ListApps(ctx context.Context, includeSystem bool) ([]InstalledApp, error) {
	raw, err := d.allApps(ctx)
	if err != nil {
		return nil, err
	}
	return parsePhoneApps(raw, includeSystem)
}

// allApps is devicectl's list of every app on the phone, Apple's included.
// Such a list is never empty, so an empty one, which devicectl has given with
// "success", is a list it could not read and not a phone without apps
// (CHALLENGES 538). The phone's own installation service is asked then (568).
func (d *Devicectl) allApps(ctx context.Context) (json.RawMessage, error) {
	raw, err := d.run(ctx, "device", "info", "apps", "--device", d.Phone.UDID, "--include-all-apps")
	if err != nil {
		return nil, err
	}
	var list devicectlApps
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse devicectl app list: %w", err)
	}
	if len(list.Apps) == 0 {
		if apps, err := lockdownApps(ctx, d.Phone.UDID); err == nil && len(apps) > 0 {
			return json.Marshal(map[string]any{"apps": apps})
		}
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "could not read the apps on %s: devicectl reported success and listed none, not even Apple's own",
			d.Phone.Label()).
			WithRemedy("this says nothing about which apps are installed; `xcrun devicectl device info apps --include-all-apps --device <udid>` " +
				"shows devicectl's own answer, and another version of Xcode may give the list")
	}
	return raw, nil
}

// lockdownApps is a variable so a test can answer for the phone.
var lockdownApps = func(ctx context.Context, udid string) ([]map[string]any, error) {
	conn, err := LockdownService(ctx, udid, "com.apple.mobile.installation_proxy")
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	m, err := lockdownCall(conn, map[string]any{"Command": "Lookup", "ClientOptions": map[string]any{
		"ApplicationType": "Any",
		"ReturnAttributes": []any{"CFBundleIdentifier", "CFBundleDisplayName", "CFBundleName",
			"CFBundleShortVersionString", "ApplicationType", "SBAppTags", "Path"},
	}})
	if err != nil {
		return nil, err
	}
	return lookupApps(m), nil
}

// lookupApps puts the installation service's answer in devicectl's words.
func lookupApps(reply map[string]any) []map[string]any {
	found, _ := reply["LookupResult"].(map[string]any)
	var apps []map[string]any
	for id, v := range found {
		a, _ := v.(map[string]any)
		text := func(k string) string { s, _ := a[k].(string); return s }
		name := text("CFBundleDisplayName")
		if name == "" {
			name = text("CFBundleName")
		}
		tags, _ := a["SBAppTags"].([]any)
		apps = append(apps, map[string]any{
			"bundleIdentifier": id, "name": name, "version": text("CFBundleShortVersionString"),
			"defaultApp": text("ApplicationType") != "User", "hidden": slices.Contains(tags, any("hidden")),
			"url": "file://" + text("Path"),
		})
	}
	return apps
}

func parsePhoneApps(raw json.RawMessage, includeSystem bool) ([]InstalledApp, error) {
	var list devicectlApps
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse devicectl app list: %w", err)
	}
	var out []InstalledApp
	for _, a := range list.Apps {
		if a.Hidden {
			continue
		}
		if a.DefaultApp && !includeSystem {
			continue
		}
		out = append(out, InstalledApp{
			ID: a.BundleIdentifier, Name: a.Name, Version: a.Version, System: a.DefaultApp,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// devicectlWhat names a devicectl call in an error, without the device's
// UDID, which identifies the phone (CHALLENGES 474).
func devicectlWhat(args []string) string {
	out := []string{"devicectl"}
	for i := 0; i < len(args); i++ {
		out = append(out, args[i])
		if args[i] == "--device" && i+1 < len(args) {
			out = append(out, "<the iPhone>")
			i++
		}
	}
	return strings.Join(out, " ")
}
