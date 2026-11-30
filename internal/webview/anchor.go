package webview

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// AnchorFrame finds where a page sits inside a WebView that is taller than
// it, from text both sides can see.
//
// NewFrame refuses a WebView taller than its page, because the page cannot
// say where in it it starts. That was written for mobile Safari, whose chrome
// is composed over a full-screen WebView, and it said an app's own WKWebView
// was unaffected. Kiwix's is not: it runs the full height of the screen,
// under iOS 26's bars, and its page starts below the navigation bar, so
// every tap into a ZIM page was refused (CHALLENGES 248).
//
// The native tree already says where the page's text is on screen: WebKit
// publishes each run of text as a static text with a real frame. A run whose
// words occur once among the WebView's texts, and once in the page, is an
// anchor; its frame against the page's own rectangle for the same words
// gives the page's origin. One anchor could be a coincidence, so two at
// least must agree, within a few device pixels, or the frame is refused as
// before.
func AnchorFrame(ctx context.Context, e evaluator, host *uitree.Node, m *Metrics) (*Frame, error) {
	if host.Bounds.Width() <= 0 || m == nil || m.CSSWidth <= 0 {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "no WebView frame or page viewport to anchor")
	}
	scale := float64(host.Bounds.Width()) / m.CSSWidth

	// A run of text is matched to the page's text node; a button, link or
	// field to the page's element of that name, whose box is the one its
	// accessibility frame gives. Zoomed in on a field, a page may have one
	// whole run of text on screen and two controls (CHALLENGES 429).
	// Counted apart: a link's label is the text inside it, once as each.
	texts, boxes := map[string]uitree.Rect{}, map[string]uitree.Rect{}
	seenText, seenBox := map[string]int{}, map[string]int{}
	var walk func(n *uitree.Node)
	walk = func(n *uitree.Node) {
		for _, c := range n.Children {
			if c.Displayed && !c.Bounds.Empty() {
				words := strings.TrimSpace(c.Label)
				if len([]rune(words)) >= 4 {
					switch c.Class {
					case "XCUIElementTypeStaticText":
						seenText[words]++
						texts[words] = c.Bounds
					case "XCUIElementTypeButton", "XCUIElementTypeLink", "XCUIElementTypeTextField":
						seenBox[words]++
						boxes[words] = c.Bounds
					}
				}
			}
			walk(c)
		}
	}
	walk(host)
	unique := func(m map[string]uitree.Rect, seen map[string]int) []string {
		var out []string
		for w := range m {
			if seen[w] == 1 {
				out = append(out, w)
			}
		}
		sort.Strings(out)
		if len(out) > anchorsAsked {
			out = out[:anchorsAsked]
		}
		return out
	}
	textWords, boxWords := unique(texts, seenText), unique(boxes, seenBox)
	if len(textWords)+len(boxWords) < 2 {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "too few words on the page to anchor it")
	}

	targ, _ := json.Marshal(textWords)
	barg, _ := json.Marshal(boxWords)
	raw, err := e.Evaluate(ctx, fmt.Sprintf(anchorScript, targ, barg))
	if err != nil {
		return nil, err
	}
	var rects struct {
		Texts, Boxes map[string]struct{ X, Y float64 }
	}
	if err := json.Unmarshal([]byte(raw), &rects); err != nil {
		return nil, fmt.Errorf("parse page anchors: %w", err)
	}

	var xs, ys []int
	for _, kind := range []struct {
		page   map[string]struct{ X, Y float64 }
		native map[string]uitree.Rect
	}{{rects.Texts, texts}, {rects.Boxes, boxes}} {
		for w, r := range kind.page {
			n, ok := kind.native[w]
			if !ok {
				continue
			}
			xs = append(xs, n.X1-int((r.X-m.OffsetX)*scale))
			ys = append(ys, n.Y1-int((r.Y-m.OffsetY)*scale))
		}
	}
	x, xok := agreed(xs, scale)
	y, yok := agreed(ys, scale)
	if !xok || !yok {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "the page's text and the WebView's did not agree on "+
			"where the page starts (%d anchors)", len(xs))
	}
	return &Frame{OriginX: x, OriginY: y, Scale: scale, Host: host.Bounds, OffsetX: m.OffsetX, OffsetY: m.OffsetY}, nil
}

// anchorsAsked bounds how many words are looked for in the page.
const anchorsAsked = 40

// agreed is the median of offsets when at least two lie within two CSS
// pixels of it — what rounding a frame to whole points can move it by.
func agreed(offsets []int, scale float64) (int, bool) {
	if len(offsets) < 2 {
		return 0, false
	}
	sorted := append([]int(nil), offsets...)
	sort.Ints(sorted)
	median := sorted[len(sorted)/2]
	tolerance := int(2*scale) + 1
	close := 0
	for _, o := range sorted {
		if o-median <= tolerance && median-o <= tolerance {
			close++
		}
	}
	return median, close >= 2
}

// anchorScript finds each of the given words as one text node in the page,
// and returns where that text is, in the visual viewport's CSS pixels.
// Words found more than once are left out: an anchor has to be one place.
//
// An anchor whose top-left corner is off the screen is left out too: the
// native tree clipped such a frame to the screen's edge, so its corner and
// the page's are two different places. Only the corner is used, and a frame
// that runs off the right was not clipped. And the rectangle is used as the page gives it: in
// Safari zoomed in on a focused field, getBoundingClientRect was already
// relative to what is on screen, and subtracting visualViewport.offsetLeft
// as well put every tap 600 device pixels to the right. With two clipped
// anchors agreeing, a tap went to x 2140 on a screen 1320 wide
// (CHALLENGES 429).
const anchorScript = `(() => {
  const wantTexts = new Set(%s), wantBoxes = new Set(%s);
  const cornerOn = (r) => r.width > 0 && r.height > 0 &&
    r.left >= 0 && r.top >= 0 && r.left < innerWidth && r.top < innerHeight;
  const once = (found, count) => {
    const out = {};
    for (const w in found) {
      if (count[w] === 1 && cornerOn(found[w])) out[w] = {X: found[w].left, Y: found[w].top};
    }
    return out;
  };
  const tFound = {}, tCount = {};
  const walker = document.createTreeWalker(document.body || document, NodeFilter.SHOW_TEXT);
  for (let t = walker.nextNode(); t; t = walker.nextNode()) {
    const w = t.textContent.replace(/\s+/g, ' ').trim();
    if (!wantTexts.has(w)) continue;
    tCount[w] = (tCount[w] || 0) + 1;
    const range = document.createRange();
    range.selectNodeContents(t);
    tFound[w] = range.getBoundingClientRect();
  }
  const bFound = {}, bCount = {};
  document.querySelectorAll('a,button,input,textarea,[role=button],[role=link]').forEach((el) => {
    const w = (el.getAttribute('aria-label') || el.textContent || el.value || el.placeholder || '')
      .replace(/\s+/g, ' ').trim();
    if (!wantBoxes.has(w)) return;
    bCount[w] = (bCount[w] || 0) + 1;
    bFound[w] = el.getBoundingClientRect();
  });
  return JSON.stringify({Texts: once(tFound, tCount), Boxes: once(bFound, bCount)});
})()`
