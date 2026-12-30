package device

import (
	"strings"
	"testing"
)

// Lines as the Android 15 emulator logged them, with TalkBack's log output
// level at VERBOSE, while a keyboard walked MobiumApp's Form Demo; the hint
// is made up, to hold an utterance said in two fragments.
const talkBackLog = `         1792599100.668  3147  3147 V talkback: SpeechControllerImpl: Speaking fragment text="Form", utteranceId=talkback_4, spans=null, event=type:EVENT_TYPE_ACCESSIBILITY subtype:TYPE_VIEW_ACCESSIBILITY_FOCUSED displayId:0 time:188164
         1792599101.944  3147  3147 V talkback: SpeechControllerImpl: Speaking fragment text="not checked. Email me. Check box", utteranceId=talkback_5, spans=null, event=type:EVENT_TYPE_ACCESSIBILITY subtype:TYPE_VIEW_ACCESSIBILITY_FOCUSED displayId:0 time:189452
         1792599101.945  3147  3147 V talkback: SpeechControllerImpl: Speaking fragment text="Double-tap to toggle", utteranceId=talkback_5, spans=null, event=type:EVENT_TYPE_ACCESSIBILITY subtype:TYPE_VIEW_ACCESSIBILITY_FOCUSED displayId:0 time:189452
         1792599103.264  3147  3147 V talkback: SpeechControllerImpl: Speaking fragment text="Saved", utteranceId=talkback_6, spans=null, event=type:EVENT_TYPE_ACCESSIBILITY subtype:TYPE_ANNOUNCEMENT displayId:0 time:190772
         1792599120.333  3147  3147 V talkback: SpeechControllerImpl: Speaking fragment text="TalkBack off", utteranceId=talkback_17, spans=null, event=null
--------- beginning of main
         1792599509.528  3147  3147 V talkback: SpeechControllerImpl: Speaking fragment text="Form", utteranceId=talkback_4, spans=null, event=type:EVENT_TYPE_ACCESSIBILITY subtype:TYPE_VIEW_ACCESSIBILITY_FOCUSED displayId:0 time:288164
`

func TestTalkBackSpokenReadsEachUtterance(t *testing.T) {
	got, err := parseTalkBackSpoken([]byte(strings.ReplaceAll(talkBackLog, "\n", "\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("%d utterances, want 5: %+v", len(got), got)
	}
	if got[1].Text != "not checked. Email me. Check box Double-tap to toggle" || !got[1].Focus || got[1].ID != 5 {
		t.Errorf("an utterance's fragments are not joined: %+v", got[1])
	}
	if got[2].Focus || got[2].Event != "TYPE_ANNOUNCEMENT" {
		t.Errorf("an announcement read as a move of the cursor: %+v", got[2])
	}
	if got[3].Event != "" {
		t.Errorf("a line with no event has one: %+v", got[3])
	}
	if got[3].Focus || got[3].ID != 17 {
		t.Errorf("a line with no event: %+v", got[3])
	}
	// TalkBack turned on again numbers from 1 in the same process, 3147: its
	// talkback_4 is a new utterance, not the last time's "Form".
	if got[4].Key() == got[0].Key() {
		t.Errorf("a restarted TalkBack's utterance was taken for the last one's: %+v and %+v", got[4], got[0])
	}
}

// At the default log level TalkBack logs no speech, and logcat's -e leaves
// nothing: none read, which the tool takes for TalkBack being quiet.
func TestTalkBackSpokenEmptyIsNone(t *testing.T) {
	got, err := parseTalkBackSpoken([]byte("--------- beginning of main\n"))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v; want none", got, err)
	}
}

// TalkBack logs each word as it begins it: the last one's time says whether
// it is still talking.
func TestTalkBackHeardKnowsTheLastWord(t *testing.T) {
	log := talkBackLog + "         1792605255.775  1406  4899 V talkback: FeedbackFragmentsIterator: onFragmentRangeStarted ,  speak word = off\n"
	spoken, last, err := parseTalkBackHeard([]byte(log))
	if err != nil {
		t.Fatal(err)
	}
	if last != 1792605255775 {
		t.Errorf("last word at %d, want 1792605255775", last)
	}
	if len(spoken) != 5 {
		t.Errorf("a word line was read as an utterance: %d utterances", len(spoken))
	}
}

// As TalkBack 16 logged one sentence on the Android 16 emulator: planned
// whole, then said in two fragments, the second 0.6 s after the first.
const (
	talkBack16Plan = `         1798617767.396  3422  3422 D talkback: Pipeline: execute() feedback=Feedback{eventId=type:EVENT_TYPE_ACCESSIBILITY subtype:TYPE_VIEW_ACCESSIBILITY_FOCUSED displayId:0 time:502475, failovers=[Part= speech= action=SPEAK  text="Save button. Button"  options= earcons=[2132017175]  queueMode=INTERRUPT/FLUSH_ALL    hint= null    ]}
`
	talkBack16First = `         1798617767.403  3422  3422 V talkback: SpeechControllerImpl: Speaking fragment text="Save button", utteranceId=talkback_20, TtsSpan=null, locale=en_US, event=type:EVENT_TYPE_ACCESSIBILITY subtype:TYPE_VIEW_ACCESSIBILITY_FOCUSED displayId:0 time:502475
`
	talkBack16Second = `         1798617768.022  3422  3422 V talkback: SpeechControllerImpl: Speaking fragment text="Button", utteranceId=talkback_20, TtsSpan=null, locale=null, event=type:EVENT_TYPE_ACCESSIBILITY subtype:TYPE_VIEW_ACCESSIBILITY_FOCUSED displayId:0 time:502475
`
)

func TestASentenceIsWholeFromItsFirstFragment(t *testing.T) {
	other := strings.Replace(talkBack16Plan, "time:502475", "time:499999", 1)
	for _, c := range []struct{ name, spoken, plan, want string }{
		{"first fragment", talkBack16First, talkBack16Plan, "Save button. Button"},
		{"both", talkBack16First + talkBack16Second, talkBack16Plan, "Save button. Button"},
		{"planned for another event", talkBack16First, other, "Save button"},
		{"no plan logged", talkBack16First + talkBack16Second, "", "Save button Button"},
	} {
		got, err := parseTalkBackSpoken([]byte(c.spoken))
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: %+v, %v; want one utterance", c.name, got, err)
		}
		if err := completeSentences(got, []byte(c.plan)); err != nil || got[0].Text != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got[0].Text, err, c.want)
		}
	}
}
