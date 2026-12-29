package device

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/fakecmd"
)

// A forward is removed for a call that was canceled too (CHALLENGES 556).
func TestRemoveForwardOutlivesTheCall(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	bin := fakecmd.Script(t, dir, "adb", `echo "$*" >> `+fakecmd.Path(log))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (&ADB{Path: bin, Serial: "fake"}).RemoveForward(ctx, 4321); err != nil {
		t.Errorf("RemoveForward for a canceled call: %v", err)
	}
	if out, _ := os.ReadFile(log); !strings.Contains(string(out), "forward --remove tcp:4321") {
		t.Errorf("adb was asked %q", out)
	}
}
