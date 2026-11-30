package mobiumdriver

import (
	"context"
	"encoding/xml"
	"sync"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// A real phone's notifications and system UI are its owner's, so what they
// show is blanked before any tool sees it (CHALLENGES 422). On Android that
// is all of SystemUI: its notification shade, quick settings, lock screen and
// heads-up banners, whose ids vary by maker, so the whole package is hidden
// rather than a list of containers that could miss one. On an iPhone it is
// each notification, wherever SpringBoard shows it.

const systemUIPackage = "com.android.systemui"

// iosNotificationID is the identifier of a notification's view, in
// Notification Center, on the lock screen and as a banner.
const iosNotificationID = "NotificationShortLookView"

func androidPrivate(n *uitree.Node) bool { return n.Package == systemUIPackage }

func androidPrivateElement(el xml.StartElement) bool {
	return uitree.AttrValue(el, "package") == systemUIPackage
}

func iosPrivate(n *uitree.Node) bool { return n.TestID == iosNotificationID }

func iosPrivateElement(el xml.StartElement) bool {
	return uitree.AttrValue(el, "name") == iosNotificationID
}

// phoneCheck asks once whether an Android device is a real phone; a serial
// does not change from one to the other.
type phoneCheck struct {
	once  sync.Once
	phone bool
}

func (p *phoneCheck) is(ctx context.Context, adb *device.ADB) bool {
	// A driver built by a test has no device, and is not a phone.
	p.once.Do(func() { p.phone = adb != nil && !adb.IsEmulator(ctx) })
	return p.phone
}

// hideTree blanks a phone's private nodes in a parsed tree. An iOS cell
// composes its label from the notification it holds, so there a node
// repeating a notification's label is hidden too.
func hideTree(t *uitree.Tree, phone bool, private func(*uitree.Node) bool, repeated bool) *uitree.Tree {
	if phone && t != nil {
		t.Hide(private, repeated)
	}
	return t
}

// hideSource blanks a phone's private elements in a raw hierarchy.
func hideSource(src Source, phone bool, private func(xml.StartElement) bool, repeated bool) (Source, error) {
	if !phone || len(src.XML) == 0 {
		return src, nil
	}
	out, _, err := uitree.HideSource(src.XML, private, repeated)
	if err != nil {
		return Source{}, err
	}
	src.XML = out
	return src, nil
}
