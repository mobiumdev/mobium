package device

import (
	"context"
)

// A phone's orientation through Xcode 27.1's devicectl: `device orientation
// set` turns it. Its `get` reported the rotation lock off with it on, so it is
// not read (CHALLENGES 453).

// SetOrientation sets the phone's orientation, in devicectl's names:
// portrait, portraitUpsideDown, landscapeLeft or landscapeRight.
func (d *Devicectl) SetOrientation(ctx context.Context, orientation string) error {
	_, err := d.run(ctx, "device", "orientation", "set", "--device", d.Phone.UDID, orientation)
	return err
}
