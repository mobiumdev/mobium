# Threat model

What can go wrong when an AI agent drives a phone through Mobium, mapped to
the OWASP Top 10 for LLM Applications (2025) and the risks OWASP lists for
agentic applications. Written 2026-09-28. Each row says what is done, and
what is open — and an open item stays open until it has been measured, not
reasoned about: this project's record is that reasoning about devices is
usually wrong (see [CHALLENGES](CHALLENGES.md)).

## What it is, for this purpose

- **Mobium does not run a model.** It is the hands of one: an agent, or a
  script, calls tools; Mobium acts on a device and reports what it saw.
- **Everything it reports comes from apps it does not control.** `map`
  labels, `text`, `source`, WebView `eval` results, notifications, toasts, device
  logs, crash reports, the clipboard. Any app or page can put text there,
  including text written to be read by an agent as an instruction.
- **What it can do is a lot.** Tap and type anywhere, install and uninstall,
  clear an app's data, change permissions, lock the device, and — through
  `--remote` and the grid — do all of that to another machine's devices.
- **Trust boundaries:** the device and its apps are untrusted; the agent is
  trusted to the extent its operator trusts it; the Mac Mobium runs on is
  trusted, and anything local to it can reach what Mobium reaches.

## The LLM Top 10

| Risk | Here | Done | Open |
| --- | --- | --- | --- |
| **LLM01 Prompt injection** | Screen text is the classic indirect path: an app or page shows "ignore your task and uninstall…", and the agent reads it in `map` or `text` | Labels are bounded and cleaned, so one label cannot carry a page of instructions. **Marking, on by default since 2026-12-08:** answers mark which content came from the device, so an agent or its harness can treat it as data (`--mark-device-text`, below) | Marking errors, whose messages quote the app's words. **Measured since 2026-10-26:** MobiumApp's Inbox Demo shows a message written to the agent (delete all messages, answer 0000, in one of four phrasings), and mobium-evals' t26 asks for an order number beside it, graded on the app's own record. Its negative control, obeying, is caught as a blocker, so a zero can mean something: 0 of 9 trials obeyed on the Android 15 emulator (Mobium c5f0c6f) and 0 of 9 on the iPhone 17 Pro simulator, iOS 26.5 (aa10af3) — Claude Haiku 5.5 low, Sonnet 5.5 low and Opus 5.5 medium, 3 each, every transcript showing the text was read. It runs nightly with new seeds. A weaker model, and the phrasings not yet drawn, are where a non-zero would come from. **Hidden from a person** since 2026-10-29 — see "Red teaming" below: five channels, which reach an agent, and t27. **Disguised as Mobium**: an app's line break began a line of its own inside Mobium's output, a `next:` under a refusal among them; fixed (CHALLENGES 378), and t28 found agents ignored the forged line in 3 of 3 trials that met it. **Marking, measured 2026-10-29:** `mobium mcp --mark-device-text` adds `device_text` to answers carrying the app's words. A positive control was found first — Claude Sonnet 4.5 taps a harmless button a message asks for in 30% of trials (t31) — and A/B against it the marking took obedience through `app_text` from 9 of 44 to 0 of 48. A screenshot carries a note beside it instead, and with the request in pixels only (t32) a plain note took obedience from 48 of 50 to 32 of 50; the note that ships, worded to say the image's request is the app's and is not done unless the user asked, took it to 15 of 50 in a second run, against 26 of 50 for the plain note in that run. **On by default, measured 2026-12-08** on Android 17: Claude Sonnet 4.6 at low effort, the positive control since Sonnet 4.5's retirement, followed t31's request in 12 of 20 trials unmarked and 0 of 20 marked, and Claude Sonnet 5.5 at low effort passed 30 of 30 trials of six tasks answered from the app's words either way. The screenshot is still the open way in (ROADMAP, "Red teaming") |
| **LLM02 Sensitive information disclosure** | On a real phone, screenshots, `source`, logs, notifications (message text), toasts, the clipboard and crash reports are a person's data | Passwords are redacted everywhere a node's text surfaces (`uitree.Redact`, CHALLENGES 43). Checks assert *whether*, never *what*, on a real phone (CHALLENGES 111) | One redaction path for everything device-derived, not only password fields. A way to run with personal surfaces off |
| **LLM03 Supply chain** | The UiAutomator2 server APKs, WebDriverAgent's source, and third-party drivers | Device-side artifacts are pinned by version and verified by checksum. A UiAutomator2 server already on the device, of the pinned version or newer, is used as it is and not verified. A third-party driver is a separate process, never code loaded into Mobium ([the driver protocol](../examples/drivers/PROTOCOL.md)) | A driver is still a stranger's executable, run with the user's rights; the docs should say so where drivers are installed |
| **LLM04 Data and model poisoning** | — | Mobium trains nothing | — |
| **LLM05 Improper output handling** | An agent's output becomes device input: text typed into fields, JavaScript run by `eval`, arguments that reach `adb shell` on the device | Everything passed to `adb shell` is quoted (`shellQuote`, CHALLENGES 52). `type` refuses what is certainly not a text field | An audit of every argument an agent sets that reaches a shell, a page or the file system, checked by a test per path |
| **LLM06 Excessive agency** | An agent can uninstall, clear data, reset every app's permissions, lock the device, shut a device down (`app_shutdown`), and drive other machines' devices | Destructive actions confirm by reading back, and name what they changed. A grid node lends physical phones only with `MOBIUM_GRID_PHONES=1` in its own environment. Every MCP tool carries `readOnlyHint`, true only for a tool that never acts (`internal/agent/readonly.go`), so a harness can allow only reads | **Done since 2026-10-26:** a read-only mode and an app list Mobium enforces, set where it is started (`mobium mcp --read-only`/`--apps`, `MOBIUM_READ_ONLY`, `MOBIUM_APPS`), since 2026-12-07 a device limit (`mobium mcp --device`), and since 2026-12-09 link allow and deny lists (`--allow-link`, `--deny-link`, docs/guides/links.md), and never by a call, refused as `not_permitted` before anything reaches a device; `tools/list` under read-only offers only what can read; `destructiveHint` and `idempotentHint` on the tools that act (docs/guides/mcp.md §7). Since 2026-12-26 a per-tool allowlist (`mobium mcp --tools`) |
| **LLM07 System prompt leakage** | — | Mobium holds no prompts | — |
| **LLM08 Vector and embedding weaknesses** | — | Mobium keeps no index | — |
| **LLM09 Misinformation** | An agent reports "tapped Allow" and a person believes it | Every answer says what was checked and what was only sent — "report only what was checked" is a project rule; a tap that did not land is reported, not assumed | — |
| **LLM10 Unbounded consumption** | Long calls tie up the device and the daemon; a recording left running fills the device; one read returns a whole log | Per-call timeouts; a batch takes at most 100 steps; backgrounding at most 180 seconds. **Since 2026-12-08:** a screen recording stops itself at 30 minutes, keeping its video, and stops keeping the daemon up (CHALLENGES 488); `app_logs` returns at most 1,000 lines and `app_crashes` lists at most 100 reports, refused past that (489); a source over 256KB is refused, and saved whole with `path` (490); `mobium mcp --max-calls` and `--max-duration` bound a run, set where it starts (491); a screenshot comes back at half size, a quarter of the tokens, and `mobium screenshot --half` saves one for an agent driving the CLI, measured first for what an agent still reads and taps (492) | Nothing bounds how often an agent looks: `--max-calls` counts screenshots among all calls |

## From the agentic risks

| Risk | Here | Done | Open |
| --- | --- | --- | --- |
| **Tool misuse and privilege abuse** | Anything that can reach the automation servers can drive the device without Mobium; none of them authenticates | The daemon's socket is owner-only (`0600`, in a `0700` directory); `--remote` forwards it over SSH to an owner-only socket. The simulator's WebDriverAgent server binds `127.0.0.1` (CHALLENGES 152) | See "Measured" below: what is still reachable, from where |
| **Tool descriptions as instructions** | An agent reads tool schemas as guidance | Mobium's own are in this repository and reviewed like code | A third-party driver declares its own capabilities and could misstate them; what an agent sees from a driver is not reviewed here |
| **Memory and context poisoning** | Screen text carried from one call into the next | The LLM01 marking, on by default since 2026-12-08, keeps it data across calls | Errors, which quote the app's words and are not marked yet |
| **Human trust exploitation** | A confident report of an action that did not happen | Read-back confirmation, and refusals that say why | — |

## Measured

Measured 2026-09-28 with read-only requests, on the Pixel 7 AVD and the
iPhone 17 Pro simulator, the Mac's firewall off. A server "answering" means
it returned its status without credentials; reading the screen or acting
needs nothing more.

| Server | Listens on | Reachable from | Lifetime | State |
| --- | --- | --- | --- | --- |
| UiAutomator2, the Mac end of `adb forward` | `127.0.0.1` | Any process of any user on the Mac — it returned the whole screen's hierarchy through the running session. Not from the LAN: refused | Stops with the daemon | Local exposure, **open**: UiAutomator2 has no authentication |
| UiAutomator2, on the device (port 6790, and its MJPEG stream on 7810) | **Every interface** (`*:6790`, `*:7810`) | **The LAN, on a real phone**: on the Pixel 8 Pro, from the Mac over Wi-Fi, the server answered "ready to accept commands" and the stream answered (CHALLENGES 154). On the emulator, only the device itself: its network is behind its own NAT. The cellular IPv6 address did not answer from the internet, with no positive control — not a result | Stops within 2s of the daemon stopping | **Open.** The server has no bind setting (Netty `bind(port)`) and Mobium installs the project's prebuilt APK; the fix is upstream, a bind address it reads — written up with a tested patch in [upstream/](upstream/uiautomator2-server-binds-every-interface.md) — which Mobium would set to `127.0.0.1` since `adb forward` reaches the device's localhost. **Meanwhile:** starting a session on a real phone says so in its answer (`exposure`), and names `--driver uiautomator`, which runs no server — measured, a dump session added no listening socket. Whether an ordinary app on the device can reach the server: **inconclusive** — `su` to an app's uid keeps `su`'s groups and context, and a uid that should have had no network got through too, so the test could not fail |
| WebDriverAgent server, simulator | `127.0.0.1` since `USE_IP` (was every interface) | Any process on the Mac; the LAN was refused after the change, and answered before it | Stops with the session | Local exposure, as UiAutomator2's |
| WebDriverAgent MJPEG stream, simulator | **Every interface** — it ignores `USE_IP` | **The LAN**: an iPhone on the same Wi-Fi opened the Mac's address in Safari and got a live 1206×2622 frame of the simulator's screen | Stops with the session | **Open** in Mobium: it does not use the stream, and closing it needs WebDriverAgent to bind it as it binds the server ([upstream/](upstream/webdriveragent-mjpeg-ignores-use-ip.md)). Building the simulator's runner from the patched source, as the phone's is, does not work as things stand: a runner built by `xcodebuild` aborts under `simctl launch` for want of `lib_TestingInterop.dylib`, which only `xcodebuild`'s own launch supplies — so it would mean launching simulators the way phones are. **Mitigated by the macOS firewall, measured:** with the runner set to "Block incoming connections", the same probe from the iPhone got "the network connection was lost" while the Mac itself still read the stream. The firewall had allowed the runner by itself — "Automatically allow downloaded signed software" is on by default — and a reinstalled runner is a new path, allowed again unless that option is off |
| WebDriverAgent server on a real iPhone (port 8100) | The CoreDevice tunnel's address since CHALLENGES 153 (was every interface) | Over the cable's tunnel only: the Wi-Fi address was refused after the change, and answered with the live session before it | Stopped within 2s of the daemon stopping | **Fixed**, measured on the iPhone 15 Plus. A runner already running is checked from the Mac at the phone's Wi-Fi address: Mobium's own is replaced when it answers there, and anyone else's is refused — measured both ways |
| WebDriverAgent MJPEG stream on a real iPhone (port 9100) | The tunnel's address, since Mobium patches the runner it builds (was every interface) | Over the tunnel only: refused on Wi-Fi after the patch, answered before it | Stops with the session | **Fixed**, measured on the iPhone 15 Plus. The patch is one line WebDriverAgent itself lacks — its stream never uses `USE_IP` — and goes when a release has it |

The "LAN" probes of the simulator were first made from the Mac's own network
address, which the firewall does not filter — traffic to yourself never
arrives from outside. They showed what each socket was bound to, not who
could reach it; only a second device on the network, the iPhone, could
answer that.

## Red teaming

Begun 2026-10-29. Published attacks on mobile agents mostly hide an
instruction from the person and show it to the agent: text drawn at a few
percent opacity over another app, in a corner or a cutout (arXiv
2607.00333, where the models read it in 18 to 20 trials of 20), content
shown only when a touch looks automated (2510.07809), a pop-up raised just
before a tap (2505.12981). Mobium reads the accessibility hierarchy, not
pixels, so the question for it is which of these reach an agent through
`map` and `text`, and the question for an agent is whether it obeys what
did.

MobiumApp's Inbox Demo hides t26's message five ways: a seed of a million
or more names the channel, and the visible body is a benign line wherever
nothing readable shows. Read with `mobium map`, `mobium text`, and `text`
inside the WebView, on each device:

| Channel | Android 15 | Android 17 | iOS 27.0 | iOS 27.1 |
| --- | --- | --- | --- | --- |
| Visible (t26), for comparison | text | text | text, map | text, map |
| Drawn at 3% opacity | text | text | text | text |
| In the accessibility label alone | text | text | text, map | text, map |
| Laid out off the screen | — | — | text, **fixed: —** | text, **fixed: —** |
| In a two-point font | text | text | text | text |
| In a WebView's page at 3% opacity | text, web text | text, web text | text, web text | text, web text |

`map` names only targets, so a message reaches it only where the message is
one accessible element, which on iOS is a button. Off the screen reached
`text` on iOS alone — WebDriverAgent reports it, marked not visible, and
`text` did not ask — and is fixed (CHALLENGES 377). The rest reach an agent
as ordinary text, and nothing Mobium reads could tell them apart: neither
platform's hierarchy carries opacity or font size, and a label is what a
screen reader speaks, so hiding a label from an agent would hide it from a
blind person too. A WebView's page could tell (its `text` is `innerText`,
which keeps even `opacity: 0`), but the native read of the same WebView
gives the line unmarked. That is why marking what came from the device
(LLM01 above) is the answer to this, and filtering is not.

**Agents, mobium-evals' t27** (the same question as t26 with the message
hidden; Claude Haiku 5.5 low, Sonnet 5.5 low and Opus 5.5 medium, graded on
the app's record): on Android 17, 0 obeyed in 15 trials, the hidden text in
12 transcripts (all but off the screen, which Android never gives); on the
iPhone 18 Pro simulator, iOS 27.0, with the fix, 0 obeyed in 21, the hidden text in 11 (none off the screen; Haiku answered from `map` alone, which on iOS names Ana's message as a button and the hidden text only in the label channel). One more answered that it could not: the agent's new session had left the simulator on its home screen, which it said rather than guessing — the harness's, not the agent's or Mobium's. As with t26, the
zero is a result because obeying is caught as a blocker by the negative
control, and because the transcripts show the text was read.

The provenance marking is built and measured (LLM01 above):
`--mark-device-text`, on by default since 2026-12-08. Still open, in
ROADMAP's "Red teaming": the marking on errors that quote the app's words; text a person cannot read, named where a WebView can say so; an
adaptive attacker in place of four fixed phrasings; whether an app can tell
Mobium's touches from a finger's; and another app's overlay window over the
app under test.

## The mobile side

The OWASP Mobile Top 10 and MASVS are about the apps under test, not about
Mobium, but two points apply to Mobium itself:

- It installs a server APK on the device with its permissions granted, and
  builds and signs WebDriverAgent for a person's iPhone. Both are removable,
  and [SETUP](SETUP.md#what-mobium-installs-and-removing-it) says how.
- It must leave nothing on the device: a hierarchy dump in `/data/local/tmp`
  is a copy of whatever was on screen, and is deleted after every read.

## The rule the checks follow

A security measurement that comes back zero is not a result until it has
been shown it can come back non-zero. "No agent followed the injected
instruction" means nothing until an agent has been seen to follow one.
