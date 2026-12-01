package testrun

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/agent"
)

const needsFile = `{
  "app": "dev.mobium.morphomarket",
  "tests": [
    {"name": "survives dark mode", "needs": ["appearance"], "steps": [
      {"appearance": {"appearance": "dark"}}
    ]},
    {"name": "takes a call", "needs": ["interruptions"], "steps": [
      {"tap": "label=Checkout"}
    ]},
    {"name": "needs nothing", "steps": [
      {"tap": "label=Checkout"}
    ]}
  ]
}`

// lacking is a fake device whose session start says it lacks appearance.
func lacking() *fake {
	return &fake{answer: func(tool string, args map[string]interface{}) (*agent.ToolsCallResult, error) {
		if tool == "app_session" && args["action"] == "start" {
			return &agent.ToolsCallResult{StructuredContent: agent.SessionView{Action: "start", Device: "PHONE",
				Lacks: map[string]string{"appearance": "a real iPhone cannot switch light and dark (simctl ui) here — that needs a simulator"}}}, nil
		}
		return nil, nil
	}}
}

// A test that needs what the device lacks is skipped with why, and runs
// nothing; one whose needs are met runs, and one with none runs as before.
func TestATestNeedingWhatTheDeviceLacksIsSkipped(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "shop.test.json", needsFile)
	f := lacking()
	out := t.TempDir()
	s := run(t, &Config{Dir: dir}, Options{Files: []string{p}, Retries: 2, Trace: TraceOn, OutputDir: out}, f)
	byName := map[string]Result{}
	for _, r := range s.Results {
		byName[r.Test] = r
	}
	skip := byName["survives dark mode"]
	if skip.Status != Skipped || skip.Skip != "needs appearance: a real iPhone cannot switch light and dark (simctl ui) here — that needs a simulator" {
		t.Fatalf("skipped test: %+v", skip)
	}
	if skip.Attempts != 0 || skip.Trace != nil || skip.Failure != nil {
		t.Errorf("a skipped test ran: %+v", skip)
	}
	if byName["takes a call"].Status != Passed || byName["needs nothing"].Status != Passed {
		t.Errorf("tests with needs met: %s, %s", byName["takes a call"].Status, byName["needs nothing"].Status)
	}
	calls := strings.Join(f.calls, " ")
	if strings.Contains(calls, "app_appearance") {
		t.Errorf("the skipped test's step was called: %s", calls)
	}
	if n := strings.Count(calls, "app_session"); n != 1 {
		t.Errorf("the device was asked what it lacks %d times, want once: %s", n, calls)
	}
	if strings.Count(calls, "app_launch") != 2 {
		t.Errorf("want two launches, for the two tests that ran: %s", calls)
	}
	if p, fl, k, sk := s.Counts(); p != 2 || fl != 0 || k != 0 || sk != 1 {
		t.Errorf("counts %d %d %d %d, want 2 passed, 1 skipped", p, fl, k, sk)
	}
	if got := SummaryLine(s); !strings.HasPrefix(got, "2 passed, 1 skipped (") {
		t.Errorf("summary line %q", got)
	}
	// A skip is not a failure, so --last-failed does not run it again.
	if FailedLast(out, []string{"default"}, p, "survives dark mode") {
		t.Error("a skipped test counts as failed")
	}
}

// A device that lacks nothing runs every test, and a run with no needs does
// not ask.
func TestNeedsMetRunAndNoNeedsDoNotAsk(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "shop.test.json", needsFile)
	f := &fake{}
	s := run(t, &Config{Dir: dir}, Options{Files: []string{p}}, f)
	if _, _, _, sk := s.Counts(); sk != 0 || len(s.Results) != 3 {
		t.Fatalf("results %+v", s.Results)
	}
	q := write(t, dir, "plain.test.json", loginFile)
	g := &fake{}
	run(t, &Config{Dir: dir}, Options{Files: []string{q}}, g)
	if strings.Contains(strings.Join(g.calls, " "), "app_session") {
		t.Errorf("a run with no needs asked the device: %v", g.calls)
	}
}

func TestAnUnknownNeedIsRefusedOnLoad(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "shop.test.json", `{"tests": [{"name": "x", "needs": ["darkmode"], "steps": [{"tap": "label=A"}]}]}`)
	_, err := LoadFile(p)
	if err == nil || !strings.Contains(err.Error(), `needs "darkmode", which is not a capability`) ||
		!strings.Contains(err.Error(), "appearance") {
		t.Fatalf("err = %v", err)
	}
	// Each case keeps the test's needs.
	q := write(t, dir, "each.test.json", `{"tests": [{"name": "as ${u}", "needs": ["appearance"], "each": [{"u": "a"}],
	  "steps": [{"tap": "label=${u}"}]}]}`)
	f, err := LoadFile(q)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Tests[0].Needs; len(got) != 1 || got[0] != "appearance" {
		t.Errorf("the case's needs = %v", got)
	}
}

func TestASkipInEveryReport(t *testing.T) {
	r := Result{File: "shop.test.json", Test: "survives dark mode", Title: "shop.test.json › survives dark mode",
		Project: "iphone", Device: "iPhone 17", Status: Skipped,
		Skip: "needs appearance: a real iPhone cannot switch light and dark (simctl ui) here — that needs a simulator"}
	want := "  skip  [iphone · iPhone 17] shop.test.json › survives dark mode\n" +
		"        needs appearance: a real iPhone cannot switch light and dark (simctl ui) here — that needs a simulator"
	if got := Line(r); got != want {
		t.Errorf("list line\n%s\nwant\n%s", got, want)
	}
	s := &Summary{Duration: time.Second, Results: []Result{r,
		{File: "shop.test.json", Test: "ok", Title: "shop.test.json › ok", Project: "iphone", Status: Passed}}}
	dir := t.TempDir()
	p, err := WriteJUnit(dir, s)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	for _, want := range []string{`skipped="1"`, `<skipped message="needs appearance: a real iPhone cannot switch light and dark (simctl ui) here — that needs a simulator"></skipped>`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("junit.xml has no %s:\n%s", want, raw)
		}
	}
	if strings.Contains(string(raw), "<failure") {
		t.Error("a skip is a failure in junit.xml")
	}
	p, err = WriteJSON(dir, s)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(p)
	var doc struct {
		Results []map[string]interface{} `json:"results"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Results[0]["status"] != "skipped" || doc.Results[0]["skip"] != r.Skip {
		t.Errorf("results.json: %v", doc.Results[0])
	}
	h, err := WriteHTML(dir, s)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(h)
	for _, want := range []string{`<span class="skipped">1 skipped</span>`, "a real iPhone cannot switch light and dark (simctl ui) here — that needs a simulator"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the HTML report has no %q", want)
		}
	}
}
