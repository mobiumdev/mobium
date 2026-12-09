package agent

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// record is app_record: start recording the screen, stop and save it, or
// say whether a recording is running.
//
// A recording is judged by what the file holds — its duration and frame
// count, read from its header — not by a file existing. The two recorders
// count differently and both are right: Android writes a frame only when the
// screen changes, so four still seconds are one frame of 0.00s; the
// simulator's recorder also writes one frame, and calls it 3.92s. So the
// wall time is reported beside them, and a recording of a still screen is
// not an error.
func (h *Handlers) record(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.recordOn(ctx, s, args)
}

// recordOn is app_record once the device is resolved.
func (h *Handlers) recordOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	view := RecordView{Device: s.dev.Serial}
	switch action := stringArg(args, "action"); action {
	case "", "status":
		if s.recording == nil {
			if lost := lostNote(recordingNoteKind, "recording", s.dev.Serial); lost != "" {
				return Result("not recording — "+lost, view), nil
			}
			return Result("not recording", view), nil
		}
		view.Elapsed = time.Since(s.recording.Started()).Round(time.Millisecond)
		if c, ok := s.recording.(*cappedRecording); ok && c.Cut() {
			view.Cut = true
			return Result(fmt.Sprintf("stopped at the %s limit, %s after it started — stop it with a path "+
				"to save it", recordLimit(), view.Elapsed.Round(time.Second)), view), nil
		}
		view.Recording = true
		return Result(fmt.Sprintf("recording for %s", view.Elapsed), view), nil

	case "start":
		if c, ok := s.recording.(*cappedRecording); ok && c.Cut() {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "a recording stopped at the %s limit is waiting "+
				"to be saved — stop it with action \"stop\" and a path first", recordLimit())
		}
		if s.recording != nil {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "already recording, for %s — stop it with "+
				"action \"stop\" and a path first", time.Since(s.recording.Started()).Round(time.Second))
		}
		rec, ok := mobiumdriver.AsScreenRecorder(s.driver)
		if !ok {
			return nil, cannot(s, mobiumdriver.CapRecording, "record the screen")
		}
		// A recording cannot be masked as a screenshot is, so on a real
		// phone it does not start over its notifications or system UI
		// (CHALLENGES 425).
		if tree, err := s.driver.Snapshot(ctx); err == nil && tree.Hidden > 0 {
			return nil, mobiumerr.New(mobiumerr.DeviceNotReady, "this phone's notifications or system UI are "+
				"on screen, and a recording would show them").
				WithRemedy("close the notification shade or unlock the phone, then start the recording")
		}
		r, err := rec.StartRecording(ctx)
		if err != nil {
			return nil, err
		}
		s.recording = capRecording(r)
		writeNote(recordingNoteKind, s.dev.Serial, audioNote{PID: os.Getpid(), Started: r.Started()})
		view.Recording = true
		return Result(fmt.Sprintf("recording, for at most %s — stop it with action \"stop\" and a path",
			recordLimit()), view), nil

	case "stop":
		if s.recording == nil {
			if lost := lostNote(recordingNoteKind, "recording", s.dev.Serial); lost != "" {
				removeNote(recordingNoteKind, s.dev.Serial)
				return nil, mobiumerr.New(mobiumerr.Internal, "%s", lost).WithRemedy("a recording lives in the " +
					"session that started it: start a new one, and stop it before the session or the daemon ends")
			}
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "nothing is recording — start with action \"start\"")
		}
		path := stringArg(args, "path")
		// return_data sends the video back instead of saving it here: the
		// CLI and pipe ask for it when the daemon's disk is not the caller's,
		// and save it where the caller asked.
		returnData := path == "" && boolArg(args, "return_data")
		if path == "" && !returnData {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "stop needs a path to save the video to, "+
				"e.g. \"session.mp4\"")
		}
		if returnData {
			dir, err := os.MkdirTemp("", "mobium-record-")
			if err != nil {
				return nil, err
			}
			defer func() { _ = os.RemoveAll(dir) }()
			path = filepath.Join(dir, "recording.mp4")
		}
		// The folder is made before the recording stops, as a screenshot's is:
		// a test file's "not-yet/r.mp4" failed the pull once the recording
		// had ended, and the recording was lost.
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("save the recording: %w", err)
		}
		r := s.recording
		if c, ok := r.(*cappedRecording); ok && c.Cut() {
			view.Cut = true
		}
		s.recording = nil
		removeNote(recordingNoteKind, s.dev.Serial)
		view.Elapsed = time.Since(r.Started()).Round(time.Millisecond)
		info, err := r.Stop(ctx, path)
		if err != nil {
			return nil, err
		}
		view.Path, view.Duration, view.Frames, view.Bytes = path, info.Duration.Round(time.Millisecond), info.Frames, info.Bytes
		if returnData {
			video, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("read the recording back: %w", err)
			}
			view.Path, view.Data = "", base64.StdEncoding.EncodeToString(video)
			return Result(fmt.Sprintf("recorded %d frames, returned rather than saved", info.Frames), view), nil
		}
		return Result(RecordSavedMessage(path, view), view), nil

	default:
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "action must be \"start\", \"stop\" or omitted, got %q", action)
	}
}

// RecordSavedMessage is what a stop says once the video is on disk — the
// daemon's when it saved it, and the CLI's or pipe's when the video came
// back and they saved it where the caller asked.
func RecordSavedMessage(path string, v RecordView) string {
	frames := fmt.Sprintf("%d frames", v.Frames)
	if v.Frames == 1 {
		frames = "1 frame"
	}
	msg := fmt.Sprintf("saved %s: %s, %s of video, recorded over %s", path, frames, v.Duration, v.Elapsed)
	if v.Cut {
		msg += fmt.Sprintf(" — stopped at the %s limit, so it ends there", recordLimit())
	}
	if v.Frames <= 1 {
		// Said so the caller does not take it for a failed recording.
		msg += " — one frame means the screen did not change while recording"
	}
	return msg
}

// RecordView is the result of app_record.
type RecordView struct {
	Recording bool          `json:"recording"`
	Elapsed   time.Duration `json:"elapsed,omitempty"`
	Path      string        `json:"path,omitempty"`
	Duration  time.Duration `json:"duration,omitempty"`
	Frames    int           `json:"frames,omitempty"`
	Bytes     int64         `json:"bytes,omitempty"`
	// Cut is true when the recording reached MaxScreenRecording and Mobium
	// stopped it.
	Cut bool `json:"cut,omitempty"`
	// Data is the video, base64, when it was returned rather than saved.
	Data   string `json:"data,omitempty"`
	Device string `json:"device"`
}

// recordLimit is MaxScreenRecording as a person reads it.
func recordLimit() string {
	if m := MaxScreenRecording.Minutes(); m >= 1 && m == float64(int(m)) {
		return fmt.Sprintf("%d minutes", int(m))
	}
	return MaxScreenRecording.String()
}
