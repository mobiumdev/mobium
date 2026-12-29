package webview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/fakecmd"
)

// A frozen process's socket is never forwarded: on the Android 15 emulator
// each GET to one waited out the timeout and a few listings stopped adbd
// (CHALLENGES 379). The live socket beside it is still asked.
func TestContextsLeaveAFrozenProcessAlone(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	bin := fakecmd.Script(t, dir, "adb", "echo \"$@\" >> "+fakecmd.Path(logPath)+`
case "$*" in
  *"cat /proc/net/unix"*)
    echo "0000: 00000002 00000000 00010000 0001 01 1 @webview_devtools_remote_100"
    echo "0000: 00000002 00000000 00010000 0001 01 2 @webview_devtools_remote_200" ;;
  *cgroup.freeze*) echo "100 1"; echo "200 0" ;;
  *forward*tcp:0*) echo 1 ;;
esac
`)
	t.Setenv("MOBIUM_ADB_PATH", bin)
	adb, err := device.New("emulator-5554")
	if err != nil {
		t.Fatal(err)
	}

	sockets, err := Sockets(context.Background(), adb)
	if err != nil {
		t.Fatal(err)
	}
	if len(sockets) != 2 || !sockets[0].Frozen || sockets[1].Frozen {
		t.Fatalf("sockets = %+v, want 100 frozen and 200 not", sockets)
	}
	for _, list := range []func() error{
		func() error { _, err := Contexts(context.Background(), adb); return err },
		func() error { _, err := ContextsOf(context.Background(), adb, "com.example"); return err },
	} {
		if err := list(); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(logPath)
	calls := string(data)
	if strings.Contains(calls, "localabstract:webview_devtools_remote_100") {
		t.Errorf("the frozen process's socket was forwarded:\n%s", calls)
	}
	if !strings.Contains(calls, "localabstract:webview_devtools_remote_200") {
		t.Errorf("the live process's socket was not asked:\n%s", calls)
	}
}

// Where the freezer's file is depends on the Android version (CHALLENGES 551).
func TestAFrozenProcessIsFoundInEitherPlace(t *testing.T) {
	for _, place := range []string{"uid_10", "apps/uid_10", "system/uid_10"} {
		dir := t.TempDir()
		for pid, state := range map[string]string{"100": "1", "200": "0"} {
			at := filepath.Join(dir, "cgroup", filepath.FromSlash(place), "pid_"+pid)
			if err := os.MkdirAll(at, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(at, "cgroup.freeze"), []byte(state+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		bin := fakecmd.Script(t, dir, "adb", `
case "$*" in
  *"cat /proc/net/unix"*)
    echo "0000: 00000002 00000000 00010000 0001 01 1 @webview_devtools_remote_100"
    echo "0000: 00000002 00000000 00010000 0001 01 2 @webview_devtools_remote_200" ;;
  *cgroup.freeze*)
    while [ "$1" != shell ]; do shift; done; shift
    sh -c "$(echo "$*" | sed "s#/sys/fs/cgroup#"`+fakecmd.Path(filepath.Join(dir, "cgroup"))+`"#g")" ;;
esac
`)
		t.Setenv("MOBIUM_ADB_PATH", bin)
		adb, err := device.New("emulator-5554")
		if err != nil {
			t.Fatal(err)
		}
		got, err := Sockets(context.Background(), adb)
		if err != nil || len(got) != 2 || !got[0].Frozen || got[1].Frozen {
			t.Errorf("%s: sockets = %+v, %v; want 100 frozen and 200 not", place, got, err)
		}
	}
}

// A device whose cgroup files cannot be read has nothing frozen, so every
// socket is asked as before.
func TestContextsWithNoFreezerAskEverySocket(t *testing.T) {
	dir := t.TempDir()
	bin := fakecmd.Script(t, dir, "adb", `
case "$*" in
  *"cat /proc/net/unix"*) echo "0000: 00000002 00000000 00010000 0001 01 1 @webview_devtools_remote_100" ;;
  *cgroup.freeze*) echo "100 " ;;
esac
`)
	t.Setenv("MOBIUM_ADB_PATH", bin)
	adb, err := device.New("emulator-5554")
	if err != nil {
		t.Fatal(err)
	}
	sockets, err := Sockets(context.Background(), adb)
	if err != nil {
		t.Fatal(err)
	}
	if len(sockets) != 1 || sockets[0].Frozen {
		t.Fatalf("sockets = %+v, want one, not frozen", sockets)
	}
}

// Chrome's socket does not name its process, so the browsers running are asked.
func TestContextsLeaveAFrozenBrowserAlone(t *testing.T) {
	for states, want := range map[string]bool{
		"browser 1":            true,
		"browser 0":            false,
		"browser 1\nbrowser 0": false,
		"browser 0\nbrowser 1": false,
		"browser":              false,
		"":                     false,
	} {
		dir := t.TempDir()
		logPath := filepath.Join(dir, "calls.log")
		bin := fakecmd.Script(t, dir, "adb", "echo \"$@\" >> "+fakecmd.Path(logPath)+`
case "$*" in
  *"cat /proc/net/unix"*) echo "0000: 00000002 00000000 00010000 0001 01 1 @chrome_devtools_remote" ;;
  *"pidof com.android.chrome"*) echo "`+strings.ReplaceAll(states, "\n", `"; echo "`)+`" ;;
  *forward*tcp:0*) echo 1 ;;
esac
`)
		t.Setenv("MOBIUM_ADB_PATH", bin)
		adb, err := device.New("emulator-5554")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Contexts(context.Background(), adb); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(logPath)
		if left := !strings.Contains(string(data), "localabstract:chrome_devtools_remote"); left != want {
			t.Errorf("%q: left alone = %v, want %v:\n%s", states, left, want, data)
		}
	}
}

// A browser that found the plain name taken puts its pid in its own.
func TestABrowsersNumberedSocketIsItsProcess(t *testing.T) {
	bin := fakecmd.Script(t, t.TempDir(), "adb", `
case "$*" in
  *"cat /proc/net/unix"*) echo "0000: 00000002 00000000 00010000 0001 01 1 @chrome_devtools_remote_300" ;;
  *"for p in 300"*) echo "300 1" ;;
esac
`)
	t.Setenv("MOBIUM_ADB_PATH", bin)
	adb, err := device.New("emulator-5554")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Sockets(context.Background(), adb); err != nil || len(got) != 1 || got[0].PID != "300" || !got[0].Frozen {
		t.Errorf("sockets = %+v, %v", got, err)
	}
}
