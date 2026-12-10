package mobiumdriver

import (
	"context"
	"encoding/xml"
	"strings"
	"sync"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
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

// iosPrivateIn is iosPrivate for one tree, less the banner the app in front
// posted itself. That banner is the app's own output, which a test asserts
// on like any other text; hidden, it also hid everything naming the app,
// the app's own root included, and a screenshot came back black.
func iosPrivateIn(t *uitree.Tree) func(*uitree.Node) bool {
	own := ownBanner(t)
	return func(n *uitree.Node) bool { return iosPrivate(n) && n != own }
}

// ownBanner is a banner hung beside the app it shows over (as underBanner
// lays it, on the tree's root) whose sender is that app, or nil. A banner's label
// starts with its sender's display name, in capitals on iOS 26 and 27
// ("MOBIUMAPP, now, Mobium, ..."), and carries no bundle id; the
// application element's label is the app's display name. Notification Center and the lock screen
// are SpringBoard's tree, whose root is no sender, so they stay hidden.
func ownBanner(t *uitree.Tree) *uitree.Node {
	if t == nil || t.Root == nil {
		return nil
	}
	app := ""
	for _, n := range t.Root.Children {
		if n.Class == "XCUIElementTypeApplication" {
			app = strings.TrimSpace(n.Label)
			break
		}
	}
	if app == "" || strings.EqualFold(app, "SpringBoard") {
		return nil
	}
	for _, n := range t.Root.Children {
		if n.TestID != iosNotificationID {
			continue
		}
		sender, _, _ := strings.Cut(n.Label, ",")
		if strings.EqualFold(strings.TrimSpace(sender), app) {
			return n
		}
	}
	return nil
}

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

// maskShot is a real phone's screenshot with what Hide hides painted black.
// The screen is read before the capture and after it, and both reads' areas
// are masked, so a shade that opened or closed around the capture is
// covered. A screen that cannot be read refuses the screenshot rather than
// sending it unchecked (CHALLENGES 425).
func maskShot(ctx context.Context, snap func(context.Context) (*uitree.Tree, error),
	take func(context.Context) ([]byte, error)) ([]byte, error) {
	before, err := snap(ctx)
	if err != nil {
		return nil, unchecked(err)
	}
	shot, err := take(ctx)
	if err != nil {
		return nil, err
	}
	after, err := snap(ctx)
	if err != nil {
		return nil, unchecked(err)
	}
	return uitree.MaskPNG(shot, append(append([]uitree.Rect{}, before.HiddenAreas...), after.HiddenAreas...))
}

func unchecked(err error) error {
	return mobiumerr.Wrap(mobiumerr.CodeOf(err), err, "a real phone's screenshot is checked for its "+
		"notifications and system UI first, and the screen could not be read")
}
