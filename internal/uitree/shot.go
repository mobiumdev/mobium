package uitree

import (
	"bytes"
	"image"
	_ "image/png" // the format DecodeShot reads

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// maxShotPixels is twice an 8K screen.
const maxShotPixels = 64 << 20

// DecodeShot reads a device's screenshot. Its header says how much memory to
// ask for, so the size is checked first.
func DecodeShot(shot []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(shot))
	if err != nil {
		return nil, mobiumerr.Wrap(mobiumerr.DeviceServer, err, "read the screenshot's size")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxShotPixels/cfg.Height {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "the screenshot says it is %dx%d, which no screen is", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(shot))
	if err != nil {
		return nil, mobiumerr.Wrap(mobiumerr.DeviceServer, err, "read the screenshot")
	}
	return img, nil
}
