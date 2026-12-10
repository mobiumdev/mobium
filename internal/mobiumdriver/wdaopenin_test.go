package mobiumdriver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A link given to one app sends its bundle id; an app not installed is
// named as that, from WebDriverAgent's code 4.
func TestOpenURLInSendsTheBundleAndNamesAMissingApp(t *testing.T) {
	var sent map[string]interface{}
	installed := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewDecoder(r.Body).Decode(&sent)
		if !installed {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"value":{"error":"unknown error","message":"Error Domain=FBSOpenApplicationServiceErrorDomain Code=4 \"The request to open \\\"x\\\" failed.\""}}`))
			return
		}
		w.Write([]byte(`{"value":null}`))
	}))
	defer srv.Close()
	c := newW3CClient(5 * time.Second)
	c.setBase(srv.URL)
	c.sessionID = "S1"
	w := &WDA{w3c: c, scale: 1}
	if err := w.OpenURLIn(context.Background(), "https://example.com", "dev.mobium.shop"); err != nil {
		t.Fatal(err)
	}
	if sent["bundleId"] != "dev.mobium.shop" || sent["url"] != "https://example.com" {
		t.Errorf("sent %v", sent)
	}
	installed = false
	err := w.OpenURLIn(context.Background(), "shop://cart", "dev.mobium.gone")
	if err == nil || !strings.Contains(err.Error(), "dev.mobium.gone is not installed") {
		t.Errorf("got %v", err)
	}
}
