package mobiumdriver

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// A real iPhone dropped keys at the server's speed in four fills of four;
// it types at 10 keys a second from the first attempt. A simulator keeps the
// server's speed first.
func TestTypingSpeedOfTheFirstAttempt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		phone bool
		want  interface{}
	}{{"simulator", false, nil}, {"iPhone", true, float64(10)}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.source = miniIOSSource
			d := wdaFor(f)
			if tc.phone {
				d.phone = &device.Devicectl{}
			}
			field := &uitree.Node{TestID: "field", Class: "XCUIElementTypeTextField"}
			if err := d.SetText(context.Background(), field, "1234567"); err != nil {
				t.Fatalf("SetText: %v", err)
			}
			for _, c := range f.calls() {
				if strings.HasSuffix(c.path, "/value") && c.method == http.MethodPost {
					if got := c.body["frequency"]; got != tc.want {
						t.Errorf("frequency = %v, want %v", got, tc.want)
					}
					return
				}
			}
			t.Fatal("nothing was typed")
		})
	}
}
