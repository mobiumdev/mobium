package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/fakecmd"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// Only a browser's tabs are listed before a link (CHALLENGES 552).
func TestTabsAreListedOnlyForABrowser(t *testing.T) {
	for _, c := range []struct {
		name, answer string
		listed       bool
	}{
		{"an app", "echo 'No activities found'", false},
		{"a browser", "echo '1 activities found:'; echo '  com.android.chrome/.Main'", true},
		{"no answer", "exit 1", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			logPath := filepath.Join(dir, "calls.log")
			bin := fakecmd.Script(t, dir, "adb", "echo \"$@\" >> "+fakecmd.Path(logPath)+`
case "$*" in
  "devices -l") echo "List of devices attached"; echo "emulator-5554 device model:x" ;;
  *query-activities*) `+c.answer+` ;;
esac
`)
			t.Setenv("MOBIUM_ADB_PATH", bin)
			s := &session{dev: &device.Device{Serial: "emulator-5554"}, driver: &buttonDriver{tree: &uitree.Tree{}}, backend: BackendUIA2, launched: "com.example"}
			before := (&Handlers{}).tabsBefore(context.Background(), s)
			calls, _ := os.ReadFile(logPath)
			if listed := strings.Contains(string(calls), "/proc/net/unix"); (before != nil) != c.listed || listed != c.listed {
				t.Errorf("before = %v, sockets listed = %v; want %v:\n%s", before, listed, c.listed, calls)
			}
		})
	}
}
