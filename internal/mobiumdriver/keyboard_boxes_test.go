package mobiumdriver

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// codeBoxes are a code's secure boxes on iOS, which may share a name or have
// none. One key moves the focus on, or gives the box typed into a new id.
type codeBoxes struct {
	name         string
	moves, loses bool
	keys         int
}

func (f *codeBoxes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	p, typed, value := r.URL.Path, f.keys > 0, "null"
	first := strings.Contains(p, "/ONE/") || strings.Contains(p, "/ONE-AGAIN/")
	switch {
	case strings.HasSuffix(p, "/element/active"):
		value = `{"ELEMENT":"ONE"}`
		if typed && f.moves {
			value = `{"ELEMENT":"TWO"}`
		} else if typed {
			value = `{"ELEMENT":"ONE-AGAIN"}`
		}
	case strings.HasSuffix(p, "/keys"), strings.HasSuffix(p, "/value") && r.Method == http.MethodPost:
		f.keys++
	case strings.HasSuffix(p, "/attribute/name"):
		value = fmt.Sprintf("%q", f.name)
	case strings.HasSuffix(p, "/attribute/type"):
		value = `"XCUIElementTypeSecureTextField"`
	case strings.HasSuffix(p, "/rect"):
		value = fmt.Sprintf(`{"x":%d,"y":100,"width":40,"height":40}`, map[bool]int{true: 10, false: 60}[first])
	case strings.HasSuffix(p, "/attribute/value"):
		value = `""`
		if first && typed && !f.loses {
			value = `"•"`
		}
	}
	fmt.Fprintf(w, `{"value":%s}`, value)
}

func TestACodesBoxIsTypedIntoOnce(t *testing.T) {
	for _, name := range []string{"PIN digit", ""} {
		for _, c := range []struct{ moves, loses, ok bool }{{true, false, true}, {true, true, false}, {false, false, true}} {
			f := &codeBoxes{name: name, moves: c.moves, loses: c.loses}
			srv := httptest.NewServer(f)
			client := newW3CClient(5 * time.Second)
			client.setBase(srv.URL)
			client.sessionID = "S1"
			_, err := (&WDA{w3c: client, scale: 1}).TypeIntoFocus(context.Background(), "7")
			srv.Close()
			if (err == nil) != c.ok || f.keys != 1 {
				t.Errorf("name %q, %+v: typed %d times, %v", name, c, f.keys, err)
			}
		}
	}
}
