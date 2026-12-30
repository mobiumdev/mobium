package agent

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/device"
)

// The end of a session names what it put back and what it could not. It said
// "anything it changed for the session is put back" whatever the restores
// came to, and with a device left in dark mode. CHALLENGES 563.
func TestASessionsEndSaysWhatItPutBack(t *testing.T) {
	end := func(s *session) (string, SessionView) {
		t.Helper()
		h := NewHandlers()
		h.sessions["fake"] = s
		res, err := h.sessionEnd(map[string]interface{}{})
		if err != nil {
			t.Fatal(err)
		}
		return textOf(res), res.StructuredContent.(SessionView)
	}
	works := func(context.Context) error { return nil }
	fails := func(context.Context) error { return errors.New("the device\nhas gone") }

	text, view := end(&session{dev: fakeDevice(), driver: &themeDriver{mode: "dark"}, backend: BackendUIA2})
	if strings.Contains(text, "put back") || view.PutBack != nil || view.NotPutBack != nil {
		t.Errorf("nothing was put back, and it said %q, %+v", text, view)
	}

	text, view = end(&session{dev: fakeDevice(), driver: &themeDriver{mode: "dark"}, backend: BackendUIA2,
		orientUndo: works, axUndo: map[string]device.AXUndo{"text_scale": works, "bold_text": fails}})
	if !slices.Equal(view.PutBack, []string{"orientation", "text_scale"}) {
		t.Errorf("put back = %q", view.PutBack)
	}
	if !slices.Equal(view.NotPutBack, []string{"bold_text (the device has gone)"}) {
		t.Errorf("not put back = %q", view.NotPutBack)
	}
	if !strings.Contains(text, "; put back: orientation, text_scale; NOT put back: bold_text (the device has gone)") {
		t.Errorf("text = %q", text)
	}
}
