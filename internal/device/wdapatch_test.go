package device

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// As WebDriverAgent 16.12.8 has it, abbreviated.
const fbWebServerSample = `- (void)initScreenshotsBroadcaster
{
  [self readMjpegSettingsFromEnv];
  self.mjpegServer = [[FBMjpegServer alloc] init];
  self.screenshotsBroadcaster = [[FBTCPSocket alloc]
                                 initWithPort:(uint16_t)FBConfiguration.sharedInstance.mjpegServerPort];
  self.mjpegServer.socket = self.screenshotsBroadcaster;
  self.screenshotsBroadcaster.delegate = self.mjpegServer;
`

func TestBindStreamSetsTheInterfaceBeforeTheSocketStarts(t *testing.T) {
	got, err := bindStream(fbWebServerSample)
	if err != nil {
		t.Fatal(err)
	}
	set := strings.Index(got, "self.screenshotsBroadcaster.interface = FBConfiguration.sharedInstance.bindingIPAddress;")
	alloc := strings.Index(got, "[[FBTCPSocket alloc]")
	if set < alloc || set > strings.Index(got, "self.mjpegServer.socket =") {
		t.Errorf("the interface is not set between creating the socket and handing it over:\n%s", got)
	}
	again, err := bindStream(got)
	if err != nil || again != got {
		t.Errorf("patching twice changed it again: %v", err)
	}
}

// A source that no longer has the anchor is refused rather than built open.
func TestBindStreamRefusesAChangedSource(t *testing.T) {
	if _, err := bindStream("- (void)initScreenshotsBroadcaster\n{\n}\n"); err == nil {
		t.Error("a source without the anchor was accepted")
	}
}

// The real pinned source, when it is on this machine, takes the patch.
func TestPatchAppliesToThePinnedSource(t *testing.T) {
	src := filepath.Join(cacheRoot(), "webdriveragent-device", WDAVersion, "WebDriverAgent-"+WDAVersion)
	raw, err := os.ReadFile(filepath.Join(src, wdaStreamBind.file))
	if err != nil {
		t.Skip("the pinned source is not unpacked here")
	}
	if _, err := bindStream(string(raw)); err != nil {
		t.Error(err)
	}
}

// The runner's icon is Mobium's: written over WebDriverAgent's one image,
// and a source without the icon set still builds.
func TestPatchGivesTheRunnerMobiumsIcon(t *testing.T) {
	for _, withIcon := range []bool{true, false} {
		src := t.TempDir()
		server := filepath.Join(src, wdaStreamBind.file)
		if err := os.MkdirAll(filepath.Dir(server), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(server, []byte(fbWebServerSample), 0o644); err != nil {
			t.Fatal(err)
		}
		icon := filepath.Join(src, wdaIconFile)
		if withIcon {
			if err := os.MkdirAll(filepath.Dir(icon), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(icon, []byte("WebDriverAgent's"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := patchWDASource(src); err != nil {
			t.Fatalf("icon set %v: %v", withIcon, err)
		}
		got, err := os.ReadFile(icon)
		if withIcon && (err != nil || !bytes.Equal(got, wdaIcon)) {
			t.Errorf("the runner's icon was not replaced: %v", err)
		}
		if !withIcon && err == nil {
			t.Errorf("an icon was written where the source has no icon set")
		}
	}
}

// An app icon must be 1024 square and opaque, or the build refuses it.
func TestRunnerIconIsAnAppIcon(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(wdaIcon))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1024 || b.Dy() != 1024 {
		t.Errorf("the icon is %v, not 1024x1024", b)
	}
	if o, ok := img.(interface{ Opaque() bool }); !ok || !o.Opaque() {
		t.Errorf("the icon is not opaque (%T)", img)
	}
}
