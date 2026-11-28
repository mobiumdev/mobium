package agent

import (
	"testing"

	"github.com/mobiumdev/mobium/internal/uitree"
)

// A request that acts for the device's owner is refused without an app,
// wherever its verb is; asking something, or opening an app, is not.
func TestActsForSomeone(t *testing.T) {
	for req, want := range map[string]string{
		"Text Mom that I am late":      "text",
		"Hey Google, call Alex":        "call",
		"OK Siri please send an email": "send",
		"Buy more milk":                "buy",
		"Can you text Alex I'm late":   "text",
		"Tell Alex I'm late":           "tell",
		"Remind me to call Alex":       "call",
		"Hey Siri, I want to pay Sam":  "pay",
		"Tell me a joke":               "",
		"Tell me to call Alex later":   "call",
		"Open Clock":                   "",
		"What is 15 times 3":           "",
		"Show my texts":                "",
		"Calculate 15 times 3":         "",
	} {
		if got := actsForSomeone(req); got != want {
			t.Errorf("actsForSomeone(%q) = %q, want %q", req, got, want)
		}
	}
}

// Reached is the assistant handing the request to the app, never the app
// being in front once the panel closes: "Open MobiumApp", a web search
// signed out, read as MobiumApp coming forward when it had been under the
// panel all along.
func TestReachedNeedsAHandOff(t *testing.T) {
	v := &AssistantView{Front: "dev.mobium.mobiumapp"}
	v.setReached("dev.mobium.mobiumapp", false)
	if v.Reached == nil || *v.Reached {
		t.Error("an app uncovered by closing the panel was reported reached")
	}
	v.setReached("dev.mobium.mobiumapp", true)
	if v.Reached == nil || !*v.Reached {
		t.Error("an app the assistant handed off to was not reported reached")
	}
	v = &AssistantView{Front: "x"}
	v.setReached("", true)
	if v.Reached != nil {
		t.Error("reached was reported with no app named")
	}
}

// The answer is new text that is not a control's: Google Assistant's
// suggestion chips and the request itself are left out.
func TestNewTextsLeavesOutControlsAndTheRequest(t *testing.T) {
	xml := `<hierarchy><node class="android.widget.FrameLayout" package="` + assistantPackage + `" bounds="[0,0][1080,2400]">` +
		`<node class="android.widget.TextView" package="` + assistantPackage + `" text="What is 15 times 3" bounds="[0,100][1080,200]" />` +
		`<node class="android.widget.TextView" package="` + assistantPackage + `" text="45" bounds="[0,200][1080,300]" />` +
		`<node class="android.widget.Button" package="` + assistantPackage + `" text="Learn English" clickable="true" bounds="[0,300][1080,400]" />` +
		`<node class="android.widget.TextView" package="com.example" text="under the panel" bounds="[0,400][1080,500]" />` +
		`</node></hierarchy>`
	tr, err := uitree.ParseAndroid([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	got := newTexts(tr, assistantPackage, map[string]bool{"what is 15 times 3": true})
	if len(got) != 1 || got[0] != "45" {
		t.Errorf("answer %v, want [45]", got)
	}
}

// A read during Siri's hand-off can come back as SpringBoard with no Siri
// window, the app not yet in front: it is never the hand-off, unless the
// request was made from SpringBoard.
func TestSiriSettledWaitsOutSpringBoard(t *testing.T) {
	springboard := fixture(t, "ios-springboard.xml")
	settings := fixture(t, "ios26-settings-root.xml")
	const prefs, app = "com.apple.Preferences", "dev.mobium.mobiumapp"
	cases := []struct {
		name      string
		tree      *uitree.Tree
		was       string
		panel     bool
		done      bool
		wantFront string
	}{
		{"SpringBoard before the hand-off", springboard, prefs, false, false, ""},
		{"SpringBoard after the panel", springboard, prefs, true, false, ""},
		{"another app came forward", settings, app, false, true, prefs},
		{"the panel closed and the app came back", settings, prefs, true, true, prefs},
		{"nothing yet", settings, prefs, false, false, ""},
		{"asked from the home screen, the panel closed", springboard, "com.apple.springboard", true, true, "com.apple.springboard"},
	}
	for _, c := range cases {
		done, front := siriSettled(c.tree, c.was, c.panel)
		if done != c.done || front != c.wantFront {
			t.Errorf("%s: done %v front %q, want %v %q", c.name, done, front, c.done, c.wantFront)
		}
	}
}
