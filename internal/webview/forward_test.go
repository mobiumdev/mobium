package webview

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/fakecmd"
)

// A call that is canceled, or that finds a bad page, removes its forward:
// adb is never started under a canceled context (CHALLENGES 556).
func TestACanceledCallRemovesItsForward(t *testing.T) {
	for name, call := range map[string]func(context.Context, *device.ADB) error{
		"list": func(ctx context.Context, adb *device.ADB) error {
			_, _, err := contextsOn(ctx, adb, Socket{Name: "chrome_devtools_remote"}, time.Minute)
			return err
		},
		"close": func(ctx context.Context, adb *device.ADB) error {
			return CloseTarget(ctx, adb, "chrome_devtools_remote", "1")
		},
		"attach": func(ctx context.Context, adb *device.ADB) error {
			_, err := Attach(ctx, adb, Context{Socket: "chrome_devtools_remote", WSURL: "ws://127.0.0.1:1/devtools/page/1"})
			return err
		},
		"attach, bad url": func(ctx context.Context, adb *device.ADB) error {
			_, err := Attach(ctx, adb, Context{Socket: "chrome_devtools_remote", WSURL: "ws://%zz"})
			return err
		},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		// Never answers: the person gives up while the page is being asked.
		page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cancel()
			<-ctx.Done()
			time.Sleep(50 * time.Millisecond)
		}))
		at, _ := url.Parse(page.URL)
		dir := t.TempDir()
		log := filepath.Join(dir, "log")
		t.Setenv("MOBIUM_ADB_PATH", fakecmd.Script(t, dir, "adb", `echo "$*" >> `+fakecmd.Path(log)+`
case "$*" in *"forward tcp:0"*) echo `+at.Port()+` ;; esac`))
		adb, err := device.New("emulator-5554")
		if err != nil {
			t.Fatal(err)
		}
		if err := call(ctx, adb); err == nil {
			t.Errorf("%s: no error from a call that was given up", name)
		}
		out, _ := os.ReadFile(log)
		if want := fmt.Sprintf("forward --remove tcp:%s", at.Port()); !strings.Contains(string(out), want) {
			t.Errorf("%s: adb was never asked to %q:\n%s", name, want, out)
		}
		cancel()
		page.Close()
	}
}
