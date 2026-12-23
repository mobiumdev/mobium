package webview

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"strings"

	"github.com/mobiumdev/mobium/internal/uitree"
)

// mapScript collects the actionable elements of a page, in the same spirit as
// vibium's browser_map: a ref-able element plus the label a person reads.
//
// Coordinates come back in CSS pixels from getBoundingClientRect, which is
// what the viewport metrics are expressed in, so the two can be reconciled.
// candidatesJS declares __mobiumCandidates(): the elements map lists, in the
// order it lists them. Shared with the actionability check, which picks its
// element by the same index, so the two can never disagree about which
// element a ref means.
//
// The candidates include those inside every frame the page can see into — a
// same-origin iframe, and frames nested in it — after the page's own, so a
// page with no frames numbers its elements as it always did. A cross-origin
// frame's document is closed to the page and is skipped. out.paths says
// which frame each one is in, "" for the page itself. MobiumApp's Frames
// page mapped its own button and none of its frames' (CHALLENGES 228).
//
// Each document's open shadow roots are visited too, nested ones included:
// a web component's controls are inside one, and were left out of the map
// (CHALLENGES 426). A closed root is out of the page's reach, and of the map's.
//
// __mobiumView is what is on screen, in the coordinates getBoundingClientRect
// uses. Chrome's are the layout viewport's, and a page zoomed and panned
// shows part of it: Chrome panned 176 CSS px read a button off the screen
// as in view, and a tap went to the button now there (CHALLENGES 433).
// Safari's are already relative to what is on screen. visualViewport.pageLeft
// less scrollX is the visible area's left edge in both: 176 in Chrome, 0 in
// Safari.
//
// The visual viewport is used only while the page is zoomed: an app's
// WKWebView kept one 333 CSS px tall, 17 px down, after the keyboard had
// gone, and a box on screen read as off it, or was tapped 50 device px
// above itself. What a keyboard covers is the native tree's to say
// (Frame.Covered).
//
// __mobiumReveal centers an element in what is on screen, scrolling the rest
// of the way by hand when scrollIntoView, which centers it in the layout
// viewport, leaves it outside.
//
// __mobiumRect is an element's rectangle in the top page's viewport: a
// frame's elements report theirs in the frame's, so each enclosing frame's
// position and border is added.
//
// __mobiumTopAt is what is on top at a point of the top page, descending
// through shadow roots, as Vibium does, and through frames the page can see
// into; a cross-origin frame is itself the answer.
//
// __mobiumSecret says a field's text is not for output: a password input, one
// whose autocomplete says password, or one the page draws as dots. One that
// was so when last looked at still is: a page's own "show password" makes it
// a text input.
const candidatesJS = `function __mobiumSecret(e) {
  if (!window.__mobiumSecrets) Object.defineProperty(window, '__mobiumSecrets', {value: new WeakSet()});
  if (window.__mobiumSecrets.has(e)) return true;
  const dots = e.ownerDocument.defaultView.getComputedStyle(e).webkitTextSecurity;
  const secret = /^input$/i.test(e.tagName) && e.type === 'password' ||
    /(^|\s)(current|new)-password(\s|$)/i.test(e.getAttribute('autocomplete') || '') || !!dots && dots !== 'none';
  if (secret) window.__mobiumSecrets.add(e);
  return secret;
}
// An element's text, what a secret editable one inside it holds given as dots:
// the longest first, since one may be part of another.
function __mobiumText(root) {
  let text = root.innerText || '';
  if (!text || !root.querySelectorAll) return text;
  [...root.querySelectorAll('[contenteditable]')].filter(__mobiumSecret).map(e => (e.innerText || '').trim())
    .filter(s => s).sort((a, b) => b.length - a.length)
    .forEach(s => { text = text.split(s).join('•'.repeat([...s].length)); });
  return text;
}
function __mobiumCandidates() {
  const sel = 'a,button,input,select,textarea,summary,[role=button],[role=link],[role=checkbox],[role=tab],[role=slider],[onclick],[contenteditable=true]';
  const out = [];
  out.paths = [];
  const visit = (root, path) => {
    root.querySelectorAll(sel).forEach(e => {
      const r = e.getBoundingClientRect();
      if (r.width <= 0 || r.height <= 0) return;
      const st = e.ownerDocument.defaultView.getComputedStyle(e);
      if (st.visibility === 'hidden' || st.display === 'none' || st.opacity === '0') return;
      out.push(e);
      out.paths.push(path);
    });
    root.querySelectorAll('*').forEach(h => { if (h.shadowRoot) visit(h.shadowRoot, path); });
  };
  const frames = (doc, path) => {
    doc.querySelectorAll('iframe,frame').forEach((f, i) => {
      let d = null;
      try { d = f.contentDocument; } catch (_) {}
      if (!d || !d.documentElement) return;
      const r = f.getBoundingClientRect();
      if (r.width <= 0 || r.height <= 0) return;
      const p = (path ? path + ' >> ' : '') + (f.id ? f.tagName.toLowerCase() + '#' + f.id : f.tagName.toLowerCase() + '[' + i + ']');
      visit(d, p);
      frames(d, p);
    });
  };
  visit(document, '');
  frames(document, '');
  return out;
}
function __mobiumView() {
  const vv = window.visualViewport;
  if (!vv) return {left: 0, top: 0, right: innerWidth, bottom: innerHeight};
  if (vv.scale <= 1.01) return {left: 0, top: 0, right: innerWidth, bottom: innerHeight};
  const left = vv.pageLeft - scrollX, top = vv.pageTop - scrollY;
  return {left: left, top: top, right: left + vv.width, bottom: top + vv.height};
}
function __mobiumOutOfView(r) {
  const v = __mobiumView();
  return r.top < v.top || r.left < v.left || r.bottom > v.bottom || r.right > v.right;
}
function __mobiumReveal(el) {
  el.scrollIntoView({block: 'center', inline: 'center', behavior: 'instant'});
  const r = __mobiumRect(el);
  if (!__mobiumOutOfView(r)) return;
  const v = __mobiumView();
  window.scrollBy({left: (r.left + r.right - v.left - v.right) / 2,
    top: (r.top + r.bottom - v.top - v.bottom) / 2, behavior: 'instant'});
}
function __mobiumRect(el) {
  const r = el.getBoundingClientRect();
  let x = r.x, y = r.y, w = el.ownerDocument.defaultView;
  while (w && w !== window && w.frameElement) {
    const f = w.frameElement, fr = f.getBoundingClientRect();
    x += fr.x + f.clientLeft;
    y += fr.y + f.clientTop;
    w = w.parent;
  }
  return {x: x, y: y, width: r.width, height: r.height, left: x, top: y, right: x + r.width, bottom: y + r.height};
}
function __mobiumTopAt(x, y) {
  let doc = document, ox = 0, oy = 0;
  let hit = doc.elementFromPoint(x, y);
  for (;;) {
    while (hit && hit.shadowRoot) {
      const inner = hit.shadowRoot.elementFromPoint(x - ox, y - oy);
      if (!inner || inner === hit) break;
      hit = inner;
    }
    if (!hit || (hit.tagName !== 'IFRAME' && hit.tagName !== 'FRAME')) return hit;
    let d = null;
    try { d = hit.contentDocument; } catch (_) {}
    if (!d) return hit;
    const fr = hit.getBoundingClientRect();
    ox += fr.x + hit.clientLeft;
    oy += fr.y + hit.clientTop;
    doc = d;
    const inner = d.elementFromPoint(x - ox, y - oy);
    if (!inner) return hit;
    hit = inner;
  }
}`

// Each element's key is kept against the element itself, in the page, so two
// that look the same are told apart and an element keeps its key when others
// come and go (CHALLENGES 511). It begins with a word drawn for the document:
// a page loaded again numbers from one, and its keys are not the old page's,
// also where a test build has fixed Math.random.
const mapScript = `(() => {
  ` + candidatesJS + `
  const key = (e) => {
    try {
      if (!window.__mobiumKeys) {
        Object.defineProperty(window, '__mobiumKeys',
          {value: {of: new WeakMap(), text: new WeakMap(), next: 0, page: performance.timeOrigin + '-' + Math.random().toString(36).slice(2)}});
      }
      const k = window.__mobiumKeys;
      if (!k.of.has(e)) k.of.set(e, k.page + ':' + (++k.next));
      return k.of.get(e);
    } catch (_) { return ''; }
  };
  // How often a secret field's text was found changed: its ref is told so
  // when the text is another's, and the text stays in the page.
  const changes = (e) => {
    try {
      const all = window.__mobiumKeys.text, was = all.get(e) || {times: 0};
      const now = e.isContentEditable ? e.innerText : e.value;
      if (was.text !== now) all.set(e, {text: now, times: was.times + 1});
      return all.get(e).times;
    } catch (_) { return 0; }
  };
  const out = [];
  const cands = __mobiumCandidates();
  cands.forEach((e, i) => {
    const r = __mobiumRect(e);
    // A checkbox or radio's value is usually "on", which is not a name; the
    // label a person reads is. Only for those two: every other field keeps
    // what it shows.
    const t = (e.getAttribute('type') || '').toLowerCase();
    // A range's value is a position, not a name, as a checkbox's is: it
    // printed as "50 (input)" (CHALLENGES 319).
    const labeled = t === 'checkbox' || t === 'radio' || t === 'range';
    // Nor is a secret one: its text is kept out of the label, and so out of
    // everything that prints one.
    const secret = __mobiumSecret(e);
    const tied = e.labels && e.labels.length ? e.labels[0].innerText : '';
    const named = labeled ? tied : '';
    const label = (named || (secret ? '' : __mobiumText(e) || (t === 'range' ? '' : e.value)) || e.getAttribute('aria-label') ||
                   e.getAttribute('placeholder') || e.getAttribute('title') ||
                   e.getAttribute('alt') || (secret ? tied : '') || '').trim().replace(/\s+/g, ' ').slice(0, 60);
    const role = (e.getAttribute('role') || '').toLowerCase();
    const field = (e.tagName === 'INPUT' && !/^(button|submit|reset|image)$/.test(t)) ||
      /^(TEXTAREA|SELECT)$/.test(e.tagName) || e.isContentEditable || role === 'slider';
    const name = field ? [...new Set([e.labels && e.labels.length ? e.labels[0].innerText : '',
      e.getAttribute('aria-label'), e.getAttribute('placeholder'), e.getAttribute('name'),
      t === 'checkbox' || t === 'radio' ? e.getAttribute('value') : '']
      .map(s => (s || '').trim().replace(/\s+/g, ' ')).filter(s => s))].join(' ').slice(0, 120) : label;
    out.push({
      key: key(e),
      name: name,
      changes: secret ? changes(e) : 0,
      tag: e.tagName.toLowerCase(),
      type: (e.getAttribute('type') || '').toLowerCase(),
      role: e.getAttribute('role') || '',
      id: e.id || '',
      testid: e.getAttribute('data-testid') || '',
      label: label,
      disabled: !!e.disabled,
      checked: (t === 'checkbox' || t === 'radio') && e.tagName === 'INPUT' ? e.checked :
        /^(checkbox|radio|switch|menuitemcheckbox|menuitemradio)$/i.test(e.getAttribute('role') || '') &&
          /^(true|false)$/.test(e.getAttribute('aria-checked') || '') ? e.getAttribute('aria-checked') === 'true' : null,
      value: t === 'range' ? String(e.value) :
        (e.getAttribute('role') || '').toLowerCase() === 'slider' ?
          (e.getAttribute('aria-valuetext') || e.getAttribute('aria-valuenow') || '') : '',
      frame: cands.paths[i],
      x: r.x, y: r.y, w: r.width, h: r.height
    });
  });
  return JSON.stringify(out);
})()`

// heldScript says whether the element with a key is still in the document,
// shown or not. The map lists only what is shown.
const heldScript = `(() => {
  const k = window.__mobiumKeys, key = %s;
  const walk = (root) => [...root.querySelectorAll('*')].some(e => {
    if (k.of.get(e) === key || e.shadowRoot && walk(e.shadowRoot)) return true;
    let d = null;
    try { d = /^I?FRAME$/.test(e.tagName) ? e.contentDocument : null; } catch (_) {}
    return !!d && walk(d);
  });
  return String(!!k && walk(document));
})()`

// Held reports whether the page still has an element of an earlier map, shown
// or not. A cross-origin frame that is gone took its elements with it.
func Held(ctx context.Context, p Page, e Element) (bool, error) {
	if e.Key == "" {
		return false, nil
	}
	script := fmt.Sprintf(heldScript, jsString(e.Key))
	if e.context == 0 {
		raw, err := p.Evaluate(ctx, script)
		return raw == "true", err
	}
	c, ok := p.(contextual)
	if !ok {
		return false, nil
	}
	raw, err := c.evaluateIn(ctx, e.context, script)
	return err == nil && raw == "true", nil
}

// Element is one actionable element of a page, in CSS pixels.
type Element struct {
	Tag      string `json:"tag"`
	Type     string `json:"type"`
	Role     string `json:"role"`
	ID       string `json:"id"`
	TestID   string `json:"testid"`
	Label    string `json:"label"`
	Disabled bool   `json:"disabled"`
	// Checked is a checkbox, radio or switch's state, as a native one's is:
	// nil for anything that cannot be checked (CHALLENGES 432).
	Checked *bool `json:"checked,omitempty"`
	// Value is a range's value as the page holds it, and empty for anything
	// else: a slider's state, as a native one's is.
	Value string `json:"value,omitempty"`
	// Key is the element's own, the same each time the page is mapped until
	// the page drops it, and no other element's; "" where the page gave none.
	Key string `json:"key,omitempty"`
	// Changes counts the times a secret field's text was found changed, and
	// stands for the text, which is not given.
	Changes int `json:"changes,omitempty"`
	// Name is what the element is called, without what using it changes: a
	// field's is its label, not the text in it. Label is what a person reads.
	Name string `json:"name,omitempty"`
	// Frame is the frame the element is in, as a path of frame selectors
	// from the top page — "iframe#sameFrame >> iframe#nestedFrame" — or ""
	// for the page itself.
	Frame string  `json:"frame,omitempty"`
	X     float64 `json:"x"`
	// Where it lives, for acting on it: the execution context of the
	// cross-origin frame it is in (0 for the page and the frames the page
	// can see into), its index among that context's candidates, and the
	// path of that frame's element in the page.
	context int
	local   int
	box     string
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
}

// evaluator is the one thing a page has to be able to do. Everything else
// here — the map, the text, the viewport — is a script run through it, which
// is why Android over CDP and iOS over Remote Web Inspector share all of it
// and differ only in transport.
type evaluator interface {
	Evaluate(ctx context.Context, expression string) (string, error)
}

// Page is what the tool layer needs from an attached web context, whichever
// protocol is underneath.
type Page interface {
	evaluator
	CookieJar
	LayoutMetrics(ctx context.Context) (*Metrics, error)
	Map(ctx context.Context) ([]Element, error)
	Text(ctx context.Context) (string, error)
	Healthy(ctx context.Context) bool
	Close() error
}

func mapPage(ctx context.Context, e evaluator) ([]Element, error) {
	raw, err := e.Evaluate(ctx, mapScript)
	if err != nil {
		return nil, err
	}
	var els []Element
	if err := json.Unmarshal([]byte(raw), &els); err != nil {
		return nil, fmt.Errorf("parse page map: %w", err)
	}
	return els, nil
}

// closedFramesScript counts the frames on a page, at any depth, whose
// document the page cannot see into: cross-origin ones. Their elements are
// not among the candidates, and a map that left them out without a word
// would read as a frame with nothing in it.
const closedFramesScript = `(() => {
  let n = 0;
  const walk = (doc) => doc.querySelectorAll('iframe,frame').forEach(f => {
    const r = f.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return;
    let d = null;
    try { d = f.contentDocument; } catch (_) {}
    if (!d || !d.documentElement) { n++; return; }
    walk(d);
  });
  walk(document);
  return String(n);
})()`

// ClosedFrames is how many frames on the page are closed to it.
func ClosedFrames(ctx context.Context, p evaluator) (int, error) {
	raw, err := p.Evaluate(ctx, closedFramesScript)
	if err != nil {
		return 0, err
	}
	var n int
	if _, err := fmt.Sscanf(strings.Trim(raw, `"`), "%d", &n); err != nil {
		return 0, fmt.Errorf("parse closed frames %q: %w", raw, err)
	}
	return n, nil
}

// pageTextScript is the page's visible text, an editable element's that is
// secret replaced by bullets, its length kept. An input's is never in it.
const pageTextScript = `(() => {
  ` + candidatesJS + `
  return document.body ? __mobiumText(document.body) : '';
})()`

func pageText(ctx context.Context, e evaluator) (string, error) {
	return e.Evaluate(ctx, pageTextScript)
}

// Map returns the page's actionable elements, its cross-origin frames' too.
func (s *Session) Map(ctx context.Context) ([]Element, error) {
	els, _, err := mapAll(ctx, s)
	return els, err
}

// Text returns the page's visible text.
func (s *Session) Text(ctx context.Context) (string, error) { return pageText(ctx, s) }

// Frame converts between a page's CSS pixels and the device's screen pixels.
//
// The native WebView element is the ground truth for both: its on-screen
// rectangle gives the origin, and its width against the page's CSS viewport
// width gives the scale. Deriving the scale from a devicePixelRatio the page
// reports would be wrong wherever the WebView does not fill the screen, which
// is most hybrid apps.
type Frame struct {
	OriginX, OriginY int
	Scale            float64
	// OffsetX and OffsetY are where the visible area starts in the page's
	// own coordinates, taken off before scaling (CHALLENGES 433).
	OffsetX, OffsetY float64
	// Host is the WebView on screen. A point the page puts outside it was
	// placed by a frame that is wrong, and is not touched (CHALLENGES 429).
	Host uitree.Rect
	// Covered is the iOS keyboard over it, from the native tree; a point
	// under it is not touched (CHALLENGES 433).
	Covered uitree.Rect
}

// Holds reports whether a device point is inside the WebView on screen. A
// frame with no host recorded holds every point.
func (f *Frame) Holds(x, y int) bool {
	h := f.Host
	return h.Empty() || x >= h.X1 && y >= h.Y1 && x < h.X2 && y < h.Y2
}

// NewFrame reconciles a native WebView node with a page's viewport.
//
// It also checks the two agree, which is not a formality. On iOS Safari the
// XCUIElementTypeWebView element covers the entire window — chrome included —
// while the page's viewport is 160 CSS points shorter, and the page cannot see
// its own inset: `screenY`, `visualViewport.offsetTop` and `pageTop` are all
// zero. Trusting the host's origin there puts every tap 186 device pixels too
// high, which is enough to hit a different link and not enough to look wrong.
//
// An embedded WKWebView or Android WebView usually has a frame equal to its
// content, so the two agree and nothing changes. When they do not — Safari,
// and an app whose WebView runs under iOS 26's bars, as Kiwix's does — this
// refuses, and the caller looks for the origin in text both trees can see
// (AnchorFrame); only if that fails too does the refusal reach the caller.
// Reading the page still works; only coordinates are affected.
func NewFrame(host uitree.Rect, m *Metrics) (*Frame, error) {
	if host.Width() <= 0 || host.Height() <= 0 {
		return nil, mobiumerr.New(mobiumerr.ElementNotReachable, "the webview has no on-screen area to map into")
	}
	if m == nil || m.CSSWidth <= 0 {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "the page reported no viewport size")
	}
	scale := float64(host.Width()) / m.CSSWidth

	// Compare like with like: the host's height in the page's own units.
	if m.CSSHeight > 0 {
		hostCSSHeight := float64(host.Height()) / scale
		// A tolerance rather than equality: a scrollbar or a rounded density
		// can move this by a pixel or two, and a hybrid app's WebView is
		// sometimes a hair taller than its viewport.
		const tolerance = 4
		if diff := hostCSSHeight - m.CSSHeight; diff > tolerance || diff < -tolerance {
			return nil, mobiumerr.New(mobiumerr.DeviceServer,
				"the WebView element is %.0f CSS pixels tall but the page's viewport is %.0f, "+
					"so the page does not fill its host and where it sits inside it cannot be "+
					"determined — the page reports no offset of its own. Taps are refused rather "+
					"than landing somewhere up to %.0f device pixels away; the page's text, which "+
					"would say, could not be matched to the WebView's on screen. Mobile Safari, "+
					"and an app whose WebView runs under its bars, look like this. "+
					"Reading still works — app_text and app_map are unaffected.",
				hostCSSHeight, m.CSSHeight, (hostCSSHeight-m.CSSHeight)*scale)
		}
	}

	return &Frame{OriginX: host.X1, OriginY: host.Y1, Scale: scale, Host: host, OffsetX: m.OffsetX, OffsetY: m.OffsetY}, nil
}

// NewFrameUnderKeyboard is NewFrame for an app's own WebView with the iOS
// keyboard up over it, which leaves the WebView where it was and shrinks the
// page's viewport — 571 CSS pixels against a 584-pixel WebView on
// MobiumApp's Web form, 255 against 401 on its Frames page, while the page
// scrolled the field into view — so NewFrame's comparison of the two,
// written for mobile Safari's chrome, refused every action. The page still
// starts at the WebView's top: on the iPhone 17 Pro simulator, with the
// keyboard up and the page scrolled by 62, a touch at the WebView's top plus
// a field's rectangle focused that field, and again unscrolled. So the frame
// is the WebView's, by its width. CHALLENGES 230.
func NewFrameUnderKeyboard(host uitree.Rect, m *Metrics) (*Frame, error) {
	if host.Width() <= 0 || host.Height() <= 0 {
		return nil, mobiumerr.New(mobiumerr.ElementNotReachable, "the webview has no on-screen area to map into")
	}
	if m == nil || m.CSSWidth <= 0 {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "the page reported no viewport size")
	}
	return &Frame{OriginX: host.X1, OriginY: host.Y1, Scale: float64(host.Width()) / m.CSSWidth, Host: host,
		OffsetX: m.OffsetX, OffsetY: m.OffsetY}, nil
}

// ToDevice converts a CSS-pixel rectangle to device pixels on screen.
func (f *Frame) ToDevice(x, y, w, h float64) uitree.Rect {
	x1 := f.OriginX + int((x-f.OffsetX)*f.Scale)
	y1 := f.OriginY + int((y-f.OffsetY)*f.Scale)
	return uitree.Rect{
		X1: x1,
		Y1: y1,
		X2: x1 + int(w*f.Scale),
		Y2: y1 + int(h*f.Scale),
	}
}

// NeutralRole maps an element onto mobium's neutral role vocabulary, so `role=button`
// means the same thing whether it resolves in a native view or a WebView.
func (e Element) NeutralRole() string {
	if e.Role != "" {
		switch e.Role {
		case "button", "link", "checkbox", "tab", "radio", "slider", "switch":
			return e.Role
		}
	}
	switch e.Tag {
	case "a":
		return "link"
	case "button", "summary":
		return "button"
	case "select":
		return "input"
	case "textarea":
		return "input"
	case "input":
		switch e.Type {
		case "checkbox":
			return "checkbox"
		case "radio":
			return "radio"
		case "range":
			return "slider"
		case "button", "submit", "reset", "image":
			return "button"
		default:
			return "input"
		}
	}
	return "button"
}

// Selector is the most durable CSS selector for this element, used as its
// locator so a ref survives a re-map.
//
// Inside a frame it is the frame's path, then " >> ", then the selector in
// the frame's document: CSS does not cross a frame, and the same id can be
// in a frame and on the page.
func (e Element) Selector() string {
	var sel string
	switch {
	case e.TestID != "":
		sel = fmt.Sprintf("[data-testid=%q]", e.TestID)
	case e.ID != "":
		sel = "#" + e.ID
	default:
		return ""
	}
	if e.Frame != "" {
		return e.Frame + " >> " + sel
	}
	return sel
}

// Both transports must satisfy the same contract, or the tool layer would have
// to know which platform it is on — which is the thing this package exists to
// prevent.
var (
	_ Page = (*Session)(nil)
	_ Page = (*IOSSession)(nil)
)

// focusScript says whether the field with focus is secret. A cross-origin
// frame with focus does not say, and is taken to be.
const focusScript = `(() => {
  ` + candidatesJS + `
  let e = document.activeElement;
  while (e) {
    if (e.shadowRoot && e.shadowRoot.activeElement) { e = e.shadowRoot.activeElement; continue; }
    if (!/^I?FRAME$/.test(e.tagName)) break;
    let d = null;
    try { d = e.contentDocument; } catch (_) {}
    if (!d) return 'true';
    e = d.activeElement;
  }
  return String(!!e && __mobiumSecret(e));
})()`

// SecretFocus reports whether the page's focused field is one whose text is
// not for output, as one that could not be asked about is.
func SecretFocus(ctx context.Context, p Page) bool {
	raw, err := p.Evaluate(ctx, focusScript)
	return err != nil || raw != "false"
}

// sourceScript serializes the document with every secret field's value
// attribute, or text, replaced by bullets, keeping the length — in a clone, so the page
// is not touched. What a user types into an input is a property, not an
// attribute, and outerHTML never carries it; a value written into the
// markup is an attribute, and would.
const sourceScript = `(() => {
  ` + candidatesJS + `
  // Copied into a document that runs nothing: a copy made in the page runs its
  // custom elements, which can add to themselves and put the lists out of step.
  const inert = document.contentType === 'text/html' ? document.implementation.createHTMLDocument('') :
    document.implementation.createDocument(null, '', null);
  const doc = inert.importNode(document.documentElement, true);
  // The page's own elements say which are secret: a clone has no style. The
  // two lists are in one order.
  const copies = [...doc.querySelectorAll('*')], own = [...document.documentElement.querySelectorAll('*')];
  if (copies.length !== own.length || copies.some((c, i) => c.localName !== own[i].localName))
    throw new Error('the copy of the page is not the page, so its passwords cannot be left out');
  let redacted = 0;
  own.forEach((e, i) => {
    const input = /^input$/i.test(e.tagName);
    if (!input && !/^textarea$/i.test(e.tagName) && !e.hasAttribute('contenteditable') || !__mobiumSecret(e)) return;
    const held = input ? e.getAttribute('value') : copies[i].textContent;
    if (!held) return;
    const dots = '•'.repeat([...held].length);
    if (input) copies[i].setAttribute('value', dots); else copies[i].textContent = dots;
    redacted++;
  });
  const doctype = document.doctype ? new XMLSerializer().serializeToString(document.doctype) + '\n' : '';
  return JSON.stringify({html: doctype + doc.outerHTML, redacted});
})()`

// Source returns the page's markup as it stands now — the DOM serialized,
// not the HTML that was loaded — and how many password values it hid.
func Source(ctx context.Context, p Page) (string, int, error) {
	raw, err := p.Evaluate(ctx, sourceScript)
	if err != nil {
		return "", 0, err
	}
	var out struct {
		HTML     string `json:"html"`
		Redacted int    `json:"redacted"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return "", 0, mobiumerr.New(mobiumerr.DeviceServer, "the page's source did not come back as expected: %v", err)
	}
	return out.HTML, out.Redacted, nil
}
