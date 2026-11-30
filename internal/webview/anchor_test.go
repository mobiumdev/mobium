package webview

import (
	"context"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/uitree"
)

type anchorEval struct{ out string }

func (f anchorEval) Evaluate(ctx context.Context, expression string) (string, error) {
	return f.out, nil
}

// host is a WebView 402 points wide at 3x, running the full height of the
// screen as Kiwix's does, holding static texts at their screen frames.
func anchorHost(texts map[string]uitree.Rect) *uitree.Node {
	host := &uitree.Node{Class: "XCUIElementTypeWebView", Bounds: uitree.Rect{X1: 0, Y1: 0, X2: 1206, Y2: 2622}, Displayed: true}
	for label, r := range texts {
		host.Children = append(host.Children, &uitree.Node{Class: "XCUIElementTypeStaticText", Label: label,
			Bounds: r, Displayed: true, Parent: host})
	}
	return host
}

// Where a WebView is taller than its page, two runs of text both trees can
// see give where the page starts: Kiwix's page begins 116 points down, under
// its navigation bar, and the anchors say 348 device pixels. CHALLENGES 248.
func TestAnchorFrameFindsWhereThePageStarts(t *testing.T) {
	host := anchorHost(map[string]uitree.Rect{
		"Hank Crawford":      {X1: 636, Y1: 1281, X2: 900, Y2: 1320},
		"Georgia on My Mind": {X1: 636, Y1: 1170, X2: 960, Y2: 1209},
	})
	page := anchorEval{`{"Texts":{"Hank Crawford":{"X":212,"Y":311},"Georgia on My Mind":{"X":212,"Y":274}},"Boxes":{}}`}
	f, err := AnchorFrame(context.Background(), page, host, &Metrics{CSSWidth: 402, CSSHeight: 758})
	if err != nil {
		t.Fatal(err)
	}
	if f.OriginX != 0 || f.OriginY != 348 || f.Scale != 3 {
		t.Errorf("frame = %+v, want origin (0, 348) at 3x", f)
	}
}

// Anchors that disagree are no answer: the refusal stands.
func TestAnchorFrameRefusesAnchorsThatDisagree(t *testing.T) {
	host := anchorHost(map[string]uitree.Rect{
		"Hank Crawford":      {X1: 636, Y1: 1281, X2: 900, Y2: 1320},
		"Georgia on My Mind": {X1: 636, Y1: 1170, X2: 960, Y2: 1209},
	})
	page := anchorEval{`{"Texts":{"Hank Crawford":{"X":212,"Y":311},"Georgia on My Mind":{"X":212,"Y":100}},"Boxes":{}}`}
	if _, err := AnchorFrame(context.Background(), page, host, &Metrics{CSSWidth: 402, CSSHeight: 758}); err == nil ||
		!strings.Contains(err.Error(), "did not agree") {
		t.Errorf("disagreeing anchors were accepted: %v", err)
	}
	one := anchorHost(map[string]uitree.Rect{"Hank Crawford": {X1: 636, Y1: 1281, X2: 900, Y2: 1320}})
	if _, err := AnchorFrame(context.Background(), page, one, &Metrics{CSSWidth: 402, CSSHeight: 758}); err == nil {
		t.Error("a single run of text was taken as enough to anchor the page")
	}
}

// TestAnchorFrameZoomedOnAField: Safari zoomed in on a focused field, on the
// iOS 27 simulator. The page's text starts off the screen to the left, and
// its native frames are clipped to x 0, so the page script leaves those out;
// the field and the button, matched by name to the page's elements, agree on
// where the page sits. The page's rectangles are already relative to what is
// on screen: the button lands on its native frame's center, and not at
// x 2140 of a screen 1320 wide, where a tap went before (CHALLENGES 429).
func TestAnchorFrameZoomedOnAField(t *testing.T) {
	host := &uitree.Node{Class: "XCUIElementTypeWebView", Bounds: uitree.Rect{X1: 0, Y1: 0, X2: 1320, Y2: 2868}, Displayed: true}
	for _, c := range []struct {
		class, label string
		r            uitree.Rect
	}{
		{"XCUIElementTypeStaticText", "Zoom DOM", uitree.Rect{X1: 0, Y1: 315, X2: 1002, Y2: 540}},
		{"XCUIElementTypeTextField", "Light email", uitree.Rect{X1: 321, Y1: 696, X2: 996, Y2: 789}},
		{"XCUIElementTypeButton", "Light submit", uitree.Rect{X1: 1017, Y1: 696, X2: 1413, Y2: 789}},
	} {
		host.Children = append(host.Children, &uitree.Node{Class: c.class, Label: c.label, Bounds: c.r, Displayed: true, Parent: host})
	}
	page := anchorEval{`{"Texts":{},"Boxes":{"Light email":{"X":74,"Y":117},"Light submit":{"X":233,"Y":117}}}`}
	f, err := AnchorFrame(context.Background(), page, host, &Metrics{CSSWidth: 303, CSSHeight: 547})
	if err != nil {
		t.Fatal(err)
	}
	got := f.ToDevice(233+89.234/2, 117+10, 0, 0)
	if d := got.X1 - (1017+1413)/2; d < -12 || d > 12 {
		t.Errorf("the button's center is at x %d, want about %d, its native frame's", got.X1, (1017+1413)/2)
	}
	if f.Holds(2140, 740) || !f.Holds(got.X1, got.Y1) {
		t.Errorf("the WebView holds 2140: %v, holds the button: %v", f.Holds(2140, 740), f.Holds(got.X1, got.Y1))
	}
}

// TestAnchorFrameCountsTextsAndControlsApart: a link's label is the text
// inside it, and the native tree has both. Counted together, the words were
// seen twice and left out, and Safari's first page, with one heading and one
// link, could not be anchored (CHALLENGES 429).
func TestAnchorFrameCountsTextsAndControlsApart(t *testing.T) {
	host := &uitree.Node{Class: "XCUIElementTypeWebView", Bounds: uitree.Rect{X1: 0, Y1: 0, X2: 1320, Y2: 2868}, Displayed: true}
	link := &uitree.Node{Class: "XCUIElementTypeLink", Label: "Second page", Bounds: uitree.Rect{X1: 30, Y1: 690, X2: 420, Y2: 780}, Displayed: true, Parent: host}
	link.Children = []*uitree.Node{{Class: "XCUIElementTypeStaticText", Label: "Second page", Bounds: uitree.Rect{X1: 30, Y1: 690, X2: 420, Y2: 780}, Displayed: true, Parent: link}}
	host.Children = []*uitree.Node{
		{Class: "XCUIElementTypeStaticText", Label: "First heading", Bounds: uitree.Rect{X1: 30, Y1: 450, X2: 600, Y2: 560}, Displayed: true, Parent: host},
		link,
	}
	page := anchorEval{`{"Texts":{"First heading":{"X":10,"Y":60},"Second page":{"X":10,"Y":115}},"Boxes":{"Second page":{"X":10,"Y":115}}}`}
	if _, err := AnchorFrame(context.Background(), page, host, &Metrics{CSSWidth: 440, CSSHeight: 796}); err != nil {
		t.Errorf("a heading and a link did not anchor the page: %v", err)
	}
}
