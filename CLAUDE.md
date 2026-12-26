# CLAUDE.md

Mobile app automation for AI agents and people: native, hybrid and
cross-platform apps, and pages in a mobile browser or installed as a PWA, on
Android emulators and phones, iOS simulators and iPhones — one Go binary,
driven from a CLI, an MCP server, or five language clients. docs/APP-TYPES.md
says which app types were driven and how; a claim about one goes there too.

## Key Docs

- CONTRIBUTING.md — the rules, and why each exists. Read it before changing code
- docs/DEVELOPMENT.md — from a fresh clone to a passing `make ci`, and driving a device
- docs/ARCHITECTURE.md — every layer, and one call traced end to end
- docs/API.md and docs/FLAGS.md — every tool and argument, generated
- docs/CHALLENGES.md and docs/challenges/ — every defect and what it taught. Read before asserting platform behavior
- docs/guides/ — how to use each surface; examples/drivers/PROTOCOL.md — the driver protocol
- docs/ROADMAP.md — what is next

## Tech Stack

- Go: the `mobium` binary, no runtime dependencies
- The UiAutomator2 server (Android) and WebDriverAgent (iOS), driven directly over HTTP — no Node
- CDP (Android WebViews) and WebKit's Remote Web Inspector (iOS WebViews)
- MCP server on stdio (`mobium mcp`)
- Clients: Go, Python, JavaScript, Java, .NET — each spawns `mobium pipe`

## Design Philosophy

*Mutatis mutandis*: the existing thing with the necessary changes, never a
parallel implementation. And the device is the authority, not the reasoning
about it:

- **Measure, don't reason.** Most of the defects in docs/challenges/ were
  found only by running on a device. A test built from an assumption passes
  with the assumption
- **A zero is not a result until it has been seen to come back non-zero.**
  Give every check a positive control
- **Refuse rather than approximate**, and **report only what was checked**
- **A remedy in an error must be one that works** — it will be followed

## Rules

- Run `make ci` before committing. After adding a tool, a flag or a schema property, run `make api flags` and add it everywhere — CLI, MCP schema, all five clients (CONTRIBUTING.md, "Adding a tool, a flag or an error")
- Every error has a code: `mobiumerr.New(mobiumerr.<Code>, ...)`, never a bare `fmt.Errorf`
- The CLI implements no behavior; it calls a tool. Behavior lives in `internal/agent`
- After rebuilding, `mobium daemon stop` — a running daemon serves the old binary. Stop the daemon before shutting a device down, never after (docs/SHUTDOWN.md)
- Clients spawn `mobium pipe`, never `mobium mcp`
- A bug report has the parts docs/BUGS.md lists, a severity and a priority
- A defect gets an entry in the last file of docs/challenges/, or past its last number in a new file that docs/CHALLENGES.md links — how it was found, what it broke, how it is handled — and the counts at the top of docs/CHALLENGES.md and in docs/RELEASE-CHECKLIST.md move with it
- Claims about a device are checked on a device: a `docs/checks/` script, or a measurement you can show. A guide's commands and output are ones that actually ran
- **A real phone is somebody's.** Never print its private data — location, notifications, network names, the device's name — assert whether, not what. Read a check for device-wide changes before running it on a phone, and put back what it changes

## Writing Style

- Write short sentences.
- Use RFC 2119 keywords (MUST, SHOULD, MAY) for obligations.
- Commits MUST have an imperative subject. The body MUST carry only facts the diff cannot show: what was measured, on which device, and what was ruled out.
- Comments MUST only clarify code that needs it. Comments MUST NOT narrate. Existing long comment blocks are not license to add more.
- A defect's story belongs in its CHALLENGES entry. Code and commits SHOULD cite the entry by number rather than retell it.
