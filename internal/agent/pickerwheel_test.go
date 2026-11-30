package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// wheelScreen is Contacts' birthday picker on the iOS 27 simulator, its
// month wheel reading month.
func wheelScreen(t *testing.T, month string) *uitree.Tree {
	t.Helper()
	wheel := `<XCUIElementTypePickerWheel type="XCUIElementTypePickerWheel" value="` + month + `" name="" label="" ` +
		`enabled="true" visible="true" accessible="true" x="0" y="500" width="100" height="200" traits="Adjustable"/>`
	xml := `<?xml version="1.0" encoding="UTF-8"?><XCUIElementTypeApplication type="XCUIElementTypeApplication" ` +
		`name="Contacts" label="Contacts" enabled="true" visible="true" accessible="false" x="0" y="0" width="440" height="956">` +
		`<XCUIElementTypeWindow type="XCUIElementTypeWindow" enabled="true" visible="true" accessible="false" x="0" y="0" width="440" height="956">` +
		`<XCUIElementTypePicker type="XCUIElementTypePicker" enabled="true" visible="true" accessible="false" x="0" y="500" width="440" height="200">` +
		wheel + `</XCUIElementTypePicker></XCUIElementTypeWindow></XCUIElementTypeApplication>`
	tree, err := uitree.ParseIOS([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// wheelDriver turns its one wheel, and records what it was asked for.
type wheelDriver struct {
	recordingTyper
	turned []string
}

func (d *wheelDriver) SetPickerWheel(ctx context.Context, n *uitree.Node, value string) error {
	d.turned = append(d.turned, value)
	return nil
}

// TestFillTurnsAPickerWheel: app_fill turns a wheel to a value, never typing
// into it; app_type and an empty value are refused, naming app_fill. Before
// this, app_fill refused a wheel and said to drag it like a slider's thumb,
// which a wheel does not have (CHALLENGES 423).
func TestFillTurnsAPickerWheel(t *testing.T) {
	run := func(text string, replace bool) (*wheelDriver, *ToolsCallResult, error) {
		d := &wheelDriver{}
		d.screens = []*uitree.Tree{wheelScreen(t, "May")}
		h := NewHandlers()
		h.implicitWait, h.settleWindow = 0, 0
		s := &session{dev: fakeDevice(), driver: d, backend: BackendWDA}
		res, err := h.typeTextOn(context.Background(), s,
			map[string]interface{}{"target": "role=adjustable", "text": text}, replace)
		return d, res, err
	}
	d, res, err := run("March", true)
	if err != nil || len(d.turned) != 1 || d.turned[0] != "March" || len(d.set) != 0 {
		t.Fatalf("fill March: turned %v, typed %q (%v)", d.turned, d.set, err)
	}
	if !strings.Contains(res.Content[0].Text, "turned") {
		t.Errorf("the result: %q", res.Content[0].Text)
	}
	for _, c := range []struct {
		text    string
		replace bool
	}{{"March", false}, {"", true}} {
		d, _, err := run(c.text, c.replace)
		if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument || len(d.turned)+len(d.set) != 0 || !strings.Contains(err.Error(), "app_fill") {
			t.Errorf("text %q replace %v: %v, turned %v", c.text, c.replace, err, d.turned)
		}
		if strings.Contains(err.Error(), "thumb") {
			t.Errorf("the refusal still says to drag a thumb: %v", err)
		}
	}
}
