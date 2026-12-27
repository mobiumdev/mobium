package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// testPNG is a w x h PNG whose pixel (x, y) has red 40*x and green 40*y.
func testPNG(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: uint8(40 * x), G: uint8(40 * y), B: 200, A: 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// CHALLENGES 492.
func TestAHalfScreenshotAveragesEachBlock(t *testing.T) {
	half, w, h, fw, fh, err := halfScreenshot(testPNG(5, 3))
	if err != nil {
		t.Fatal(err)
	}
	if w != 3 || h != 2 || fw != 5 || fh != 3 {
		t.Fatalf("size %dx%d of %dx%d, want 3x2 of 5x3", w, h, fw, fh)
	}
	img, _ := png.Decode(bytes.NewReader(half))
	if b := img.Bounds(); b.Dx() != 3 || b.Dy() != 2 {
		t.Fatalf("the PNG is %v", b)
	}
	for _, c := range []struct{ x, y, r, g int }{
		{0, 0, 20, 20},  // the average of reds 0, 40 and greens 0, 40
		{2, 0, 160, 20}, // the odd last column: x=4 alone
		{2, 1, 160, 80}, // and the odd last row: y=2 alone
	} {
		r, g, b, a := img.At(c.x, c.y).RGBA()
		if int(r>>8) != c.r || int(g>>8) != c.g || b>>8 != 200 || a>>8 != 255 {
			t.Errorf("pixel %d,%d = %d,%d,%d,%d, want %d,%d,200,255", c.x, c.y, r>>8, g>>8, b>>8, a>>8, c.r, c.g)
		}
	}
	if _, _, _, _, _, err := halfScreenshot([]byte("not a png")); err == nil {
		t.Error("a screenshot that is not a PNG was halved")
	}
}

func TestAnAgentGetsAHalfSizeScreenshotUnlessItAsksForFull(t *testing.T) {
	h, _ := withBox(t)
	size := func(res *ToolsCallResult) (int, int, string) {
		var w, ht int
		for _, c := range res.Content {
			if c.Type == "image" {
				raw, _ := base64.StdEncoding.DecodeString(c.Data)
				cfg, _ := png.DecodeConfig(bytes.NewReader(raw))
				w, ht = cfg.Width, cfg.Height
			}
		}
		return w, ht, resultText(res)
	}
	res, err := h.Call("app_screenshot", map[string]interface{}{})
	if err != nil {
		t.Fatal(err)
	}
	if w, ht, text := size(res); w != 3 || ht != 2 || !strings.Contains(text, "3x2 of the screen's 5x3") || !strings.Contains(text, "twice") {
		t.Errorf("default: %dx%d, %q", w, ht, text)
	}
	res, err = h.Call("app_screenshot", map[string]interface{}{"size": "full"})
	if err != nil {
		t.Fatal(err)
	}
	if w, ht, text := size(res); w != 5 || ht != 3 || text != "" {
		t.Errorf("full: %dx%d, %q", w, ht, text)
	}
	if _, err := h.Call("app_screenshot", map[string]interface{}{"size": "quarter"}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("size quarter: %v", err)
	}
}

func TestASavedScreenshotIsWholeUnlessAskedForHalf(t *testing.T) {
	h, _ := withBox(t)
	dir := t.TempDir()
	for _, c := range []struct {
		size     string
		w, ht    int
		withNote bool
	}{{"", 5, 3, false}, {"half", 3, 2, true}, {"full", 5, 3, false}} {
		path := filepath.Join(dir, "shot-"+c.size+".png")
		args := map[string]interface{}{"path": path}
		if c.size != "" {
			args["size"] = c.size
		}
		res, err := h.Call("app_screenshot", args)
		if err != nil {
			t.Fatal(err)
		}
		f, _ := os.Open(path)
		cfg, _ := png.DecodeConfig(f)
		f.Close()
		if cfg.Width != c.w || cfg.Height != c.ht || strings.Contains(resultText(res), "half size:") != c.withNote {
			t.Errorf("size %q saved %dx%d: %q", c.size, cfg.Width, cfg.Height, resultText(res))
		}
	}
}

// windowDriver is a desktop's: its picture is a window at 200, 160.
type windowDriver struct{ *boxDriver }

func (d windowDriver) WindowShot(ctx context.Context) ([]byte, int, int, error) {
	png, err := d.Screenshot(ctx)
	return png, 200, 160, err
}

// A desktop's picture is its front window. A tap takes the screen's pixels,
// so the answer says where the window is, at either size, and a whole
// screen's says nothing of it (CHALLENGES 540).
func TestAWindowsScreenshotSaysWhereTheWindowIs(t *testing.T) {
	h, d := withBox(t)
	h.sessions["fake"].driver = windowDriver{d}
	for size, want := range map[string]string{
		"half": "twice this image's, plus 200 and 160",
		"full": "this image's, plus 200 and 160",
	} {
		res, err := h.Call("app_screenshot", map[string]interface{}{"size": size})
		if err != nil {
			t.Fatal(err)
		}
		// Through JSON, as the inspector and the CLI get it from the daemon.
		raw, _ := json.Marshal(res)
		var back ToolsCallResult
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		m := back.Content[0].Meta
		if !strings.Contains(resultText(&back), want) || m == nil || m.WindowAt == nil || *m.WindowAt != (PointView{200, 160}) {
			t.Errorf("%s: %q, %+v", size, resultText(&back), m)
		}
		// A structured answer would hide the picture and the note (303).
		if back.StructuredContent != nil {
			t.Errorf("%s: a structured answer beside the image: %v", size, back.StructuredContent)
		}
	}
}
