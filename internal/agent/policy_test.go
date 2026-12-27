package agent

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

func front(app string) func() (string, error) { return func() (string, error) { return app, nil } }

func noFront(t *testing.T) func() (string, error) {
	return func() (string, error) {
		t.Helper()
		t.Error("the app in front was asked for when the call could be decided without it")
		return "", errors.New("asked")
	}
}

func TestReadOnlyRefusesWhatActsAndAllowsWhatReads(t *testing.T) {
	p := Policy{ReadOnly: true}
	for _, c := range []struct {
		name string
		args map[string]interface{}
		ok   bool
	}{
		{"app_map", nil, true},
		{"app_text", nil, true},
		{"app_alert", map[string]interface{}{}, true}, // reports the dialog
		{"app_alert", map[string]interface{}{"action": "accept"}, false},
		{"app_tap", map[string]interface{}{"target": "@e1"}, false},
		{"app_uninstall", map[string]interface{}{"app": "x"}, false},
		{"app_batch", map[string]interface{}{}, true}, // its steps are held one by one
	} {
		err := p.permit(c.name, c.args, noFront(t), nil)
		if c.ok != (err == nil) {
			t.Errorf("%s %v: %v", c.name, c.args, err)
		}
		if err != nil && mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
			t.Errorf("%s refused as %s, want not_permitted", c.name, mobiumerr.CodeOf(err))
		}
	}
}

func TestAnAppListHoldsWhatACallNamesAndWhatIsInFront(t *testing.T) {
	p := Policy{Apps: []string{"dev.mobium.shop"}}
	if err := p.permit("app_launch", map[string]interface{}{"app": "dev.mobium.shop"}, noFront(t), nil); err != nil {
		t.Errorf("launching the allowed app: %v", err)
	}
	if err := p.permit("app_clear_data", map[string]interface{}{"app": "com.android.chrome"}, noFront(t), nil); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("clearing another app's data: %v", err)
	}
	if err := p.permit("app_install", map[string]interface{}{"path": "x.apk"}, noFront(t), nil); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("installing under an app list: %v", err)
	}
	if err := p.permit("app_tap", map[string]interface{}{"target": "@e1"}, front("dev.mobium.shop"), nil); err != nil {
		t.Errorf("a tap in the allowed app: %v", err)
	}
	if err := p.permit("app_tap", map[string]interface{}{"target": "@e1"}, front("com.android.settings"), nil); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("a tap in Settings: %v", err)
	}
	// A permission prompt over the allowed app is answered on its behalf.
	if err := p.permit("app_alert", map[string]interface{}{"action": "accept"}, front("com.google.android.permissioncontroller"), nil); err != nil {
		t.Errorf("answering a permission prompt: %v", err)
	}
	// Reads and device settings are not the app list's business.
	if err := p.permit("app_map", nil, noFront(t), nil); err != nil {
		t.Errorf("a read: %v", err)
	}
	if err := p.permit("app_appearance", map[string]interface{}{"appearance": "dark"}, noFront(t), nil); err != nil {
		t.Errorf("a device setting: %v", err)
	}
}

func TestPoliciesOnlyNarrow(t *testing.T) {
	a := Policy{Apps: []string{"a", "b"}}
	if m := a.Merge(Policy{ReadOnly: true}); !m.ReadOnly || len(m.Apps) != 2 {
		t.Errorf("merge = %+v", m)
	}
	if m := a.Merge(Policy{Apps: []string{"b", "c"}}); len(m.Apps) != 1 || m.Apps[0] != "b" {
		t.Errorf("two lists = %+v, want their common app", m)
	}
	if m := a.Merge(Policy{Apps: []string{"c"}}); m.allows("a") || m.allows("c") || len(m.Apps) == 0 {
		t.Errorf("two lists with nothing in common = %+v, want nothing allowed", m)
	}
	if got := policyOfMeta(map[string]interface{}{MetaPolicy: PolicyMeta(Policy{ReadOnly: true, Apps: []string{"x"}})}); !got.ReadOnly || len(got.Apps) != 1 {
		t.Errorf("the policy across _meta = %+v", got)
	}
	if PolicyMeta(Policy{}) != nil {
		t.Error("an empty policy travels")
	}
}

// The policy is held before anything reaches a device: a read-only Mobium
// refuses a tap with no device connected at all.
func TestARefusedCallNeverReachesTheDevice(t *testing.T) {
	h := NewHandlers()
	h.SetPolicy(Policy{ReadOnly: true})
	_, err := h.Call("app_tap", map[string]interface{}{"target": "@e1", "device": "emulator-9999"})
	if mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Fatalf("tap under read-only: %v", err)
	}
	// The call's own policy narrows the handlers': a daemon started without
	// one still holds a call that carries it.
	h2 := NewHandlers()
	_, err = h2.CallMeta("app_uninstall", map[string]interface{}{"app": "x", "device": "emulator-9999"},
		map[string]interface{}{MetaPolicy: PolicyMeta(Policy{ReadOnly: true})})
	if mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Fatalf("uninstall with a read-only _meta: %v", err)
	}
}

func TestReadOnlyListsOnlyWhatCanRead(t *testing.T) {
	names := map[string]bool{}
	for _, tl := range ToolsFor(Policy{ReadOnly: true}) {
		names[tl.Name] = true
	}
	for _, want := range []string{"app_map", "app_text", "app_alert", "app_screenshot"} {
		if !names[want] {
			t.Errorf("%s not listed under read-only", want)
		}
	}
	for _, not := range []string{"app_tap", "app_uninstall", "app_launch"} {
		if names[not] {
			t.Errorf("%s listed under read-only", not)
		}
	}
	if len(ToolsFor(Policy{})) != len(GetToolSchemas()) {
		t.Error("no policy hid a tool")
	}
}

func TestAnnotationsSayWhatACallMayDo(t *testing.T) {
	for _, c := range []struct {
		name              string
		destructive, idem interface{}
	}{
		{"app_uninstall", true, true},
		{"app_launch", false, true},
		{"app_set", nil, true},
		{"app_tap", nil, nil}, // a tap can press Delete: MCP's default stands
	} {
		a := Annotations(c.name)
		if a["readOnlyHint"] != false || a["destructiveHint"] != c.destructive || a["idempotentHint"] != c.idem {
			t.Errorf("%s: %v", c.name, a)
		}
	}
	for _, tl := range GetToolSchemas() {
		a := tl.Annotations
		if a["readOnlyHint"] == true && (a["destructiveHint"] != nil || a["idempotentHint"] != nil) {
			t.Errorf("%s reads only and says what an action would do: %v", tl.Name, a)
		}
		if destructiveTools[tl.Name] && additiveTools[tl.Name] {
			t.Errorf("%s is both destructive and additive", tl.Name)
		}
	}
	for name := range destructiveTools {
		if !actingTools[name] {
			t.Errorf("%s is destructive and not an acting tool", name)
		}
	}
}

func opensIn(app string) func(string) (string, error) {
	return func(string) (string, error) { return app, nil }
}

func TestAnAppListHoldsALinkToTheAppItOpensIn(t *testing.T) {
	p := Policy{Apps: []string{"dev.mobium.shop"}}
	url := map[string]interface{}{"url": "mobiumshop://cart"}
	if err := p.permit("app_open_url", url, noFront(t), opensIn("dev.mobium.shop")); err != nil {
		t.Errorf("a link the allowed app handles was refused: %v", err)
	}
	for _, c := range []struct {
		why   string
		opens func(string) (string, error)
	}{
		{"another app", opensIn("com.android.chrome")},
		{"no app, or a chooser", opensIn("")},
		{"a platform that cannot say", nil},
	} {
		if err := p.permit("app_open_url", url, noFront(t), c.opens); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
			t.Errorf("%s: %v, want not_permitted", c.why, err)
		}
	}
	if err := (Policy{}).permit("app_open_url", url, noFront(t), nil); err != nil {
		t.Errorf("without a policy a link was refused: %v", err)
	}
}

func TestADeviceLimitHoldsWhatACallNames(t *testing.T) {
	p := Policy{Device: "emulator-5554"}
	for _, c := range []struct {
		name string
		args map[string]interface{}
		ok   bool
	}{
		{"app_launch", map[string]interface{}{"app": "x"}, true},                             // names no device
		{"app_launch", map[string]interface{}{"app": "x", "device": "emulator-5554"}, true},  // names this one
		{"app_launch", map[string]interface{}{"app": "x", "device": "emulator-5556"}, false}, // names another
		{"app_text", map[string]interface{}{"device": "emulator-5556"}, false},               // a read too
		{"app_batch", map[string]interface{}{"device": "emulator-5556"}, false},
		{"app_devices", map[string]interface{}{}, true},
	} {
		err := p.permit(c.name, c.args, noFront(t), nil)
		if c.ok != (err == nil) {
			t.Errorf("%s %v: %v", c.name, c.args, err)
		}
		if err != nil && mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
			t.Errorf("%s refused as %s, want not_permitted", c.name, mobiumerr.CodeOf(err))
		}
	}
	if m := p.Merge(Policy{Apps: []string{"x"}}); m.Device != "emulator-5554" || len(m.Apps) != 1 {
		t.Errorf("a device and an app list merge to %+v", m)
	}
	if m := p.Merge(Policy{Device: "emulator-5556"}); m.permit("app_text", map[string]interface{}{"device": "emulator-5554"}, noFront(t), nil) == nil ||
		m.permit("app_text", map[string]interface{}{"device": "emulator-5556"}, noFront(t), nil) == nil {
		t.Errorf("two different devices merge to %+v, want neither allowed", m)
	}
}

// Through the handlers, as mobium mcp --device sets them up: the refusal
// comes before any device is looked for.
func TestADeviceLimitRefusesBeforeReachingADevice(t *testing.T) {
	h := NewHandlers()
	h.SetDefaultDevice("emulator-9998")
	h.SetPolicy(Policy{Device: "emulator-9998"})
	_, err := h.Call("app_launch", map[string]interface{}{"app": "x", "device": "emulator-9999"})
	if mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Fatalf("a call naming another device: %v", err)
	}
}

// A link given to an allowed app needs no guess at where the device would
// send it; one given to another app is refused before anything opens.
func TestAnAppListHoldsALinkGivenToAnApp(t *testing.T) {
	p := Policy{Apps: []string{"dev.mobium.shop"}}
	unasked := func(string) (string, error) {
		t.Error("the device was asked where a link goes when the call named the app")
		return "", nil
	}
	if err := p.permit("app_open_url", map[string]interface{}{"url": "https://example.com", "app": "dev.mobium.shop"}, noFront(t), unasked); err != nil {
		t.Errorf("a link given to the allowed app was refused: %v", err)
	}
	err := p.permit("app_open_url", map[string]interface{}{"url": "shop://cart", "app": "com.android.chrome"}, noFront(t), unasked)
	if mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("a link given to another app: %v, want not_permitted", err)
	}
}

func TestLinkPatternsMatchWholeLinksWithStars(t *testing.T) {
	for _, c := range []struct {
		pattern, link string
		want          bool
	}{
		{"mobiumshop://*", "mobiumshop://bugs?on=a,b", true},
		{"mobiumshop://*", "MobiumShop://cart", true},
		{"mobiumshop://*", "mobiumshopx://cart", false},
		{"https://shop.example.com/app/*", "https://shop.example.com/app/cart?x=1", true},
		{"https://shop.example.com/app/*", "https://shop.example.com/web/cart", false},
		{"https://shop.example.com/app/*", "https://evil.example/?https://shop.example.com/app/", false},
		{"https://*.example.com/*", "https://a.example.com/x", true},
		{"https://*.example.com/*", "https://example.com.evil/x", false},
		{"tel:*", "tel:000", true},
		{"tel:*", "https://example.com/tel:1", false},
		{"*", "anything", true},
		{"a*b*b", "ab", false},
		{"exact://x", "exact://x", true},
		{"exact://x", "exact://xy", false},
	} {
		if got := linkMatches(c.pattern, c.link); got != c.want {
			t.Errorf("%q against %q: %v, want %v", c.pattern, c.link, got, c.want)
		}
	}
}

func TestLinkRulesSplitAtTheLastEquals(t *testing.T) {
	rules, err := ParseLinkRules([]string{"mobiumshop://bugs?on=*=dev.mobium.shop"})
	if err != nil || len(rules) != 1 || rules[0].Pattern != "mobiumshop://bugs?on=*" || rules[0].App != "dev.mobium.shop" {
		t.Errorf("got %v, %v", rules, err)
	}
	for _, bad := range []string{"mobiumshop://*", "=dev.mobium.shop", "mobiumshop://*="} {
		if _, err := ParseLinkRules([]string{bad}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
			t.Errorf("%q: %v, want invalid_argument", bad, err)
		}
	}
}

// A deny list holds with no app list and with an app named; a rule sends a
// link to an allowed app without asking the device, and a rule naming an
// app the list does not allow is refused, where Mobium starts and per call.
func TestLinkListsHoldWhereTheyShould(t *testing.T) {
	unasked := func(string) (string, error) {
		t.Error("the device was asked where a link goes when a list decided it")
		return "", nil
	}
	deny := Policy{DenyLinks: []string{"tel:*"}}
	for _, args := range []map[string]interface{}{
		{"url": "tel:000"},
		{"url": "TEL:000", "app": "com.android.dialer"},
	} {
		if err := deny.permit("app_open_url", args, noFront(t), unasked); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
			t.Errorf("%v: %v, want not_permitted", args, err)
		}
	}
	if err := deny.permit("app_open_url", map[string]interface{}{"url": "https://example.com"}, noFront(t), nil); err != nil {
		t.Errorf("a link off the deny list was refused: %v", err)
	}
	rules, _ := ParseLinkRules([]string{"mobiumshop://*=dev.mobium.shop", "other://*=com.other"})
	p := Policy{Apps: []string{"dev.mobium.shop"}, AllowLinks: rules[:1]}
	if err := p.permit("app_open_url", map[string]interface{}{"url": "mobiumshop://cart"}, noFront(t), unasked); err != nil {
		t.Errorf("a link a rule gives to the allowed app was refused: %v", err)
	}
	p.AllowLinks = rules
	if err := p.CheckLinkRules(); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("a rule for an app off the list was accepted at start: %v", err)
	}
	if err := p.permit("app_open_url", map[string]interface{}{"url": "other://x"}, noFront(t), unasked); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("a rule for an app off the list: %v, want not_permitted", err)
	}
}

// Merged policies keep every deny entry, and both lists travel in _meta.
func TestLinkListsMergeAndTravel(t *testing.T) {
	rules, _ := ParseLinkRules([]string{"mobiumshop://*=dev.mobium.shop"})
	a := Policy{DenyLinks: []string{"tel:*"}}
	b := Policy{DenyLinks: []string{"sms:*"}, AllowLinks: rules}
	m := a.Merge(b)
	if m.deniedBy("tel:1") == "" || m.deniedBy("sms:1") == "" {
		t.Errorf("a merge dropped a deny entry: %v", m.DenyLinks)
	}
	back := policyOfMeta(map[string]interface{}{MetaPolicy: toJSONish(PolicyMeta(m))})
	if back.deniedBy("tel:1") == "" || back.deniedBy("sms:1") == "" {
		t.Errorf("deny entries lost in _meta: %v", back.DenyLinks)
	}
	if r, ok := back.linkRule("mobiumshop://cart"); !ok || r.App != "dev.mobium.shop" {
		t.Errorf("allow rule lost in _meta: %v", back.AllowLinks)
	}
}

// toJSONish is v as it arrives after a JSON round trip.
func toJSONish(v map[string]interface{}) map[string]interface{} {
	b, _ := json.Marshal(v)
	var out map[string]interface{}
	json.Unmarshal(b, &out)
	return out
}

func TestPolicyWindowsProgramNames(t *testing.T) {
	p := Policy{Apps: []string{"notepad.exe", "dev.mobium.shop"}}
	for app, want := range map[string]bool{
		"Notepad.exe": true, "notepad.exe": true, "dev.mobium.shop": true,
		"Dev.Mobium.Shop": false, "other.exe": false, `C:\tmp\notepad.exe`: false,
	} {
		if got := p.allows(app); got != want {
			t.Errorf("allows(%q) = %v, want %v", app, got, want)
		}
	}
}

// A tool list offers its tools and refuses the rest, the tools that run
// outside the handlers' lock included.
func TestAToolListOffersAndAllowsOnlyItsTools(t *testing.T) {
	p := Policy{Tools: []string{"app_map", "app_tap", "app_batch"}}
	var names []string
	for _, tl := range ToolsFor(p) {
		names = append(names, tl.Name)
	}
	slices.Sort(names)
	if got := strings.Join(names, ","); got != "app_batch,app_map,app_tap" {
		t.Errorf("offered %s", got)
	}
	p.ReadOnly = true
	if got := ToolsFor(p); len(got) != 1 || got[0].Name != "app_map" {
		t.Errorf("under read-only too: %d tools", len(got))
	}

	h := NewHandlers()
	h.SetPolicy(Policy{Tools: []string{"app_map", "app_batch"}})
	for _, call := range []string{
		`{"name":"app_tap","arguments":{"target":"@e1","device":"emulator-9999"}}`,
		`{"name":"app_check","arguments":{"claim":"x"}}`,
	} {
		res, rpcErr := CallTool(json.RawMessage(call), h)
		if rpcErr != nil {
			t.Fatal(rpcErr)
		}
		if out, _ := json.Marshal(res); !strings.Contains(string(out), "not one of the tools this Mobium offers") {
			t.Errorf("%s: %s", call, out)
		}
	}
	h = NewHandlers()
	h.SetPolicy(Policy{Tools: []string{"app_map"}})
	if _, err := h.Call("app_batch", map[string]interface{}{}); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("a batch left out: %v", err)
	}
}

func TestToolListsOnlyNarrow(t *testing.T) {
	a := Policy{Tools: []string{"app_map", "app_tap"}}
	if m := a.Merge(Policy{Tools: []string{"app_tap", "app_text"}}); !slices.Equal(m.Tools, []string{"app_tap"}) {
		t.Errorf("two lists = %v, want their common tool", m.Tools)
	}
	if m := a.Merge(Policy{}); !slices.Equal(m.Tools, a.Tools) {
		t.Errorf("one list = %v", m.Tools)
	}
	if n := len(ToolsFor(a.Merge(Policy{Tools: []string{"app_text"}}))); n != 0 {
		t.Errorf("two lists with nothing in common offer %d tools", n)
	}
}

func TestParseTools(t *testing.T) {
	if got, err := ParseTools(" app_map, app_tap,"); err != nil || !slices.Equal(got, []string{"app_map", "app_tap"}) {
		t.Errorf("%v, %v", got, err)
	}
	for _, bad := range []string{"", " , ", "app_map,app_tpa"} {
		if got, err := ParseTools(bad); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
			t.Errorf("%q: %v, %v", bad, got, err)
		}
	}
}

// A step the list leaves out refuses the whole batch, before a step it allows
// has run: app_devices needs no device, and would have.
func TestABatchWithAToolLeftOutRunsNothing(t *testing.T) {
	h := NewHandlers()
	h.SetPolicy(Policy{Tools: []string{"app_batch", "app_devices"}})
	for _, left := range []string{"app_text", "app_nosuch"} {
		_, err := h.Call("app_batch", map[string]interface{}{"steps": []interface{}{
			map[string]interface{}{"name": "app_devices"}, map[string]interface{}{"name": left}}})
		if mobiumerr.CodeOf(err) != mobiumerr.NotPermitted || !strings.Contains(err.Error(), "step 2") ||
			strings.Contains(err.Error(), "ran before") {
			t.Errorf("%s: %v", left, err)
		}
	}
}
