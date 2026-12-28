package device

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/fakecmd"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// TestInstallOutlastsAnOrdinaryCommand: an install is given InstallTimeout,
// while any other command still ends at the ordinary limit (CHALLENGES 546).
func TestInstallOutlastsAnOrdinaryCommand(t *testing.T) {
	bin := fakecmd.Script(t, t.TempDir(), "tool", `case "$*" in
  *dumpsys*) echo "  topResumedActivity=ActivityRecord{1 u0 com.example/.Main t1}" ;;
  *install*) sleep 1; case "$*" in devicectl*) echo '{"info":{"outcome":"success"},"result":{}}' ;; *) echo Success ;; esac ;;
  *) exec sleep 2 ;;
esac`)
	oldDefault, oldInstall := defaultTimeout, InstallTimeout
	t.Cleanup(func() { defaultTimeout, InstallTimeout = oldDefault, oldInstall })
	defaultTimeout = 400 * time.Millisecond

	ctx := context.Background()
	a := &ADB{Path: bin, Serial: "fake"}
	s := &Simctl{Path: bin, UDID: "fake"}
	d := &Devicectl{Path: bin, Phone: Phone{UDID: "fake"}}
	for _, tc := range []struct {
		name            string
		install, launch func() error
	}{
		{"adb", func() error { return a.InstallApp(ctx, "/tmp/app.apk") },
			func() error { _, err := a.Run(ctx, "shell", "true"); return err }},
		{"simctl", func() error { return s.InstallApp(ctx, "/tmp/My.app") },
			func() error { return s.LaunchApp(ctx, "com.example") }},
		{"devicectl", func() error { return d.InstallApp(ctx, "/tmp/My.app") },
			func() error { return d.LaunchApp(ctx, "com.example") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			InstallTimeout = 30 * time.Second
			if err := tc.install(); err != nil {
				t.Errorf("an install longer than the ordinary limit: %v", err)
			}
			if err := tc.launch(); mobiumerr.CodeOf(err) != mobiumerr.Timeout || !strings.Contains(err.Error(), "timed out after 400ms") {
				t.Errorf("another command that hangs: got %v, want a timeout after 400ms", err)
			}
			InstallTimeout = 300 * time.Millisecond
			if err := tc.install(); mobiumerr.CodeOf(err) != mobiumerr.Timeout || !strings.Contains(err.Error(), "timed out after 300ms") {
				t.Errorf("an install past its own limit: got %v, want a timeout after 300ms", err)
			}
		})
	}
}
