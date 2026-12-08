package device

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

type zipEntry struct {
	name, body string
	mode       os.FileMode
}

func writeZip(t *testing.T, entries ...zipEntry) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "app.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		if strings.HasSuffix(e.name, "/") {
			mode = os.ModeDir | 0o755
		}
		h.SetMode(mode)
		out, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

// TestUnzipAppFindsTheOneApp: a .zip with the .app at its top level, as
// Morpho Market's release ships it, or under Payload/, as an .ipa has it.
func TestUnzipAppFindsTheOneApp(t *testing.T) {
	for _, dir := range []string{"", "Payload/"} {
		src := writeZip(t,
			zipEntry{name: dir + "Morpho Market.app/"},
			zipEntry{name: dir + "Morpho Market.app/Info.plist", body: "plist"},
			zipEntry{name: dir + "Morpho Market.app/Morpho Market", body: "binary", mode: 0o755},
			zipEntry{name: dir + "Morpho Market.app/Frameworks/A.framework/Current", body: "Versions/A", mode: os.ModeSymlink | 0o777},
		)
		app, cleanup, err := UnzipApp(src)
		if err != nil {
			t.Fatalf("%q: %v", dir, err)
		}
		if filepath.Base(app) != "Morpho Market.app" {
			t.Errorf("%q: answered %s", dir, app)
		}
		// Windows has no executable bit, and an iOS app installs from a Mac.
		if info, err := os.Stat(filepath.Join(app, "Morpho Market")); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 {
			t.Errorf("%q: the binary lost its executable bit: %v %v", dir, info, err)
		}
		if link, err := os.Readlink(filepath.Join(app, "Frameworks/A.framework/Current")); err != nil || filepath.ToSlash(link) != "Versions/A" {
			t.Errorf("%q: the link was not kept: %q %v", dir, link, err)
		}
		cleanup()
		if _, err := os.Stat(app); !os.IsNotExist(err) {
			t.Errorf("%q: cleanup left %s", dir, app)
		}
	}
}

// TestUnzipAppRefusesWhatIsNotOneApp: no .app, two, or an entry that
// escapes, is refused as invalid_argument, never installed in part.
func TestUnzipAppRefusesWhatIsNotOneApp(t *testing.T) {
	for _, tc := range []struct {
		why     string
		entries []zipEntry
		says    string
	}{
		{"no app", []zipEntry{{name: "README.txt", body: "x"}}, "holds no .app"},
		{"two apps", []zipEntry{{name: "A.app/Info.plist", body: "x"}, {name: "Payload/B.app/Info.plist", body: "x"}}, "holds 2 apps (A.app, B.app)"},
		{"an escaping entry", []zipEntry{{name: "../evil", body: "x"}}, "could not be unpacked"},
		{"an escaping link", []zipEntry{{name: "A.app/link", body: "../../../etc", mode: os.ModeSymlink | 0o777}}, "could not be unpacked"},
		{"an absolute link", []zipEntry{{name: "A.app/link", body: "/etc", mode: os.ModeSymlink | 0o777}}, "could not be unpacked"},
		// y is the top folder, and y/../q reads as inside it while through y
		// it is outside.
		{"a link that climbs through another", []zipEntry{
			{name: "A.app/y", body: ".", mode: os.ModeSymlink | 0o777},
			{name: "A.app/x", body: "y/../q", mode: os.ModeSymlink | 0o777},
		}, "could not be unpacked"},
	} {
		_, _, err := UnzipApp(writeZip(t, tc.entries...))
		if mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument || err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v", tc.why, err)
		}
	}
}
