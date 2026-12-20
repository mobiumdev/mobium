package webview

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

// The map's script, run on a page that is only as much of one as it needs.
// A key is an element's own across maps, and no other page's; a field's name
// holds nothing typed into it (CHALLENGES 511).
func TestMapScriptKeysAndNames(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	js := fmt.Sprintf(`
// A fixed property cannot be deleted, and here one global is every load's.
const define = Object.defineProperty;
Object.defineProperty = (o, k, d) => define(o, k, {...d, configurable: true});
const load = (at) => {
  global.window = global; delete global.__mobiumKeys;
  Object.defineProperty(global, 'performance', {value: {timeOrigin: at}, configurable: true});
};
Math.random = () => 0.5;
const view = {getComputedStyle: () => ({}), }; view.frameElement = null;
const el = (tag, attrs, more) => Object.assign({tagName: tag, ownerDocument: {defaultView: view}, id: '',
  getAttribute: (n) => n in attrs ? attrs[n] : null,
  getBoundingClientRect: () => ({x: 0, y: 0, width: 9, height: 9})}, more);
let els = [el('BUTTON', {}, {innerText: 'Remove'}), el('BUTTON', {}, {innerText: 'Remove'}),
  el('INPUT', {type: 'password', 'aria-label': 'PIN', name: 'pin'}, {value: 'typed-in'}),
  el('INPUT', {type: 'submit'}, {value: 'Send'}),
  el('INPUT', {type: 'checkbox'}, {value: 'on', labels: [{innerText: 'Mug'}]}),
  el('INPUT', {type: 'radio', name: 'size', value: 'M'}, {value: 'M'}),
  el('INPUT', {type: 'text', placeholder: 'Item', value: 'old'}, {value: 'new'}),
  el('DIV', {role: 'slider', 'aria-label': 'Bass'}, {innerText: '50'})];
global.document = {querySelectorAll: (s) => s === 'iframe,frame' ? [] : els};
const map = () => JSON.parse(%[1]s), held = (wanted) => %[2]s;
const keys = (m) => m.map(e => e.key);
load(1);
const a = map(); const first = els.shift(); const b = map();
const say = (what, ok) => console.log((ok ? 'ok ' : 'BAD ') + what);
say('keys differ', new Set(keys(a)).size === els.length + 1 && a.every(e => e.key));
say('keys stay with their elements', keys(a).slice(1).join() === keys(b).join());
say('names ' + a.map(e => e.name).join('|'), a.map(e => e.name).join('|') === 'Remove|Remove|PIN pin|Send|Mug|size M|Item|Bass');
say('a removed element is not held', held(a[0].key) === 'false');
const all = els, only = (e) => ({querySelectorAll: (s) => s === '*' ? [e] : []});
const hosts = [{tagName: 'MY-FIELD', shadowRoot: only(first)}, {tagName: 'IFRAME', contentDocument: only(first)}];
say('held in a shadow root, and in a frame', hosts.every(h => { els = [h]; return held(a[0].key) === 'true'; }));
els = all;
els = [Object.assign(first, {getBoundingClientRect: () => ({width: 0, height: 0})}), ...els];
say('a hidden one is held, and not mapped', held(a[0].key) === 'true' && !keys(map()).includes(a[0].key));
load(2);
say('another load, other keys', !keys(map()).some(k => keys(a).concat(keys(b)).includes(k)));
`, mapScript, fmt.Sprintf(heldScript, "wanted"))
	out, err := exec.Command(node, "-e", js).CombinedOutput()
	if err != nil || strings.Contains(string(out), "BAD") || strings.Count(string(out), "ok ") != 7 {
		t.Fatalf("%v\n%s", err, out)
	}
}

// framedPage holds its one element in a cross-origin frame's context, which
// the page's own script cannot see into.
type framedPage struct {
	Page
	fakeFrames
	gone bool
}

func (p *framedPage) Evaluate(context.Context, string) (string, error) { return "false", nil }

func (p *framedPage) evaluateIn(_ context.Context, id int, _ string) (string, error) {
	if p.gone {
		return "", errors.New("no such context")
	}
	return fmt.Sprint(id == 4), nil
}

// An element in a cross-origin frame is asked after in the frame, and one
// whose frame is gone is gone with it (CHALLENGES 511).
func TestHeldAsksTheElementsOwnFrame(t *testing.T) {
	for _, c := range []struct {
		page *framedPage
		e    Element
		want bool
	}{
		{&framedPage{}, Element{Key: "k", context: 4}, true},
		{&framedPage{}, Element{Key: "k"}, false},
		{&framedPage{gone: true}, Element{Key: "k", context: 4}, false},
		{&framedPage{}, Element{context: 4}, false},
	} {
		if got, err := Held(context.Background(), c.page, c.e); err != nil || got != c.want {
			t.Errorf("%+v: held %v (%v), want %v", c.e, got, err, c.want)
		}
	}
}
