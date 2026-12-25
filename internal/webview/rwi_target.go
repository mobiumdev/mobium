package webview

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// WebKit gives a page a new target when it moves to another site. It
// announces the new one as provisional while the old page is still shown,
// says when it takes over, and destroys the old one. A session that kept the
// target it was attached with sent to one that was gone, and `logs` lost what
// the new page threw (CHALLENGES 522).

// targetEvent is one of the inspector's Target.* events.
type targetEvent struct {
	Method string `json:"method"`
	Params struct {
		TargetInfo struct {
			ID          string `json:"targetId"`
			Type        string `json:"type"`
			Provisional bool   `json:"isProvisional"`
		} `json:"targetInfo"`
		ID    string `json:"targetId"`
		OldID string `json:"oldTargetId"`
		NewID string `json:"newTargetId"`
	} `json:"params"`
}

// targetEventOf reads body as a Target event, but for the replies and events
// a target sends through one.
func targetEventOf(body map[string]any) (targetEvent, bool) {
	var ev targetEvent
	switch body["method"] {
	case "Target.targetCreated", "Target.didCommitProvisionalTarget", "Target.targetDestroyed":
	default:
		return ev, false
	}
	raw, err := json.Marshal(body)
	return ev, err == nil && json.Unmarshal(raw, &ev) == nil
}

// gone reports whether ev says target will answer nothing more.
func (ev targetEvent) gone(target string) bool {
	switch ev.Method {
	case "Target.didCommitProvisionalTarget":
		return ev.Params.OldID == target
	case "Target.targetDestroyed":
		return ev.Params.ID == target
	}
	return false
}

// provisional reports whether ev announces a target the page is moving to.
// A frame has targets of its own, which are not the page's.
func (ev targetEvent) provisional() bool {
	info := ev.Params.TargetInfo
	return ev.Method == "Target.targetCreated" && info.Provisional && info.Type != "frame"
}

// turnedOn is what a target the page is moving to has been sent.
type turnedOn struct{ page, script, console bool }

type command struct {
	method string
	params map[string]any
}

// missing lists what the session has on and the target does not, and counts
// it as sent. The caller holds s.mu.
func (s *IOSSession) missing(on *turnedOn) []command {
	var out []command
	if s.atLoadScript != "" && !on.script {
		if !on.page {
			out = append(out, command{"Page.enable", map[string]any{}})
		}
		out = append(out, command{"Page.setBootstrapScript", map[string]any{"source": s.atLoadScript}})
		on.page, on.script = true, true
	}
	if s.errorsOn && !on.console {
		out = append(out, command{"Console.enable", map[string]any{}})
		on.console = true
	}
	return out
}

// sendAll sends each command to target and waits for no answer: about 45 ms
// passed between a target's announcement and its page taking over, and the
// capture has to be there before the page's scripts.
func (s *IOSSession) sendAll(target string, commands []command) {
	for _, c := range commands {
		_ = s.sendTo(target, s.newID(), c.method, c.params)
	}
}

// expect records a target the page is moving to, and prepares it.
func (s *IOSSession) expect(target string) {
	s.mu.Lock()
	if s.coming == nil {
		s.coming = map[string]*turnedOn{}
	}
	on := s.coming[target]
	if on == nil {
		on = &turnedOn{}
		s.coming[target] = on
	}
	commands := s.missing(on)
	s.mu.Unlock()
	s.sendAll(target, commands)
}

// prepareComing gives what the session has just turned on to every target
// the page is already moving to: a context can be entered during a move.
func (s *IOSSession) prepareComing() {
	s.mu.Lock()
	var targets []string
	for id := range s.coming {
		targets = append(targets, id)
	}
	s.mu.Unlock()
	for _, id := range targets {
		s.expect(id)
	}
}

// moveTo makes next the session's target, if old was.
func (s *IOSSession) moveTo(old, next string) {
	s.mu.Lock()
	on := s.coming[next]
	delete(s.coming, next)
	if s.targetID == "" || s.targetID != old {
		s.mu.Unlock()
		return
	}
	if on == nil {
		on = &turnedOn{}
	}
	commands := s.missing(on)
	s.targetID, s.pageOn = next, on.page
	s.mu.Unlock()
	s.sendAll(next, commands)
}

// followTarget keeps the session on its page's target until it closes.
func (s *IOSSession) followTarget(msgs <-chan rwiMessage, unsubscribe func(), done <-chan struct{}) {
	defer unsubscribe()
	for {
		select {
		case <-done:
			return
		case msg, ok := <-msgs:
			if !ok {
				return
			}
			ev, ok := targetEventOf(socketData(msg))
			if !ok {
				continue
			}
			switch {
			case ev.provisional():
				s.expect(ev.Params.TargetInfo.ID)
			case ev.Method == "Target.didCommitProvisionalTarget":
				s.moveTo(ev.Params.OldID, ev.Params.NewID)
			case ev.Method == "Target.targetDestroyed":
				s.mu.Lock()
				delete(s.coming, ev.Params.ID)
				s.mu.Unlock()
			}
		}
	}
}

// ofOnePage reports whether params name something only the page they came
// from has: a frame's context, or a handle to an object.
func ofOnePage(params map[string]any) bool {
	for _, key := range []string{"contextId", "objectId", "promiseObjectId"} {
		if _, ok := params[key]; ok {
			return true
		}
	}
	return false
}

// errMoved is the answer to a command its page left before answering.
func errMoved(method string) error {
	return mobiumerr.New(mobiumerr.DeviceServer, "the page moved to another site before it answered %s", method)
}

// targetWait is how long a command waits for the page's next target, once
// WebKit has said the one it was sent to is gone.
const targetWait = 2 * time.Second

// nextTarget waits for the session to leave old for another target.
func (s *IOSSession) nextTarget(ctx context.Context, old string) error {
	deadline := time.After(targetWait)
	for {
		s.mu.Lock()
		now := s.targetID
		s.mu.Unlock()
		if now != old {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return mobiumerr.New(mobiumerr.NoSuchContext, "the page this context was entered on is gone").
				WithRemedy("run app_contexts, then app_context to enter the page again")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
