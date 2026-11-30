package uitree

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// MaskPNG paints each area of a screenshot black, in the screenshot's
// pixels, and returns it as a PNG again (CHALLENGES 425).
func MaskPNG(shot []byte, areas []Rect) ([]byte, error) {
	if len(areas) == 0 {
		return shot, nil
	}
	src, err := png.Decode(bytes.NewReader(shot))
	if err != nil {
		return nil, mobiumerr.Wrap(mobiumerr.DeviceServer, err, "read the screenshot to mask it")
	}
	img := image.NewRGBA(src.Bounds())
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)
	black := image.NewUniform(color.Black)
	for _, a := range areas {
		r := image.Rect(a.X1, a.Y1, a.X2, a.Y2).Intersect(img.Bounds())
		draw.Draw(img, r, black, image.Point{}, draw.Src)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, mobiumerr.Wrap(mobiumerr.Internal, err, "write the masked screenshot")
	}
	return out.Bytes(), nil
}
