package device

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// Booting and shutting down the virtual devices: an Android emulator by its
// AVD's name, an iOS simulator by its name or UDID. Each waits for the
// outcome, not for the command: an emulator's process is up long before
// Android has booted, and `simctl shutdown` returns while the simulator is
// still going down.

// emulatorBootTimeout bounds a cold boot of an emulator, or a simulator's,
// inside the daemon's own limit on a call (240s), so a slow boot is answered
// as one rather than cut off.
var emulatorBootTimeout = 210 * time.Second

// goneTimeout bounds waiting for a device to be gone after it was told to go.
var goneTimeout = time.Minute

// emuKillWait is how long an emulator's console has to take a kill, and the
// emulator to leave adb's list after it, before its process is ended.
var emuKillWait = 10 * time.Second

// FindEmulator finds the SDK's emulator binary: under ANDROID_HOME or
// ANDROID_SDK_ROOT, the SDK's usual place, or on PATH.
func FindEmulator() (string, error) {
	for _, root := range sdkRoots() {
		p := filepath.Join(root, "emulator", "emulator"+exeSuffix())
		if isExec(p) {
			return p, nil
		}
	}
	if p, err := exec.LookPath("emulator"); err == nil {
		return p, nil
	}
	return "", mobiumerr.New(mobiumerr.ToolchainMissing, "cannot find the Android emulator: none under "+
		"ANDROID_HOME or ANDROID_SDK_ROOT, nor on PATH, as the daemon sees them — set ANDROID_HOME to the SDK and "+
		"restart the daemon (mobium daemon stop), or install it with `sdkmanager emulator` (mobium doctor checks the rest)")
}

// AVDs lists the Android virtual devices this machine has.
func AVDs(ctx context.Context) ([]string, error) {
	emu, err := FindEmulator()
	if err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, emu, "-list-avds").Output()
	if err != nil {
		return nil, mobiumerr.New(mobiumerr.ToolchainMissing, "list the AVDs: %v", err)
	}
	var avds []string
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		// The emulator prints its own notes on stdout too, "INFO | ...".
		if l := strings.TrimSpace(sc.Text()); l != "" && !strings.Contains(l, "|") && !strings.Contains(l, " ") {
			avds = append(avds, l)
		}
	}
	return avds, nil
}

// RunningAVD is the serial of the emulator running avd, or "".
func RunningAVD(ctx context.Context, avd string) string {
	devs, err := Devices(ctx)
	if err != nil {
		return ""
	}
	for _, d := range devs {
		if d.Emulator && emulatorAVD(ctx, d.Serial) == avd {
			return d.Serial
		}
	}
	return ""
}

// emulatorAVD asks a running emulator which AVD it is.
func emulatorAVD(ctx context.Context, serial string) string {
	a, err := New(serial)
	if err != nil {
		return ""
	}
	return a.avdName(ctx)
}

// avdName asks the emulator's console, which answers "<name>" then "OK", and
// Android when the console is silent: with its token file emptied by another
// tool, every boot timed out on an emulator that was up. CHALLENGES 565.
func (a *ADB) avdName(ctx context.Context) string {
	if out, err := a.Run(ctx, "emu", "avd", "name"); err == nil {
		for _, l := range strings.Split(string(out), "\n") {
			if l = strings.TrimSpace(l); l != "" && l != "OK" {
				return l
			}
		}
	}
	out, err := a.Shell(ctx, "getprop", "ro.boot.qemu.avd_name")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Booted is a virtual device a boot answered with.
type Booted struct {
	Serial   string `json:"device"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	// Already says it was running before it was asked for.
	Already bool   `json:"already"`
	Took    string `json:"took,omitempty"`
	// Note is what a person must still do to see it, when anything.
	Note string `json:"note,omitempty"`
}

// emulatorArgs cold-boots avd with no host audio, headless unless window.
// -no-audio goes on a window too: the host's audio output breaks up what a
// capture hears (CHALLENGES 390), and the stream Mobium reads is not the
// host's, so a window loses only the Mac's speakers.
func emulatorArgs(avd string, window bool) []string {
	args := []string{"-avd", avd, "-no-snapshot-load", "-no-boot-anim", "-no-audio"}
	if !window {
		args = append(args, "-no-window")
	}
	return args
}

// BootEmulator starts the AVD named avd and waits until Android has booted:
// adb sees it and sys.boot_completed is 1. It cold-boots: the quick-boot
// snapshot has brought back an app days older than the one installed
// (docs/SETUP.md). window shows it; without, it runs headless, as checks do.
// The emulator's output goes to log, whose last lines say why when it dies.
func BootEmulator(ctx context.Context, avd string, window bool, log string) (Booted, error) {
	start := time.Now()
	if s := RunningAVD(ctx, avd); s != "" {
		return Booted{Serial: s, Name: avd, Platform: "android", Already: true}, nil
	}
	avds, err := AVDs(ctx)
	if err != nil {
		return Booted{}, err
	}
	if !contains(avds, avd) {
		return Booted{}, mobiumerr.New(mobiumerr.NoDevice, "no AVD named %q — this machine has %s", avd, listOrNone(avds))
	}
	emu, _ := FindEmulator()
	before := map[string]bool{}
	if devs, err := Devices(ctx); err == nil {
		for _, d := range devs {
			before[d.Serial] = true
		}
	}
	args := emulatorArgs(avd, window)
	if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
		return Booted{}, err
	}
	lf, err := os.Create(log)
	if err != nil {
		return Booted{}, err
	}
	// The child has its own descriptor; this one is only the parent's.
	defer func() { _ = lf.Close() }()
	cmd := exec.Command(emu, args...)
	cmd.Stdout, cmd.Stderr = lf, lf
	Detach(cmd)
	if err := cmd.Start(); err != nil {
		return Booted{}, mobiumerr.New(mobiumerr.ToolchainMissing, "start the emulator: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	ctx, cancel := context.WithTimeout(ctx, emulatorBootTimeout)
	defer cancel()
	serial := ""
	var focused time.Time
	for {
		select {
		case err := <-exited:
			return Booted{}, mobiumerr.New(mobiumerr.DeviceNotReady, "the emulator for %s exited before it booted (%v): %s",
				avd, err, logTail(log))
		case <-ctx.Done():
			return Booted{}, mobiumerr.New(mobiumerr.Timeout, "%s did not finish booting within %s — it is still "+
				"starting, or stuck; its output is in %s", avd, emulatorBootTimeout, log)
		case <-time.After(time.Second):
		}
		if serial == "" {
			devs, _ := Devices(ctx)
			for _, d := range devs {
				if d.Emulator && !before[d.Serial] && emulatorAVD(ctx, d.Serial) == avd {
					serial = d.Serial
				}
			}
			continue
		}
		// Booted is not yet usable: for a second or two after Android says
		// boot completed no window has focus — the launcher is still coming
		// up — and the first call made then failed reading a screen that was
		// changing. So it also waits for something on screen to have focus,
		// which came 1.2 to 1.9s later on the Pixel 7 AVD.
		if a, err := New(serial); err == nil {
			if out, err := a.Shell(ctx, "getprop", "sys.boot_completed"); err == nil && strings.TrimSpace(string(out)) == "1" &&
				windowFocused(ctx, a) {
				if focused.IsZero() {
					focused = time.Now()
				}
				// The launcher has focus before any app can start, so an
				// install right after was refused. CHALLENGES 564.
				note := ""
				if a.storageStillUnlocking(ctx) {
					if time.Since(focused) < storageSelfUnlockWait {
						continue
					}
					note = "Android has not unlocked its storage, so no app can start yet"
				}
				return Booted{Serial: serial, Name: avd, Platform: "android",
					Took: time.Since(start).Round(time.Second).String(), Note: note}, nil
			}
		}
	}
}

// windowFocused reports whether a window has input focus: something is on
// screen. `dumpsys window` says mCurrentFocus=null until then.
func windowFocused(ctx context.Context, a *ADB) bool {
	out, err := a.Shell(ctx, "dumpsys", "window")
	if err != nil {
		return false
	}
	return focusedIn(string(out))
}

// focusedIn reads the main display's focus from `dumpsys window`. A car lists
// a section for each display, and its first, an instrument cluster's display
// 3, has no focus ever, so a boot waiting on the first line never ended
// (CHALLENGES 400). Display 0's section decides, where there are sections.
func focusedIn(dump string) bool {
	first, inMain, sections := "", false, false
	for _, l := range strings.Split(dump, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "Display: mDisplayId=") {
			sections = true
			inMain = strings.HasPrefix(l, "Display: mDisplayId=0 ") || l == "Display: mDisplayId=0"
			continue
		}
		if !strings.HasPrefix(l, "mCurrentFocus=") {
			continue
		}
		if inMain {
			return !strings.Contains(l, "=null")
		}
		if first == "" {
			first = l
		}
	}
	if sections {
		return false
	}
	return first != "" && !strings.Contains(first, "=null")
}

// ShutdownEmulator stops a running emulator and waits until adb no longer
// lists it. A device that is not an emulator is refused: a phone is
// somebody's.
func ShutdownEmulator(ctx context.Context, serial string) error {
	devs, err := Devices(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, d := range devs {
		if d.Serial == serial {
			if !d.Emulator {
				return mobiumerr.New(mobiumerr.InvalidArgument, "%s is a real Android device, and mobium does not "+
					"power off a phone — it is somebody's", serial)
			}
			found = true
		}
	}
	if !found {
		return mobiumerr.New(mobiumerr.NoDevice, "no emulator %s is running (see `mobium devices`)", serial)
	}
	adb, err := FindADB()
	if err != nil {
		return err
	}
	listed := func(ctx context.Context) bool {
		devs, err := Devices(ctx)
		if err != nil {
			return true
		}
		for _, d := range devs {
			if d.Serial == serial {
				return true
			}
		}
		return false
	}
	// A frozen emulator does not answer its console, and `adb emu kill`
	// waited on it without end: `mobium shutdown` on one stopped with
	// SIGSTOP ran six minutes and left it running. So the console gets
	// emuKillWait, and an emulator still listed after it is ended through
	// its own process, named by its discovery file. CHALLENGES 285.
	kctx, cancel := context.WithTimeout(ctx, emuKillWait)
	out, killErr := exec.CommandContext(kctx, adb, "-s", serial, "emu", "kill").CombinedOutput()
	cancel()
	if killErr == nil {
		gctx, cancel := context.WithTimeout(ctx, emuKillWait)
		for listed(gctx) && gctx.Err() == nil {
			time.Sleep(250 * time.Millisecond)
		}
		cancel()
	}
	if listed(ctx) {
		if err := killEmulatorProcess(serial, discoveryDirs()); err != nil {
			// An emulator deletes its discovery file as it exits, so a console
			// that said it was killing it and a file already gone mean it is on
			// its way out, only slower than emuKillWait: on a Windows laptop
			// adb listed one for longer, and shutdown said it "did not answer
			// its console" while quoting "OK: killing emulator, bye bye" — it
			// was gone seconds later (CHALLENGES 376). That is waited out.
			answered := killErr == nil
			if !(answered && errors.Is(err, errNoDiscoveryFile)) {
				said := strings.TrimSpace(string(out))
				if answered {
					return mobiumerr.New(mobiumerr.DeviceServer, "%s answered its console (%s) and was still listed "+
						"after %s, and %v", serial, said, emuKillWait, err)
				}
				return mobiumerr.New(mobiumerr.DeviceServer, "%s did not answer its console (adb emu kill: %v %s), "+
					"and %v", serial, killErr, said, err)
			}
		}
	}
	return waitGone(ctx, func(ctx context.Context) bool {
		devs, err := Devices(ctx)
		if err != nil {
			return false
		}
		for _, d := range devs {
			if d.Serial == serial {
				return false
			}
		}
		return true
	}, serial)
}

// BootSimulator boots the simulator named ref — its name or UDID — and waits
// for it to finish (Simctl.Boot). A name several simulators share is refused
// with their UDIDs, unless exactly one of them is booted.
func BootSimulator(ctx context.Context, ref string) (Booted, error) {
	start := time.Now()
	sims, err := Simulators(ctx)
	if err != nil {
		return Booted{}, err
	}
	var matches []Simulator
	for _, s := range sims {
		if s.UDID == ref || strings.EqualFold(s.Name, ref) {
			matches = append(matches, s)
		}
	}
	if len(matches) == 0 {
		return Booted{}, mobiumerr.New(mobiumerr.NoDevice, "no simulator named %q (see `mobium devices`, or "+
			"`xcrun simctl list devices` for the ones not booted)", ref)
	}
	if len(matches) > 1 {
		var booted []Simulator
		var udids []string
		for _, m := range matches {
			udids = append(udids, m.UDID)
			if m.Booted() {
				booted = append(booted, m)
			}
		}
		if len(booted) != 1 {
			return Booted{}, mobiumerr.New(mobiumerr.InvalidArgument, "%d simulators are named %q (%s) — give a UDID",
				len(matches), ref, strings.Join(udids, ", "))
		}
		matches = booted
	}
	sim := matches[0]
	if sim.Booted() {
		return Booted{Serial: sim.UDID, Name: sim.Name, Platform: "ios", Already: true}, nil
	}
	sc, err := NewSimctl(sim.UDID)
	if err != nil {
		return Booted{}, err
	}
	if err := sc.Boot(ctx); err != nil {
		return Booted{}, mobiumerr.New(mobiumerr.DeviceNotReady, "boot %s: %w", sim.Name, err)
	}
	return Booted{Serial: sim.UDID, Name: sim.Name, Platform: "ios", Took: time.Since(start).Round(time.Second).String()}, nil
}

// ShutdownSimulator shuts a simulator down and waits until simctl reports
// it shut down.
func ShutdownSimulator(ctx context.Context, udid string) error {
	sc, err := NewSimctl(udid)
	if err != nil {
		return err
	}
	if _, err := sc.Run(ctx, "shutdown", udid); err != nil && !strings.Contains(err.Error(), "current state: Shutdown") {
		return mobiumerr.New(mobiumerr.DeviceServer, "shut down %s: %w", udid, err)
	}
	return waitGone(ctx, func(ctx context.Context) bool {
		sims, err := Simulators(ctx)
		if err != nil {
			return false
		}
		for _, s := range sims {
			if s.UDID == udid {
				return !s.Booted() && s.State == "Shutdown"
			}
		}
		return true
	}, udid)
}

func waitGone(ctx context.Context, gone func(context.Context) bool, what string) error {
	ctx, cancel := context.WithTimeout(ctx, goneTimeout)
	defer cancel()
	for !gone(ctx) {
		select {
		case <-ctx.Done():
			return mobiumerr.New(mobiumerr.Timeout, "%s was told to shut down and is still there after %s", what, goneTimeout)
		case <-time.After(500 * time.Millisecond):
		}
	}
	return nil
}

// logTail is the last non-empty line of a log file, for an error.
func logTail(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "(no output)"
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return "(no output)"
}

func listOrNone(xs []string) string {
	if len(xs) == 0 {
		return "none"
	}
	return strings.Join(xs, ", ")
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// errNoDiscoveryFile is killEmulatorProcess finding no discovery file for the
// emulator — which, after its console said it was killing it, is one exiting.
var errNoDiscoveryFile = mobiumerr.New(mobiumerr.DeviceServer, "its process is not named by any discovery file")

// discoveryDirs is where emulators' discovery files are read from; a test
// points it at its own folder, away from any real emulator's.
var discoveryDirs = emulatorDiscoveryDirs

// killEmulatorProcess ends the emulator adb calls serial through its process,
// the one its discovery file names — only once the system says that process
// is an emulator, since a file left by one that died can name a number
// reused. Windows too: refusing there left a frozen emulator that only
// taskkill could end, while the error said to run `mobium shutdown`.
func killEmulatorProcess(serial string, dirs []string) error {
	pid := emulatorPID(serial, dirs)
	if pid == 0 {
		return errNoDiscoveryFile
	}
	// The program's name, not its path: macOS's ps gives the whole path, and
	// a directory named for an emulator made a plain sleep look like one.
	path, err := processPath(pid)
	name := strings.ToLower(filepath.Base(path))
	if err != nil || !strings.Contains(name, "qemu") && !strings.Contains(name, "emulator") {
		return mobiumerr.New(mobiumerr.DeviceServer, "its discovery file names pid %d, which is not an emulator", pid)
	}
	p, err := os.FindProcess(pid)
	if err == nil {
		err = p.Kill()
	}
	if err != nil {
		return mobiumerr.New(mobiumerr.DeviceServer, "its process, pid %d, could not be ended: %v", pid, err)
	}
	return nil
}

// emulatorPID is the pid in the newest discovery file for serial, or 0.
func emulatorPID(serial string, dirs []string) int {
	console, ok := strings.CutPrefix(serial, "emulator-")
	if !ok {
		return 0
	}
	best, bestTime := 0, time.Time{}
	for _, dir := range dirs {
		files, _ := filepath.Glob(filepath.Join(dir, "pid_*.ini"))
		for _, f := range files {
			if readIni(f)["port.serial"] != console {
				continue
			}
			pid, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "pid_"), ".ini"))
			info, serr := os.Stat(f)
			if err != nil || serr != nil || !info.ModTime().After(bestTime) {
				continue
			}
			best, bestTime = pid, info.ModTime()
		}
	}
	return best
}
