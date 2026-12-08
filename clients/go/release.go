package mobium

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

const modulePath = "github.com/mobiumdev/mobium/clients/go"

// releaseBase is where release archives are downloaded from; a test
// points it at a server of its own.
var releaseBase = "https://github.com/mobiumdev/mobium/releases/download"

// A pseudo-version names a commit, not a release: v0.0.0-20261008020356-5b57d8f0eb84.
var pseudoVersion = regexp.MustCompile(`\d{14}-[0-9a-f]{12}$`)

// ClientVersion is the version of this module in the running program: the
// tag it was fetched at, or "" when it was built from a checkout or a
// replace directive.
func ClientVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	if info.Main.Path == modulePath {
		return cleanVersion(info.Main.Version)
	}
	for _, dep := range info.Deps {
		if dep.Path == modulePath {
			if dep.Replace != nil {
				return ""
			}
			return cleanVersion(dep.Version)
		}
	}
	return ""
}

func cleanVersion(v string) string {
	if v == "(devel)" {
		return ""
	}
	return v
}

// ReleaseBinary returns the mobium binary of the release matching this
// client's version, downloading it on first use into the user's cache
// folder. The archive is checked against the release's SHA256SUMS before
// anything is unpacked. `mobium mcp`, the CLI and `mobium skill install`
// all come with it.
func ReleaseBinary(ctx context.Context) (string, error) {
	return releaseBinary(ctx, ClientVersion(), runtime.GOOS, runtime.GOARCH)
}

func releaseBinary(ctx context.Context, version, goos, goarch string) (string, error) {
	// Go stamps a build from a checkout with build metadata (v0.2.0-rc1+dirty)
	// or a pseudo-version: neither is a release.
	if version == "" || strings.Contains(version, "+") || pseudoVersion.MatchString(version) {
		return "", fmt.Errorf("this Go client was not fetched at a release tag, so there is no release binary to match it: "+
			"put mobium on PATH or set MOBIUM_BIN_PATH (got version %q)", version)
	}
	name, ext, err := archiveName(version, goos, goarch)
	if err != nil {
		return "", err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no cache folder to keep the mobium binary in: %w", err)
	}
	dir := filepath.Join(cache, "mobium", "release", version, goos+"_"+goarch)
	exe := "mobium"
	if goos == "windows" {
		exe += ".exe"
	}
	bin := filepath.Join(dir, exe)
	if info, err := os.Stat(bin); err == nil && !info.IsDir() {
		return bin, nil
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("cannot make %s: %w", dir, err)
	}
	base := releaseBase + "/" + version
	sums, err := fetch(ctx, base+"/SHA256SUMS", 1<<20)
	if err != nil {
		return "", err
	}
	want, err := checksumFor(sums, name+ext)
	if err != nil {
		return "", fmt.Errorf("%s/SHA256SUMS: %w", base, err)
	}
	archive, err := fetch(ctx, base+"/"+name+ext, 512<<20)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != want {
		return "", fmt.Errorf("%s%s does not match its checksum (sha256 %s, SHA256SUMS says %s): nothing was unpacked",
			name, ext, got, want)
	}
	member := name + "/" + exe
	var body []byte
	if ext == ".zip" {
		body, err = fromZip(archive, member)
	} else {
		body, err = fromTarGz(archive, member)
	}
	if err != nil {
		return "", fmt.Errorf("%s%s: %w", name, ext, err)
	}
	// Written beside it and renamed: two programs fetching at once each
	// put a whole binary in place.
	tmp, err := os.CreateTemp(dir, ".mobium-*")
	if err != nil {
		return "", fmt.Errorf("cannot write in %s: %w", dir, err)
	}
	_, werr := tmp.Write(body)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o755)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), bin)
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return "", fmt.Errorf("cannot write %s: %w", bin, werr)
	}
	return bin, nil
}

// archiveName is the release asset for a platform, as the release
// workflow names it: mobium_0.2.0_darwin_arm64.tar.gz, …_windows_amd64.zip.
func archiveName(version, goos, goarch string) (name, ext string, err error) {
	switch goos {
	case "darwin", "linux":
		ext = ".tar.gz"
	case "windows":
		ext = ".zip"
	default:
		return "", "", fmt.Errorf("mobium is released for macOS, Linux and Windows, not %s", goos)
	}
	if goarch != "amd64" && goarch != "arm64" {
		return "", "", fmt.Errorf("mobium is released for amd64 and arm64, not %s", goarch)
	}
	return fmt.Sprintf("mobium_%s_%s_%s", strings.TrimPrefix(version, "v"), goos, goarch), ext, nil
}

func fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("download %s: larger than %d bytes", url, limit)
	}
	return body, nil
}

func checksumFor(sums []byte, file string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == file {
			if len(fields[0]) != sha256.Size*2 {
				return "", fmt.Errorf("the checksum for %s is not a sha256", file)
			}
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum for %s", file)
}

func fromTarGz(archive []byte, member string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("no %s in it", member)
		}
		if err != nil {
			return nil, err
		}
		if h.Name == member && h.Typeflag == tar.TypeReg {
			return io.ReadAll(tr)
		}
	}
}

func fromZip(archive []byte, member string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if f.Name == member {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, fmt.Errorf("no %s in it", member)
}
