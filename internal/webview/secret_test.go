package webview

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

// The map's script, run on a page that is only as much of one as it needs: a
// secret field's text is in nothing it returns, and the field is still named.
func TestMapScriptLeavesOutASecret(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	js := fmt.Sprintf(`
global.window = global;
const view = {getComputedStyle: (e) => e.style || {}, frameElement: null};
const el = (tag, attrs, more) => Object.assign({tagName: tag, type: attrs.type, ownerDocument: {defaultView: view}, id: '',
  getAttribute: (n) => n in attrs ? attrs[n] : null,
  getBoundingClientRect: () => ({x: 0, y: 0, width: 9, height: 9})}, more);
const els = [
  el('INPUT', {type: 'password', 'aria-label': 'PIN'}, {value: 'hunter2'}),
  el('INPUT', {type: 'password', placeholder: 'dots'}, {value: 'hunter2', labels: [{innerText: 'Password'}]}),
  el('INPUT', {type: 'text', autocomplete: 'section-a current-password', 'aria-label': 'Shown'}, {value: 'hunter2'}),
  el('INPUT', {type: 'text', 'aria-label': 'Dotted'}, {value: 'hunter2', style: {webkitTextSecurity: 'disc'}}),
  el('DIV', {contenteditable: 'true', title: 'Typed'}, {innerText: 'hunter2', style: {webkitTextSecurity: 'disc'}}),
  el('INPUT', {type: 'password'}, {value: 'hunter2'}),
  el('INPUT', {type: 'password'}, {value: 'hunter2', labels: [{innerText: 'Tied'}]}),
  el('INPUT', {type: 'password', 'aria-label': 'Later'}, {value: 'hunter2'}),
  el('INPUT', {type: 'text', autocomplete: 'New-Password', 'aria-label': 'New'}, {value: 'hunter2'}),
  el('INPUT', {type: 'text', 'aria-label': 'City'}, {value: 'Oslo', style: {webkitTextSecurity: 'none'}}),
  el('DIV', {onclick: ''}, {innerText: 'Code hunter2', querySelectorAll: () => [els[4]]}),
];
global.document = {querySelectorAll: (s) => s === 'iframe,frame' ? [] : els};
const map = () => %s;
const first = JSON.parse(map());
els[7].type = 'text'; els[0].value = 'hunter2!'; // shown by the page's own button, and changed
const again = JSON.parse(map());
if (again[0].changes !== first[0].changes + 1 || again[1].changes !== first[1].changes || again[9].changes) throw new Error('changes');
console.log(JSON.stringify(again));`, mapScript)
	out, err := exec.Command(node, "-e", js).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var got []Element
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var labels []string
	for _, e := range got {
		labels = append(labels, e.Label)
	}
	if l := strings.Join(labels, "|"); strings.Contains(string(out), "hunter2") || l != "PIN|dots|Shown|Dotted|Typed||Tied|Later|New|Oslo|Code •••••••" {
		t.Errorf("labels %s in %s", l, out)
	}
}

// The page's text and source, run the same way: bullets for a secret, the rest
// as it is, and no source at all from a copy that is not in step with the page.
func TestTextAndSourceLeaveOutASecret(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	js := fmt.Sprintf(`
global.window = global;
const view = {getComputedStyle: (e) => e.style || {}};
const el = (tag, attrs, text, style) => ({tagName: tag, localName: tag.toLowerCase(), type: attrs.type, attrs: {...attrs}, textContent: text,
  innerText: text, style, ownerDocument: {defaultView: view}, getAttribute(n) { return n in this.attrs ? this.attrs[n] : null; },
  hasAttribute(n) { return n in this.attrs; }, setAttribute(n, v) { this.attrs[n] = v; }});
const dots = {webkitTextSecurity: 'disc'};
const els = [el('P', {}, 'Order'), el('INPUT', {type: 'password', value: 'hunter2'}, ''), el('INPUT', {type: 'text', value: 'Oslo'}, ''),
  el('TEXTAREA', {}, 'hunter3', dots), el('DIV', {contenteditable: 'true'}, 'hunter4', dots), el('DIV', {contenteditable: 'true'}, 'hunter45', dots),
  el('DIV', {contenteditable: 'true'}, 'Note'), el('input', {type: 'password', value: 'hunter2'}, '')];
let extra = [];
const copy = () => { const all = [...extra, ...els.map(e => el(e.tagName, e.attrs, e.textContent))];
  return {querySelectorAll: () => all, get outerHTML() { return all.map(e => e.localName + '=' + (e.attrs.value || e.textContent)).join(' '); }}; };
global.document = {contentType: 'text/html', implementation: {createHTMLDocument: () => ({importNode: copy})},
  documentElement: {querySelectorAll: () => els}, body: {innerText: 'Order hunter4 hunter45 Note', querySelectorAll: () => els.filter(e => 'contenteditable' in e.attrs)}};
console.log(%s);
console.log(JSON.parse(%s).html);
extra = [el('SPAN', {}, '')];
try { console.log(%s); } catch (e) { console.log('refused'); }`, pageTextScript, sourceScript, sourceScript)
	out, err := exec.Command(node, "-e", js).CombinedOutput()
	if want := "Order ••••••• •••••••• Note\np=Order input=••••••• input=Oslo textarea=••••••• div=••••••• div=•••••••• div=Note input=•••••••\nrefused\n"; err != nil || string(out) != want {
		t.Errorf("%v\n%s\nwant\n%s", err, out, want)
	}
}

// The focused field, looked for through shadow roots and frames.
func TestFocusSaysWhetherTheFieldIsSecret(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	js := fmt.Sprintf(`
global.window = global;
const field = (type) => ({tagName: 'INPUT', type, ownerDocument: {defaultView: {getComputedStyle: () => ({})}}, getAttribute: () => null});
const host = (e) => ({tagName: 'X-HOST', shadowRoot: {activeElement: e}}), frame = (d) => ({tagName: 'IFRAME', contentDocument: d});
const ask = (e) => { global.document = {activeElement: e}; return %s; };
console.log([field('text'), field('password'), host(field('password')), frame({activeElement: field('password')}),
  frame({activeElement: host(field('text'))}), frame(null), null].map(ask).join(' '));`, focusScript)
	out, err := exec.Command(node, "-e", js).CombinedOutput()
	if want := "false true true true false true false\n"; err != nil || string(out) != want {
		t.Errorf("%v: got %s, want %s", err, out, want)
	}
}

// Each script that gives a page's text to output asks whether it is secret.
// What each then does is web-secrets.sh's to show, on a real page.
func TestEveryScriptThatGivesTextAsksFirst(t *testing.T) {
	for name, script := range map[string]string{
		"focus": focusScript, "map": mapScript, "fill": fillScript, "text": pageTextScript, "source": sourceScript,
		"cover": actionableScript, "cover of a frame": frameHitScript,
	} {
		if own := strings.ReplaceAll(script, candidatesJS, ""); !strings.Contains(own, "__mobiumSecret(") && !strings.Contains(own, "__mobiumText(") {
			t.Errorf("%s does not ask", name)
		} else if strings.HasPrefix(name, "cover") && !strings.Contains(own, "__mobiumSecret(") {
			t.Errorf("%s does not ask whether the control itself is secret", name)
		}
	}
}
