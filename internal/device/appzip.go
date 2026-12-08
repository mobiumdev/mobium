package device

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// UnzipApp unpacks a .zip that holds one iOS app, at its top level or under
// Payload/ as an .ipa has it, and answers with the .app's path. Neither
// simctl nor devicectl installs such a zip: simctl answered "Missing bundle
// ID" and devicectl CoreDevice error 3002 (CHALLENGES 486). cleanup removes
// what was unpacked.
func UnzipApp(src string) (app string, cleanup func(), err error) {
	dir, err := os.MkdirTemp("", "mobium-app-")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	name := filepath.Base(src)
	if err := unzipTo(src, dir); err != nil {
		cleanup()
		return "", nil, mobiumerr.New(mobiumerr.InvalidArgument, "%s could not be unpacked: %v", name, err)
	}
	var apps []string
	for _, in := range []string{dir, filepath.Join(dir, "Payload")} {
		entries, _ := os.ReadDir(in)
		for _, e := range entries {
			if e.IsDir() && strings.HasSuffix(e.Name(), ".app") {
				apps = append(apps, filepath.Join(in, e.Name()))
			}
		}
	}
	switch len(apps) {
	case 1:
		return apps[0], cleanup, nil
	case 0:
		cleanup()
		return "", nil, mobiumerr.New(mobiumerr.InvalidArgument, "%s holds no .app at its top level or under Payload/", name).
			WithRemedy("install the .app itself, or a .zip or .ipa that holds one")
	default:
		names := make([]string, len(apps))
		for i, a := range apps {
			names[i] = filepath.Base(a)
		}
		sort.Strings(names)
		cleanup()
		return "", nil, mobiumerr.New(mobiumerr.InvalidArgument, "%s holds %d apps (%s), and installs one", name, len(apps), strings.Join(names, ", ")).
			WithRemedy("unzip it and install the .app you mean")
	}
}
