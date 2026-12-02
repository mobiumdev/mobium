package mobiumdriver

import (
	"context"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// A real iPhone was refused in a simulator's terms: simctl, and a setting
// on the Mac. A phone's network is its own. CHALLENGES 450.
func TestIOSNetworkRefusalNamesTheDevice(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name      string
		d         *WDA
		want, not string
	}{
		{"a simulator", &WDA{}, "simctl has no network command", "devicectl"},
		{"an iPhone", &WDA{phone: &device.Devicectl{}}, "devicectl has no network command", "simctl"},
	} {
		_, shape := c.d.Shape(ctx, 300, 0, 0)
		for _, err := range []error{shape, c.d.SetOffline(ctx, true)} {
			msg := err.Error()
			if mobiumerr.CodeOf(err) != mobiumerr.Unsupported || !strings.Contains(msg, c.want) || strings.Contains(msg, c.not) {
				t.Errorf("%s: %v", c.name, err)
			}
		}
	}
}
