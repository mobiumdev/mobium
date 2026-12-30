<p align="center"><img src="assets/branding/mobium-banner.gif" alt="Mobium — mobile app automation for AI agents and people. Android, iOS, TV, Wear OS, Car, Meta Quest." width="100%"></p>

# Mobium

*Mutatis mutandis.*

**Mobile app automation for AI agents and people.** Android emulators, Android
phones, iOS simulators and iPhones — and TVs, Wear OS, Android Automotive,
Meta Quest's 2D app panels, and Mac apps — driven through one tool layer from
a single Go binary with no runtime dependencies.

```sh
mobium launch com.example.shop && mobium map && mobium tap @e5 && mobium map
```

Mobium drives mobile apps the way [Vibium](https://github.com/VibiumDev/vibium)
drives browsers: a `map` → `@ref` → act loop that an agent can follow without
learning a new model. It is Vibium's architecture with the browser swapped for
a device.

**What it is for:** letting a coding agent check its own work on mobile. An
agent that changed a login screen should be able to open the app, read what is
actually on screen, tap through the flow and look at the result — without a
person driving an emulator for it. People get the same commands.

- [Quick start](#quick-start)
- [How it works](#how-it-works)
- [Platforms](#platforms)
- [App types](#app-types)
- [Hybrid apps and WebViews](#hybrid-apps-and-webviews)
- [Front doors](#front-doors)
- [Drivers for other platforms](#drivers-for-other-platforms)
- [Documentation](#documentation)
- [License](#license)

## Quick start

Requirements:

- **The `mobium` binary** for macOS, Linux or Windows (built, not yet declared
  supported), amd64 or arm64: `npm install -g mobium`, `pip install mobium` in
  a virtual environment, or, needing neither, a release archive
  ([SETUP.md](docs/SETUP.md#installing-a-release))
- **Android:** platform-tools on `PATH` (or `ANDROID_HOME`, or
  `MOBIUM_ADB_PATH`), and an emulator or a phone with USB debugging on
- **iOS:** full Xcode and a booted simulator — or an iPhone on a cable, with
  an Apple ID (a free one works) added to Xcode

```sh
npm install -g mobium
mobium doctor       # checks the environment; needs no device and no daemon
```

```
$ mobium devices
emulator-5554    device     (android emulator, model: sdk_gphone64_arm64, Android 15 (API 35), navigation: gestures)

$ mobium map
@e1 Navigate up (button)
@e2 Email address (input)
@e3 password (password)
@e4 Remember me (checkbox, unchecked)
@e5 Sign In (button)
@e6 Forgot password? (link)

$ mobium type @e2 "someone@example.com"
$ mobium tap @e5
tapped @e5 at (540, 930)
```

**New here? [docs/quickstart](docs/quickstart/README.md)** walks from nothing
to a script that starts a session, launches an app, taps, screenshots and
quits — for the command line and for each client, on Android and iOS, with
the output and screenshots of it running. **Contributing?**
[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) goes from a fresh clone to a change
that passes CI.

[docs/SETUP.md](docs/SETUP.md) covers emulators, Android phones over USB and
Wi-Fi, iOS simulators and iPhones, and the setup traps whose error messages
name the wrong cause. `mobium doctor` checks the same list and names the fix.

## How it works

### Refs

`mobium map` snapshots the accessibility hierarchy, keeps the nodes a person
could act on, and gives each one the most durable locator that identifies it
uniquely — a resource-id if there is one, then an accessibility label, then
visible text, and a sibling path only as a last resort.

`mobium tap @e5` **re-snapshots and re-resolves** that locator before touching
anything. It never replays the coordinates from the map, because the screen
moves between commands and a tap at a stale point fails silently. A locator
that has become ambiguous is refused rather than guessed:

```
$ mobium tap text=Continue
error: text=Continue matches 2 elements — use a ref from app_map; in a script, text=Continue,nth=1 is the first shown, and "within" names a row
```

### One locator vocabulary

The same locator means the same thing on both platforms, compiled per
platform:

| Locator | Android | iOS |
| --- | --- | --- |
| `text=Sign In` | `text` | `value`, or the label of a control with no text of its own |
| `label=Email` | `content-desc` | accessibility label |
| `testid=submit` | `resource-id` | `accessibilityIdentifier` |
| `role=button` | `android.widget.Button` and kin | `XCUIElementTypeButton` |

Coordinates are device pixels on both platforms, so a point read off a
screenshot can be tapped directly.

### Actions wait, and refuse what they cannot do

Before acting, every action waits for its target to exist, be in view, stop
moving and be enabled, and scrolls to it if it is off screen. It refuses —
rather than taps — a target under a dialog or the keyboard, and `type` refuses
what is certainly not a text field. When the app itself has drawn a control
over the target, a tap aims at a clear part of it, waits for the cover to go,
or refuses and names the cover; anything else drawn over the point is
reported in the result. Inside a WebView the page itself is asked, with
Vibium's checks: the element is scrolled into view, and a tap waits for it to
be visible, enabled, still and not covered — the page's own hit test says
what is on top — and otherwise refuses with the check that failed. `type` there fills a field the way Vibium's
fill does: only a field that can take text, confirmed by reading it back, a
password never echoed. `wait` blocks for an element to appear,
disappear or read a certain way, so no flow needs a sleep.

A backend that cannot do something correctly says so and names the fix,
instead of approximating it. `adb shell input text` mangles quotes and
non-ASCII, so the zero-install backend declines text entry rather than typing
the wrong string.

### What it covers

| | |
| --- | --- |
| Reading | `map`, and `map --diff` for what an action changed; `text`, `find`, `screenshot`, the raw `source` with passwords hidden, WebView contexts |
| Acting | tap, double tap, type and `fill`, swipe, long press, drag and drop, two-finger zoom and rotate, a second finger while one holds; `set`/`unset` reach a checkbox's or a switch's state and confirm it; the soft keyboard |
| Waiting | `wait` for visible or hidden, text or value, enabled or disabled, checked or unchecked, focused, or a count — or, with `--not`, for it to stop being so |
| Devices | `devices` lists them; `boot` starts an emulator or a simulator and answers once it is up, `shutdown` stops one after ending its session — an agent with no shell can start a device |
| Apps | launch, terminate, install, uninstall, list, clear data, open a URL or deep link, foreground app, any app's state, backgrounding and resuming |
| Files | `upload` and `download` between this machine and where the device keeps downloads — the Download folder on Android, an app's Documents on iOS — or, with `--device-path`, a file or folder at any path: a shell path on Android, an app's private data for a debuggable build, an app's data container on iOS |
| Device state | permissions, appearance, accessibility settings for the session (reduce motion, bold text, contrast, text size and more; a simulator and Android), orientation, per-app language, hardware buttons and a TV remote's D-pad and media keys, shake and biometrics (enroll, then a matching or a stranger's face or finger) on emulators and simulators, and on a real phone to an app's gray box, screen lock, simulated calls and messages, notifications, timezone and the device's clock, battery, clipboard, geolocation and routes |
| Dialogs | `alert` reads, answers and types into a system or app dialog; `dialogs` declares answers for one that gets in an action's way |
| Diagnostics | device logs, crash reports and ANRs, screen recording, a session `trace` in Vibium's record format, for player.vibium.dev, `hit-test` — which view UIKit would really give a tap, below accessibility (iOS; before every tap with `launch --hit-test` on a simulator), `audit` — Apple's own accessibility audit of the screen (iOS), `doctor` |
| Assistive tech and media | `speech` says what the screen reader says, about one element or walking the screen; `assistant` asks Siri or Google's assistant in typed text and reports what came back; `audio` captures what the device plays and says what it held ([ACCESSIBILITY.md](docs/ACCESSIBILITY.md)) |
| Network | offline, latency, bandwidth, and on Android a proxy between the app and its servers ([PROXY.md](docs/PROXY.md)) |
| Tests and checking | `mobium test` runs JSON tests on the devices a config names; `inspect` records what you do as a test; `check` has an independent model judge a claim about a recorded session ([the verifier](docs/guides/verifier.md)) |
| Batches | `batch` runs a known sequence of calls in one, each checked before the first runs, stopping at the first failure |

[docs/API.md](docs/API.md) lists every tool and which front door reaches it,
and [docs/FLAGS.md](docs/FLAGS.md) every argument. Both are generated, and the
build fails if either is stale. Add `--json` to any command for its structured
answer.

**Where the platforms differ, the answer says which question it answered.**
Android reads a mock location back and confirms it; iOS's `simctl` has no
`get`, so there the answer is that the request was accepted. iOS reads the
clipboard; Android refuses the read, because since Android 10 only a focused
app may, and reporting "empty" would be a different and usually false claim.

## Platforms

Verified on devices, not only compiled: a Pixel 7 emulator on Android 15 and
Android 17, a Pixel 8 Pro on Android 17, an iPhone 17 Pro simulator on iOS
26.5 and an iPhone 18 Pro simulator on iOS 27.0, and an iPhone 15 Plus on iOS
26.6.2 and, since its updates, iOS 27.0.1 and 27.2.1. TVs, Wear OS, cars and Meta Quest
are below. The end-to-end flows in
[docs/checks/](docs/checks/) each drive a real device and assert on what
happened rather than on an exit code.

| | `uiautomator2` | `uiautomator` | `wda` | `macos`, `windows` |
| --- | --- | --- | --- | --- |
| platform | Android (default) | Android | iOS simulator and iPhone | apps on the Mac or PC Mobium runs on |
| installs on the device | two APKs, once | nothing | one runner, once | nothing |
| `map` on an emulator | 0.04s | 1.96s | — | — |
| type into an element | yes | no | yes | yes |
| drag, double tap | yes | no | yes | yes |
| two fingers | yes | no | yes | no |
| a screen that never stops moving | fine | cannot read it | fine | not measured |

**Android** uses the [UiAutomator2 server](https://github.com/appium/appium-uiautomator2-server)
directly over HTTP, with no Node in between. Pick `--driver uiautomator` when you cannot install anything on the
device; it reads through `uiautomator dump`, which waits for the screen to go
idle and so cannot read one that animates.

**iOS simulators** use the prebuilt
[WebDriverAgent](https://github.com/appium/WebDriverAgent) runner, installed
with `simctl`. **A real iPhone** takes the same backend: turn on Developer
Mode and Settings > Developer > Enable UI Automation, add an Apple ID to
Xcode, and the first command builds and signs WebDriverAgent for your team.
Appearance and a simulated location or route are set through Xcode 27.1's
`devicectl` and put back when the session ends. So is the clipboard, which
cannot be put back: it is the owner's. Permissions, which only `simctl` sets,
are refused on a phone with the reason. Reduce Motion,
Increase Contrast, Reduce Transparency and text size go through `devicectl`
too; the other accessibility settings go through the phone's own Settings
app.
[docs/SETUP.md](docs/SETUP.md#ios-real-device) has the steps.

**TVs** are driven with a remote: a Fire TV over `adb connect`, an Android
TV, and since 2026-10-09 an Apple TV simulator, which takes WebDriverAgent's
tvOS runner. `press` sends the D-pad, select, back and media keys, and a
D-pad press is reported by where focus went. An Apple TV has no touch screen,
so a tap there is refused, naming the remote
([docs/SETUP.md](docs/SETUP.md#an-apple-tv-simulator)).

**Wear OS** is Android, and the Android backends drive it with nothing
added: since 2026-10-13 on a Wear OS 5.1 emulator, through Wear's own
Settings — its chips, its toggles and its own dialog, which `app_alert`
answers — with swiping right as a watch's back
([docs/checks/wear-os.sh](docs/checks/wear-os.sh)). Not yet a real watch,
and not the crown: `press` has no rotary input.

**A car's screen** is Android too: since 2026-11-11 the UiAutomator2 backend
drives the Android Automotive 15 emulator — the system bars and the app
between them, the app's dialogs and the car's permission prompt, with the
keyboard left out of `map` as a phone leaves it — and acts for user 10, the
driver, as the car's apps do ([docs/checks/automotive.sh](docs/checks/automotive.sh)).
Not yet a real car, nor the instrument cluster's displays, and the
`uiautomator` driver reads only the app's window there.

**Meta Quest's 2D apps** are Android too: since 2026-10-25 the Android
backends drive the panels on the Meta Spatial Simulator, Meta's Horizon OS
emulator, where every app is a panel and every panel stays open. Not yet a
real headset, and not immersive apps, which publish no accessibility tree
([docs/HORIZON-OS.md](docs/HORIZON-OS.md)).

**Mac apps** are driven through Accessibility, from Go with no cgo, since
2026-11-27 on a SwiftUI app in a macOS 26.6.2 virtual machine
([docs/checks/desktop.sh](docs/checks/desktop.sh)): `map`, `click` (with
`--double` and `--button right`), `drag`, `hover`, typing read back, a sheet
treated as a dialog, scrolling with the wheel, the menu bar's menus, keys
and shortcuts by `press` (`press escape`, `press cmd+shift+r`), and the front
window's screenshot.
Name the Mac Mobium runs on with `--device macos`. It moves the real pointer
and keyboard, so leave the Mac alone during a run. The process that runs it
needs Accessibility and, for screenshots, Screen Recording. Not yet: Electron
apps, or any app but the check's own
([docs/SETUP.md](docs/SETUP.md#a-mac)).

**Windows apps** are driven through UI Automation, since 2026-12-16 on a WPF
app on Windows 11 on ARM, in a virtual machine (the same
[docs/checks/desktop.sh](docs/checks/desktop.sh)), with the commands a Mac
app takes: `--device windows`. Run Mobium on the signed-in user's unlocked
desktop, and leave the mouse and keyboard alone during a run. Not yet:
Electron apps, or a run on an Intel or AMD PC
([docs/SETUP.md](docs/SETUP.md#a-windows-pc)).

**Windows is not declared supported yet.** Everything that
needs no device, the named-pipe daemon transport included, passes in CI on a
Windows runner; since 2026-10-22 an Android emulator and a phone have been
driven from a Windows laptop, through the CLI, MCP and all five clients; and
on 2026-10-27 the checks a person at the machine runs passed on the
v0.1.0-rc1 prerelease, as a standard user, and the `windows/arm64` build
drove a device from Windows on ARM. Left is a full sweep of the device checks
on an emulator, which needs a machine with more than 8 GB
([docs/WINDOWS.md](docs/WINDOWS.md)).

Both device-side agents are pinned by version, verified against checksums
compiled into the binary, and refused on a mismatch.

## App types

What an app is built with decides where its elements are, so it decides what
Mobium reaches. Each type has been driven on a device:

| Type | How Mobium reaches it | Driven here |
| --- | --- | --- |
| **Native** — Android SDK, Jetpack Compose, UIKit, SwiftUI | the platform's accessibility tree | Settings, Calculator, Clock, Wikipedia, F-Droid, Aegis, Seal (Compose); on iOS also NetNewsWire, Ice Cubes (SwiftUI), Pocket Casts and Kiwix |
| **Hybrid** — a native shell around WebViews | the shell through the tree; each WebView as its own context, [below](#hybrid-apps-and-webviews) | Wikipedia's articles, MobiumApp's web screens |
| **Mobile web and PWAs** — a page in a browser, or installed to the home screen | the browser's page as a context; on iOS a tap in the page is placed from text the page and the native tree both report | Safari, Chrome, Squoosh as a PWA — on Android a PWA's taps only while Chrome reports its WebView |
| **Cross-platform, native once removed** — React Native | an ordinary native app: it renders real native views | MobiumApp, on both platforms and on real phones |
| **Cross-platform that paints** — Flutter | the semantics tree Flutter publishes for accessibility, like any app | MobiumApp's Flutter demo, on both platforms |

A browser is reachable but not managed — no tabs, no browser sessions; testing
a website is [Vibium](https://github.com/VibiumDev/vibium)'s job.
[docs/APP-TYPES.md](docs/APP-TYPES.md) has what was measured for each type,
what is checked in and what was driven only once.

## Hybrid apps and WebViews

A hybrid app's web content is not usable through the accessibility tree, so
Mobium attaches to the WebView, and switching context changes what `map` and
`tap` operate on:

```
$ mobium contexts
NATIVE_APP  (current)
WEBVIEW_com.example  — Checkout https://shop.example/cart

$ mobium context WEBVIEW_com.example
$ mobium map
@e1 Promo code (input)
@e2 Apply (button)
$ mobium tap @e2
tapped @e2 at (462, 397) in WEBVIEW_com.example
```

**Reads go over the page's debugging protocol; taps stay native.** The page is
mapped by a script, its CSS coordinates are converted to device pixels using
the WebView's on-screen frame and the page's visual viewport, and the tap is
delivered by the native driver like any other. Android WebViews speak CDP; iOS
WKWebViews speak WebKit's Remote Web Inspector, over a Unix socket on a
simulator and through usbmuxd and lockdown on a phone.

A WebView is reachable only if the app opted in —
`WebView.setWebContentsDebuggingEnabled(true)` on Android, `isInspectable` on
iOS 16.4 and later. Neither can be forced from outside. Which kinds of app
Mobium drives, and what React Native and Flutter each put in the tree, is in
[docs/APP-TYPES.md](docs/APP-TYPES.md).

## Front doors

The CLI does not implement behavior. It calls the same tools an MCP client
calls, so the surfaces cannot drift:

```mermaid
flowchart LR
    cli["CLI"] --> daemon
    clients["Python · JS · Go · Java · .NET"] --> pipe["mobium pipe"] --> daemon
    mcp["MCP client"] --> mcpcmd["mobium mcp"]
    daemon["daemon<br/>sessions, @refs"] --> agent
    mcpcmd --> agent["internal/agent<br/>every tool, written once"]
    agent --> driver["internal/mobiumdriver<br/>uiautomator2 · uiautomator ·<br/>wda · macos · windows · external"]
    agent --> webview["internal/webview<br/>CDP · Remote Web Inspector"]
    driver --> devices["emulators, phones,<br/>simulators, iPhones, Macs, PCs"]
    webview --> devices
```

`mobium inspect` serves the same tools as a page on this machine: the
screen with every element outlined, the locator for the one clicked, and
what you do recorded as a test
([docs/guides/inspector.md](docs/guides/inspector.md)).

[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) has the full picture: every
layer, the package graph, and one call traced end to end.

The daemon starts on demand, holds the `@ref` table and exits after 30 idle
minutes. `MOBIUM_SESSION=<name>` gives a run its own daemon, so two terminals
or two CI jobs on one host stay isolated — and since one daemon serves one
call at a time, runs on different devices at once should each have one; every
client takes it as a `session` option ([SETUP.md](docs/SETUP.md#parallel-runs)).

**MCP:**

```sh
claude mcp add mobium -- mobium mcp
```

[The MCP guide](docs/guides/mcp.md) has other clients' configuration, an
agent at work, and what the protocol carries; [the command-line
guide](docs/guides/cli.md) is the same for `mobium` itself.

**Agent skill:** [skills/mobile-check/SKILL.md](skills/mobile-check/SKILL.md) teaches the
loop, the locators, WebView contexts, and that a command reporting success is
not evidence the app did anything.

It comes with the binary, matching its commands:

```sh
mobium skill install          # into .claude/skills; --user for every project
```

**Language clients** — Python, JavaScript, Go, Java and .NET, each covering the
whole tool surface with no dependencies:

```python
from mobium import start

with start(platform="android", app="com.example.shop") as device:   # quits when the block ends
    sign_in = device.wait_for("text=Sign in")
    device.tap(sign_in.ref)
```

```go
import mobium "github.com/mobiumdev/mobium/clients/go"

dev, err := mobium.Start(ctx, mobium.WithPlatform("ios"), mobium.WithApp("com.example.shop"))
defer dev.Quit(ctx)
el, err := dev.WaitFor(ctx, "text=Sign in", nil)
err = dev.Tap(ctx, el.Ref)
```

`start` opens the session on the device and launches the app fresh; `quit`
ends it and puts back what it changed for the session, such as accessibility
settings and network conditions. On the command line they are `mobium session start` and
`mobium session end`.

Every client spawns `mobium pipe`, which forwards to the shared daemon: a
device-side server holds one session at a time, so a client with its own
session would invalidate the CLI's. The Go client is a separate module that
needs only the standard library; the Java and .NET clients write their own
JSON so a test harness forces no library version onto the app under test. See
[clients/java](clients/java/README.md) and [clients/dotnet](clients/dotnet/README.md).

## Drivers for other platforms

Anything Mobium does not drive itself — a Roku, a Linux desktop app, a platform nobody has written yet — is a **driver**: an executable named `mobium-driver-<name>`
on your `PATH`, in any language, speaking JSON-RPC on stdio.

```sh
mobium map --driver roku
```

A driver needs three methods to be useful — `snapshot`, `screenshot` and
`tap` — and inherits locators, `@ref`s, waiting, scrolling, the CLI, MCP and
all five clients. [examples/drivers/](examples/drivers/) has the guide and a
complete driver in dependency-free Python that produces the same map as the
built-in backend; [PROTOCOL.md](examples/drivers/PROTOCOL.md) is the
protocol.

## Documentation

| | |
| --- | --- |
| [docs/quickstart/](docs/quickstart/README.md) | using Mobium: install it and drive a device, from each client |
| [docs/guides/](docs/guides/README.md) | the command line and MCP, auto-wait, gray box, `mobium test`, network conditions, the verifier, and driving other machines' devices through a grid |
| [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) | working on Mobium: toolchains, `make ci`, device checks, pull requests |
| [docs/BUGS.md](docs/BUGS.md) | what a bug report holds, and how severity and priority are set |
| [docs/PHILOSOPHY.md](docs/PHILOSOPHY.md) | *mutatis mutandis*: where the motto comes from, and the one design rule |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | the layers, the package graph, and one call end to end |
| [docs/SETUP.md](docs/SETUP.md) | attaching an emulator, a phone or a simulator |
| [docs/SHUTDOWN.md](docs/SHUTDOWN.md) | stopping without orphaning a device session |
| [docs/API.md](docs/API.md) | every tool and what reaches it (generated) |
| [docs/FLAGS.md](docs/FLAGS.md) | every argument and the command that sets it (generated) |
| [docs/APP-TYPES.md](docs/APP-TYPES.md) | native, web, hybrid and cross-platform apps |
| [docs/GESTURES.md](docs/GESTURES.md) | every touch gesture and what each platform did |
| [docs/BACK.md](docs/BACK.md) | back on Android and iOS — the key, the edge swipe, what apps do with them — and what is missing |
| [docs/FORMFLUX.md](docs/FORMFLUX.md) | one device impersonating many screens |
| [docs/CHALLENGES.md](docs/CHALLENGES.md) | platform behaviors found while building this, and how each is handled |
| [docs/THREAT-MODEL.md](docs/THREAT-MODEL.md) | what can go wrong when an agent drives a phone, and what is done and open |
| [docs/upstream/](docs/upstream/README.md) | problems in projects Mobium depends on, written up with a patch |
| [docs/WINDOWS.md](docs/WINDOWS.md) | the state of Windows support |
| [docs/ACCESSIBILITY.md](docs/ACCESSIBILITY.md) | screen readers, speech and voice assistants: what was measured and what Mobium does with them |
| [docs/PROXY.md](docs/PROXY.md) | a proxy between the app and its servers, and driving Charles |
| [docs/HORIZON-OS.md](docs/HORIZON-OS.md) | Meta Quest's 2D apps on Horizon OS: what is driven on the simulator, and what is not yet |
| [docs/ROADMAP.md](docs/ROADMAP.md) | what is next |
| [docs/RELEASE-CHECKLIST.md](docs/RELEASE-CHECKLIST.md) | the device checks CI cannot run |
| [examples/drivers/PROTOCOL.md](examples/drivers/PROTOCOL.md) | the protocol a third-party driver speaks |
| [docs/checks/](docs/checks/) | end-to-end scripts that drive a real device |
| [examples/drivers/](examples/drivers/) | writing a driver |
| [CONTRIBUTING.md](CONTRIBUTING.md) | building, testing and the project's rules |

Several checks drive **[MobiumApp](https://github.com/mobiumdev/mobium-app)**,
a React Native app built to be driven: each screen is a control for a case
that can go wrong, and on iOS it is the only way to reach an app's WebView,
since one that has not opted into inspection (`isInspectable`) is invisible
to any debugger, and that cannot be forced from outside.

## License

Apache License 2.0 — see [LICENSE](LICENSE) and [NOTICE](NOTICE). Code
published before this change was MIT licensed, and stays MIT for anyone who
has it.

Built binaries statically link Go libraries under MIT, BSD and
Apache-2.0 licenses; they are listed, with their notices, in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). The two device-side agents
(the UiAutomator2 server, Apache-2.0, and WebDriverAgent, whose LICENSE file
is BSD-3-Clause) are not bundled: Mobium downloads them from their upstream
releases at runtime, pinned and checksummed, and installs them on the device.
