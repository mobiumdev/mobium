package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// fakeRecording records nothing and reports what it is told to.
type fakeRecording struct {
	info      device.MP4Info
	err       error
	stopped   string
	discarded bool
}

func (f *fakeRecording) Started() time.Time { return time.Now().Add(-5 * time.Second) }
func (f *fakeRecording) Stop(ctx context.Context, dest string) (device.MP4Info, error) {
	f.stopped = dest
	return f.info, f.err
}
func (f *fakeRecording) Discard(ctx context.Context) { f.discarded = true }

type recordDriver struct {
	fakeDriver
	rec *fakeRecording
}

func (d *recordDriver) StartRecording(ctx context.Context) (device.Recording, error) {
	return d.rec, nil
}

func withRecorder(t *testing.T, rec *fakeRecording) (func(map[string]interface{}) (*ToolsCallResult, error), *session) {
	t.Helper()
	h := NewHandlers()
	s := &session{dev: fakeDevice(), driver: &recordDriver{rec: rec}, backend: BackendUIA2}
	return func(args map[string]interface{}) (*ToolsCallResult, error) {
		return h.recordOn(context.Background(), s, args)
	}, s
}

func TestRecordStartsStopsAndRefusesOutOfOrder(t *testing.T) {
	rec := &fakeRecording{info: device.MP4Info{Frames: 233, Duration: 6 * time.Second}}
	call, _ := withRecorder(t, rec)
	if _, err := call(map[string]interface{}{"action": "stop", "path": "/tmp/x.mp4"}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("stop with nothing recording: %v", err)
	}
	if _, err := call(map[string]interface{}{"action": "start"}); err != nil {
		t.Fatal(err)
	}
	if _, err := call(map[string]interface{}{"action": "start"}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("a second start: %v", err)
	}
	if _, err := call(map[string]interface{}{"action": "stop"}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
		t.Errorf("stop with no path: %v", err)
	}
	res, err := call(map[string]interface{}{"action": "stop", "path": "/tmp/x.mp4"})
	if err != nil || rec.stopped != "/tmp/x.mp4" || !strings.Contains(textOf(res), "233 frames") {
		t.Errorf("stop: %v, %q, %q", err, rec.stopped, textOf(res))
	}
}

// One frame is what a still screen records, and is said to be, not reported
// as a broken recording.
func TestAStillRecordingIsExplained(t *testing.T) {
	call, _ := withRecorder(t, &fakeRecording{info: device.MP4Info{Frames: 1}})
	_, _ = call(map[string]interface{}{"action": "start"})
	res, err := call(map[string]interface{}{"action": "stop", "path": "/tmp/x.mp4"})
	if err != nil || !strings.Contains(textOf(res), "1 frame,") || !strings.Contains(textOf(res), "did not change") {
		t.Errorf("%v, %q", err, textOf(res))
	}
}

// Ending a session finishes its recording cleanly and keeps nothing: a
// recorder left running would record a device no session holds.
func TestClosingASessionDiscardsItsRecording(t *testing.T) {
	rec := &fakeRecording{}
	call, s := withRecorder(t, rec)
	_, _ = call(map[string]interface{}{"action": "start"})
	s.close()
	if !rec.discarded || s.recording != nil {
		t.Errorf("discarded = %v, recording = %v", rec.discarded, s.recording)
	}
}

// The folder a recording is saved into is made before the recording stops:
// a test file's path in a new folder failed once the recording had ended.
func TestRecordMakesTheFolder(t *testing.T) {
	rec := &fakeRecording{info: device.MP4Info{Frames: 3, Duration: time.Second}}
	call, _ := withRecorder(t, rec)
	_, _ = call(map[string]interface{}{"action": "start"})
	path := filepath.Join(t.TempDir(), "not-yet", "deeper", "r.mp4")
	if _, err := call(map[string]interface{}{"action": "stop", "path": path}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Dir(path)); err != nil || !fi.IsDir() {
		t.Fatalf("the folder was not made: %v", err)
	}
}

// A stop after the session went says what became of the recording, and says it
// once. CHALLENGES 388.
func TestARecordingLostWithItsSessionIsNamed(t *testing.T) {
	t.Setenv("MOBIUM_HOME", t.TempDir())
	call, s := withRecorder(t, &fakeRecording{})
	if _, err := call(map[string]interface{}{"action": "start"}); err != nil {
		t.Fatal(err)
	}
	s.closeWhy = "the daemon was stopped"
	s.close()
	res, err := call(map[string]interface{}{})
	if err != nil || !strings.Contains(textOf(res), "was lost: the daemon was stopped") {
		t.Errorf("status: %v, %q", err, textOf(res))
	}
	_, err = call(map[string]interface{}{"action": "stop", "path": "/tmp/x.mp4"})
	if err == nil || !strings.Contains(err.Error(), "was lost: the daemon was stopped") {
		t.Errorf("stop: %v", err)
	}
	_, err = call(map[string]interface{}{"action": "stop", "path": "/tmp/x.mp4"})
	if err == nil || !strings.Contains(err.Error(), "nothing is recording") {
		t.Errorf("a second stop: %v", err)
	}
}

// A stop refused for its missing path leaves the recording, so nothing may say
// it was lost. CHALLENGES 388.
func TestARecordingStoppedCleanlyLeavesNoNote(t *testing.T) {
	t.Setenv("MOBIUM_HOME", t.TempDir())
	call, s := withRecorder(t, &fakeRecording{info: device.MP4Info{Frames: 1, Duration: time.Second}})
	if _, err := call(map[string]interface{}{"action": "start"}); err != nil {
		t.Fatal(err)
	}
	if _, err := call(map[string]interface{}{"action": "stop"}); err == nil {
		t.Fatal("a stop with no path was accepted")
	}
	if lost := lostNote(recordingNoteKind, "recording", s.dev.Serial); lost == "" {
		t.Error("a running recording left no note")
	}
	if _, err := call(map[string]interface{}{"action": "stop", "path": t.TempDir() + "/x.mp4"}); err != nil {
		t.Fatal(err)
	}
	if lost := lostNote(recordingNoteKind, "recording", s.dev.Serial); lost != "" {
		t.Errorf("a saved recording reads as %q", lost)
	}
}

// TestRecordDoesNotStartOverAPhonesShade: a recording cannot be masked, so on
// a real phone, where the screen read hid something private, it is refused
// before it starts (CHALLENGES 425).
func TestRecordDoesNotStartOverAPhonesShade(t *testing.T) {
	rec := &fakeRecording{}
	h := NewHandlers()
	shade := &uitree.Tree{Root: &uitree.Node{}, Hidden: 12}
	d := &recordDriver{fakeDriver: fakeDriver{screens: []*uitree.Tree{shade}}, rec: rec}
	s := &session{dev: fakeDevice(), driver: d, backend: BackendUIA2}
	_, err := h.recordOn(context.Background(), s, map[string]interface{}{"action": "start"})
	if mobiumerr.CodeOf(err) != mobiumerr.DeviceNotReady || s.recording != nil {
		t.Errorf("started over a phone's shade: %v, recording %v", err, s.recording)
	}
}

// simRecording is a simulator's recorder: simctl, still running or not.
type simRecording struct {
	fakeRecording
	running bool
}

func (r *simRecording) Running() bool { return r.running }

// Another session on the same simulator restarts WebDriverAgent, and the
// session that was recording is replaced when next used. A simulator's
// recording never needed WebDriverAgent: it goes on in the session that
// replaces it, and a stopped one, or another kind, is discarded as before.
// Measured on the iPhone 18 Pro simulator, iOS 27.0: a `mobium test` run
// beside a recording lost it. CHALLENGES 456.
func TestASimulatorRecordingOutlivesItsSession(t *testing.T) {
	h := NewHandlers()
	live := &simRecording{running: true}
	old := &session{dev: fakeDevice(), recording: live}
	h.retire("sim", old, "the device stopped answering — it restarted, or went away")
	if live.discarded {
		t.Fatal("a running simulator recording was discarded")
	}
	next := &session{dev: fakeDevice()}
	h.adopt("sim", next)
	if next.recording != live {
		t.Fatal("the new session did not take the recording")
	}

	for _, rec := range []device.Recording{&simRecording{running: false}, &fakeRecording{}} {
		h.retire("other", &session{dev: fakeDevice(), recording: rec}, "gone")
		if _, held := h.heldRecordings["other"]; held {
			t.Errorf("%T was held", rec)
		}
	}

	h.retire("left", &session{dev: fakeDevice(), recording: &simRecording{running: true}}, "gone")
	held := h.heldRecordings["left"].(*simRecording)
	h.closeSessions()
	if !held.discarded || len(h.heldRecordings) != 0 {
		t.Error("a held recording outlived the daemon")
	}
}
