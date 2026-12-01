package webview

import (
	"encoding/json"
	"testing"
)

// inspectorEvent wraps a Console.messageAdded as the inspector delivers it.
func inspectorEvent(t *testing.T, message map[string]any) rwiMessage {
	t.Helper()
	inner, _ := json.Marshal(map[string]any{"method": "Console.messageAdded", "params": map[string]any{"message": message}})
	outer, _ := json.Marshal(map[string]any{"method": "Target.dispatchMessageFromTarget",
		"params": map[string]any{"targetId": "page-1", "message": string(inner)}})
	return rwiMessage{Selector: "_rpc_applicationSentData:", Argument: map[string]any{"WIRMessageDataKey": outer}}
}

// WebKit's inspector carries the error window.onerror was told only
// "Script error." of; a console.error call is not an uncaught error.
// CHALLENGES 441.
func TestUncaughtErrorReadsTheInspectorsMessage(t *testing.T) {
	text, ok := uncaughtError(inspectorEvent(t, map[string]any{"source": "javascript", "level": "error",
		"text": "ReferenceError: Can't find variable: checkout", "url": "about:blank", "line": 1}))
	if !ok || text != "ReferenceError: Can't find variable: checkout (about:blank:1)" {
		t.Errorf("got %q %v", text, ok)
	}
	if _, ok := uncaughtError(inspectorEvent(t, map[string]any{"source": "console-api", "level": "error", "text": "payment failed"})); ok {
		t.Error("a console.error call was taken for an uncaught error")
	}
}

func TestHiddenErrorsAreFilledInOrderAndSpentCopiesDropped(t *testing.T) {
	s := &IOSSession{uncaught: []string{
		"TypeError: a (https://shop.test/:3)", // seen whole by the page, below
		"ReferenceError: b (about:blank:1)",
		"ReferenceError: c (about:blank:2)",
	}}
	entries := []ConsoleEntry{
		{Level: "log", Text: "Script error. but a log"},
		{Level: "error", Text: "TypeError: a (https://shop.test/:3)"},
		{Level: "error", Text: "Script error. (?:?)"},
	}
	s.fillHiddenErrors(entries)
	if entries[0].Text != "Script error. but a log" || entries[2].Text != "ReferenceError: b (about:blank:1)" {
		t.Errorf("entries: %+v", entries)
	}
	if len(s.uncaught) != 1 || s.uncaught[0] != "ReferenceError: c (about:blank:2)" {
		t.Errorf("left for the next read: %v", s.uncaught)
	}
}
