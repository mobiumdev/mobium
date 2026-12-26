package device

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// A device path that climbs out is refused, and one without app must be the
// shell's, from the root.
func TestCheckDevicePath(t *testing.T) {
	for _, c := range []struct {
		p    string
		abs  bool
		okay bool
	}{
		{"/sdcard/x", true, true}, {"sdcard/x", true, false}, {"/sdcard/../data", true, false},
		{"files/x.txt", false, true}, {"files/../../x", false, false}, {"", false, false},
	} {
		if err := CheckDevicePath(c.p, c.abs); (err == nil) != c.okay {
			t.Errorf("CheckDevicePath(%q, %v) = %v", c.p, c.abs, err)
		}
	}
	// What Git Bash makes of /data/local/tmp/x, measured: refused naming
	// the rewrite, with or without app, which would take it as relative.
	for _, abs := range []bool{true, false} {
		err := CheckDevicePath("C:/Program Files/Git/data/local/tmp/x", abs)
		if err == nil || !strings.Contains(mobiumerr.Text(err), "Git Bash") || !strings.Contains(mobiumerr.Text(err), "MSYS2_ARG_CONV_EXCL") {
			t.Errorf("a path Git Bash rewrote (absolute %v): %v", abs, err)
		}
	}
}

// With app, a path is relative to the app's data folder, where run-as
// starts, or absolute inside it; anything else is refused.
func TestAppPath(t *testing.T) {
	for in, want := range map[string]string{
		"files/x": "files/x", "./files/x": "files/x",
		"/data/user/0/com.x/files/x": "files/x", "/data/data/com.x/databases/d.db": "databases/d.db",
	} {
		if got, err := appPath("com.x", in); err != nil || got != want {
			t.Errorf("appPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := appPath("com.x", "/data/user/0/com.other/files/x"); err == nil {
		t.Error("a path in another app's data was accepted")
	}
}

// What arrived is held to what was sent, file by file.
func TestTreeDiff(t *testing.T) {
	sent := Tree{"a": 3, "b/c": 5}
	if d := sent.diff(Tree{"a": 3, "b/c": 5}); d != "" {
		t.Errorf("identical trees differ: %s", d)
	}
	if d := sent.diff(Tree{"a": 3}); d == "" {
		t.Error("a missing file was not noticed")
	}
	if d := sent.diff(Tree{"a": 3, "b/c": 4}); d == "" {
		t.Error("a short file was not noticed")
	}
	if d := sent.diff(Tree{"a": 3, "b/c": 5, "extra": 1}); d == "" {
		t.Error("an extra file was not noticed")
	}
}

// A folder goes out as tar and comes back the same; an entry naming a place
// outside the folder is refused, not written.
func TestTarRoundTripAndEscape(t *testing.T) {
	src := t.TempDir()
	_ = os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("one"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("two22"), 0o644)
	var buf bytes.Buffer
	if err := tarFolder(src, &buf); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "out")
	if err := untarInto(&buf, dst); err != nil {
		t.Fatal(err)
	}
	want, _, _ := LocalTree(src)
	got, _, _ := LocalTree(dst)
	if d := want.diff(got); d != "" {
		t.Errorf("the round trip changed the folder: %s", d)
	}

	var evil bytes.Buffer
	tw := tar.NewWriter(&evil)
	_ = tw.WriteHeader(&tar.Header{Name: "../escaped.txt", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	out := filepath.Join(t.TempDir(), "in")
	if err := untarInto(&evil, out); err == nil {
		t.Error("an entry outside the folder was unpacked")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(out), "escaped.txt")); err == nil {
		t.Error("the escaping entry was written")
	}
}

// Android allows a backslash in a file's name, where Windows reads a folder.
func TestUntarIntoKeepsABackslashNameInside(t *testing.T) {
	for _, name := range []string{`..\evil.txt`, `a\..\..\evil.txt`, `\evil.txt`, `C:\evil.txt`} {
		root := t.TempDir()
		dst := filepath.Join(root, "dst")
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		if err := tw.WriteHeader(&tar.Header{Name: "./" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		err := untarInto(&buf, dst)
		if runtime.GOOS == "windows" && err == nil {
			t.Errorf("%s: unpacked, and it names a place outside the folder", name)
		}
		if runtime.GOOS != "windows" && err != nil {
			t.Errorf("%s: an ordinary name here, refused: %v", name, err)
		}
		if _, err := os.Lstat(filepath.Join(root, "evil.txt")); err == nil {
			t.Errorf("%s: written outside the folder", name)
		}
	}
}
