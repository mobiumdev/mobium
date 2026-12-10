package mobiumdriver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// An app restarted from outside reads as its old process for a while; a read
// waits for the new one, and fails if it never comes. CHALLENGES 495.
func TestSnapshotRereadsAnAppRestartedFromOutside(t *testing.T) {
	stale := `{"value":{"error":"stale element reference","message":"The previously found element \"Application 'dev.mobium.shop'\" is not present in the current view anymore. Original error: Application dev.mobium.shop is not running"}}`
	xml := `<?xml version="1.0" encoding="UTF-8"?><XCUIElementTypeApplication type="XCUIElementTypeApplication" ` +
		`name="x" label="x" enabled="true" visible="true" accessible="false" x="0" y="0" width="390" height="844" ` +
		`bundleId="dev.mobium.shop"/>`
	defer func(was time.Duration) { staleAppWait = was }(staleAppWait)
	staleAppWait = time.Second
	for _, tc := range []struct {
		staleReads int
		wantErr    bool
	}{{0, false}, {1, false}, {3, false}, {1000, true}} {
		var mu sync.Mutex
		reads := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if !strings.HasSuffix(r.URL.Path, "/source") {
				w.Write([]byte(`{"value":null}`))
				return
			}
			reads++
			if reads <= tc.staleReads {
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte(stale))
				return
			}
			b, _ := json.Marshal(map[string]string{"value": xml})
			w.Write(b)
		}))
		c := newW3CClient(5 * time.Second)
		c.setBase(srv.URL)
		c.sessionID = "S1"
		tree, err := (&WDA{w3c: c, scale: 1}).Snapshot(context.Background())
		srv.Close()
		if tc.wantErr {
			if err == nil {
				t.Errorf("%d stale reads: read as %s, want the error", tc.staleReads, tree.Package())
			}
			continue
		}
		if err != nil {
			t.Errorf("%d stale reads: %v", tc.staleReads, err)
		} else if got := tree.Package(); got != "dev.mobium.shop" {
			t.Errorf("%d stale reads: read %s", tc.staleReads, got)
		}
	}
}
