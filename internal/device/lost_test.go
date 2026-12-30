package device

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

func skipWithoutShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in adb is a shell script")
	}
}

// fakeADB is an adb that runs script, with its arguments in "$*" and a
// directory of its own in $D.
func fakeADB(t *testing.T, serial, script string) *ADB {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nD='"+dir+"'\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &ADB{Path: path, Serial: serial}
}

// A device whose server stopped answering is lost only when adb says so.
// CHALLENGES 562.
func TestLost(t *testing.T) {
	skipWithoutShell(t)
	t.Run("answers", func(t *testing.T) {
		t.Parallel()
		if err := fakeADB(t, "emulator-5554", "exit 0").Lost(context.Background()); err != nil {
			t.Errorf("a device that answers was called lost: %v", err)
		}
	})
	t.Run("gone", func(t *testing.T) {
		t.Parallel()
		err := fakeADB(t, "emulator-5554", `echo "adb: device 'emulator-5554' not found" >&2; exit 1`).Lost(context.Background())
		e, ok := mobiumerr.As(err)
		if !ok || e.Code != mobiumerr.DeviceNotReady || !strings.Contains(e.Remedy, "mobium boot") {
			t.Fatalf("err = %#v, want device_not_ready with a remedy for an emulator", err)
		}
	})
	t.Run("adb server restarted", func(t *testing.T) {
		t.Parallel()
		err := fakeADB(t, "emulator-5554", `[ -e "$D/asked" ] && exit 0
touch "$D/asked"; echo "adb: device offline" >&2; exit 1`).Lost(context.Background())
		if err != nil {
			t.Errorf("a device missing for a moment was called lost: %v", err)
		}
	})
	t.Run("frozen", func(t *testing.T) {
		t.Parallel()
		start := time.Now()
		err := fakeADB(t, "emulator-5554", "exec sleep 60").Lost(context.Background())
		if mobiumerr.CodeOf(err) != mobiumerr.DeviceNotReady || !strings.Contains(err.Error(), "not answering adb") {
			t.Errorf("err = %v, want a device not answering adb", err)
		}
		if took := time.Since(start); took > 2*lostAnswer {
			t.Errorf("took %s to say so", took)
		}
	})
}

// An app can start only once the storage is unlocked, which an emulator with
// no screen lock does by itself after its launcher is up. CHALLENGES 564.
func TestStorageStillUnlocking(t *testing.T) {
	skipWithoutShell(t)
	for _, c := range []struct {
		state, lock string
		want        bool
	}{
		{"RUNNING_LOCKED", "user has no password", true},
		{"BOOTING", "user has no password", true},
		{"RUNNING_UNLOCKING", "didn't match", true},
		{"RUNNING_UNLOCKED", "user has no password", false},
		// Asking about mobium's PIN enters it.
		{"RUNNING_LOCKED", "verified successfully", true},
		// Somebody has to enter this one, so a boot has nothing to wait for.
		{"RUNNING_LOCKED", "didn't match", false},
	} {
		a := fakeADB(t, "emulator-5554", `case "$*" in
*dumpsys*user*) printf 'Current user: 0\n  Started users state: [0=`+c.state+`]\n' ;;
*) echo "`+c.lock+`" ;;
esac`)
		if got := a.storageStillUnlocking(context.Background()); got != c.want {
			t.Errorf("%s, %q: still unlocking = %v, want %v", c.state, c.lock, got, c.want)
		}
	}
}

// An emulator something else booted may still be unlocking when the first
// call reaches it: that is waited out, not refused with talk of a PIN.
func TestEnsureStorageUnlockedWaitsForAnEmulatorStillStarting(t *testing.T) {
	skipWithoutShell(t)
	a := fakeADB(t, "emulator-5554", `case "$*" in
*dumpsys*user*) n=$(cat "$D/n" 2>/dev/null || echo 0); echo $((n+1)) >"$D/n"
  s=RUNNING_LOCKED; [ "$n" -ge 2 ] && s=RUNNING_UNLOCKED
  printf 'Current user: 0\n  Started users state: [0=%s]\n' "$s" ;;
*lock_settings*) echo "user has no password" ;;
*) echo 1 ;;
esac`)
	if pin, err := a.EnsureStorageUnlocked(context.Background()); err != nil || pin {
		t.Errorf("pin=%v err=%v, want it waited out with no PIN", pin, err)
	}
}

// CHALLENGES 565.
func TestAVDNameWhenTheConsoleIsSilent(t *testing.T) {
	skipWithoutShell(t)
	for name, script := range map[string]string{
		"console": `case "$*" in *emu*) printf 'my-avd\r\nOK\r\n' ;; *) echo other ;; esac`,
		"silent":  `case "$*" in *getprop*avd_name*) echo my-avd ;; esac`,
	} {
		if got := fakeADB(t, "emulator-5554", script).avdName(context.Background()); got != "my-avd" {
			t.Errorf("%s: name = %q", name, got)
		}
	}
}

// Only a listing that worked and says so makes a simulator or an iPhone lost:
// one that failed says nothing of it. CHALLENGES 562.
func TestLostSimulatorNeedsAListingThatSaysSo(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("simctl is looked for on a Mac only")
	}
	const udid = "AAAAAAAA-0000-0000-0000-000000000001"
	for _, c := range []struct {
		name, script string
		lost         bool
	}{
		{"booted", `echo '{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-26-5":[{"udid":"` + udid + `","name":"x","state":"Booted","isAvailable":true}]}}'`, false},
		{"shut down", `echo '{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-26-5":[{"udid":"` + udid + `","name":"x","state":"Shutdown","isAvailable":true}]}}'`, true},
		{"simctl failed", "exit 1", false},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "xcrun"), []byte("#!/bin/sh\n"+c.script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		if err := LostSimulator(context.Background(), udid); (err != nil) != c.lost {
			t.Errorf("%s: %v, want lost = %v", c.name, err, c.lost)
		}
	}
}

// Each stream says which process wrote a line: an old app's do not count.
func TestGrayBoxStreamsCarryTheProcess(t *testing.T) {
	skipWithoutShell(t)
	check := func(name string, g *GrayBox) {
		t.Helper()
		if !g.AwaitOn(context.Background(), 5*time.Second) {
			t.Fatalf("%s: never heard the app", name)
		}
		time.Sleep(200 * time.Millisecond)
		if g.pid != 4242 || g.away {
			t.Errorf("%s: pid = %d, away = %v; want 4242, and process 99 ignored", name, g.pid, g.away)
		}
	}

	g := NewGrayBox()
	stop, err := fakeADB(t, "emulator-5554", `case "$*" in
*date*) echo 1791244770.5 ;;
*logcat*) echo "--------- beginning of main"
  echo "1791244770.773  4242  4260 I MobiumGrayBox: MOBIUM-GRAYBOX on t=1"
  echo "1791244770.774    99   120 I MobiumGrayBox: MOBIUM-GRAYBOX away t=2"
  exec sleep 5 ;;
esac`).StreamGrayBox(g)
	if err != nil {
		t.Fatal(err)
	}
	check("logcat", g)
	stop()

	sim := fakeADB(t, "", `echo "Filtering the log data"
echo '{"eventMessage":"MOBIUM-GRAYBOX on t=1","processID":4242}'
echo '{"eventMessage":"MOBIUM-GRAYBOX away t=2","processID":99}'
exec sleep 5`)
	g = NewGrayBox()
	if stop, err = (&Simctl{Path: sim.Path, UDID: "x"}).StreamGrayBox(g); err != nil {
		t.Fatal(err)
	}
	check("simulator", g)
	stop()

	g = NewGrayBox()
	p := &PhoneLog{}
	p.FeedGrayBox(g)
	p.add(phoneLogEntry{LogEntry: LogEntry{PID: 4242, Message: "MOBIUM-GRAYBOX on t=1"}})
	p.add(phoneLogEntry{LogEntry: LogEntry{PID: 99, Message: "MOBIUM-GRAYBOX away t=2"}})
	check("iPhone", g)
}

// CHALLENGES 566.
func TestASimulatorsBootHasLongerThanOneCommand(t *testing.T) {
	if got := commandTimeout([]string{"bootstatus", "x", "-b"}); got != emulatorBootTimeout {
		t.Errorf("limit = %s, want %s", got, emulatorBootTimeout)
	}
}
