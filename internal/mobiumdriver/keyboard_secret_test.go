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

// pinForm is a form whose secure PIN field may hand focus to a plain one as
// the PIN arrives, or say that it is secure only then, as a Flutter field does.
type pinForm struct {
	moves, secureLate bool
	lands             string
	keys              int
}

func (f *pinForm) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	p, typed := r.URL.Path, f.keys > 0
	value := "null"
	pin := strings.Contains(p, "/PIN/")
	held := ""
	if pin && typed {
		held = f.lands
	}
	switch {
	case strings.HasSuffix(p, "/element/active"):
		value = `{"ELEMENT":"PIN"}`
		if f.moves && typed {
			value = `{"ELEMENT":"CITY"}`
		}
	case strings.HasSuffix(p, "/keys"), strings.HasSuffix(p, "/value") && r.Method == http.MethodPost:
		f.keys++
	case strings.HasSuffix(p, "/attribute/focused"):
		value = `"true"`
	case strings.HasSuffix(p, "/attribute/name"), strings.HasSuffix(p, "/attribute/resource-id"):
		value = map[bool]string{true: `"pin"`, false: `"city"`}[pin]
	case strings.HasSuffix(p, "/attribute/password"):
		value = fmt.Sprintf(`"%t"`, pin)
	case strings.HasSuffix(p, "/attribute/type"):
		value = `"XCUIElementTypeTextField"`
		if pin && (typed || !f.secureLate) {
			value = `"XCUIElementTypeSecureTextField"`
		}
	case strings.HasSuffix(p, "/attribute/value"), strings.HasSuffix(p, "/text"):
		value = fmt.Sprintf("%q", held)
	}
	fmt.Fprintf(w, `{"value":%s}`, value)
}

// What is typed into a password field is in no result's plain value and in no
// error, and is never typed again into the field focus moved to
// (CHALLENGES 513).
func TestAPasswordTypedAtTheFocusIsNotGivenAway(t *testing.T) {
	for _, c := range []struct {
		name string
		form pinForm
		ok   bool
	}{
		{"took it and moved on", pinForm{moves: true, lands: "4821"}, true},
		{"lost some and moved on", pinForm{moves: true, lands: "48"}, false},
		{"secure once filled", pinForm{secureLate: true, lands: "••••"}, true},
	} {
		for _, platform := range []string{"ios", "android"} {
			if platform == "android" && c.form.secureLate {
				continue
			}
			form := c.form
			srv := httptest.NewServer(&form)
			client := newW3CClient(5 * time.Second)
			client.setBase(srv.URL)
			client.sessionID = "S1"
			typer := interface {
				TypeIntoFocus(context.Context, string) (*FocusedField, error)
			}(&UIA2{w3c: client})
			if platform == "ios" {
				typer = &WDA{w3c: client, scale: 1}
			}
			f, err := typer.TypeIntoFocus(context.Background(), "4821")
			srv.Close()
			if (err == nil) != c.ok || err != nil && strings.Contains(err.Error(), "48") {
				t.Errorf("%s, %s: %v", platform, c.name, err)
			}
			if f == nil || !f.Password || f.ID != "pin" {
				t.Errorf("%s, %s: reported %+v, want the PIN field, as a password", platform, c.name, f)
			}
			if form.keys != 1 {
				t.Errorf("%s, %s: typed %d times, want once", platform, c.name, form.keys)
			}
		}
	}
}
