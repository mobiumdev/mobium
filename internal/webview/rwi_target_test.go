package webview

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/plist"
)

// movingPage is a page that changes target as WebKit's do: a command to a
// target it does not have is refused in the envelope's reply.
type movingPage struct {
	conn net.Conn
	mu   sync.Mutex
	live map[string]bool
	sent map[string][]string // commands each target took
	mute string              // a method it takes and never answers
	// refuse, when set, is why an envelope is refused by a target it has.
	refuse string
	// moving, when set, is a target the page is moving to as it is entered.
	moving string
	// endFirst, when set, runs once before a refusal is sent.
	endFirst func()
}

func (p *movingPage) event(v map[string]any) {
	data, _ := json.Marshal(v)
	body, _ := plist.Marshal(map[string]any{"__selector": "_rpc_applicationSentData:",
		"__argument": map[string]any{"WIRMessageDataKey": data}})
	head := make([]byte, 4)
	binary.BigEndian.PutUint32(head, uint32(len(body)))
	p.conn.Write(append(head, body...))
}

func (p *movingPage) announce(id string, provisional bool) {
	p.mu.Lock()
	p.live[id] = true
	p.mu.Unlock()
	p.event(map[string]any{"method": "Target.targetCreated", "params": map[string]any{
		"targetInfo": map[string]any{"targetId": id, "type": "page", "isProvisional": provisional}}})
}

func (p *movingPage) commit(old, next string) {
	p.mu.Lock()
	delete(p.live, old)
	p.mu.Unlock()
	p.event(map[string]any{"method": "Target.didCommitProvisionalTarget",
		"params": map[string]any{"oldTargetId": old, "newTargetId": next}})
	p.event(map[string]any{"method": "Target.targetDestroyed", "params": map[string]any{"targetId": old}})
}

func (p *movingPage) took(id string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.sent[id]...)
}

func (p *movingPage) serve() {
	for {
		head := make([]byte, 4)
		if _, err := io.ReadFull(p.conn, head); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint32(head))
		if _, err := io.ReadFull(p.conn, body); err != nil {
			return
		}
		v, _ := plist.Unmarshal(body)
		m, _ := v.(map[string]any)
		if m["__selector"] == "_rpc_forwardSocketSetup:" {
			// WebKit lists them in no order: neither of these is the page's.
			p.event(map[string]any{"method": "Target.targetCreated", "params": map[string]any{
				"targetInfo": map[string]any{"targetId": "frame-1", "type": "frame"}}})
			if p.moving != "" {
				p.announce(p.moving, true)
			}
			p.announce("page-1", false)
			continue
		}
		arg, _ := m["__argument"].(map[string]any)
		env, _ := arg["WIRSocketDataKey"].([]byte)
		var outer struct {
			ID     int
			Params struct{ TargetID, Message string }
		}
		var cmd struct {
			ID     int
			Method string
		}
		if json.Unmarshal(env, &outer) != nil || json.Unmarshal([]byte(outer.Params.Message), &cmd) != nil {
			continue
		}
		id := outer.Params.TargetID
		p.mu.Lock()
		live, mute, refuse := p.live[id], cmd.Method == p.mute, p.refuse
		if live {
			p.sent[id] = append(p.sent[id], cmd.Method)
		}
		p.mu.Unlock()
		if refuse != "" {
			p.event(map[string]any{"id": outer.ID, "error": map[string]any{"message": refuse}})
			continue
		}
		if live {
			p.event(map[string]any{"id": outer.ID, "result": map[string]any{}})
		}
		switch {
		case !live:
			p.mu.Lock()
			end := p.endFirst
			p.endFirst = nil
			p.mu.Unlock()
			if end != nil {
				end()
			}
			p.event(map[string]any{"id": outer.ID, "error": map[string]any{"code": -32000,
				"message": "Missing target for given targetId"}})
		case !mute:
			text, _ := json.Marshal(map[string]any{"id": cmd.ID, "result": map[string]any{
				"result": map[string]any{"type": "string", "value": id}}})
			p.event(map[string]any{"method": "Target.dispatchMessageFromTarget",
				"params": map[string]any{"targetId": id, "message": string(text)}})
		}
	}
}

func onMovingPage(t *testing.T) (*IOSSession, *movingPage) { return enterPage(t, "") }

func enterPage(t *testing.T, moving string) (*IOSSession, *movingPage) {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() { client.Close(); server.Close() })
	p := &movingPage{conn: server, live: map[string]bool{}, sent: map[string][]string{}, moving: moving}
	go p.serve()
	s := &IOSSession{in: newInspector(client, "test"), app: "PID:1", page: int64(1)}
	if err := s.setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, p
}

// eventually waits for the session's own goroutine to have acted.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

// TestASessionFollowsItsPageToAnotherSite: a link to another site gave the
// page a new target, and every command to the old one waited 30 s
// (CHALLENGES 522). The new target takes the capture before it takes over.
func TestASessionFollowsItsPageToAnotherSite(t *testing.T) {
	s, p := onMovingPage(t)
	ctx := context.Background()
	if err := InstallConsole(ctx, s); err != nil {
		t.Fatal(err)
	}
	if !ConsoleAtLoad(ctx, s) {
		t.Fatal("the capture was not registered at load")
	}
	for _, move := range [][2]string{{"page-1", "page-2"}, {"page-2", "page-3"}} {
		old, next := move[0], move[1]
		p.announce(next, true)
		want := []string{"Page.enable", "Page.setBootstrapScript", "Console.enable"}
		eventually(t, "the provisional target was not prepared", func() bool { return reflect.DeepEqual(p.took(next), want) })
		if got, err := s.Evaluate(ctx, "1"); err != nil || got != old {
			t.Errorf("before %s took over, %q answered (%v), not %s", next, got, err, old)
		}
		p.commit(old, next)
		start := time.Now()
		if got, err := s.Evaluate(ctx, "1"); err != nil || got != next {
			t.Errorf("after the move, %q answered (%v), not %s", got, err, next)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("the first command after the move took %s", took)
		}
	}
	// Page is on already: a second Page.enable is refused by WebKit.
	if err := s.enablePage(ctx); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(strings.Join(p.took("page-3"), " "), "Page.enable"); n != 1 {
		t.Errorf("Page.enable was sent %d times to one target", n)
	}
}

// TestACommandThePageLeftIsAnsweredAndNotSentAgain: it may have run.
func TestACommandThePageLeftIsAnsweredAndNotSentAgain(t *testing.T) {
	s, p := onMovingPage(t)
	p.mu.Lock()
	p.mute = "Runtime.evaluate"
	p.mu.Unlock()
	p.announce("page-2", true)
	go func() {
		for len(p.took("page-1")) == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		p.commit("page-1", "page-2")
	}()
	_, err := s.Evaluate(context.Background(), "submit()")
	if mobiumerr.CodeOf(err) != mobiumerr.DeviceServer || !strings.Contains(err.Error(), "moved to another site") {
		t.Errorf("err = %v", err)
	}
	if got := p.took("page-2"); len(got) != 0 {
		t.Errorf("the command was sent again: %v", got)
	}
}

// TestAPageThatIsGoneIsSaidToBe: no target follows a page that was closed.
func TestAPageThatIsGoneIsSaidToBe(t *testing.T) {
	s, p := onMovingPage(t)
	p.mu.Lock()
	delete(p.live, "page-1")
	p.mu.Unlock()
	_, err := s.Evaluate(context.Background(), "1")
	if mobiumerr.CodeOf(err) != mobiumerr.NoSuchContext {
		t.Errorf("err = %v", err)
	}
}

// TestAnotherPagesMoveIsNotFollowed: the event names the target it replaces.
func TestAnotherPagesMoveIsNotFollowed(t *testing.T) {
	s, p := onMovingPage(t)
	p.announce("other-2", true)
	p.commit("other-1", "other-2")
	time.Sleep(50 * time.Millisecond)
	if got, err := s.Evaluate(context.Background(), "1"); err != nil || got != "page-1" {
		t.Errorf("%q answered (%v), not page-1", got, err)
	}
}

// TestAContextEnteredDuringAMoveIsCapturedAfterIt: the new target was
// announced before there was anything to give it, and was then left without
// the capture, so `logs` said a page that threw logged nothing.
func TestAContextEnteredDuringAMoveIsCapturedAfterIt(t *testing.T) {
	s, p := enterPage(t, "page-2")
	ctx := context.Background()
	if err := InstallConsole(ctx, s); err != nil {
		t.Fatal(err)
	}
	if !ConsoleAtLoad(ctx, s) {
		t.Fatal("the capture was not registered at load")
	}
	want := []string{"Console.enable", "Page.enable", "Page.setBootstrapScript"}
	eventually(t, "the target was not prepared before it took over",
		func() bool { return reflect.DeepEqual(p.took("page-2"), want) })
	p.commit("page-1", "page-2")
	if got, err := s.Evaluate(ctx, "1"); err != nil || got != "page-2" {
		t.Errorf("%q answered (%v), not page-2", got, err)
	}
	if got := p.took("page-2"); !reflect.DeepEqual(got, append(want, "Runtime.evaluate")) {
		t.Errorf("page-2 took %v", got)
	}
}

// TestAMoveNobodyAnnouncedIsPreparedWhenItIsMade: later loads are captured.
func TestAMoveNobodyAnnouncedIsPreparedWhenItIsMade(t *testing.T) {
	s, p := onMovingPage(t)
	if !ConsoleAtLoad(context.Background(), s) {
		t.Fatal("the capture was not registered at load")
	}
	p.mu.Lock()
	p.live["page-2"] = true
	p.mu.Unlock()
	p.commit("page-1", "page-2")
	want := []string{"Page.enable", "Page.setBootstrapScript"}
	eventually(t, "the target was not prepared", func() bool { return reflect.DeepEqual(p.took("page-2"), want) })
}

// TestAHandleOfThePageThatLeftIsNotSentToTheNext: a frame's context 3 there
// is another frame's here.
func TestAHandleOfThePageThatLeftIsNotSentToTheNext(t *testing.T) {
	s, p := onMovingPage(t)
	p.announce("page-2", true)
	p.commit("page-1", "page-2")
	eventually(t, "the move was not followed", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.targetID == "page-2" })
	s.mu.Lock()
	s.targetID = "page-1" // as a command that read it just before the move
	s.mu.Unlock()
	go func() {
		time.Sleep(30 * time.Millisecond)
		s.moveTo("page-1", "page-2")
	}()
	_, err := s.evaluateIn(context.Background(), 3, "1")
	if mobiumerr.CodeOf(err) != mobiumerr.DeviceServer || !strings.Contains(err.Error(), "moved to another site") {
		t.Errorf("err = %v", err)
	}
	if got := p.took("page-2"); len(got) != 0 {
		t.Errorf("the next page took %v", got)
	}
}

// TestAnEndReadBeforeTheRefusalIsNotTheAnswer: the old target's end can be
// read after a command is sent to it and before WebKit refuses the command,
// which then never ran and is sent again.
func TestAnEndReadBeforeTheRefusalIsNotTheAnswer(t *testing.T) {
	s, p := onMovingPage(t)
	p.mu.Lock()
	p.live["page-2"] = true
	delete(p.live, "page-1")
	p.endFirst = func() { p.commit("page-1", "page-2") }
	p.mu.Unlock()
	if got, err := s.Evaluate(context.Background(), "1"); err != nil || got != "page-2" {
		t.Errorf("%q answered (%v), not page-2", got, err)
	}
}

// TestAnyOtherRefusalIsReported: only a missing target is worth sending again.
func TestAnyOtherRefusalIsReported(t *testing.T) {
	s, p := onMovingPage(t)
	p.mu.Lock()
	p.refuse = "Target is paused"
	p.mu.Unlock()
	_, err := s.Evaluate(context.Background(), "1")
	if mobiumerr.CodeOf(err) != mobiumerr.DeviceServer || !strings.Contains(err.Error(), "Target is paused") {
		t.Errorf("err = %v", err)
	}
}
