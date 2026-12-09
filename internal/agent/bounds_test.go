package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// CHALLENGES 490: a long article's page source was 1.48MB in one answer.
func TestASourceOverTheCapIsRefusedAndSavedWhole(t *testing.T) {
	big := strings.Repeat("<p>x</p>", maxSourceBytes/8+1)
	view := SourceView{Format: "html", Device: "emulator-5554"}
	_, err := sourceAnswer(big, view, map[string]interface{}{})
	if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument || !strings.Contains(err.Error(), "KB") {
		t.Errorf("a source over the cap: %v", err)
	}
	if res, err := sourceAnswer("<hierarchy/>", view, map[string]interface{}{}); err != nil || resultText(res) != "<hierarchy/>" {
		t.Errorf("a small source: %v, %v", resultText(res), err)
	}
	path := filepath.Join(t.TempDir(), "deep", "page.html")
	res, err := sourceAnswer(big, view, map[string]interface{}{"path": path})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != big {
		t.Errorf("saved %d bytes, want %d", len(b), len(big))
	}
	if strings.Contains(resultText(res), "<p>") {
		t.Error("a saved source was also answered inline")
	}
	if res, err := sourceAnswer(big, view, map[string]interface{}{"return_data": true}); err != nil || resultText(res) != big {
		t.Errorf("return_data, for the CLI and pipe to save: %v", err)
	}
}

func TestAnAgentCannotLiftTheSourceCap(t *testing.T) {
	raw, _ := json.Marshal(ToolsCallParams{Name: "app_batch", Arguments: map[string]interface{}{
		"steps": []interface{}{map[string]interface{}{"name": "app_source", "arguments": map[string]interface{}{"return_data": true}}},
	}})
	var p ToolsCallParams
	_ = json.Unmarshal(absoluteCallParams(raw), &p)
	step := p.Arguments["steps"].([]interface{})[0].(map[string]interface{})["arguments"].(map[string]interface{})
	if _, ok := step["return_data"]; ok {
		t.Error("return_data reached app_source inside a batch over MCP")
	}
	raw, _ = json.Marshal(ToolsCallParams{Name: "app_source", Arguments: map[string]interface{}{"return_data": true}})
	_ = json.Unmarshal(absoluteCallParams(raw), &p)
	if _, ok := p.Arguments["return_data"]; ok {
		t.Error("return_data reached app_source over MCP")
	}
}

// CHALLENGES 491: nothing bounded how many calls a run made, or for how long.
func TestTheCallBudgetRefusesPastItsLimit(t *testing.T) {
	h := NewHandlers()
	h.policy = h.policy.Merge(Policy{MaxCalls: 2})
	for i := 0; i < 2; i++ {
		if err := h.spend("app_map"); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	if err := h.spend("app_batch"); err != nil {
		t.Errorf("a batch is counted by its steps, not itself: %v", err)
	}
	if err := h.spend("app_map"); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("the third call under --max-calls 2: %v", err)
	}
	h = NewHandlers()
	h.policy = h.policy.Merge(Policy{MaxDuration: time.Minute})
	if err := h.spend("app_map"); err != nil {
		t.Errorf("within the time: %v", err)
	}
	h.started = time.Now().Add(-2 * time.Minute)
	if err := h.spend("app_map"); mobiumerr.CodeOf(err) != mobiumerr.NotPermitted {
		t.Errorf("past --max-duration: %v", err)
	}
}

func TestBudgetsMergeToTheLower(t *testing.T) {
	got := Policy{MaxCalls: 10}.Merge(Policy{MaxCalls: 5, MaxDuration: time.Hour})
	if got.MaxCalls != 5 || got.MaxDuration != time.Hour {
		t.Errorf("merged: %+v", got)
	}
	if got := (Policy{MaxCalls: 5}).Merge(Policy{}); got.MaxCalls != 5 {
		t.Errorf("zero is no limit, not the lower: %+v", got)
	}
}

func TestEveryCallPassesTheBudget(t *testing.T) {
	h := NewHandlers()
	h.SetPolicy(Policy{MaxCalls: 1})
	_, first := h.Call("app_no_such_tool", map[string]interface{}{})
	_, second := h.Call("app_no_such_tool", map[string]interface{}{})
	if mobiumerr.CodeOf(first) == mobiumerr.NotPermitted || mobiumerr.CodeOf(second) != mobiumerr.NotPermitted {
		t.Errorf("first: %v; second: %v", first, second)
	}
}
