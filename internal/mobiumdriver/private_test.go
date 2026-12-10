package mobiumdriver

import (
	"bytes"
	"context"
	"html"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// fixture reads a hierarchy from this package's testdata, or uitree's.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	if raw, err := os.ReadFile(filepath.Join("testdata", name)); err == nil {
		return raw
	}
	raw, err := os.ReadFile(filepath.Join("..", "uitree", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// shown is everything a tree hands a tool: its text, and each mapped label.
func shown(tree *uitree.Tree) string {
	var b strings.Builder
	b.WriteString(tree.Text())
	for _, e := range tree.Map() {
		b.WriteString("\n" + e.Label)
	}
	return b.String()
}

// TestPhoneShadeIsHidden: the Android 17 emulator's shade, open over a
// posted notification, a message and quick settings. On a real phone none
// of it reaches a tool, through the tree or the raw source (CHALLENGES 422).
func TestPhoneShadeIsHidden(t *testing.T) {
	raw := fixture(t, "android17-shade-open.xml")
	private := []string{"SecretTitle", "Secret body 4821", "555-1234", "mobium set message", "AndroidWifi"}

	tree, err := uitree.ParseAndroid(raw)
	if err != nil {
		t.Fatal(err)
	}
	before := shown(tree)
	for _, s := range private {
		if !strings.Contains(before, s) && !strings.Contains(string(raw), s) {
			t.Fatalf("the fixture does not show %q, so its absence would prove nothing", s)
		}
	}
	if !strings.Contains(before, "SecretTitle") {
		t.Fatal("the unhidden tree does not show the notification, so the test cannot fail")
	}

	hideTree(tree, true, androidPrivate, false)
	if tree.Hidden == 0 {
		t.Error("nothing was hidden")
	}
	after := shown(tree)
	for _, s := range private {
		if strings.Contains(after, s) {
			t.Errorf("%q still reaches a tool from the tree", s)
		}
	}

	src, err := hideSource(Source{XML: raw}, true, androidPrivateElement, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range private {
		if strings.Contains(string(src.XML), s) {
			t.Errorf("%q still reaches a tool from the source", s)
		}
	}
	if _, err := uitree.ParseAndroid(src.XML); err != nil {
		t.Errorf("the hidden source no longer parses: %v", err)
	}

	// An emulator's shade is the test's own, and is left alone.
	emu, _ := uitree.ParseAndroid(raw)
	hideTree(emu, false, androidPrivate, false)
	if !strings.Contains(shown(emu), "SecretTitle") {
		t.Error("an emulator's shade was hidden")
	}
}

// TestPhoneAppIsNotHidden: an app's own screen on a phone keeps its text,
// and an iPhone's home screen keeps its icons' names, a banner over it or not.
func TestPhoneAppIsNotHidden(t *testing.T) {
	home, err := uitree.ParseIOS(fixture(t, "ios-springboard.xml"))
	if err != nil {
		t.Fatal(err)
	}
	before := shown(home)
	hideTree(home, true, iosPrivate, true)
	if home.Hidden != 0 || shown(home) != before {
		t.Errorf("the home screen changed: %d hidden", home.Hidden)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "springboard-banner-ios26.xml"))
	if err != nil {
		t.Fatal(err)
	}
	banner, err := uitree.ParseIOS(raw)
	if err != nil {
		t.Fatal(err)
	}
	icons := 0
	banner.Walk(func(n *uitree.Node) bool {
		if n.Class == "XCUIElementTypeIcon" && n.Label != "" {
			icons++
		}
		return true
	})
	hideTree(banner, true, iosPrivate, true)
	if banner.Hidden == 0 {
		t.Error("the banner was not hidden")
	}
	banner.Walk(func(n *uitree.Node) bool {
		if n.Class == "XCUIElementTypeIcon" && n.Label != "" {
			icons--
		}
		return true
	})
	if icons != 0 {
		t.Errorf("%d icons lost their names under a banner", icons)
	}

	tree, err := uitree.ParseAndroid(fixture(t, "fdroid-list-uia2.xml"))
	if err != nil {
		t.Fatal(err)
	}
	before = shown(tree)
	hideTree(tree, true, androidPrivate, false)
	if tree.Hidden != 0 || shown(tree) != before {
		t.Errorf("an app's screen changed: %d hidden", tree.Hidden)
	}
}

// TestPhoneNotificationCenterIsHidden: on an iPhone each notification is
// hidden, title and body, in Notification Center, in a group and as a
// banner, including the cell above it that repeats its label.
func TestPhoneNotificationCenterIsHidden(t *testing.T) {
	titled := regexp.MustCompile(`name="(?:NotificationTitle|TextContent\.Primary)"[^>]*label="([^"]+)"`)
	for _, name := range []string{"ios26-notification-center.xml", "ios26-notification-center-group.xml", "ios26-notification-banner.xml"} {
		raw := fixture(t, name)
		var private []string
		for _, m := range titled.FindAllSubmatch(raw, -1) {
			private = append(private, html.UnescapeString(string(m[1])))
		}
		tree, err := uitree.ParseIOS(raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(private) == 0 || !strings.Contains(shown(tree), private[0]) {
			t.Fatalf("%s: no notification shown before hiding (%q), so the test cannot fail", name, private)
		}
		hideTree(tree, true, iosPrivate, true)
		src, err := hideSource(Source{XML: raw}, true, iosPrivateElement, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range private {
			if strings.Contains(shown(tree), s) {
				t.Errorf("%s: %q still reaches a tool from the tree", name, s)
			}
			if strings.Contains(html.UnescapeString(string(src.XML)), s) {
				t.Errorf("%s: %q still reaches a tool from the source", name, s)
			}
		}
	}
}

// whitePNG is a white screenshot of the given size.
func whitePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pixelAt(t *testing.T, shot []byte, x, y int) color.Color {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(shot))
	if err != nil {
		t.Fatal(err)
	}
	return color.RGBAModel.Convert(img.At(x, y))
}

// TestPhoneScreenshotMasksTheShade: a real phone's screenshot has the areas
// Hide hid painted black, from a read before the capture and one after; the
// rest is left alone; and a screen that cannot be read refuses the
// screenshot rather than sending it unchecked (CHALLENGES 425).
func TestPhoneScreenshotMasksTheShade(t *testing.T) {
	shade, err := uitree.ParseAndroid(fixture(t, "android17-shade-open.xml"))
	if err != nil {
		t.Fatal(err)
	}
	hideTree(shade, true, androidPrivate, false)
	if len(shade.HiddenAreas) == 0 {
		t.Fatal("no hidden areas, so the test cannot fail")
	}
	app := &uitree.Tree{Root: &uitree.Node{}}
	area := shade.HiddenAreas[0]
	cx, cy := area.Center()
	black := color.RGBA{0, 0, 0, 255}
	white := color.RGBA{255, 255, 255, 255}

	// The shade in either read is masked: it may open, or close, around the capture.
	for _, reads := range [][]*uitree.Tree{{shade, app}, {app, shade}} {
		i := 0
		snap := func(context.Context) (*uitree.Tree, error) { t := reads[i]; i++; return t, nil }
		take := func(context.Context) ([]byte, error) { return whitePNG(t, 1080, 2400), nil }
		shot, err := maskShot(context.Background(), snap, take)
		if err != nil {
			t.Fatal(err)
		}
		if got := pixelAt(t, shot, cx, cy); got != black {
			t.Errorf("the shade's area reads %v, not black", got)
		}
	}

	// Nothing private: the screenshot is the device's, untouched.
	plain := whitePNG(t, 1080, 2400)
	shot, err := maskShot(context.Background(),
		func(context.Context) (*uitree.Tree, error) { return app, nil },
		func(context.Context) ([]byte, error) { return plain, nil })
	if err != nil || !bytes.Equal(shot, plain) || pixelAt(t, shot, cx, cy) != white {
		t.Errorf("an ordinary screenshot was changed (%v)", err)
	}

	took := false
	_, err = maskShot(context.Background(),
		func(context.Context) (*uitree.Tree, error) {
			return nil, mobiumerr.New(mobiumerr.Timeout, "read timed out")
		},
		func(context.Context) ([]byte, error) { took = true; return plain, nil })
	if mobiumerr.CodeOf(err) != mobiumerr.Timeout || took {
		t.Errorf("an unreadable screen: %v, captured %v", err, took)
	}
}

// bannerOverApp is what underBanner hands back on a phone: the app's tree,
// with SpringBoard's banner hung last on its root.
func bannerOverApp(t *testing.T, sender, body string) *uitree.Tree {
	t.Helper()
	tree, err := uitree.ParseIOS([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<XCUIElementTypeApplication type="XCUIElementTypeApplication" name="MobiumApp" label="MobiumApp" enabled="true" visible="true" accessible="false" x="0" y="0" width="430" height="932" index="0">
  <XCUIElementTypeStaticText type="XCUIElementTypeStaticText" value="One-time code" name="otpTitle" label="One-time code" enabled="true" visible="true" accessible="true" x="20" y="200" width="300" height="30" index="0"/>
</XCUIElementTypeApplication>`))
	if err != nil {
		t.Fatal(err)
	}
	board, err := uitree.ParseIOS([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<XCUIElementTypeApplication type="XCUIElementTypeApplication" name="SpringBoard" label="SpringBoard" enabled="true" visible="true" accessible="false" x="0" y="0" width="430" height="932" index="0">
  <XCUIElementTypeOther type="XCUIElementTypeOther" name="NotificationShortLookView" label="` + sender + `, now, MobiumApp, ` + body + `" enabled="true" visible="true" accessible="true" x="8" y="58" width="414" height="67" index="0"/>
</XCUIElementTypeApplication>`))
	if err != nil {
		t.Fatal(err)
	}
	var banner *uitree.Node
	board.Walk(func(n *uitree.Node) bool {
		if n.TestID == iosNotificationID {
			banner = n
		}
		return banner == nil
	})
	banner.Parent = tree.Root
	tree.Root.Children = append(tree.Root.Children, banner)
	return tree
}

// TestPhoneKeepsTheFrontAppsOwnBanner: on a real iPhone a banner MobiumApp
// posted over itself was blanked, and with it everything naming MobiumApp,
// its own root included, so its screenshot came back black. Its own banner
// is its output; another app's stays the owner's.
func TestPhoneKeepsTheFrontAppsOwnBanner(t *testing.T) {
	tree := bannerOverApp(t, "MOBIUMAPP", "Your MobiumApp code is 123456")
	hideTree(tree, true, iosPrivateIn(tree), true)
	if !strings.Contains(shown(tree), "Your MobiumApp code is 123456") || !strings.Contains(shown(tree), "One-time code") {
		t.Errorf("the app's own banner or screen was hidden: %q", shown(tree))
	}
	if len(tree.HiddenAreas) != 0 {
		t.Errorf("masked %v", tree.HiddenAreas)
	}

	other := bannerOverApp(t, "MESSAGES", "the owner's message")
	hideTree(other, true, iosPrivateIn(other), true)
	if strings.Contains(shown(other), "the owner's message") {
		t.Errorf("another app's banner reached a tool: %q", shown(other))
	}
	if !strings.Contains(shown(other), "One-time code") {
		t.Errorf("the app under another app's banner was hidden: %q", shown(other))
	}
}
