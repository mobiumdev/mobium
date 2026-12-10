package agent

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// toastDriver answers each read of the queue with the next of reads, then
// the last one again.
type toastDriver struct {
	mu    sync.Mutex
	reads [][]device.Toast
	n     int
	phone bool
}

func (d *toastDriver) Snapshot(ctx context.Context) (*uitree.Tree, error) { return nil, nil }
func (d *toastDriver) Screenshot(ctx context.Context) ([]byte, error)     { return nil, nil }
func (d *toastDriver) Tap(ctx context.Context, x, y int) error            { return nil }
func (d *toastDriver) Name() string                                       { return "fake" }
func (d *toastDriver) Toasts(ctx context.Context, app string) ([]device.Toast, error) {
	if app == "" && d.phone {
		return nil, mobiumdriver.PrivateToastsError()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	list := d.reads[min(d.n, len(d.reads)-1)]
	d.n++
	out := []device.Toast{}
	for _, t := range list {
		if app == "" || t.Package == app {
			out = append(out, t)
		}
	}
	return out, nil
}

func callToasts(t *testing.T, d *toastDriver, args map[string]interface{}) (*ToolsCallResult, error) {
	t.Helper()
	h := NewHandlers()
	s := &session{dev: fakeDevice(), driver: d, backend: BackendUIA2}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return h.toastsOn(ctx, s, args)
}

func TestToastsListsEachWithItsApp(t *testing.T) {
	d := &toastDriver{reads: [][]device.Toast{{
		{Package: "com.example.shop", Text: "Added to cart"},
		{Package: "com.example.chat", Text: "Two\nlines"},
	}}}
	res, err := callToasts(t, d, map[string]interface{}{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "com.example.shop — Added to cart\ncom.example.chat — Two lines"; textOf(res) != want {
		t.Errorf("text = %q, want %q", textOf(res), want)
	}
}

// A toast raised after the call began is found by waiting for it.
func TestToastsWaitsForTheText(t *testing.T) {
	d := &toastDriver{reads: [][]device.Toast{
		{},
		{{Package: "com.example.shop", Text: "Saving"}},
		{{Package: "com.example.shop", Text: "Saved draft 42"}},
	}}
	res, err := callToasts(t, d, map[string]interface{}{"text": "draft 42"})
	if err != nil {
		t.Fatal(err)
	}
	if textOf(res) != "com.example.shop — Saved draft 42" {
		t.Errorf("text = %q", textOf(res))
	}
}

// A wait that finds nothing times out, naming the toasts it did see.
func TestToastsWaitTimesOutNamingWhatItSaw(t *testing.T) {
	d := &toastDriver{reads: [][]device.Toast{{{Package: "com.example.shop", Text: "Saving"}}}}
	_, err := callToasts(t, d, map[string]interface{}{"text": "Saved", "timeout_ms": 250})
	if mobiumerr.CodeOf(err) != mobiumerr.Timeout || !strings.Contains(err.Error(), "com.example.shop — Saving") {
		t.Fatalf("err = %v", err)
	}
}

// A real phone's toasts are its owner's: read one app's, or nothing.
func TestToastsOnAPhoneNeedApp(t *testing.T) {
	d := &toastDriver{phone: true, reads: [][]device.Toast{{
		{Package: "com.example.shop", Text: "Added to cart"},
		{Package: "com.example.chat", Text: "owner's message"},
	}}}
	for _, args := range []map[string]interface{}{{}, {"text": "Added"}} {
		_, err := callToasts(t, d, args)
		if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
			t.Fatalf("%v: err = %v", args, err)
		}
	}
	res, err := callToasts(t, d, map[string]interface{}{"app": "com.example.shop"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(textOf(res), "owner's message") || !strings.Contains(textOf(res), "Added to cart") {
		t.Errorf("text = %q", textOf(res))
	}
}

func TestToastsRefusesABadTimeout(t *testing.T) {
	d := &toastDriver{reads: [][]device.Toast{{}}}
	for _, ms := range []int{0, 120001} {
		if _, err := callToasts(t, d, map[string]interface{}{"text": "x", "timeout_ms": ms}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
			t.Errorf("timeout_ms %d: err = %v", ms, err)
		}
	}
}
