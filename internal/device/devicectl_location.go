package device

import (
	"context"
	"encoding/json"
	"os"
	"strconv"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// A phone's simulated location through Xcode 27.1's devicectl (CHALLENGES
// 454). There is no get: what an app reads is the only evidence.

// SimulateLocation places the phone at a coordinate until it is cleared. A
// negative value is given with "=", or devicectl reads it as an option.
func (d *Devicectl) SimulateLocation(ctx context.Context, lat, lon float64) error {
	_, err := d.run(ctx, "device", "simulate", "location", "coordinate", "--device", d.Phone.UDID,
		"--latitude="+strconv.FormatFloat(lat, 'f', -1, 64), "--longitude="+strconv.FormatFloat(lon, 'f', -1, 64))
	return err
}

// ClearLocation ends any simulated location or route. The phone reported
// the last simulated fix until a real one arrived, about 10 s later.
func (d *Devicectl) ClearLocation(ctx context.Context) error {
	_, err := d.run(ctx, "device", "simulate", "location", "clear", "--device", d.Phone.UDID)
	return err
}

// devicectlRoute is `simulate location route`'s --route-file: a position
// every interval seconds, moving at speed meters a second.
type devicectlRoute struct {
	Mode      string              `json:"mode"`
	Interval  float64             `json:"interval"`
	Speed     float64             `json:"speed"`
	Waypoints []devicectlWaypoint `json:"waypoints"`
}

type devicectlWaypoint struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// SimulateRoute moves the phone along waypoints at speedMPS, a position a
// second, which the phone interpolates itself. The route goes in a file,
// deleted after, so no coordinate is read as an option.
func (d *Devicectl) SimulateRoute(ctx context.Context, pts []Point, speedMPS float64) error {
	if len(pts) < 2 {
		return mobiumerr.New(mobiumerr.InvalidArgument, "a route needs at least two waypoints, got %d", len(pts))
	}
	r := devicectlRoute{Mode: "interval", Interval: 1, Speed: speedMPS}
	for _, p := range pts {
		r.Waypoints = append(r.Waypoints, devicectlWaypoint{p.Lat, p.Lon})
	}
	body, err := json.Marshal(r)
	if err != nil {
		return mobiumerr.New(mobiumerr.Internal, "encode a route: %w", err)
	}
	f, err := os.CreateTemp("", "mobium-route-*.json")
	if err != nil {
		return mobiumerr.New(mobiumerr.Internal, "write a route file: %w", err)
	}
	defer os.Remove(f.Name())
	_, werr := f.Write(body)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return mobiumerr.New(mobiumerr.Internal, "write a route file: %w", werr)
	}
	_, err = d.run(ctx, "device", "simulate", "location", "route", "--device", d.Phone.UDID, "--route-file", f.Name())
	return err
}
