package uitree

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

// Hide blanks what each node private names shows, and every node under it:
// text, label, value, placeholder, and an id that repeats one of them, as
// iOS's does. With repeated, it also blanks any node whose text, label or
// value holds a private node's whole label, as an iOS cell's composed label
// holds its notification's, or is the app name that label starts with, as a
// group's header is; not an app's icon. It records the count in t.Hidden and returns it.
// A real phone's notifications and system UI are its owner's (CHALLENGES 422).
func (t *Tree) Hide(private func(*Node) bool, repeated bool) int {
	if t == nil || t.Root == nil {
		return 0
	}
	var labels []string
	var hide func(n *Node, under bool)
	hide = func(n *Node, under bool) {
		if private(n) && !under {
			under = true
			if !n.Bounds.Empty() {
				t.HiddenAreas = append(t.HiddenAreas, n.Bounds)
			}
			if repeated && n.Label != "" {
				labels = append(labels, n.Label)
			}
		}
		if under && blank(n) {
			t.Hidden++
		}
		for _, c := range n.Children {
			hide(c, under)
		}
	}
	hide(t.Root, false)
	if len(labels) > 0 {
		apps := appNames(labels)
		t.Walk(func(n *Node) bool {
			named := n.Class != iconClass && namesAny(apps, n.Text, n.Label)
			if (named || holdsAny(labels, n.Text, n.Label, n.Value)) && blank(n) {
				t.Hidden++
				if !n.Bounds.Empty() {
					t.HiddenAreas = append(t.HiddenAreas, n.Bounds)
				}
			}
			return true
		})
	}
	return t.Hidden
}

// iconClass is a home screen app icon, which keeps its name: it is how an
// app is reached, and a notification's app name repeats it.
const iconClass = "XCUIElementTypeIcon"

// appNames takes the app name each notification's label starts with,
// "MOBIUMAPP, 3 hours ago, …".
func appNames(labels []string) []string {
	var out []string
	for _, l := range labels {
		if name, _, ok := strings.Cut(l, ", "); ok && name != "" {
			out = append(out, name)
		}
	}
	return out
}

func namesAny(names []string, fields ...string) bool {
	for _, f := range fields {
		for _, n := range names {
			if f != "" && strings.EqualFold(f, n) {
				return true
			}
		}
	}
	return false
}

func holdsAny(labels []string, fields ...string) bool {
	for _, f := range fields {
		for _, l := range labels {
			if f != "" && strings.Contains(f, l) {
				return true
			}
		}
	}
	return false
}

func blank(n *Node) bool {
	shown := n.Text != "" || n.Label != "" || n.Value != "" || n.Hint != ""
	if n.TestID != "" && (n.TestID == n.Text || n.TestID == n.Label) {
		n.TestID = ""
		shown = true
	}
	n.Text, n.Label, n.Value, n.Hint = "", "", "", ""
	return shown
}

// shownAttrs are the attributes a raw hierarchy shows text in, on both
// platforms.
var shownAttrs = map[string]bool{
	"text": true, "content-desc": true, "hint": true,
	"label": true, "value": true, "placeholderValue": true,
}

// HideSource is Hide for a raw hierarchy: it blanks the shown attributes of
// each element private names, of every element under it and, with repeated,
// of any element whose shown attributes hold a private element's whole label.
// An element's name is blanked where it repeats its label, as iOS's does.
// Like RedactSource, it rewrites only those start tags, and reports how many.
func HideSource(raw []byte, private func(xml.StartElement) bool, repeated bool) ([]byte, int, error) {
	var labels []string
	if repeated {
		var err error
		if labels, err = privateLabels(raw, private); err != nil {
			return nil, 0, err
		}
	}
	apps := appNames(labels)
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	type patch struct {
		from, to int64
		tag      []byte
	}
	var patches []patch
	depth, under := 0, -1
	for {
		start := dec.InputOffset()
		tok, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, err
		}
		// The decoder reports a self-closing element's end as well, so depth
		// counts every element the same way.
		switch el := tok.(type) {
		case xml.EndElement:
			depth--
			if depth == under {
				under = -1
			}
		case xml.StartElement:
			end := dec.InputOffset()
			if under < 0 && private(el) {
				under = depth
			}
			named := AttrValue(el, "type") != iconClass && namesAny(apps, shownValues(el)...)
			if under >= 0 || named || holdsAny(labels, shownValues(el)...) {
				selfClosing := bytes.HasSuffix(bytes.TrimRight(raw[start:end], " \t\r\n"), []byte("/>"))
				if tag, ok := blankTag(el, selfClosing); ok {
					patches = append(patches, patch{start, end, tag})
				}
			}
			depth++
		}
	}
	if len(patches) == 0 {
		return raw, 0, nil
	}
	var out bytes.Buffer
	prev := int64(0)
	for _, p := range patches {
		out.Write(raw[prev:p.from])
		out.Write(p.tag)
		prev = p.to
	}
	out.Write(raw[prev:])
	return out.Bytes(), len(patches), nil
}

func blankTag(el xml.StartElement, selfClosing bool) ([]byte, bool) {
	label := ""
	for _, a := range el.Attr {
		if a.Name.Local == "label" {
			label = a.Value
		}
	}
	changed := false
	for i, a := range el.Attr {
		hide := shownAttrs[a.Name.Local] || (a.Name.Local == "name" && a.Value != "" && a.Value == label)
		if hide && a.Value != "" {
			el.Attr[i].Value = ""
			changed = true
		}
	}
	if !changed {
		return nil, false
	}
	return renderStart(el, selfClosing), true
}

// privateLabels lists the label of each element private names.
func privateLabels(raw []byte, private func(xml.StartElement) bool) ([]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	var out []string
	for {
		tok, err := dec.RawToken()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if el, ok := tok.(xml.StartElement); ok && private(el) {
			for _, a := range el.Attr {
				if a.Name.Local == "label" && a.Value != "" {
					out = append(out, a.Value)
				}
			}
		}
	}
}

func shownValues(el xml.StartElement) []string {
	var out []string
	for _, a := range el.Attr {
		if shownAttrs[a.Name.Local] {
			out = append(out, a.Value)
		}
	}
	return out
}

// AttrValue is a raw element's attribute, or "".
func AttrValue(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
