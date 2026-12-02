package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumdriver"
)

// placeDriver is iOS placing a device: a set, a clear and a route, none read
// back. phone makes it a real iPhone.
type placeDriver struct {
	fakeDriver
	phone  bool
	calls  []string
	placed bool
}

func (d *placeDriver) OnPhone() bool { return d.phone }
func (d *placeDriver) SetLocation(ctx context.Context, lat, lon float64) error {
	d.calls, d.placed = append(d.calls, "set"), true
	return nil
}
func (d *placeDriver) ClearLocation(ctx context.Context) error {
	d.calls, d.placed = append(d.calls, "clear"), false
	return nil
}
func (d *placeDriver) StartRoute(ctx context.Context, pts []device.Point, speed float64) error {
	d.calls, d.placed = append(d.calls, "route"), true
	return nil
}

var (
	_ mobiumdriver.Geolocation = (*placeDriver)(nil)
	_ mobiumdriver.RouteRunner = (*placeDriver)(nil)
)

func callLocation(t *testing.T, h *Handlers, s *session, args map[string]interface{}) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	res, err := h.locationOn(ctx, s, args)
	if err != nil {
		t.Fatal(err)
	}
	return textOf(res)
}

// A phone's simulated position is its owner's location: the session's end
// clears it, after a set and after a route that has finished. A simulator's
// is left as the session set it. CHALLENGES 454.
func TestAPhoneLocationIsClearedWhenTheSessionEnds(t *testing.T) {
	h := NewHandlers()
	for _, args := range []map[string]interface{}{
		{"latitude": -33.8688, "longitude": 151.2093},
		{"waypoints": []interface{}{"37.7749,-122.4194", "37.7750,-122.4195"}, "speed": 1000.0},
	} {
		d := &placeDriver{phone: true}
		s := &session{dev: fakeDevice(), driver: d, backend: BackendWDA}
		if msg := callLocation(t, h, s, args); !strings.Contains(msg, "cleared when the session ends") {
			t.Errorf("the answer does not say it is cleared: %q", msg)
		}
		s.close()
		if d.placed {
			t.Errorf("%v: the phone was left placed: %v", args, d.calls)
		}
	}

	d := &placeDriver{phone: true}
	s := &session{dev: fakeDevice(), driver: d, backend: BackendWDA}
	callLocation(t, h, s, map[string]interface{}{"latitude": 1.0, "longitude": 2.0})
	if msg := callLocation(t, h, s, map[string]interface{}{"clear": true}); !strings.Contains(msg, "real fix") {
		t.Errorf("a phone's clear does not say the fix lingers: %q", msg)
	}
	s.close()
	if strings.Join(d.calls, " ") != "set clear" {
		t.Errorf("a phone cleared by hand was cleared again: %v", d.calls)
	}

	sim := &placeDriver{}
	s = &session{dev: fakeDevice(), driver: sim, backend: BackendWDA}
	if msg := callLocation(t, h, s, map[string]interface{}{"latitude": 1.0, "longitude": 2.0}); strings.Contains(msg, "session ends") {
		t.Errorf("a simulator's answer speaks of a phone: %q", msg)
	}
	s.close()
	if !sim.placed {
		t.Errorf("a simulator's location was cleared at the end: %v", sim.calls)
	}
}
