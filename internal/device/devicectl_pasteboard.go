package device

import (
	"context"
	"encoding/json"
	"strings"
)

// A phone's pasteboard through Xcode 27.1's devicectl (CHALLENGES 455). It
// worked with the phone locked, where WebDriverAgent does not. There is no
// clear: copying empty text leaves one empty item.

// Copy writes text to the phone's general pasteboard, as UTF-8 text.
func (d *Devicectl) Copy(ctx context.Context, text string) error {
	_, _, err := execDevicectl(ctx, d.Path, strings.NewReader(text), false,
		"device", "pasteboard", "copy", "--device", d.Phone.UDID)
	return err
}

// Paste reads the text on the phone's general pasteboard. Run without -q,
// devicectl printed "Pasteboard is empty." on standard output, where the
// text goes, for a pasteboard with nothing on it; so it runs quiet, and the
// result decides emptiness: no content type, or no bytes, is "".
func (d *Devicectl) Paste(ctx context.Context) (string, error) {
	res, out, err := execDevicectl(ctx, d.Path, nil, true, "device", "pasteboard", "paste", "--device", d.Phone.UDID, "-q")
	if err != nil {
		return "", err
	}
	var r struct {
		ContentType string `json:"contentType"`
		ContentSize *int   `json:"contentSize"`
	}
	if json.Unmarshal(res, &r) == nil && (r.ContentType == "" || r.ContentSize != nil && *r.ContentSize == 0) {
		return "", nil
	}
	return string(out), nil
}
