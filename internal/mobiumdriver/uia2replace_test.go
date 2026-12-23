package mobiumdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/uitree"
)

// addingServer holds one focused field, and adds to it what it is not asked to
// replace, as UiAutomator2's server does once a cleared field reads empty.
type addingServer struct{ text string }

func (s *addingServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	value, p := "null", r.URL.Path
	switch {
	case strings.HasSuffix(p, "/keys"), strings.HasSuffix(p, "/value"):
		var body struct {
			Text    string
			Replace bool
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.Replace {
			s.text = ""
		}
		s.text += body.Text
	case strings.HasSuffix(p, "/element/active"), strings.HasSuffix(p, "/element"):
		value = `{"ELEMENT":"F"}`
	case strings.HasSuffix(p, "/attribute/focused"):
		value = `"true"`
	case strings.HasSuffix(p, "/text"):
		value = fmt.Sprintf("%q", s.text)
	}
	fmt.Fprintf(w, `{"value":%s}`, value)
}

func TestUIA2AsksToReplace(t *testing.T) {
	field := &addingServer{text: "again"}
	srv := httptest.NewServer(field)
	defer srv.Close()
	c := newW3CClient(5 * time.Second)
	c.setBase(srv.URL)
	c.sessionID = "S1"
	u := &UIA2{w3c: c}
	if _, err := u.TypeIntoFocus(context.Background(), "more"); err != nil || field.text != "againmore" {
		t.Errorf("typed at the focus: %q, %v", field.text, err)
	}
	n := &uitree.Node{TestID: "a:id/f", Class: "android.widget.EditText", Focused: true}
	if err := u.SetText(context.Background(), n, "new"); err != nil || field.text != "new" {
		t.Errorf("set: %q, %v", field.text, err)
	}
}
