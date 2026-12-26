package agent

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// Policy is what whoever starts Mobium allows an agent to do through it:
// nothing but read, and act only on the apps it names. It is set where
// Mobium is started — `mobium mcp --read-only --apps …`, or MOBIUM_READ_ONLY
// and MOBIUM_APPS in the environment of the daemon and the CLI — never by a
// tool call, so an agent cannot lift it. THREAT-MODEL.md, LLM06.
//
// It is enforced at dispatch, so a batch's steps are held to it one by one,
// and a refusal is not_permitted: no retry, other device or other argument
// helps, only a different policy.
type Policy struct {
	// ReadOnly refuses every call that is not a read (IsReadCall).
	ReadOnly bool
	// Apps, when not empty, are the only apps a call may name, and the only
	// apps a call that acts on the screen may act on.
	Apps []string
	// Device, when set, is the only device a call may name; a call that names
	// none goes to it. mobium mcp --device sets it.
	Device string
	// Tools, when not empty, are the only tools an agent is offered and may
	// call, in a batch's steps too. mobium mcp --tools sets it.
	Tools []string
	// MaxCalls, when above zero, is how many tool calls this Mobium makes,
	// each step of a batch counted; MaxDuration how long after it started
	// it takes them. Past either, every call is refused. CHALLENGES 491.
	MaxCalls    int
	MaxDuration time.Duration
	// AllowLinks give a link that matches one to its app, as app_open_url's
	// app would, so no other app can take it. Under an app list the app must
	// be on it.
	AllowLinks []LinkRule
	// DenyLinks are links app_open_url refuses, with or without an app list.
	DenyLinks []string
}

// LinkRule gives the links that match Pattern to App. A pattern is a whole
// link in which * stands for any run of characters, compared without case:
// "mobiumshop://*", "https://shop.example.com/app/*".
type LinkRule struct {
	Pattern string
	App     string
}

func (r LinkRule) String() string { return r.Pattern + "=" + r.App }

// PolicyEnvReadOnly and PolicyEnvApps set a Policy from the environment.
const (
	PolicyEnvReadOnly   = "MOBIUM_READ_ONLY"
	PolicyEnvApps       = "MOBIUM_APPS"
	PolicyEnvAllowLinks = "MOBIUM_ALLOW_LINKS"
	PolicyEnvDenyLinks  = "MOBIUM_DENY_LINKS"
)

// PolicyFromEnv is the policy MOBIUM_READ_ONLY (1 or true) and MOBIUM_APPS
// (comma-separated app ids) set.
func PolicyFromEnv() Policy {
	var p Policy
	switch strings.ToLower(strings.TrimSpace(os.Getenv(PolicyEnvReadOnly))) {
	case "1", "true", "yes":
		p.ReadOnly = true
	}
	p.Apps = SplitApps(os.Getenv(PolicyEnvApps))
	p.DenyLinks = strings.Fields(os.Getenv(PolicyEnvDenyLinks))
	// A rule the environment cannot parse is dropped here and refused by
	// CheckPolicyEnv where Mobium starts.
	p.AllowLinks, _ = ParseLinkRules(strings.Fields(os.Getenv(PolicyEnvAllowLinks)))
	return p
}

// CheckPolicyEnv refuses link rules in the environment that cannot be read,
// or that give links to an app MOBIUM_APPS does not allow.
func CheckPolicyEnv() error {
	if _, err := ParseLinkRules(strings.Fields(os.Getenv(PolicyEnvAllowLinks))); err != nil {
		return err
	}
	return PolicyFromEnv().CheckLinkRules()
}

// ParseLinkRules reads "pattern=app" entries. The app is after the last =,
// since a link's query may hold one and an app id never does.
func ParseLinkRules(entries []string) ([]LinkRule, error) {
	var rules []LinkRule
	for _, e := range entries {
		i := strings.LastIndex(e, "=")
		if i <= 0 || i == len(e)-1 {
			return rules, mobiumerr.New(mobiumerr.InvalidArgument, "%q is not a link rule: write pattern=app, e.g. \"mobiumshop://*=dev.mobium.shop\"", e)
		}
		rules = append(rules, LinkRule{Pattern: e[:i], App: e[i+1:]})
	}
	return rules, nil
}

// CheckLinkRules refuses rules that send links to an app the app list does
// not allow, so a mistake shows where Mobium starts rather than at the
// first link.
func (p Policy) CheckLinkRules() error {
	if len(p.Apps) == 0 {
		return nil
	}
	for _, r := range p.AllowLinks {
		if !p.allows(r.App) {
			return mobiumerr.New(mobiumerr.InvalidArgument, "the link rule %s gives links to %s, which the app list (%s) does not allow",
				r, r.App, strings.Join(p.Apps, ", "))
		}
	}
	return nil
}

// linkMatches is a link against a pattern in which * is any run of
// characters, compared without case.
func linkMatches(pattern, link string) bool {
	pattern, link = strings.ToLower(pattern), strings.ToLower(link)
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == link
	}
	if !strings.HasPrefix(link, parts[0]) {
		return false
	}
	link = link[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, part := range parts[1 : len(parts)-1] {
		i := strings.Index(link, part)
		if i < 0 {
			return false
		}
		link = link[i+len(part):]
	}
	return strings.HasSuffix(link, last) && len(link) >= len(last)
}

// deniedBy is the deny pattern url matches, or "".
func (p Policy) deniedBy(url string) string {
	for _, d := range p.DenyLinks {
		if linkMatches(d, url) {
			return d
		}
	}
	return ""
}

// linkRule is the first allow rule url matches.
func (p Policy) linkRule(url string) (LinkRule, bool) {
	for _, r := range p.AllowLinks {
		if linkMatches(r.Pattern, url) {
			return r, true
		}
	}
	return LinkRule{}, false
}

// SplitApps is a comma-separated list of app ids, trimmed, empties dropped.
func SplitApps(s string) []string {
	var apps []string
	for _, a := range strings.Split(s, ",") {
		if a = strings.TrimSpace(a); a != "" {
			apps = append(apps, a)
		}
	}
	return apps
}

// ParseTools reads a comma-separated list of tools. A name that is no tool is
// refused, so a slip shows where Mobium starts and not as a tool the agent
// lacks, and so is an empty list, which would otherwise allow every tool.
func ParseTools(s string) ([]string, error) {
	tools, known := SplitApps(s), ToolNames()
	if len(tools) == 0 {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "the tool list is empty: name at least one, e.g. app_map,app_tap, or leave --tools out to offer them all")
	}
	for _, t := range tools {
		if !slices.Contains(known, t) {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "%q is not a tool (have: %s)", t, strings.Join(known, ", "))
		}
	}
	return tools, nil
}

// offers says whether p's tool list, when it has one, holds a tool.
func (p Policy) offers(tool string) bool {
	return len(p.Tools) == 0 || slices.Contains(p.Tools, tool)
}

// permitTool refuses a tool p's list leaves out.
func (p Policy) permitTool(name string) error {
	if p.offers(name) {
		return nil
	}
	return mobiumerr.New(mobiumerr.NotPermitted, "%s is not one of the tools this Mobium offers (mobium mcp --tools)", name).
		WithRemedy("use one of the tools that are listed; only whoever starts Mobium can change the list")
}

// Merge is p with q's restrictions added: either read-only makes it
// read-only, and both app lists must allow an app, as both tool lists a tool.
func (p Policy) Merge(q Policy) Policy {
	out := Policy{ReadOnly: p.ReadOnly || q.ReadOnly, Device: p.Device,
		MaxCalls: lowest(p.MaxCalls, q.MaxCalls), MaxDuration: lowest(p.MaxDuration, q.MaxDuration),
		// Every deny list holds. A rule only picks which app takes a link,
		// and the app list still decides whether that app may.
		DenyLinks:  append(slices.Clone(p.DenyLinks), q.DenyLinks...),
		AllowLinks: append(slices.Clone(p.AllowLinks), q.AllowLinks...)}
	if q.Device != "" {
		if out.Device != "" && out.Device != q.Device {
			// Two different devices allow neither.
			out.Device = "\x00none"
		} else {
			out.Device = q.Device
		}
	}
	switch {
	case len(p.Tools) == 0:
		out.Tools = q.Tools
	case len(q.Tools) == 0:
		out.Tools = p.Tools
	default:
		for _, t := range p.Tools {
			if q.offers(t) {
				out.Tools = append(out.Tools, t)
			}
		}
		if len(out.Tools) == 0 {
			out.Tools = []string{"\x00none"}
		}
	}
	switch {
	case len(p.Apps) == 0:
		out.Apps = q.Apps
	case len(q.Apps) == 0:
		out.Apps = p.Apps
	default:
		for _, a := range p.Apps {
			if q.allows(a) {
				out.Apps = append(out.Apps, a)
			}
		}
		if len(out.Apps) == 0 {
			// Two lists with nothing in common allow nothing, not everything.
			out.Apps = []string{"\x00none"}
		}
	}
	return out
}

// lowest is the smaller of two limits, where zero is none.
func lowest[T int | time.Duration](a, b T) T {
	if a == 0 || (b != 0 && b < a) {
		return b
	}
	return a
}

// spend counts a call against the policy's budget, or refuses it once the
// budget is used. A batch is not counted: each of its steps is.
func (h *Handlers) spend(name string) error {
	p := h.policy
	if p.MaxDuration > 0 && time.Since(h.started) >= p.MaxDuration {
		return mobiumerr.New(mobiumerr.NotPermitted, "this Mobium may take calls for %s after it starts (mobium mcp --max-duration), and that time is up",
			p.MaxDuration).
			WithRemedy("stop here and report what was done; only whoever starts Mobium can allow more time")
	}
	if name == "app_batch" || p.MaxCalls == 0 {
		return nil
	}
	if h.calls >= p.MaxCalls {
		return mobiumerr.New(mobiumerr.NotPermitted, "this Mobium may make %d calls (mobium mcp --max-calls), and they are used",
			p.MaxCalls).
			WithRemedy("stop here and report what was done; only whoever starts Mobium can allow more calls")
	}
	h.calls++
	return nil
}

// Active says whether p restricts anything.
func (p Policy) Active() bool {
	return p.ReadOnly || len(p.Apps) > 0 || p.Device != "" || len(p.Tools) > 0 || len(p.AllowLinks) > 0 || len(p.DenyLinks) > 0
}

func (p Policy) allows(app string) bool {
	return slices.ContainsFunc(p.Apps, func(a string) bool { return sameApp(a, app) })
}

// sameApp compares app ids. A Windows program's name is the same one in any
// capitals: notepad.exe is Notepad.exe.
func sameApp(a, b string) bool {
	return a == b || strings.HasSuffix(strings.ToLower(a), ".exe") && strings.EqualFold(a, b)
}

// systemUI are the apps that draw over the app in front without being a
// different app the agent chose to act in: a permission prompt, the
// notification shade, the home screen's dialogs. An action on one of them
// is an action on the allowed app's behalf.
var systemUI = map[string]bool{
	"com.android.systemui":                    true,
	"com.android.permissioncontroller":        true,
	"com.google.android.permissioncontroller": true,
	"android":                             true,
	"com.apple.springboard":               true,
	"com.android.packageinstaller":        true,
	"com.google.android.packageinstaller": true,
}

// screenActions act on whatever is on the screen rather than on an app they
// name: under an app list, the app in front must be one of them.
var screenActions = map[string]bool{
	"app_tap": true, "app_type": true, "app_fill": true, "app_swipe": true, "app_long_press": true,
	"app_drag": true, "app_hover": true, "app_scroll_to": true, "app_set": true, "app_zoom": true, "app_rotate": true,
	"app_press_tap": true, "app_press_drag": true, "app_eval": true, "app_cookies": true, "app_storage": true,
	"app_hook": true, "app_keyboard": true, "app_alert": true, "app_dialogs": true, "app_clipboard": true,
}

// permit refuses a call the policy does not allow. foreground answers the app
// in front of the call's device, and is asked only when an app list must be
// held against an action on the screen. opens answers the app a link would
// open in, "" when that is not known before it opens; nil knows none.
func (p Policy) permit(name string, args map[string]interface{}, foreground func() (string, error),
	opens func(url string) (string, error)) error {
	if !p.Active() {
		return nil
	}
	if err := p.permitTool(name); err != nil {
		return err
	}
	if named, _ := args["device"].(string); p.Device != "" && named != "" && named != p.Device {
		return mobiumerr.New(mobiumerr.NotPermitted, "%s names %s, and this Mobium may use only %s",
			name, named, p.Device).
			WithRemedy("leave device out: every call goes to " + p.Device + "; the device is set where Mobium is started (mobium mcp --device)")
	}
	if name == "app_batch" {
		return nil
	}
	reads := IsReadCall(name, args)
	if p.ReadOnly && !reads {
		return mobiumerr.New(mobiumerr.NotPermitted, "%s acts, and this Mobium allows only reading (%s, or mobium mcp --read-only)",
			name, PolicyEnvReadOnly).
			WithRemedy("read the screen with app_map, app_text or app_screenshot; acting needs Mobium started without the read-only setting, which only whoever starts it can change")
	}
	if name == "app_open_url" {
		url, _ := args["url"].(string)
		if d := p.deniedBy(url); d != "" {
			return mobiumerr.New(mobiumerr.NotPermitted, "%s is on this Mobium's deny list (%s)", url, d).
				WithRemedy("only whoever starts Mobium can change the deny list (" + PolicyEnvDenyLinks + ", or mobium mcp --deny-link)")
		}
	}
	if len(p.Apps) == 0 || reads {
		return nil
	}
	if name == "app_install" {
		return mobiumerr.New(mobiumerr.NotPermitted, "app_install is not allowed while Mobium is limited to %s: the package an app file holds is not known until it is installed",
			strings.Join(p.Apps, ", ")).
			WithRemedy("install the app before starting Mobium with an app list, or add it to " + PolicyEnvApps)
	}
	if name == "app_open_url" {
		// A link given to a named app goes nowhere else.
		if app, _ := args["app"].(string); app != "" {
			if !p.allows(app) {
				return mobiumerr.New(mobiumerr.NotPermitted, "app_open_url names %s, and this Mobium may act only on %s",
					app, strings.Join(p.Apps, ", ")).
					WithRemedy("give the link to one of the allowed apps with app")
			}
			return nil
		}
		url, _ := args["url"].(string)
		if r, ok := p.linkRule(url); ok {
			if !p.allows(r.App) {
				return mobiumerr.New(mobiumerr.NotPermitted, "the link rule %s gives %s to %s, and this Mobium may act only on %s",
					r, url, r.App, strings.Join(p.Apps, ", ")).
					WithRemedy("only whoever starts Mobium can change the link rules or the app list")
			}
			return nil
		}
		// A link names no app: the device picks one (CHALLENGES 434, 493).
		app := ""
		if opens != nil && url != "" {
			var err error
			if app, err = opens(url); err != nil {
				return err
			}
		}
		if app == "" {
			return mobiumerr.New(mobiumerr.NotPermitted, "app_open_url cannot tell which app %s would open in before it opens, and this Mobium may act only on %s",
				url, strings.Join(p.Apps, ", ")).
				WithRemedy("give the link to an allowed app with app, which opens it there and nowhere else")
		}
		if !p.allows(app) {
			return mobiumerr.New(mobiumerr.NotPermitted, "%s would open in %s, and this Mobium may act only on %s",
				url, app, strings.Join(p.Apps, ", ")).
				WithRemedy("give the link to an allowed app with app, or open a link an allowed app handles")
		}
		return nil
	}
	if app, ok := args["app"].(string); ok && app != "" {
		if !p.allows(app) {
			return mobiumerr.New(mobiumerr.NotPermitted, "%s names %s, and this Mobium may act only on %s",
				name, app, strings.Join(p.Apps, ", ")).
				WithRemedy("work in one of the allowed apps; the list is set where Mobium is started (" + PolicyEnvApps + ", or mobium mcp --apps)")
		}
		return nil
	}
	if !screenActions[name] {
		return nil
	}
	front, err := foreground()
	if err != nil {
		return err
	}
	if front == "" || p.allows(front) || systemUI[front] {
		return nil
	}
	return mobiumerr.New(mobiumerr.NotPermitted, "%s would act on %s, the app in front, and this Mobium may act only on %s",
		name, front, strings.Join(p.Apps, ", ")).
		WithRemedy("bring an allowed app to the front with app_launch, then act")
}

// PolicyMeta is p as the _meta value MetaPolicy carries, or nil when p
// restricts nothing.
func PolicyMeta(p Policy) map[string]interface{} {
	if !p.Active() {
		return nil
	}
	apps := make([]interface{}, len(p.Apps))
	for i, a := range p.Apps {
		apps[i] = a
	}
	out := map[string]interface{}{"read_only": p.ReadOnly, "apps": apps}
	if len(p.AllowLinks) > 0 {
		rules := make([]interface{}, len(p.AllowLinks))
		for i, r := range p.AllowLinks {
			rules[i] = r.String()
		}
		out["allow_links"] = rules
	}
	if len(p.DenyLinks) > 0 {
		deny := make([]interface{}, len(p.DenyLinks))
		for i, d := range p.DenyLinks {
			deny[i] = d
		}
		out["deny_links"] = deny
	}
	return out
}

// policyOfMeta reads MetaPolicy back.
func policyOfMeta(meta map[string]interface{}) Policy {
	m, _ := meta[MetaPolicy].(map[string]interface{})
	var p Policy
	p.ReadOnly, _ = m["read_only"].(bool)
	p.Apps = stringsOf(m["apps"])
	p.DenyLinks = stringsOf(m["deny_links"])
	p.AllowLinks, _ = ParseLinkRules(stringsOf(m["allow_links"]))
	return p
}

func stringsOf(v interface{}) []string {
	list, _ := v.([]interface{})
	var out []string
	for _, a := range list {
		if s, ok := a.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// permitCall holds a call to the handlers' policy, narrowed by the call's own
// (MetaPolicy), reading the app in front through the call's session only when
// it has to.
func (h *Handlers) permitCall(ctx context.Context, name string, args map[string]interface{}) error {
	return h.policy.Merge(h.callPolicy).permit(name, args, func() (string, error) {
		s, err := h.sessionFor(ctx, args)
		if err != nil {
			return "", err
		}
		tree, err := s.driver.Snapshot(ctx)
		if err != nil {
			return "", err
		}
		return tree.Package(), nil
	}, func(url string) (string, error) {
		s, err := h.sessionFor(ctx, args)
		if err != nil {
			return "", err
		}
		return h.linkHandler(ctx, s, url)
	})
}

// linkResolver is a driver that can name the app a link opens in before it
// opens: WebDriverAgent on a simulator, from the apps' declared schemes.
type linkResolver interface {
	LinkHandler(ctx context.Context, url string) (string, error)
}

// deviceLinkHandler names the app a link would open in, before it opens:
// Android resolves the intent; a simulator reads the schemes its apps
// declare. "" when the device cannot say, as a real iPhone cannot.
func deviceLinkHandler(ctx context.Context, s *session, url string) (string, error) {
	if s.backend != BackendUIA2 && s.backend != BackendDump {
		if r, ok := s.driver.(linkResolver); ok {
			return r.LinkHandler(ctx, url)
		}
		return "", nil
	}
	adb, _, err := device.Select(ctx, s.dev.Serial)
	if err != nil {
		return "", err
	}
	return adb.LinkHandler(ctx, url)
}

// SetPolicy holds every later call to p, added to whatever the handlers
// already enforce: a policy only ever narrows.
func (h *Handlers) SetPolicy(p Policy) {
	h.mu.Lock()
	defer h.mu.Unlock()
	merged := h.policy.Merge(p)
	h.policy = merged
	h.limits.Store(&merged)
}

// Policy is what the handlers enforce.
func (h *Handlers) Policy() Policy {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.policy
}
