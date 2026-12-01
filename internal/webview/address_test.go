package webview

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// fakePage answers Runtime.evaluate with value, as Chrome's devtools would.
func fakePage(t *testing.T, value string) string {
	t.Helper()
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			_, msg, err := c.ReadMessage()
			if err != nil {
				return
			}
			var req struct {
				ID int `json:"id"`
			}
			_ = json.Unmarshal(msg, &req)
			reply, _ := json.Marshal(map[string]any{"id": req.ID,
				"result": map[string]any{"result": map[string]any{"type": "string", "value": value}}})
			_ = c.WriteMessage(websocket.TextMessage, reply)
		}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

// A page Android lists as about:blank says where it is: MobiumApp's Web
// storage page, loaded from a string with a base URL. CHALLENGES 440.
func TestPageAddressAsksThePage(t *testing.T) {
	ws := fakePage(t, `["https://mobiumapp.test/","Web storage"]`)
	href, title, ok := pageAddress(context.Background(), ws)
	if !ok || href != "https://mobiumapp.test/" || title != "Web storage" {
		t.Errorf("got %q %q %v", href, title, ok)
	}
	// A page that really is blank, or does not answer, keeps the listing's.
	if _, _, ok := pageAddress(context.Background(), fakePage(t, `["about:blank",""]`)); ok {
		t.Error("a blank page was given an address")
	}
	if _, _, ok := pageAddress(context.Background(), "ws://127.0.0.1:1/none"); ok {
		t.Error("a page that cannot be reached was given an address")
	}
}
