package webview

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"sync"
	"testing"

	"github.com/mobiumdev/mobium/internal/plist"
)

// fakeTarget answers wrapped inspector commands on conn as WebKit does,
// recording each method, and refuses a second Page.enable as WebKit does.
func fakeTarget(t *testing.T, conn net.Conn) func() []string {
	t.Helper()
	var mu sync.Mutex
	var methods []string
	pageOn := false
	reply := func(inner map[string]any) {
		text, _ := json.Marshal(inner)
		data, _ := json.Marshal(map[string]any{"method": "Target.dispatchMessageFromTarget",
			"params": map[string]any{"targetId": "t1", "message": string(text)}})
		body, _ := plist.Marshal(map[string]any{"__selector": "_rpc_applicationSentData:",
			"__argument": map[string]any{"WIRMessageDataKey": data}})
		head := make([]byte, 4)
		binary.BigEndian.PutUint32(head, uint32(len(body)))
		conn.Write(append(head, body...))
	}
	go func() {
		for {
			head := make([]byte, 4)
			if _, err := io.ReadFull(conn, head); err != nil {
				return
			}
			body := make([]byte, binary.BigEndian.Uint32(head))
			if _, err := io.ReadFull(conn, body); err != nil {
				return
			}
			v, _ := plist.Unmarshal(body)
			m, _ := v.(map[string]any)
			arg, _ := m["__argument"].(map[string]any)
			env, _ := arg["WIRSocketDataKey"].([]byte)
			var outer struct {
				Params struct {
					Message string `json:"message"`
				} `json:"params"`
			}
			var cmd struct {
				ID     float64 `json:"id"`
				Method string  `json:"method"`
			}
			if json.Unmarshal(env, &outer) != nil || json.Unmarshal([]byte(outer.Params.Message), &cmd) != nil {
				continue
			}
			mu.Lock()
			methods = append(methods, cmd.Method)
			second := cmd.Method == "Page.enable" && pageOn
			if cmd.Method == "Page.enable" {
				pageOn = true
			}
			mu.Unlock()
			switch {
			case second:
				reply(map[string]any{"id": cmd.ID, "error": map[string]any{"message": "Page domain already enabled"}})
			case cmd.Method == "Page.getResourceTree":
				reply(map[string]any{"id": cmd.ID, "result": map[string]any{
					"frameTree": map[string]any{"frame": map[string]any{"id": "f1"}}}})
			default:
				reply(map[string]any{"id": cmd.ID, "result": map[string]any{}})
			}
		}
	}()
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), methods...)
	}
}

// TestConsoleAtLoadAndFramesEnablePageOnce: the console capture enabled
// WebKit's Page domain, the frame lookup then sent its own Page.enable,
// which WebKit refuses the second time, and every cross-origin frame was
// left out of the map (CHALLENGES 430). Both now enable it once between them.
func TestConsoleAtLoadAndFramesEnablePageOnce(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	sent := fakeTarget(t, server)
	s := &IOSSession{in: newInspector(client, "test"), app: "PID:1", page: int64(1), targetID: "t1"}
	ctx := context.Background()

	if !ConsoleAtLoad(ctx, s) {
		t.Fatal("the console was not registered at load")
	}
	frames, err := s.frameContexts(ctx)
	if err != nil {
		t.Fatalf("the frame lookup after the console capture: %v", err)
	}
	if len(frames) != 1 {
		t.Errorf("frames = %v", frames)
	}
	enables := 0
	for _, m := range sent() {
		if m == "Page.enable" {
			enables++
		}
	}
	if enables != 1 {
		t.Errorf("Page.enable sent %d times: %v", enables, sent())
	}
}
