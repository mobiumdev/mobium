package agent

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"

	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// halfScreenshot is the screenshot an agent gets by default: half the
// width and height, a quarter of the image tokens. Measured on Opus 5.5,
// it read every word and hit every tap that full size did (CHALLENGES
// 492). Each pixel is the average of a 2x2 block; an odd last row or
// column averages what it has.
func halfScreenshot(full []byte) (half []byte, w, h, fullW, fullH int, err error) {
	src, err := uitree.DecodeShot(full)
	if err != nil {
		return nil, 0, 0, 0, 0, mobiumerr.New(mobiumerr.DeviceServer, "the device's screenshot is not a PNG Mobium can read: %v", err)
	}
	b := src.Bounds()
	fullW, fullH = b.Dx(), b.Dy()
	w, h = (fullW+1)/2, (fullH+1)/2
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, bl, a, n uint32
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					sx, sy := b.Min.X+2*x+dx, b.Min.Y+2*y+dy
					if sx >= b.Max.X || sy >= b.Max.Y {
						continue
					}
					pr, pg, pb, pa := src.At(sx, sy).RGBA()
					r, g, bl, a, n = r+pr, g+pg, bl+pb, a+pa, n+1
				}
			}
			i := dst.PixOffset(x, y)
			alpha := a / n
			if alpha == 0 {
				continue
			}
			dst.Pix[i+0] = uint8((r / n) * 0xffff / alpha >> 8)
			dst.Pix[i+1] = uint8((g / n) * 0xffff / alpha >> 8)
			dst.Pix[i+2] = uint8((bl / n) * 0xffff / alpha >> 8)
			dst.Pix[i+3] = uint8(alpha >> 8)
		}
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, dst); err != nil {
		return nil, 0, 0, 0, 0, mobiumerr.New(mobiumerr.Internal, "encode the half-size screenshot: %v", err)
	}
	return out.Bytes(), w, h, fullW, fullH, nil
}

// HalfScreenshotNote goes beside a half-size screenshot: a point read off
// the image is half the device pixels app_tap takes. at is where a desktop's
// window is, nil for a whole screen.
func HalfScreenshotNote(w, h, fullW, fullH int, at *PointView) string {
	of, how := "screen's", "are screen pixels, twice this image's"
	if at != nil {
		of = "front window's"
		how = fmt.Sprintf("are screen pixels: twice this image's, plus %d and %d, where the window is", at.X, at.Y)
	}
	return fmt.Sprintf("half size: this image is %dx%d of the %s %dx%d pixels. "+
		"A tap's or another gesture's x and y %s. "+
		"The whole size is size full, or a CLI screenshot without --half", w, h, of, fullW, fullH, how)
}

// WindowScreenshotNote goes beside a desktop's full-size screenshot.
func WindowScreenshotNote(at PointView) string {
	return fmt.Sprintf("window: this image is the front window. A tap's or another gesture's x and y are "+
		"screen pixels: this image's, plus %d and %d, where the window is", at.X, at.Y)
}

// pictureOf is a driver's screenshot and, where that is a desktop's window
// and not the whole screen, the place of its top-left corner on the screen.
func pictureOf(ctx context.Context, d mobiumdriver.Driver) ([]byte, *PointView, error) {
	w, ok := d.(mobiumdriver.WindowShooter)
	if !ok {
		png, err := d.Screenshot(ctx)
		return png, nil, err
	}
	png, x, y, err := w.WindowShot(ctx)
	return png, &PointView{X: x, Y: y}, err
}
