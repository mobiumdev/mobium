package webview

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Console output from a page, captured without subscribing to protocol events.
//
// CDP has `Log.entryAdded` and WebKit has its own equivalent, and using either
// would mean this package growing an event loop and a subscription model for
// one feature. It does not need one: a script can buffer console output in the
// page and a second script can read the buffer back, which is the same
// evaluate-and-read shape as `Map` and `Text`. One implementation serves both
// platforms, where the platforms' own routes are two mechanisms with two
// different data shapes — chromedriver's `browser` log type on Android, a non-standard
// `safariConsole` on iOS whose entries are themselves JSON.

// consoleBufferLimit bounds what the page holds. A chatty app can log
// thousands of lines a minute, and this buffer lives in the page under test:
// growing it without limit would be this tool changing the behavior of the
// thing it is measuring.
const consoleBufferLimit = 500

// installConsoleScript starts capturing. It is idempotent — running it twice
// must not wrap the console twice, or every message would be recorded once per
// installation.
//
// Two things here are deliberate and were the whole point of reading how other
// tools do it:
//
//   - **The original console methods are still called.** Capturing output by
//     swallowing it would make the browser's own devtools go quiet, and anyone
//     debugging by hand would find the tool had taken their logs away.
//   - **Uncaught errors are heard by a listener, not `window.onerror`.** The
//     capture runs before the page's scripts, so a page that assigned its own
//     handler replaced one set there, and its errors were lost (CHALLENGES
//     521). A listener leaves the page's handler alone, and is not replaced.
//     It listens in the capture phase, so a page's listener that stops the
//     event does not hide it, and takes only what the window itself was sent:
//     a failed image or script is heard there too, and is not an error thrown.
const installConsoleScript = `(() => {
  if (window.__mobiumConsole) { return "already"; }
  const buf = [];
  window.__mobiumConsole = buf;
  const push = (level, text) => {
    try {
      buf.push({ level: level, text: String(text), time: Date.now() });
      if (buf.length > __LIMIT__) { buf.shift(); }
    } catch (e) { /* never let logging break the page */ }
  };
  const render = (args) => Array.prototype.map.call(args, (a) => {
    try {
      if (a instanceof Error) { return a.stack || (a.name + ": " + a.message); }
      if (typeof a === "object" && a !== null) { return JSON.stringify(a); }
      return String(a);
    } catch (e) { return String(a); }
  }).join(" ");
  ["log", "info", "warn", "error", "debug"].forEach((level) => {
    const original = console[level];
    console[level] = function () {
      push(level, render(arguments));
      if (original) { try { original.apply(console, arguments); } catch (e) {} }
    };
  });
  window.addEventListener("error", (e) => {
    if (e.target !== window || typeof e.message !== "string") { return; }
    push("error", e.message + " (" + (e.filename || "?") + ":" + (e.lineno || "?") + ")");
  }, true);
  window.addEventListener("unhandledrejection", (e) => {
    push("error", "Unhandled promise rejection: " + ((e && e.reason) || "?"));
  });
  return "installed";
})()`

// drainConsoleScript returns everything buffered and empties the buffer, so
// each read reports what happened since the last one. That is the semantics
// every other tool in this space uses, and it means a test can assert "nothing
// was logged during this step" rather than only "nothing was ever logged".
const drainConsoleScript = `(() => {
  const buf = window.__mobiumConsole;
  if (!buf) { return "null"; }
  const want = "__LEVEL__";
  const out = [];
  const keep = [];
  for (const e of buf) {
    if (want === "" || e.level === want) { out.push(e); } else { keep.push(e); }
  }
  buf.length = 0;
  for (const e of keep) { buf.push(e); }
  return JSON.stringify(out);
})()`

// ConsoleEntry is one line the page logged.
type ConsoleEntry struct {
	// Level is "log", "info", "warn", "error" or "debug". Uncaught errors and
	// unhandled promise rejections arrive as "error".
	Level string `json:"level"`
	Text  string `json:"text"`
	// Time is milliseconds since the epoch, as the page saw it.
	Time int64 `json:"time"`
}

// InstallConsole starts capturing console output in a page.
//
// Called when a context is entered rather than when logs are first read,
// because anything logged before the shim is installed is gone. What the
// page already did before the context was entered is gone too; every page
// it loads after is captured from its start by ConsoleAtLoad.
func InstallConsole(ctx context.Context, e evaluator) error {
	// Substituted rather than formatted: this is a JavaScript program, and
	// running fmt.Sprintf over it would break the day somebody writes a
	// modulo or a percent sign into the script.
	script := consoleScript()
	_, err := e.Evaluate(ctx, script)
	if ios, ok := e.(*IOSSession); ok && err == nil {
		// Best effort: without it, an error WebKit hides stays hidden.
		_ = ios.watchErrors(ctx)
	}
	return err
}

func consoleScript() string {
	return strings.ReplaceAll(installConsoleScript, "__LIMIT__", strconv.Itoa(consoleBufferLimit))
}

// atLoad is implemented by a page that can run a script at the start of
// every document it loads, before the page's own.
type atLoad interface {
	runAtLoad(ctx context.Context, script string) error
}

// ConsoleAtLoad has the page install the capture at the start of every
// document it loads from now on, so what a page logs or throws while it
// loads, and after a navigation, is kept (CHALLENGES 427). It reports
// whether the page could; one that cannot is captured from when it is read.
func ConsoleAtLoad(ctx context.Context, p Page) bool {
	a, ok := p.(atLoad)
	return ok && a.runAtLoad(ctx, consoleScript()) == nil
}

// runAtLoad registers script with Chrome for every new document.
func (s *Session) runAtLoad(ctx context.Context, script string) error {
	if _, err := s.call(ctx, "Page.enable", nil); err != nil {
		return err
	}
	_, err := s.call(ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]interface{}{"source": script})
	return err
}

// runAtLoad sets WebKit's bootstrap script, which runs at the start of every
// document the page loads.
func (s *IOSSession) runAtLoad(ctx context.Context, script string) error {
	if err := s.enablePage(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	before := s.targetID
	s.mu.Unlock()
	if _, err := s.call(ctx, "Page.setBootstrapScript", map[string]any{"source": script}); err != nil {
		return err
	}
	s.mu.Lock()
	s.atLoadScript = script
	now := s.targetID
	var commands []command
	if now != before {
		// The page moved meanwhile, and its new target was given no script.
		commands = s.missing(&turnedOn{page: s.pageOn, console: true})
		s.pageOn = true
	}
	s.mu.Unlock()
	s.sendAll(now, commands)
	s.prepareComing()
	return nil
}

// Console returns what the page has logged since the last call, installing the
// capture first if it is not there.
//
// Reinstalling matters more than it looks: a navigation replaces the document,
// taking the buffer and the wrapped console with it. Without this, logs would
// simply stop after the first link was followed, silently.
//
// A level filter is applied **in the page**, so entries at other levels stay
// buffered for the next read. Filtering after the drain would have been two
// lines shorter and would quietly destroy them: asking for errors would throw
// away the warnings, and nothing would say so.
func Console(ctx context.Context, e evaluator, level string) ([]ConsoleEntry, error) {
	script := strings.ReplaceAll(drainConsoleScript, "__LEVEL__", level)
	raw, err := e.Evaluate(ctx, script)
	if err != nil {
		return nil, err
	}
	if raw == "null" || raw == "" {
		if err := InstallConsole(ctx, e); err != nil {
			return nil, err
		}
		// Nothing was captured before this moment, and saying so is more
		// useful than an empty list that looks like "the page logged nothing".
		return nil, nil
	}
	var entries []ConsoleEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, fmt.Errorf("could not read the page's console buffer: %w", err)
	}
	if ios, ok := e.(*IOSSession); ok {
		ios.fillHiddenErrors(entries)
	}
	return entries, nil
}
