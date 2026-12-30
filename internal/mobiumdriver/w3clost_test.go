package mobiumdriver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// hangUp is a server that takes a request and closes the connection.
func hangUp(t *testing.T) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
			c.Close()
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

// A request with no answer says whether the device went, and never that it
// reached nothing: a tap may have landed. CHALLENGES 562.
func TestARequestWithNoAnswerSaysWhetherTheDeviceIsLost(t *testing.T) {
	c := newW3CClient(5 * time.Second)
	c.setBase(hangUp(t))
	asked := 0
	// What device.Select answers with, which marks the call safe to repeat.
	gone := mobiumerr.New(mobiumerr.NoDevice, "it is gone — boot it, then retry").WithRemedy("boot it, then retry").WithDetail(device.ReachedKey, false)
	gone.Retryable = true
	c.lost = func(context.Context) error { asked++; return gone }

	err := c.do(context.Background(), http.MethodPost, "/session/x/actions", nil, nil)
	e, ok := mobiumerr.As(err)
	if !ok || e.Code != mobiumerr.DeviceNotReady || !strings.HasPrefix(e.Remedy, "boot it; read the screen") || !strings.Contains(e.Message, "may have been done") || !strings.Contains(e.Message, "it is gone") {
		t.Fatalf("err = %#v, want device_not_ready saying what was lost", err)
	}
	if strings.Contains(e.Message+e.Remedy, "then retry") {
		t.Errorf("a call that may have been done was told to retry: %q, %q", e.Message, e.Remedy)
	}
	if device.Unreached(err) || e.Retryable {
		t.Error("a call that may have been done was marked safe to make again")
	}

	c.lost = func(context.Context) error { asked++; return nil }
	if got := mobiumerr.CodeOf(c.do(context.Background(), http.MethodGet, "/source", nil, nil)); got != mobiumerr.DeviceServer {
		t.Errorf("a server that hung up on a device still there: %s, want device_server", got)
	}

	// A caller that gave up, a health check and a session's end do not ask.
	asked = 0
	done, cancel := context.WithCancel(context.Background())
	cancel()
	_ = c.do(done, http.MethodGet, "/source", nil, nil)
	c.ready(context.Background())
	c.sessionID = "x"
	c.closeSession(context.Background())
	if asked != 0 {
		t.Errorf("asked about the device %d times where nobody waits for the answer", asked)
	}
}

// A server that answers with an error is a device that is there.
func TestAnErrorFromTheServerIsNotALostDevice(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"value":{"error":"no such element","message":"none"}}`))
	}))
	defer s.Close()
	c := newW3CClient(5 * time.Second)
	c.setBase(s.URL)
	c.lost = func(context.Context) error { t.Error("asked whether the device is lost"); return nil }
	if got := mobiumerr.CodeOf(c.do(context.Background(), http.MethodGet, "/element", nil, nil)); got != mobiumerr.NoSuchElement {
		t.Errorf("code = %s", got)
	}
}

func TestEveryDriverCanSayItsDeviceIsLost(t *testing.T) {
	for name, c := range map[string]*w3cClient{
		"android":   NewUIA2(&device.ADB{}).w3c,
		"simulator": NewWDA(&device.Simctl{}).w3c,
		"iPhone":    NewWDAPhone(&device.Devicectl{}).w3c,
	} {
		if c.lost == nil {
			t.Errorf("%s: nothing asks whether the device is lost", name)
		}
	}
}
