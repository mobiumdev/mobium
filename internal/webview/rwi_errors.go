package webview

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// WebKit hides an uncaught error's message from window.onerror as "Script
// error." when the script and the page do not share an origin, and a page
// loaded from a string has none: MobiumApp's Web form logged only "Script
// error. (?:?)" on the iOS 27 simulator, where Android gave the error in
// full. Its inspector is not held to that, and announces each uncaught error
// in full as Console.messageAdded. So an iOS session listens for those, and
// the console's read puts each in place of a "Script error." (CHALLENGES 441).

const maxUncaught = 100

// watchErrors turns on WebKit's Console domain for the page and collects its
// uncaught errors until the session closes. Messages from before it was on,
// which WebKit replays when the domain is enabled, are not kept.
func (s *IOSSession) watchErrors(ctx context.Context) error {
	s.mu.Lock()
	if s.errorsOn {
		s.mu.Unlock()
		return nil
	}
	s.errorsOn = true
	s.mu.Unlock()
	defer s.prepareComing()

	msgs, unsubscribe := s.in.subscribe()
	ready := make(chan struct{})
	go func() {
		defer unsubscribe()
		for msg := range msgs {
			text, ok := uncaughtError(msg)
			if !ok {
				continue
			}
			select {
			case <-ready:
			default:
				continue
			}
			s.mu.Lock()
			if s.targetID == "" {
				s.mu.Unlock()
				return
			}
			if len(s.uncaught) < maxUncaught {
				s.uncaught = append(s.uncaught, text)
			}
			s.mu.Unlock()
		}
	}()
	if _, err := s.call(ctx, "Console.enable", map[string]any{}); err != nil {
		return err
	}
	close(ready)
	return nil
}

// uncaughtError reads one inspector message as an uncaught JavaScript error,
// formatted as the page's own capture formats one.
func uncaughtError(msg rwiMessage) (string, bool) {
	body := socketData(msg)
	if body == nil || body["method"] != "Target.dispatchMessageFromTarget" {
		return "", false
	}
	params, _ := body["params"].(map[string]any)
	inner, _ := params["message"].(string)
	var ev struct {
		Method string `json:"method"`
		Params struct {
			Message struct {
				Source string  `json:"source"`
				Level  string  `json:"level"`
				Text   string  `json:"text"`
				URL    string  `json:"url"`
				Line   float64 `json:"line"`
			} `json:"message"`
		} `json:"params"`
	}
	if json.Unmarshal([]byte(inner), &ev) != nil || ev.Method != "Console.messageAdded" {
		return "", false
	}
	m := ev.Params.Message
	if m.Source != "javascript" || m.Level != "error" || m.Text == "" {
		return "", false
	}
	where := "?"
	if m.URL != "" {
		where = fmt.Sprintf("%s:%d", m.URL, int(m.Line))
	}
	return fmt.Sprintf("%s (%s)", m.Text, where), true
}

// fillHiddenErrors puts the session's collected errors, in order, in place of
// the entries WebKit reduced to "Script error.".
func (s *IOSSession) fillHiddenErrors(entries []ConsoleEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range entries {
		if len(s.uncaught) == 0 {
			break
		}
		if entries[i].Level != "error" {
			continue
		}
		switch {
		case strings.HasPrefix(entries[i].Text, "Script error."):
			entries[i].Text, s.uncaught = s.uncaught[0], s.uncaught[1:]
		case entries[i].Text == s.uncaught[0]:
			// A page with an origin saw the error whole: its copy is spent.
			s.uncaught = s.uncaught[1:]
		}
	}
	// What no hidden entry took is kept for the next read, which may drain
	// the "Script error." it belongs to.
}
