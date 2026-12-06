package agent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeXcrun writes an xcrun whose devicectl lists devices as list, a JSON
// result, and whose simctl lists no simulators.
func fakeXcrun(t *testing.T, list string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("xcrun is a Mac tool")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"case \"$1 $2\" in\n" +
		"  'devicectl --version') exit 0 ;;\n" +
		"  'devicectl list') echo '{\"info\":{\"outcome\":\"success\"},\"result\":" + list + "}' ;;\n" +
		"  'simctl list') echo '{\"devices\":{}}' ;;\n" +
		"esac\n"
	path := filepath.Join(dir, "xcrun")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOBIUM_XCRUN_PATH", path)
	t.Setenv("MOBIUM_ADB_PATH", "")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("HOME", t.TempDir())
}

// A phone list that does not parse is said, not taken for no phones.
// CHALLENGES 478.
func TestAPhoneListThatFailsIsNoted(t *testing.T) {
	fakeXcrun(t, `{"devices":"not a list"}`)
	res, err := NewHandlers().devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	view := res.StructuredContent.(DevicesView)
	found := false
	for _, n := range view.Notes {
		found = found || strings.Contains(n, "iPhones could not be listed") && strings.Contains(n, "parse devicectl device list")
	}
	if !found {
		t.Errorf("the failed phone list is not noted: %q", view.Notes)
	}
	if !strings.Contains(res.Content[0].Text, "iPhones could not be listed") {
		t.Errorf("the text leaves it out: %s", res.Content[0].Text)
	}

	fakeXcrun(t, `{"devices":[]}`)
	res, err = NewHandlers().devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range res.StructuredContent.(DevicesView).Notes {
		if strings.Contains(n, "iPhones") {
			t.Errorf("no phones is noted as a failure: %q", n)
		}
	}
}
