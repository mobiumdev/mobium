package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/uitree"
	"github.com/mobiumdev/mobium/internal/webview"
)

// chromeTree is Chrome 158's tree on a 1008x2244 phone, with no WebView:
// the compositor's view, and the toolbar and bottom bar when given.
func chromeTree(t *testing.T, w, h, holderTop, toolbarBottom, chinTop int) *uitree.Tree {
	t.Helper()
	node := func(id string, x1, y1, x2, y2 int) string {
		return fmt.Sprintf(`<node class="android.widget.FrameLayout" package="com.android.chrome" resource-id="com.android.chrome:id/%s" bounds="[%d,%d][%d,%d]" displayed="true">`, id, x1, y1, x2, y2)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><hierarchy rotation="0">`)
	b.WriteString(node("content", 0, 0, w, h))
	b.WriteString(node("compositor_view_holder", 0, holderTop, w, h) + `</node>`)
	if toolbarBottom > 0 {
		b.WriteString(node("control_container", 0, holderTop, w, toolbarBottom) + `</node>`)
	}
	if chinTop > 0 {
		b.WriteString(node("edge_to_edge_bottom_chin", 0, chinTop, w, h) + `</node>`)
	}
	b.WriteString(`</node></hierarchy>`)
	tree, err := uitree.ParseAndroid([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// The three layouts measured on the Pixel 8 Pro (CHALLENGES 473).
func TestAChromePageIsPlacedByChromesOwnFrame(t *testing.T) {
	for _, c := range []struct {
		name                           string
		w, h, holderTop, toolbar, chin int
		cssW, cssH                     float64
		wantTop                        int
	}{
		{"portrait, toolbar shown", 1008, 2244, 113, 241, 2190, 448, 867.11, 241},
		{"portrait, toolbar scrolled away", 1008, 2244, 113, 0, 2190, 448, 947.11, 113},
		{"landscape, toolbar shown", 2131, 1008, 63, 191, 954, 947.11, 340, 191},
	} {
		f := chromePageFrame(chromeTree(t, c.w, c.h, c.holderTop, c.toolbar, c.chin),
			&webview.Metrics{CSSWidth: c.cssW, CSSHeight: c.cssH})
		if f == nil {
			t.Errorf("%s: no frame", c.name)
			continue
		}
		if f.OriginY != c.wantTop {
			t.Errorf("%s: page placed at y %d, want %d", c.name, f.OriginY, c.wantTop)
		}
	}
}

// A viewport no candidate matches is refused, not fitted.
func TestAChromePageThatFitsNoFrameIsRefused(t *testing.T) {
	f := chromePageFrame(chromeTree(t, 1008, 2244, 113, 241, 2190),
		&webview.Metrics{CSSWidth: 448, CSSHeight: 700})
	if f != nil {
		t.Errorf("a 700-pixel viewport was placed at y %d", f.OriginY)
	}
}
