package mobiumdriver

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// KeyboardKeys are the named keys app_keyboard can press, the same on both
// platforms. Tab is not among them: on Android it moves focus, and on iOS it
// types a tab character into the field — measured in the same text field on
// each — so one name would mean two things.
var KeyboardKeys = []string{"enter", "delete", "space"}

// FocusedField is the text field with keyboard focus, as the device server
// reports it. Value is raw: a caller that surfaces it redacts a password.
type FocusedField struct {
	ID       string
	Kind     string
	Value    string
	Password bool
	// MovedTo names the field that had focus once the text was in, when the
	// app moved focus on as it arrived — a one-time code's boxes do.
	MovedTo string
	// el is WebDriverAgent's element id, which names the same field on every
	// lookup.
	el string
	// at is where a password field on iOS was before it was typed into.
	at string
}

// focusLandWait bounds the wait for focus that is moving between fields.
const focusLandWait = time.Second

// focusLanded reads the focused field, and when none has focus waits briefly
// for one: an app that moves focus on as text arrives has it nowhere for a
// moment, and `keyboard --text` straight after typing a one-time code's first
// box found no field on the emulator, with the second box about to have it
// (CHALLENGES 332). No focus after the wait is still no focus.
func focusLanded(ctx context.Context, read func(context.Context) (*FocusedField, error)) (*FocusedField, error) {
	deadline := time.Now().Add(focusLandWait)
	for {
		f, err := read(ctx)
		if err != nil || f != nil || time.Now().After(deadline) {
			return f, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// ErrNoFocus is returned when no field has keyboard focus.
var ErrNoFocus = mobiumerr.New(mobiumerr.NoSuchElement, "no field has keyboard focus — tap one first, "+
	"or use app_type with a target, which finds and focuses the field itself")

// hideKeyboardWait bounds the wait for a hidden keyboard to be reported gone.
const hideKeyboardWait = 3 * time.Second

// keyboardOnScreenWait bounds the wait for a keyboard Android calls shown to
// be on the screen. A variable so a test can shorten it.
var keyboardOnScreenWait = 10 * time.Second

// keyboardDeclinedFor is how long a keyboard must keep saying it is not
// showing. On a busy emulator one on its way said so for under a second.
var keyboardDeclinedFor = 2 * time.Second

// ErrNoKeyboard is returned by HideKeyboard when the platform calls the
// keyboard shown and the keyboard put nothing on the screen.
var ErrNoKeyboard = mobiumerr.New(mobiumerr.NotConfirmed, "no keyboard is on the screen to hide")

// activeElement asks for the element with keyboard focus — W3C's Get Active
// Element, which both UiAutomator2 and WebDriverAgent answer with the focused
// text field (measured on each) — or reports ErrNoFocus.
func (c *w3cClient) activeElement(ctx context.Context) (string, error) {
	var resp struct {
		Value map[string]interface{} `json:"value"`
	}
	if err := c.do(ctx, http.MethodGet, c.sessionPath("/element/active"), nil, &resp); err != nil {
		if e, ok := mobiumerr.As(err); ok && e.Code == mobiumerr.NoSuchElement {
			return "", ErrNoFocus
		}
		return "", err
	}
	for _, key := range []string{"ELEMENT", "element-6066-11e4-a52e-4f735466cecf"} {
		if id, _ := resp.Value[key].(string); id != "" {
			return id, nil
		}
	}
	return "", ErrNoFocus
}

func (c *w3cClient) elementAttribute(ctx context.Context, elementID, name string) (string, error) {
	var resp struct {
		Value interface{} `json:"value"`
	}
	if err := c.do(ctx, http.MethodGet, c.sessionPath("/element/"+elementID+"/attribute/"+name), nil, &resp); err != nil {
		return "", err
	}
	switch v := resp.Value.(type) {
	case string:
		return v, nil
	case bool:
		if v {
			return "true", nil
		}
		return "false", nil
	case nil:
		return "", nil
	}
	return "", nil
}

func (c *w3cClient) elementText(ctx context.Context, elementID string) (string, error) {
	var resp struct {
		Value *string `json:"value"`
	}
	if err := c.do(ctx, http.MethodGet, c.sessionPath("/element/"+elementID+"/text"), nil, &resp); err != nil {
		return "", err
	}
	if resp.Value == nil {
		return "", nil
	}
	return *resp.Value, nil
}

// waitKeyboardGone polls until shown reports false.
func waitKeyboardGone(ctx context.Context, shown func(context.Context) (bool, error)) error {
	deadline := time.Now().Add(hideKeyboardWait)
	for {
		up, err := shown(ctx)
		if err != nil {
			return err
		}
		if !up {
			return nil
		}
		if time.Now().After(deadline) {
			return mobiumerr.New(mobiumerr.NotConfirmed, "asked the keyboard to hide and it is still up after %s", hideKeyboardWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func unknownKey(key string) error {
	return mobiumerr.New(mobiumerr.InvalidArgument, "unknown key %q (want %s)", key, strings.Join(KeyboardKeys, ", "))
}

// ---- Android --------------------------------------------------------------

var keyboardKeycodes = map[string]string{
	"enter": "KEYCODE_ENTER", "delete": "KEYCODE_DEL", "space": "KEYCODE_SPACE",
}

func androidPressKeyboardKey(ctx context.Context, adb interface {
	PressKey(context.Context, string) error
}, key string) error {
	code, ok := keyboardKeycodes[key]
	if !ok {
		return unknownKey(key)
	}
	return adb.PressKey(ctx, code)
}

// androidHideKeyboard sends Back, and only while the keyboard is up: Back is
// the key the keyboard consumes first, which Android defines, but with no
// keyboard showing it navigates the app back instead. Android says "shown"
// before the keyboard is on the screen to take the key, over 3 s before on a
// busy emulator, so it waits for that too (CHALLENGES 550).
func androidHideKeyboard(ctx context.Context, adb interface {
	KeyboardShown(context.Context) (bool, error)
	KeyboardRegions(context.Context) ([][4]int, error)
	KeyboardDeclined(context.Context) (bool, error)
	PressKey(context.Context, string) error
}) error {
	up, err := adb.KeyboardShown(ctx)
	if err != nil || !up {
		return err
	}
	var declined time.Time
	for deadline := time.Now().Add(keyboardOnScreenWait); ; {
		at, err := adb.KeyboardRegions(ctx)
		if err != nil {
			return err
		}
		if len(at) > 0 {
			break
		}
		if up, err := adb.KeyboardShown(ctx); err != nil || !up {
			return err
		}
		if no, err := adb.KeyboardDeclined(ctx); err != nil || !no {
			declined = time.Time{}
		} else if declined.IsZero() {
			declined = time.Now()
		} else if time.Since(declined) >= keyboardDeclinedFor {
			return ErrNoKeyboard
		}
		if time.Now().After(deadline) {
			return mobiumerr.New(mobiumerr.NotConfirmed, "Android says the keyboard is up, and it was not on the screen "+
				"after %s — back was not pressed, since the app would get it", keyboardOnScreenWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if err := adb.PressKey(ctx, "KEYCODE_BACK"); err != nil {
		return err
	}
	return waitKeyboardGone(ctx, adb.KeyboardShown)
}

// KeyboardShown reads mInputShown.
func (u *UIA2) KeyboardShown(ctx context.Context) (bool, error) { return u.adb.KeyboardShown(ctx) }

// KeyboardRegions reports where the keyboard takes touches, in pixels.
func (u *UIA2) KeyboardRegions(ctx context.Context) ([]uitree.Rect, error) {
	return androidKeyboardRegions(ctx, u.adb)
}

// KeyboardRegions reports where the keyboard takes touches, in pixels.
func (a *Android) KeyboardRegions(ctx context.Context) ([]uitree.Rect, error) {
	return androidKeyboardRegions(ctx, a.adb)
}

// ClipboardPreviewRegions reports where Android's clipboard preview takes
// touches, in pixels.
func (u *UIA2) ClipboardPreviewRegions(ctx context.Context) ([]uitree.Rect, error) {
	return rects(u.adb.ClipboardPreviewRegions(ctx))
}

func androidKeyboardRegions(ctx context.Context, adb *device.ADB) ([]uitree.Rect, error) {
	return rects(adb.KeyboardRegions(ctx))
}

func rects(raw [][4]int, err error) ([]uitree.Rect, error) {
	if err != nil {
		return nil, err
	}
	rects := make([]uitree.Rect, len(raw))
	for i, r := range raw {
		rects[i] = uitree.Rect{X1: r[0], Y1: r[1], X2: r[2], Y2: r[3]}
	}
	return rects, nil
}

// PressKeyboardKey sends a named key.
func (u *UIA2) PressKeyboardKey(ctx context.Context, key string) error {
	if err := u.focusFilled(ctx); err != nil {
		return err
	}
	return androidPressKeyboardKey(ctx, u.adb, key)
}

// HideKeyboard hides the soft keyboard, confirmed by reading it back.
func (u *UIA2) HideKeyboard(ctx context.Context) error { return androidHideKeyboard(ctx, u.adb) }

// FocusedField reports the field with keyboard focus, or nil.
func (u *UIA2) FocusedField(ctx context.Context) (*FocusedField, error) {
	id, err := u.w3c.activeElement(ctx)
	if err == ErrNoFocus {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Android answers the active-element question with whatever it last had,
	// so the element is asked whether it is focused.
	if focused, _ := u.w3c.elementAttribute(ctx, id, "focused"); focused != "true" {
		return nil, nil
	}
	f := &FocusedField{el: id}
	f.ID, _ = u.w3c.elementAttribute(ctx, id, "resource-id")
	f.Kind, _ = u.w3c.elementAttribute(ctx, id, "class")
	pw, _ := u.w3c.elementAttribute(ctx, id, "password")
	f.Password = pw == "true"
	if f.Value, err = u.w3c.elementText(ctx, id); err != nil {
		return nil, err
	}
	// An empty field reports its placeholder as its text, and the same
	// string as its hint — measured on API 35 — so the two agreeing means
	// empty. Without this, an empty field looked full and every append to
	// it was reported as a mismatch.
	if hint, _ := u.w3c.elementAttribute(ctx, id, "hint"); hint != "" && hint == f.Value {
		f.Value = ""
	}
	return f, nil
}

// HasFocus reads the node's own `focused`, which UiAutomator2 reports.
func (u *UIA2) HasFocus(_ context.Context, n *uitree.Node) (bool, error) { return n.Focused, nil }

// TypeIntoFocus adds text to the end of the focused field and confirms it.
//
// UiAutomator2 cannot type at the cursor: its keys endpoint sets the field's
// text. Asked to add, it clears the field, reads it again, and adds only when
// it reads empty: "ab" then "cd" left "cd" in a native field, and a field in
// Chrome took "again" and "againk2" as "againagaink2" now and then
// (CHALLENGES 514). So it is asked to replace, and the field is read, and written back as what it held plus the
// text: the end of the field rather than the cursor, which is where a
// just-focused field's cursor is anyway. A password field cannot be read —
// it reports one bullet per character — so one that already holds something
// is refused rather than silently replaced.
func (u *UIA2) TypeIntoFocus(ctx context.Context, text string) (*FocusedField, error) {
	if err := u.focusFilled(ctx); err != nil {
		return nil, err
	}
	before, err := focusLanded(ctx, u.FocusedField)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return nil, ErrNoFocus
	}
	want := before.Value + text
	if before.Password {
		if n := len([]rune(before.Value)); n > 0 {
			return nil, mobiumerr.New(mobiumerr.Unsupported, "the focused password field already holds %d characters, "+
				"which Android will not read back, and typing here would replace them — type the whole password "+
				"with app_fill, or delete it first (app_keyboard with key \"delete\")", n)
		}
		want = text
	}
	if err := u.w3c.do(ctx, http.MethodPost, u.w3c.sessionPath("/keys"), map[string]interface{}{"text": want, "replace": true}, nil); err != nil {
		return nil, err
	}
	after, err := u.FocusedField(ctx)
	// The app may move focus on as the text arrives, as a one-time code's
	// boxes do: on the emulator the digit was in the box, and the read just
	// after found focus between boxes, nowhere, and reported nothing
	// confirmed. The field typed into is read instead (CHALLENGES 332).
	if err == nil && before.el != "" && (after == nil || after.el != before.el) {
		return u.focusMoved(ctx, before, after, text, want)
	}
	if err != nil || after == nil {
		return nil, mobiumerr.New(mobiumerr.NotConfirmed, "typed into the focused field and could not read it back: "+
			"no field has focus now, as when a form moves to its next field as the text goes in").
			WithRemedy("read what landed with app_map or app_text before typing again — typing again may type it twice")
	}
	if after.Password {
		if len([]rune(after.Value)) != len([]rune(want)) {
			return after, mobiumerr.New(mobiumerr.NotConfirmed, "typed %d characters into the password field and it "+
				"holds %d", len([]rune(want)), len([]rune(after.Value)))
		}
		return after, nil
	}
	if after.Value != want {
		return after, mobiumerr.New(mobiumerr.NotConfirmed, "typed %q into %s and it holds %q", text, after.ID, after.Value)
	}
	return after, nil
}

// quoted is text as an error gives it: its length alone when it went into a
// password field, or may have, since one that shows its text until it is
// filled says so only after.
func quoted(text string, fields ...*FocusedField) string {
	for _, f := range fields {
		if f != nil && f.Password {
			return fmt.Sprintf("%d characters", len([]rune(text)))
		}
	}
	return fmt.Sprintf("%q", text)
}

// took says a field holds what was typed into it: a password's length is all
// that can be read of it.
func took(f *FocusedField, got, want string) bool {
	if f.Password {
		return len([]rune(got)) == len([]rune(want))
	}
	return got == want
}

// focusMoved confirms text typed into before once focus has left it, by
// reading before itself, and names where focus went once it has landed.
func (u *UIA2) focusMoved(ctx context.Context, before, after *FocusedField, text, want string) (*FocusedField, error) {
	got, err := u.w3c.elementText(ctx, before.el)
	if err != nil {
		return nil, mobiumerr.New(mobiumerr.NotConfirmed, "typed %s into %s, focus left it as the text arrived, and "+
			"it could not be read back: %w", quoted(text, before, after), before.ID, err).
			WithRemedy("read what landed with app_map or app_text before typing again — typing again may type it twice")
	}
	if hint, _ := u.w3c.elementAttribute(ctx, before.el, "hint"); hint != "" && hint == got {
		got = ""
	}
	// Focus in transit reads as none; give it a moment to land.
	for i := 0; after == nil && i < 5; i++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		after, _ = u.FocusedField(ctx)
	}
	typed := &FocusedField{ID: before.ID, Kind: before.Kind, Password: before.Password, Value: got, el: before.el}
	where := "nowhere yet"
	if after != nil && after.el != before.el {
		typed.MovedTo, where = after.ID, after.ID
	}
	if took(before, got, want) {
		return typed, nil
	}
	return typed, mobiumerr.New(mobiumerr.NotConfirmed, "typed %s into %s, which holds %s, and the app moved focus "+
		"to %s as it arrived", quoted(text, before, after), before.ID, quoted(got, before, after), where).
		WithRemedy("read what landed with app_map or app_text, then type what is missing into each field by name")
}

// The adb-only backend shares the device-side half and refuses the rest:
// `adb shell input text` mangles quotes and non-ASCII, which is why it
// already refuses app_type, and it has no way to ask what has focus.

// KeyboardShown reads mInputShown.
func (a *Android) KeyboardShown(ctx context.Context) (bool, error) { return a.adb.KeyboardShown(ctx) }

// PressKeyboardKey sends a named key.
func (a *Android) PressKeyboardKey(ctx context.Context, key string) error {
	return androidPressKeyboardKey(ctx, a.adb, key)
}

// HideKeyboard hides the soft keyboard, confirmed by reading it back.
func (a *Android) HideKeyboard(ctx context.Context) error { return androidHideKeyboard(ctx, a.adb) }

// FocusedField is refused: `uiautomator dump` has no notion of an active element.
func (a *Android) FocusedField(ctx context.Context) (*FocusedField, error) {
	return nil, mobiumerr.New(mobiumerr.Unsupported, "the uiautomator backend cannot tell which field has focus — "+
		"use the uiautomator2 backend")
}

// HasFocus reads the node's own `focused`, which `uiautomator dump` reports.
func (a *Android) HasFocus(_ context.Context, n *uitree.Node) (bool, error) { return n.Focused, nil }

// TypeIntoFocus is refused for the reason app_type is on this backend.
func (a *Android) TypeIntoFocus(ctx context.Context, text string) (*FocusedField, error) {
	return nil, mobiumerr.New(mobiumerr.Unsupported, "the uiautomator backend cannot type correctly: `adb shell input text` "+
		"mangles quotes and non-ASCII — use the uiautomator2 backend")
}

// ---- iOS ------------------------------------------------------------------

var iosKeyChars = map[string]string{"enter": "\n", "delete": "\b", "space": " "}

func (w *WDA) typeKeys(ctx context.Context, text string) error {
	return w.w3c.do(ctx, http.MethodPost, w.w3c.sessionPath("/wda/keys"),
		map[string]interface{}{"value": strings.Split(text, "")}, nil)
}

// KeyboardShown looks for the keyboard in the hierarchy, where iOS puts it —
// its keys along with it.
func (w *WDA) KeyboardShown(ctx context.Context) (bool, error) {
	// Read as every read is: under a notification banner WebDriverAgent
	// reads SpringBoard, which has no keyboard, and a raw read here said
	// "hidden" over a keyboard that was up — so `keyboard --hide` answered
	// "already hidden" and the next tap was refused as covered. Snapshot
	// reads the app under the banner (CHALLENGES 155, 288).
	tree, err := w.Snapshot(ctx)
	if err != nil {
		src, serr := w.w3c.source(ctx)
		if serr != nil {
			return false, err
		}
		return strings.Contains(src, `type="XCUIElementTypeKeyboard"`), nil
	}
	// On screen, not merely in the tree: with a hardware keyboard attached a
	// simulator keeps the software one below the screen's edge, where it
	// covers nothing and nobody can see it. Counting it said "shown" over an
	// empty screen, and the keyboard check believed it (CHALLENGES 107).
	return tree.Keyboard() != nil, nil
}

// PressKeyboardKey types the key's character, which is how WebDriverAgent
// presses a key: "\b" deleted two characters for two, "\n" pressed return.
func (w *WDA) PressKeyboardKey(ctx context.Context, key string) error {
	ch, ok := iosKeyChars[key]
	if !ok {
		return unknownKey(key)
	}
	return w.typeKeys(ctx, ch)
}

// HideKeyboard asks WebDriverAgent to dismiss the keyboard and confirms it
// went. An iPhone keyboard has no key that hides it — dismissing is the
// app's to decide — and WebDriverAgent says so: "Did not know how to dismiss
// the keyboard", measured on an iPhone 17 Pro simulator. That is refused
// with the way that usually works, not approximated by tapping somewhere.
func (w *WDA) HideKeyboard(ctx context.Context) error {
	up, err := w.KeyboardShown(ctx)
	if err != nil || !up {
		return err
	}
	if err := w.w3c.do(ctx, http.MethodPost, w.w3c.sessionPath("/wda/keyboard/dismiss"), map[string]interface{}{}, nil); err != nil {
		if e, ok := mobiumerr.As(err); ok && e.Details["w3c"] == "invalid element state" {
			return mobiumerr.New(mobiumerr.Unsupported, "an iPhone keyboard has no key that hides it, and this app "+
				"gave WebDriverAgent no other way — press enter (app_keyboard with key \"enter\"), which most "+
				"single-line fields answer by giving up focus, or tap outside the field: %w", err)
		}
		return err
	}
	return waitKeyboardGone(ctx, w.KeyboardShown)
}

// FocusedField reports the field with keyboard focus, or nil.
func (w *WDA) FocusedField(ctx context.Context) (*FocusedField, error) {
	id, err := w.w3c.activeElement(ctx)
	if err == ErrNoFocus {
		// Under a notification banner the question goes to SpringBoard,
		// where nothing has focus; asked of the app under it, the field
		// that has it answers (CHALLENGES 288).
		if app := w.appUnderBanner(ctx); app != "" {
			_ = w.asApp(ctx, app, func() error {
				id, err = w.w3c.activeElement(ctx)
				return err
			})
		}
	}
	if err == ErrNoFocus {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// On an Apple TV the keyboard has focus while it is up, and what is
	// typed is in its own text view; the field is the app's one it edits.
	if w.tvKeyboardFocused(ctx, id) {
		el, field, ok, err := w.tvEditor(ctx, nil)
		if err != nil {
			return nil, err
		}
		if ok {
			f := &FocusedField{el: el}
			if field != nil {
				f.ID, f.Kind = field.TestID, field.Class
				f.Password = field.Class == "XCUIElementTypeSecureTextField"
			}
			if f.Value, err = w.w3c.elementValue(ctx, el); err != nil {
				return nil, err
			}
			return f, nil
		}
	}
	f := &FocusedField{el: id}
	f.ID, _ = w.w3c.elementAttribute(ctx, id, "name")
	f.Kind, _ = w.w3c.elementAttribute(ctx, id, "type")
	f.Password = f.Kind == "XCUIElementTypeSecureTextField"
	if f.Value, err = w.w3c.elementValue(ctx, id); err != nil {
		return nil, err
	}
	// As on Android, an empty field reports its placeholder as its value —
	// "username" for an empty username field on the simulator. Taken at its
	// word, every append looked like a dropped keystroke, and the retry for
	// one then wrote the placeholder into the field: "usernamemob…". The
	// placeholder is its own attribute, so the two agreeing means empty.
	if ph, _ := w.w3c.elementAttribute(ctx, id, "placeholderValue"); ph != "" && ph == f.Value {
		f.Value = ""
	}
	return f, nil
}

// HasFocus asks whether n is the active element. The tree cannot say — every
// field reports focused="false", the one with the cursor included — but
// WebDriverAgent gives an element the same id on every lookup, and the active
// element is the field with the cursor: username's id, then password's after
// a tap on it, and "no such element" with nothing focused, measured on the
// simulator.
func (w *WDA) HasFocus(ctx context.Context, n *uitree.Node) (bool, error) {
	active, err := w.w3c.activeElement(ctx)
	if err == ErrNoFocus {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// On an Apple TV the keyboard has focus for the field it is editing.
	if w.tvKeyboardFocused(ctx, active) {
		if _, field, ok, err := w.tvEditor(ctx, nil); err != nil || ok {
			return ok && field != nil && sameField(field, n), err
		}
	}
	id, err := w.elementFor(ctx, n)
	if err != nil {
		return false, err
	}
	return id == active, nil
}

// sameFocus says two reads of the focus are of one field, by its name: an
// element id is bound to what the field held (focusMoved).
func sameFocus(a, b *FocusedField) bool {
	if a.ID != "" || b.ID != "" {
		return a.ID == b.ID
	}
	return a.el == b.el
}

// samePassword is sameFocus for a password field, which is typed again when it
// is short: a code's boxes may share a name, or have none, so one whose
// element id is another is the same only where the first was.
func (w *WDA) samePassword(ctx context.Context, before, after *FocusedField) bool {
	if before.el == after.el || before.at == "" {
		return sameFocus(before, after)
	}
	return before.ID == after.ID && before.at == w.place(ctx, after.el)
}

// place is an element's rectangle as the server gives it, or "".
func (w *WDA) place(ctx context.Context, id string) string {
	var resp struct {
		Value struct{ X, Y, Width, Height float64 } `json:"value"`
	}
	if err := w.w3c.do(ctx, http.MethodGet, w.w3c.sessionPath("/element/"+id+"/rect"), nil, &resp); err != nil ||
		resp.Value.Width == 0 {
		return ""
	}
	return fmt.Sprint(resp.Value)
}

// emptied is the field as it is now, holding what it held before.
func (f *FocusedField) emptied(before *FocusedField) *FocusedField {
	was := *f
	was.Value = before.Value
	return &was
}

// confirmPassword confirms keys typed into a focused password field by its
// length, which is all that can be read of it.
func (w *WDA) confirmPassword(ctx context.Context, before *FocusedField, text string) (*FocusedField, error) {
	had := len([]rune(before.Value))
	want := had + len([]rune(text))
	for attempt := 1; ; attempt++ {
		after, err := w.FocusedField(ctx)
		if err != nil || after == nil {
			return nil, mobiumerr.New(mobiumerr.NotConfirmed, "typed into the focused password field and could not "+
				"read its length back")
		}
		// Never typed again into another field: a form that moves on from a
		// PIN had it typed into the next one, in the clear (CHALLENGES 513).
		if !after.Password || !w.samePassword(ctx, before, after) {
			typed := *before
			if before.ID == after.ID {
				typed.ID = "" // boxes that share a name: ask the one typed into
			}
			return w.focusMoved(ctx, &typed, after, text, before.Value+text)
		}
		held := len([]rune(after.Value))
		if held == want {
			return after, nil
		}
		if had > 0 || attempt >= setTextAttempts {
			if err := w.keyboardLacks(ctx, text, len([]rune(text)), had, held); err != nil {
				return after, err
			}
			return after, mobiumerr.New(mobiumerr.NotConfirmed, "typed %d characters into the password field, which "+
				"held %d, and it holds %d — the keystrokes did not all arrive", len([]rune(text)), had, held)
		}
		id := after.el
		if err := w.w3c.clearElement(ctx, id); err != nil {
			return nil, err
		}
		if err := w.w3c.setElementValueAt(ctx, id, text, w.typingFrequency(attempt)); err != nil {
			return nil, err
		}
	}
}

// focusMoved confirms text typed into before once focus has moved to after,
// by reading before itself.
func (w *WDA) focusMoved(ctx context.Context, before, after *FocusedField, text, want string) (*FocusedField, error) {
	// Found again by its name: WebDriverAgent binds an element id to what
	// the element held, so the id read before the text went in is stale once
	// the field holds it, as every box was on the simulator.
	el := before.el
	if before.ID != "" {
		if id, err := w.elementFor(ctx, &uitree.Node{TestID: before.ID, Class: before.Kind}); err == nil {
			el = id
		}
	}
	got, err := w.w3c.elementValue(ctx, el)
	if err != nil {
		return nil, mobiumerr.New(mobiumerr.NotConfirmed, "typed %s into %s, the app moved focus to %s as it "+
			"arrived, and %s could not be read back: %w", quoted(text, before, after), before.ID, after.ID, before.ID, err)
	}
	if ph, _ := w.w3c.elementAttribute(ctx, el, "placeholderValue"); ph != "" && ph == got {
		got = ""
	}
	typed := &FocusedField{ID: before.ID, Kind: before.Kind, Password: before.Password, Value: got, MovedTo: after.ID, el: el}
	if took(before, got, want) {
		return typed, nil
	}
	return typed, mobiumerr.New(mobiumerr.NotConfirmed, "typed %s into %s, which holds %s, and the app moved focus "+
		"to %s as it arrived — not typed again, since a retry would go into %s", quoted(text, before, after), before.ID, quoted(got, before, after), after.ID,
		after.ID).
		WithRemedy("read what landed with app_map or app_text, then type what is missing into each field by name")
}

// TypeIntoFocus types at the cursor of the focused field and confirms it.
//
// iOS drops keystrokes: "mob ü\"q'" typed into the focused field on the
// simulator came back "m ü\"q'", reported as a success (CHALLENGES 61). So
// a mismatch is retried as app_type retries — the field set to what it
// should hold and read back. A password reads back as bullets, so only its
// length is compared, and it is retried only when it was empty before, the
// one case where what it should hold is known (CHALLENGES 159).
func (w *WDA) TypeIntoFocus(ctx context.Context, text string) (*FocusedField, error) {
	before, err := focusLanded(ctx, w.FocusedField)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return nil, ErrNoFocus
	}
	// An Apple TV types only through its keyboard, which select opens.
	if w.tv() {
		if _, _, _, err := w.tvKeyboardFor(ctx, nil); err != nil {
			return nil, err
		}
		if before, err = w.FocusedField(ctx); err != nil || before == nil {
			return nil, ErrNoFocus
		}
	}
	if before.Password {
		before.at = w.place(ctx, before.el)
	}
	if err := w.typeKeys(ctx, text); err != nil {
		return nil, err
	}
	if before.Password {
		return w.confirmPassword(ctx, before, text)
	}
	want := before.Value + text
	for attempt := 1; ; attempt++ {
		after, err := w.FocusedField(ctx)
		if err != nil || after == nil {
			return nil, mobiumerr.New(mobiumerr.NotConfirmed, "typed into the focused field and could not read it back: "+
				"no field has focus now, as when a form moves to its next field as the text goes in").
				WithRemedy("read what landed with app_map or app_text before typing again — typing again may type it twice")
		}
		if after.Value == want {
			return after, nil
		}
		// A Flutter field turns secure once it is filled (CHALLENGES 206).
		if after.Password && sameFocus(before, after) {
			return w.confirmPassword(ctx, after.emptied(before), text)
		}
		// The app may move focus on as the text arrives, as a one-time
		// code's boxes do, and then the field read back is the next one,
		// empty. Taken for a dropped keystroke, the digit was typed again
		// into each box after it: "2" into the second of six boxes left
		// them holding 1, 2, 2, 2. The field typed into is asked instead,
		// and never typed into again, since a retry goes where focus is.
		// An Apple TV's keyboard is one field read afresh each time, so
		// there the field it edits says whether focus moved.
		moved := before.el != "" && after.el != before.el
		if w.tv() && before.ID != "" {
			moved = after.ID != before.ID
		}
		if moved {
			return w.focusMoved(ctx, before, after, text, want)
		}
		if attempt >= setTextAttempts {
			return after, mobiumerr.New(mobiumerr.NotConfirmed, "typed %q and the field holds %q — iOS dropped a "+
				"keystroke, and retrying more slowly did not recover it", text, after.Value)
		}
		// The field just read, which is the focused element on a phone and
		// the keyboard's text view on an Apple TV.
		id := after.el
		if err := w.w3c.clearElement(ctx, id); err != nil {
			return nil, err
		}
		if err := w.w3c.setElementValueAt(ctx, id, want, w.typingFrequency(attempt)); err != nil {
			return nil, err
		}
	}
}
