package mobiumdriver

import "context"

// The clipboard is one capability on iOS and half of one on Android, so the
// backends implement what each can honestly do. See the Clipboard and
// ClipboardReader docs for why the read is missing on one side.

// SetClipboard writes the device clipboard through the UiAutomator2 server.
func (u *UIA2) SetClipboard(ctx context.Context, text string) error {
	return u.w3c.setClipboard(ctx, text)
}

// SetClipboard writes the clipboard: simctl on a simulator, devicectl on a
// phone. A phone's is its owner's, and what it held is not put back: there
// is no clear, and keeping it would mean reading it.
func (w *WDA) SetClipboard(ctx context.Context, text string) error {
	if w.phone != nil {
		if err := w.phoneCan(ctx, CapClipboard); err != nil {
			return err
		}
		return w.phone.Copy(ctx, text)
	}
	return w.sim.SetPasteboard(ctx, text)
}

// ClipboardText reads the clipboard: simctl on a simulator, devicectl on a
// phone.
//
// UIA2 deliberately has no counterpart: UiAutomator2's get_clipboard returns
// an empty string on Android 10 and later however full the clipboard is,
// because reading requires the requesting app to have focus and the server has
// no activity of its own. Implementing it here would turn "cannot read" into
// "is empty".
func (w *WDA) ClipboardText(ctx context.Context) (string, error) {
	if w.phone != nil {
		if err := w.phoneCan(ctx, CapClipboardRead); err != nil {
			return "", err
		}
		return w.phone.Paste(ctx)
	}
	return w.sim.Pasteboard(ctx)
}
