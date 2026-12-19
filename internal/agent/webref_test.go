package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/webview"
)

// keyedPage still holds one element it does not show, keyed "hidden".
type keyedPage struct{ layoutPage }

func (p *keyedPage) Evaluate(_ context.Context, script string) (string, error) {
	return fmt.Sprint(strings.Contains(script, `"hidden"`)), nil
}

func webButton(key, testid, id, label string, y float64) webview.Element {
	return webview.Element{Key: key, Tag: "button", TestID: testid, ID: id, Label: label, Name: label, X: 10, Y: y, W: 100, H: 20}
}

// A ref means the control map listed under it, not the first that looks the
// same, also after the page has changed (CHALLENGES 511).
func TestAWebRefMeansItsOwnControl(t *testing.T) {
	field := func(key, id, label string, y float64) webview.Element {
		e := webButton(key, "", id, label, y)
		e.Tag, e.Name = "input", ""
		return e
	}
	framed := func(e webview.Element, frame string) webview.Element { e.Frame = frame; return e }
	check := func(key, name string, y float64) webview.Element {
		e := webButton(key, "", "", name, y)
		e.Tag, e.Type, e.Checked = "input", "checkbox", new(bool)
		return e
	}
	secret := func(key string, changes int, y float64) webview.Element {
		e := field(key, "", "Password", y)
		e.Name, e.Changes = "Password", changes
		return e
	}
	named := func(e webview.Element, name string) webview.Element { e.Name = name; return e }
	type els = []webview.Element
	for name, c := range map[string]struct {
		mapped, now els
		ref         string
		y           float64 // where the element found is; 0 for a refusal
	}{
		"one test id on two rows": {
			els{webButton("p:1", "remove", "", "Remove", 20), webButton("p:2", "remove", "", "Remove", 60)}, nil, "@e2", 60},
		"one id in two shadow roots": {
			els{field("p:1", "input", "Email", 20), field("p:2", "input", "City", 60)}, nil, "@e2", 60},
		"no id, one label": {
			els{webButton("p:1", "", "", "Remove", 20), webButton("p:2", "", "", "Remove", 60)}, nil, "@e2", 60},
		"one label in two frames": {
			els{framed(webButton("a:1", "", "", "Tap me", 20), "iframe#a"), framed(webButton("b:1", "", "", "Tap me", 60), "iframe#b")},
			nil, "@e2", 60},
		"the first row gone, its ref": {
			els{webButton("p:1", "remove", "", "Remove", 20), webButton("p:2", "remove", "", "Remove", 60)},
			els{webButton("p:2", "remove", "", "Remove", 20)}, "@e1", 0},
		"the first row gone, the second's ref": {
			els{webButton("p:1", "", "", "Remove", 20), webButton("p:2", "", "", "Remove", 60)},
			els{webButton("p:2", "", "", "Remove", 25)}, "@e2", 25},
		"look-alikes on a page loaded again": {
			els{webButton("p:1", "remove", "", "Remove", 20), webButton("p:2", "remove", "", "Remove", 60)},
			els{webButton("q:1", "remove", "", "Remove", 20), webButton("q:2", "remove", "", "Remove", 60)}, "@e2", 0},
		"one of a kind, drawn again": {
			els{webButton("p:1", "", "buy", "Buy", 20)}, els{webButton("p:9", "", "buy", "Buy now", 30)}, "@e1", 30},
		"one of a kind, drawn again beside a twin": {
			els{webButton("p:1", "", "buy", "Buy", 20)},
			els{webButton("p:8", "", "buy", "Buy", 30), webButton("p:9", "", "buy", "Buy", 70)}, "@e1", 0},
		"a twin drawn beside it": {
			els{webButton("p:1", "", "buy", "Buy", 20)},
			els{webButton("p:9", "", "buy", "Buy", 30), webButton("p:1", "", "buy", "Buy", 70)}, "@e1", 70},
		"a field whose name is what it now holds": {
			els{named(field("p:1", "input", "", 20), "Email"), named(field("p:2", "input", "", 60), "City")},
			els{named(field("p:1", "input", "", 20), "Email"), named(field("p:2", "input", "Oslo", 60), "City")}, "@e2", 60},
		"a nameless field given to another row": {
			els{field("p:1", "", "Mug", 20), field("p:2", "", "Shirt", 60)}, els{field("p:1", "", "Shirt", 20)}, "@e1", 0},
		"a password field given to another row": {
			els{secret("p:1", 1, 20), secret("p:2", 1, 60)}, els{secret("p:1", 2, 20)}, "@e1", 0},
		"one of two password fields, unchanged": {
			els{secret("p:1", 1, 20), secret("p:2", 1, 60)}, nil, "@e2", 60},
		"a nameless field, unchanged": {
			els{field("p:1", "", "Mug", 20), field("p:2", "", "Shirt", 60)}, nil, "@e2", 60},
		"a nameless field with no other like it, typed into": {
			els{field("p:1", "", "Mug", 20)}, els{field("p:1", "", "Shirt", 20)}, "@e1", 20},
		"one of two, alone on the page loaded again": {
			els{webButton("p:1", "", "", "Remove", 20), webButton("p:2", "", "", "Remove", 60)},
			els{webButton("q:1", "", "", "Remove", 20)}, "@e1", 0},
		"one of a kind with an id, renamed by being used": {
			els{webButton("p:1", "", "play", "Play", 20)}, els{webButton("p:1", "", "play", "Pause", 20)}, "@e1", 20},
		"given an id when it first opens": {
			els{webButton("p:1", "", "", "Menu", 20)}, els{webButton("p:1", "", "menu-1", "Menu", 20)}, "@e1", 20},
		"a row's id, on the element given to another row": {
			els{webButton("p:1", "remove", "rm-1", "Remove", 20), webButton("p:2", "remove", "rm-2", "Remove", 60)},
			els{webButton("p:1", "remove", "rm-2", "Remove", 20)}, "@e1", 0},
		"a row's test id, on the element given to another row": {
			els{webButton("p:1", "rm-1", "", "Remove", 20), webButton("p:2", "rm-2", "", "Remove", 60)},
			els{webButton("p:1", "rm-2", "", "Remove", 20)}, "@e1", 0},
		"its element now another kind of control": {
			els{webButton("p:1", "", "", "Go", 20)}, els{named(field("p:1", "", "Go", 20), "Go")}, "@e1", 0},
		"drawn again in another frame": {
			els{framed(webButton("p:1", "", "", "Play", 20), "iframe#a")},
			els{framed(webButton("p:9", "", "", "Play", 20), "iframe#b")}, "@e1", 0},
		"drawn again as another kind of control": {
			els{webButton("p:1", "", "", "Go", 20)}, els{named(field("p:9", "", "", 20), "Go")}, "@e1", 0},
		"gone, with one like it that has an id": {
			els{webButton("p:1", "", "", "Go", 20)}, els{webButton("p:9", "", "go", "Go", 20)}, "@e1", 0},
		"a row's element given to another row": {
			els{webButton("p:1", "row", "", "Remove Mug", 20), webButton("p:2", "row", "", "Remove Shirt", 60)},
			els{webButton("p:1", "row", "", "Remove Shirt", 20)}, "@e1", 0},
		"a checkbox given to another row": {
			els{check("p:1", "Mug", 20), check("p:2", "Shirt", 60), check("p:3", "Hat", 100)},
			els{check("p:1", "Shirt", 20), check("p:2", "Hat", 60)}, "@e1", 0},
		"a checkbox given to another row, the next ref": {
			els{check("p:1", "Mug", 20), check("p:2", "Shirt", 60), check("p:3", "Hat", 100)},
			els{check("p:1", "Shirt", 20), check("p:2", "Hat", 60)}, "@e2", 0},
		"a field given to another row": {
			els{named(field("p:1", "", "1", 20), "Quantity of Mug"), named(field("p:2", "", "1", 60), "Quantity of Shirt")},
			els{named(field("p:1", "", "1", 20), "Quantity of Shirt")}, "@e1", 0},
		"the first of two frames gone, its ref": {
			els{framed(webButton("p:1", "", "", "Play", 20), "iframe[0]"), framed(webButton("p:2", "", "", "Play", 60), "iframe[1]")},
			els{framed(webButton("p:2", "", "", "Play", 20), "iframe[0]")}, "@e1", 0},
		"the first of two frames gone, the other's ref": {
			els{framed(webButton("p:1", "", "pay", "Play", 20), "iframe[0]"), framed(webButton("p:2", "", "pay", "Play", 60), "iframe[1]")},
			els{framed(webButton("p:2", "", "pay", "Play", 25), "iframe[0]")}, "@e2", 25},
		"hidden, with another like it shown": {
			els{webButton("hidden", "", "", "Next", 20)}, els{webButton("p:2", "", "", "Next", 20)}, "@e1", 0},
		"a page that gives no keys, look-alikes": {
			els{webButton("", "remove", "", "Remove", 20), webButton("", "remove", "", "Remove", 60)}, nil, "@e2", 0},
		"a page that gives no keys, one of a kind": {
			els{webButton("", "", "", "Buy", 20), webButton("", "", "", "Remove", 60)}, nil, "@e2", 60},
	} {
		t.Run(name, func(t *testing.T) {
			h, page := NewHandlers(), &keyedPage{layoutPage{els: c.mapped}}
			s := &session{dev: fakeDevice(), driver: &hostDriver{}, backend: BackendUIA2, web: page, webCtx: "WEBVIEW_test"}
			if _, err := h.listWeb(context.Background(), s, c.mapped, 0, nil); err != nil {
				t.Fatal(err)
			}
			if c.now != nil {
				page.els = c.now
			}
			_, e, _, err := h.findWeb(context.Background(), s, c.ref)
			switch {
			case c.y == 0 && err == nil:
				t.Errorf("%s acts on %q at y %v, want a refusal", c.ref, e.Label, e.Y)
			case c.y == 0 && (mobiumerr.CodeOf(err) != mobiumerr.NoSuchElement || !strings.Contains(err.Error(), "app_map")):
				t.Errorf("refused as %v", err)
			case c.y != 0 && (err != nil || e.Y != c.y):
				t.Errorf("%s is at y %v (%v), want %v", c.ref, e.Y, err, c.y)
			}
		})
	}
}

// What Mobium puts in a nameless field is what its ref then knows it by.
func TestAWebRefKnowsWhatMobiumTyped(t *testing.T) {
	mug, shirt := webButton("p:1", "", "", "Mug", 20), webButton("p:2", "", "", "Shirt", 60)
	mug.Tag, mug.Name, shirt.Tag, shirt.Name = "input", "", "input", ""
	page := &fillPage{layoutPage{els: []webview.Element{mug, shirt}}}
	h := NewHandlers()
	s := &session{dev: fakeDevice(), driver: &hostDriver{}, backend: BackendUIA2, web: page, webCtx: "WEBVIEW_test"}
	if _, err := h.listWeb(context.Background(), s, page.els, 0, nil); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := h.webType(context.Background(), s, "@e1", "Cup", true); err != nil {
			t.Fatal(err)
		}
	}
	page.els = []webview.Element{shirt}
	page.els[0].Key = "p:1"
	if _, e, _, err := h.findWeb(context.Background(), s, "@e1"); err == nil {
		t.Errorf("@e1 acts on %q, want a refusal", e.Label)
	}
}

// fillPage's first element takes every fill, and holds "Cup".
type fillPage struct{ layoutPage }

func (p *fillPage) Evaluate(context.Context, string) (string, error) {
	p.els = append([]webview.Element{}, p.els...)
	p.els[0].Label = "Cup"
	return `{"status":"ok","matches":true}`, nil
}

// A locator map prints names one element: a selector two share is not one.
func TestMapGivesNoSelectorThatNamesTwo(t *testing.T) {
	els := []webview.Element{
		webButton("p:1", "", "input", "Email", 20), webButton("p:2", "", "input", "City", 60),
		webButton("p:3", "remove", "", "Remove", 100), webButton("p:4", "remove", "", "Remove", 140),
		webButton("p:5", "", "send", "Send", 180),
	}
	h := NewHandlers()
	s := &session{dev: fakeDevice(), driver: &hostDriver{}, backend: BackendUIA2, web: &layoutPage{els: els}, webCtx: "WEBVIEW_test"}
	res, err := h.listWeb(context.Background(), s, els, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := res.StructuredContent.(MapView).Elements
	for i, want := range []string{"Email", "City", "", "", "#send"} {
		value := ""
		if l := got[i].Locator; l != nil {
			value = l.Value
		}
		if value != want {
			t.Errorf("%s: locator %+v, want %q", got[i].Ref, got[i].Locator, want)
		}
	}
}

// A test id names an element whose id the page changes in place.
func TestAWebRefOutlivesAnIDItsTestIDDoesNotNeed(t *testing.T) {
	step := webButton("p:1", "next", "step-1", "Next", 20)
	ref := webRefs([]webview.Element{step})[0]
	step.ID = "step-2"
	if i, _ := ref.find([]webview.Element{step}, map[string]webRef{"@e1": ref}); i != 0 {
		t.Errorf("found %d, want the same button", i)
	}
}
