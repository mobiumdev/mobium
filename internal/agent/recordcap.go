package agent

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
)

// MaxScreenRecording is the longest a screen recording runs: at it the
// recorder is stopped and the video kept on this machine until a stop saves
// it. A var for tests. CHALLENGES 488.
var MaxScreenRecording = 30 * time.Minute

// cutWait bounds how long the stop at the limit may take: the recorder's
// own finish, and pulling the file to this machine.
const cutWait = 2 * time.Minute

// cappedRecording stops itself at MaxScreenRecording. The timer runs
// outside h.mu, so the wrapper locks its own state.
type cappedRecording struct {
	inner device.Recording

	mu    sync.Mutex
	timer *time.Timer
	// cut is set once the recorder was stopped; after a stop at the limit,
	// dir holds the video and info and err are what that stop reported.
	cut  bool
	dir  string
	info device.MP4Info
	err  error
}

func capRecording(r device.Recording) *cappedRecording {
	c := &cappedRecording{inner: r}
	c.timer = time.AfterFunc(time.Until(r.Started().Add(MaxScreenRecording)), c.stopAtLimit)
	return c
}

func (c *cappedRecording) Started() time.Time { return c.inner.Started() }

// stopAtLimit ends the recording and keeps the video, on this machine.
func (c *cappedRecording) stopAtLimit() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cut {
		return
	}
	c.cut = true
	dir, err := os.MkdirTemp("", "mobium-record-cut-")
	if err != nil {
		c.err = err
		c.inner.Discard(context.Background())
		return
	}
	c.dir = dir
	ctx, cancel := context.WithTimeout(context.Background(), cutWait)
	defer cancel()
	c.info, c.err = c.inner.Stop(ctx, filepath.Join(dir, "recording.mp4"))
}

// Cut reports whether the recording was stopped at the limit.
func (c *cappedRecording) Cut() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cut
}

// Running reports whether anything is still recording or held: a video
// stopped at the limit is kept across a session's replacement, as a
// simulator's running recording is.
func (c *cappedRecording) Running() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cut {
		return c.err == nil
	}
	r, ok := c.inner.(interface{ Running() bool })
	return ok && r.Running()
}

// Stop saves the recording to dest: the one stopped at the limit, or the
// one still running.
func (c *cappedRecording) Stop(ctx context.Context, dest string) (device.MP4Info, error) {
	c.timer.Stop()
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.cut {
		c.cut = true
		return c.inner.Stop(ctx, dest)
	}
	defer func() { _ = os.RemoveAll(c.dir) }()
	if c.err != nil {
		return device.MP4Info{}, c.err
	}
	if err := moveRecording(filepath.Join(c.dir, "recording.mp4"), dest); err != nil {
		return device.MP4Info{}, err
	}
	return c.info, nil
}

// Discard keeps nothing: it ends the recorder, or removes the video it
// left at the limit.
func (c *cappedRecording) Discard(ctx context.Context) {
	c.timer.Stop()
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.cut {
		c.cut = true
		c.inner.Discard(ctx)
		return
	}
	if c.dir != "" {
		_ = os.RemoveAll(c.dir)
	}
}

// moveRecording moves a file, copying it when a rename cannot cross volumes.
func moveRecording(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, b, 0o644); err != nil {
		return err
	}
	return os.Remove(from)
}
