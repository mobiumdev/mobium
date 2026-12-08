package mobium

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeRelease serves one release's archive and SHA256SUMS, as GitHub lays
// them out, and counts the requests.
type fakeRelease struct {
	files    map[string][]byte
	requests atomic.Int32
}

func (f *fakeRelease) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests.Add(1)
	body, ok := f.files[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Write(body)
}

func tarGz(t *testing.T, name string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range []*tar.Header{
		{Name: name[:strings.Index(name, "/")+1], Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))},
	} {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	tw.Write(body)
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func zipped(t *testing.T, name string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(body)
	zw.Close()
	return buf.Bytes()
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// serve starts a release v0.9.0 for goos/goarch whose binary is body, and
// points the cache at a fresh folder.
func serve(t *testing.T, goos, goarch string, body []byte, sums func(asset, sum string) string) *fakeRelease {
	t.Helper()
	name, ext, err := archiveName("v0.9.0", goos, goarch)
	if err != nil {
		t.Fatal(err)
	}
	exe := "mobium"
	var archive []byte
	if ext == ".zip" {
		archive = zipped(t, name+"/mobium.exe", body)
	} else {
		archive = tarGz(t, name+"/"+exe, body)
	}
	line := sha(archive) + "  " + name + ext + "\n"
	if sums != nil {
		line = sums(name+ext, sha(archive))
	}
	f := &fakeRelease{files: map[string][]byte{
		"/v0.9.0/" + name + ext:   archive,
		"/v0.9.0/SHA256SUMS":      []byte("0000000000000000000000000000000000000000000000000000000000000000  other.tar.gz\n" + line),
		"/v0.9.0/other-file.json": []byte("{}"),
	}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	old := releaseBase
	releaseBase = srv.URL
	t.Cleanup(func() { releaseBase = old })
	cache := t.TempDir()
	t.Setenv("HOME", cache)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
	return f
}

func TestReleaseBinaryDownloadsChecksAndCaches(t *testing.T) {
	for _, p := range [][2]string{{"darwin", "arm64"}, {"linux", "amd64"}, {"windows", "arm64"}} {
		t.Run(p[0]+"_"+p[1], func(t *testing.T) {
			body := []byte("binary for " + p[0])
			f := serve(t, p[0], p[1], body, nil)
			bin, err := releaseBinary(context.Background(), "v0.9.0", p[0], p[1])
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(bin)
			if err != nil || !bytes.Equal(got, body) {
				t.Fatalf("%s holds %q (%v), want %q", bin, got, err, body)
			}
			if want := map[bool]string{true: "mobium.exe", false: "mobium"}[p[0] == "windows"]; filepath.Base(bin) != want {
				t.Errorf("binary is %s, want %s", filepath.Base(bin), want)
			}
			if !strings.Contains(bin, filepath.Join("v0.9.0", p[0]+"_"+p[1])) {
				t.Errorf("%s is not kept per version and platform", bin)
			}
			n := f.requests.Load()
			if n != 2 {
				t.Errorf("first use made %d requests, want 2 (SHA256SUMS and the archive)", n)
			}
			again, err := releaseBinary(context.Background(), "v0.9.0", p[0], p[1])
			if err != nil || again != bin {
				t.Fatalf("second use: %s, %v", again, err)
			}
			if f.requests.Load() != n {
				t.Error("second use downloaded again instead of using the cache")
			}
		})
	}
}

func TestReleaseBinaryRefusesAnArchiveThatDoesNotMatchItsChecksum(t *testing.T) {
	serve(t, "linux", "arm64", []byte("planted"), func(asset, _ string) string {
		return sha([]byte("something else")) + "  " + asset + "\n"
	})
	bin, err := releaseBinary(context.Background(), "v0.9.0", "linux", "arm64")
	if err == nil || !strings.Contains(err.Error(), "does not match its checksum") {
		t.Fatalf("got %q, %v; want a checksum refusal", bin, err)
	}
	cache, _ := os.UserCacheDir()
	entries, _ := os.ReadDir(filepath.Join(cache, "mobium", "release", "v0.9.0", "linux_arm64"))
	if len(entries) != 0 {
		t.Errorf("a refused archive left %d files behind", len(entries))
	}
}

func TestReleaseBinaryRefusesAnArchiveWithNoChecksum(t *testing.T) {
	serve(t, "darwin", "amd64", []byte("x"), func(string, string) string { return "" })
	_, err := releaseBinary(context.Background(), "v0.9.0", "darwin", "amd64")
	if err == nil || !strings.Contains(err.Error(), "no checksum for mobium_0.9.0_darwin_amd64.tar.gz") {
		t.Fatalf("got %v, want no checksum named", err)
	}
}

func TestReleaseBinaryNeedsAReleaseVersion(t *testing.T) {
	f := serve(t, "darwin", "arm64", []byte("x"), nil)
	for _, v := range []string{"", "v0.0.0-20261008020356-5b57d8f0eb84", "v0.2.1-0.20261208044808-399f49f2df59", "v0.2.0-rc1+dirty"} {
		_, err := releaseBinary(context.Background(), v, "darwin", "arm64")
		if err == nil || !strings.Contains(err.Error(), "MOBIUM_BIN_PATH") {
			t.Errorf("version %q: got %v, want a refusal naming MOBIUM_BIN_PATH", v, err)
		}
	}
	if f.requests.Load() != 0 {
		t.Error("a version with no release was looked for anyway")
	}
}

func TestArchiveNameRefusesUnreleasedPlatforms(t *testing.T) {
	for _, p := range [][2]string{{"freebsd", "amd64"}, {"linux", "386"}} {
		if _, _, err := archiveName("v1.0.0", p[0], p[1]); err == nil {
			t.Errorf("%s/%s: no refusal", p[0], p[1])
		}
	}
	name, ext, _ := archiveName("v0.2.0-rc1", "windows", "amd64")
	if name+ext != "mobium_0.2.0-rc1_windows_amd64.zip" {
		t.Errorf("got %s%s", name, ext)
	}
}

// TestReleaseBinaryFromGitHub downloads a published release and runs it.
// Opt-in, as the other network tests are: MOBIUM_NETWORK_TESTS=1, and
// MOBIUM_RELEASE to pick the release (default v0.2.0-rc1).
func TestReleaseBinaryFromGitHub(t *testing.T) {
	if os.Getenv("MOBIUM_NETWORK_TESTS") != "1" {
		t.Skip("set MOBIUM_NETWORK_TESTS=1 to download a real release")
	}
	version := os.Getenv("MOBIUM_RELEASE")
	if version == "" {
		version = "v0.2.0-rc1"
	}
	cache := t.TempDir()
	t.Setenv("HOME", cache)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
	bin, err := releaseBinary(context.Background(), version, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("%s --version: %v\n%s", bin, err, out)
	}
	if want := strings.TrimPrefix(version, "v"); !strings.Contains(string(out), want) {
		t.Errorf("%s --version said %q, want %s", bin, out, want)
	}
	fmt.Fprintf(os.Stderr, "%s: %s", bin, out)
}
