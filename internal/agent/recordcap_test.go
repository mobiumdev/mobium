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
)

// writingRecording writes a file on Stop, as a recorder does.
type writingRecording struct {
	started   time.Time
	stops     int
	discarded bool
}

func (w *writingRecording) Started() time.Time { return w.started }
func (w *writingRecording) Stop(ctx context.Context, dest string) (device.MP4Info, error) {
	w.stops++
	return device.MP4Info{Frames: 42, Duration: time.Second}, os.WriteFile(dest, []byte("video"), 0o644)
}
func (w *writingRecording) Discard(ctx context.Context) { w.discarded = true }

func withLimit(t *testing.T, d time.Duration) {
	t.Helper()
	m := MaxScreenRecording
	MaxScreenRecording = d
	t.Cleanup(func() { MaxScreenRecording = m })
}

// CHALLENGES 488: a recording nobody stopped ran until the device was full.
func TestARecordingStopsItselfAtTheLimitAndKeepsTheVideo(t *testing.T) {
	withLimit(t, 50*time.Millisecond)
	inner := &writingRecording{started: time.Now()}
	c := capRecording(inner)
	deadline := time.Now().Add(2 * time.Second)
	for !c.Cut() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !c.Cut() || inner.stops != 1 {
		t.Fatalf("at the limit: cut=%v, recorder stopped %d times; want it stopped once", c.Cut(), inner.stops)
	}
	dest := filepath.Join(t.TempDir(), "r.mp4")
	info, err := c.Stop(context.Background(), dest)
	if err != nil || info.Frames != 42 {
		t.Fatalf("stop after the limit: %+v, %v", info, err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "video" {
		t.Errorf("the video stopped at the limit was not saved: %q", b)
	}
	if inner.stops != 1 {
		t.Errorf("the recorder was stopped %d times", inner.stops)
	}
}

func TestARecordingStoppedBeforeTheLimitIsNotCut(t *testing.T) {
	withLimit(t, time.Hour)
	inner := &writingRecording{started: time.Now()}
	c := capRecording(inner)
	if _, err := c.Stop(context.Background(), filepath.Join(t.TempDir(), "r.mp4")); err != nil {
		t.Fatal(err)
	}
	if inner.stops != 1 {
		t.Errorf("stopped %d times", inner.stops)
	}
}

func TestDiscardRemovesAVideoCutAtTheLimit(t *testing.T) {
	withLimit(t, 20*time.Millisecond)
	c := capRecording(&writingRecording{started: time.Now()})
	for !c.Cut() {
		time.Sleep(5 * time.Millisecond)
	}
	dir := c.dir
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("the cut video's folder: %v", err)
	}
	c.Discard(context.Background())
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("discard left %s", dir)
	}
}

func TestAScreenRecordingPastItsLimitNoLongerKeepsTheDaemon(t *testing.T) {
	withLimit(t, time.Hour)
	h := NewHandlers()
	s := &session{}
	h.sessions["emulator-5554"] = s
	s.recording = &writingRecording{started: time.Now()}
	if !h.Recording() {
		t.Error("a recording in progress did not count")
	}
	s.recording = &writingRecording{started: time.Now().Add(-2 * time.Hour)}
	if h.Recording() {
		t.Error("a recording past its limit kept counting, so one left running would keep the daemon for ever")
	}
}

func TestRecordSaysItWasCut(t *testing.T) {
	withLimit(t, 20*time.Millisecond)
	call, s := withRecorder(t, &fakeRecording{info: device.MP4Info{Frames: 3}})
	if _, err := call(map[string]interface{}{"action": "start"}); err != nil {
		t.Fatal(err)
	}
	for !s.recording.(*cappedRecording).Cut() {
		time.Sleep(5 * time.Millisecond)
	}
	res, err := call(map[string]interface{}{})
	if err != nil || !strings.Contains(resultText(res), "stopped at the") {
		t.Errorf("status after the limit: %v, %v", resultText(res), err)
	}
	if _, err := call(map[string]interface{}{"action": "start"}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument ||
		!strings.Contains(err.Error(), "waiting to be saved") {
		t.Errorf("a start over a cut video: %v", err)
	}
}

// CHALLENGES 489: lines=1000000 returned 35,082 lines, 8.6MB, in one answer.
func TestLogsAndCrashesRefuseTooMuchAtOnce(t *testing.T) {
	for _, c := range []struct {
		arg  func(map[string]interface{}) (int, error)
		key  string
		max  int
		dflt int
	}{{logLinesArg, "lines", maxLogLines, defaultLogLines}, {crashLimitArg, "limit", maxCrashLimit, defaultCrashLimit}} {
		if _, err := c.arg(map[string]interface{}{c.key: float64(c.max + 1)}); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
			t.Errorf("%s past its maximum: %v", c.key, err)
		}
		if n, err := c.arg(map[string]interface{}{c.key: float64(c.max)}); err != nil || n != c.max {
			t.Errorf("%s at its maximum: %d, %v", c.key, n, err)
		}
		if n, err := c.arg(map[string]interface{}{}); err != nil || n != c.dflt {
			t.Errorf("%s by default: %d, %v", c.key, n, err)
		}
	}
}
