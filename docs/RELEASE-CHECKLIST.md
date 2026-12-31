# Pre-release checklist

**What CI cannot check.** Everything device-free is in `make ci`, which the
[CI workflow](../.github/workflows/ci.yml) runs on every push — formatting,
vet, both modules' tests, the four non-Go clients' own tests, and six
cross-compile targets. This file is the rest, and the rest is where most
serious defects in this project have come from: 416 of 570 were found only by
running against a real device.

Work through it before tagging a release, on three substrates: an Android
emulator, an iPhone simulator and a real iPhone — and a real Android phone for
the items that say so. Most of it is now the scripts in [checks/](checks/),
which assert what they can and print what a person should read.

**Emulator and simulator half, 2026-10-07:** every check in
[checks/](checks/) on a Pixel 7 AVD (Android 15) and an iPhone 17 Pro
simulator (iOS 26.5), side by side, about two hours. Android passed all 48
that apply to it, after the emulator stopped answering adb mid-run and was
shut down and booted again; the simulator found three defects and two
checks out of date (CHALLENGES 288–290), and fourteen checks that ran on the
other platform and failed for the wrong reason (291). `icecubes-ios.sh`
failed twice and passed once, a lead in ROADMAP. Not run: the phones and
Windows, and the manual items below.

**The iPhone half, 2026-10-07:** an iPhone 15 Plus, iOS 26.6.2. "A real
iPhone" below, all five, and then every check that runs on a phone: all
passed or refused correctly (battery, shake), except `icecubes-ios.sh`, the
lead in ROADMAP, now seen on the phone too. The phone locked mid-batch and
three checks failed for that alone, passing when run again; one of them
misread it as a finding (CHALLENGES 292). Still to run: the Pixel, Windows
and the manual items.

**The Pixel half, 2026-10-07:** a Pixel 8 Pro, Android 17: `calculator.sh`,
`external-driver.sh`, `crashes.sh` and `clients.sh` (all five clients), and
every check that runs on a phone, with the owner's settings compared before
and after — all fifteen read back as found, and no mock location left. Two
defects found and fixed (CHALLENGES 293, 294). `chrome.sh` and `pwa.sh`
stopped at Chrome's own notification promo, which Mobium refused to tap
through, rightly; answering it is the owner's. Not run on this phone:
`clock-timer.sh`, which force-stops Clock and so would cancel the owner's
alarms, and `compose-app.sh` and `third-party-app.sh`, whose apps are not on
it. Still to run: Windows and the manual items.

**Run on v0.1.0-rc3 (2026-12-05 and 06)**, on an Android 15 emulator, a
Pixel 8 Pro (Android 17), iOS 26.5 and iOS 27.0 simulators and an iPhone 15
Plus (iOS 27.2.1). It found CHALLENGES 458–474, fixed in #383 before the
release. Windows was not run: v0.1.0 ships Windows binaries without
declaring Windows supported ([WINDOWS.md](WINDOWS.md)).

**The emulator and simulator half, 2026-12-29 and 30**, on `9841b26`: an
Android 16 emulator, an Android 15 one where noted, and iPhone 17 Pro and Pro
Max simulators (iOS 26.5) on an Intel Mac. It found CHALLENGES 567, and four
checks that failed for their own reasons. Everything passed in the end except:

- **Not run, no app for them here:** `calculator.sh` and `assistant.sh` on
  Android, which need Google Calculator, `flutter.sh`, and the third-party iOS
  apps. Nor `twa.sh`, `test-ui.sh`, `test-grid.sh`, the TV, Wear OS and
  Automotive checks, or the .NET client.
- **`mobium-app.sh` needs the Android 15 emulator:** on the 16 one Google's
  "Turn on" location dialog is up whether Mobium sets a position or not.
- **`crashes.sh` on the simulator:** 9 of 10. Once the app's log lacked the line
  that it died, and the cause is not known.

**The iPhone half, 2026-12-30**, on an iPhone 15 Plus, iOS 27.2.1, with Xcode
26.5. It found CHALLENGES 568 and 569, and three checks out of date
(`kiwix-ios.sh`, `voiceover.sh`, `siri.sh`). "A real iPhone" below, all five, and
the other checks that run on a phone passed or refused correctly, except:

- **`hit-test.sh`:** Xcode 26 cannot stop an app on iOS 27 (CHALLENGES 343).
- **A lead:** `alert accept --text` left the prompt up once in 8, and said so.
- **Not run:** `siri.sh`, `pocketcasts-ios.sh`, and what needs Xcode 27.1
  (location, text size).

**The Pixel half, 2026-12-30**, on a Pixel 8 Pro, Android 17: 37 checks, no new
defect. `calculator.sh` met a tip Calculator 10 shows once, and `autowait.sh`
took a piece of confetti that had gone for one still falling; both are fixed. The
owner's settings read back as found.

- **Give each check its own session.** Run under one `MOBIUM_SESSION`, the checks
  after `gestures.sh` kept its `--driver uiautomator`, and `slider.sh` and
  `range-slider.sh` failed: that driver reads no slider's value.
- **Not run:** `clock-timer.sh`, which can cancel the owner's alarms,
  `assistant.sh`, whose requests go to the owner's account, `twa.sh`,
  `graybox-biometric.sh`, and the checks that leave tabs in the owner's Chrome.

Still to run: Windows.

**The first full run: 2026-09-25**, on a Pixel 7 AVD (API 35), an iPhone 17 Pro
simulator (iOS 26.5) and an iPhone 15 Plus (iOS 26.6.2): 29 minutes by the
clock, from booting the emulator to `clean-stop.sh` reporting clean, with the
three devices' scripts running side by side, each under its own
`MOBIUM_SESSION`. The scripts took 16 minutes on the phone, 8 on the
simulator and 6½ on the emulator; the phone's are the long pole. Everything below passed except what is listed here, and
it found four defects before they shipped (CHALLENGES 91 and 92, and two
checks that could only pass alone), and the phone below found three more:

- **A real Android phone, run the same afternoon** on a Pixel 8 Pro
  (Android 17): `calculator.sh`, `clock-timer.sh`, `external-driver.sh`,
  `crashes.sh` and `clients.sh` pass. It found two defects the emulator could
  not (CHALLENGES 93, 94) and one in the client flows.
- **Not run: Windows** — the laptop had not arrived; see that section.
- **Skipped by design on the phone:** setting a location and writing the
  clipboard, which a real iPhone refuses and the check asserts the refusal.

---

## Why there is no device job in CI

A hosted Android emulator job is possible and a hosted iOS simulator job is
easy. Neither is here, for one reason: **a device test that runs unattended
tells you it failed, not what the screen looked like.** Every defect in
[CHALLENGES.md](CHALLENGES.md) was diagnosed by reading a hierarchy or
comparing a computed point against a screenshot, which is a human activity.
The one hosted emulator job,
[`linux-quickstart.yml`](../.github/workflows/linux-quickstart.yml), is run by
hand and never on a push: it ran the quick start once on 2026-09-28, and is
parked until Linux support is decided.

That is a judgment, not a law. Revisit it when there is a suite worth running
unattended — a regression pack of screens with known-correct maps would be the
thing to build first.

**It also runs against the advice in [*Emulator vs Simulator vs Real
Device*](https://medium.com/@begunova/emulator-vs-simulator-vs-real-device-15ce1dd5babf),
which this project's author wrote.** That piece puts virtual devices squarely
in CI — roughly 90% of pre-commit validation, 70/30 virtual to real at
multi-merge, real devices nightly — on the grounds that a bug costs more the
later it is caught, so the cheap substrate belongs early.

The argument is right and the conclusion does not transfer, for a reason
specific to what is being tested here. That pipeline assumes the app under
test is the thing that might be wrong and the harness is trusted. **Here the
harness is the thing under test**, and its defects are overwhelmingly
*misreadings* of a device rather than crashes: a label attached to the wrong
node, a tap computed 186 pixels high, a rotation read in the wrong unit, a
password printed in plaintext. Each was caught by looking at a hierarchy or a
screenshot. A green unattended run would have reported all of them as passing,
because nothing threw.

So the split is the same and the line sits elsewhere: everything that can be
decided by an assertion is in `make ci` and runs on every push, and everything
that needs a person reading output is here. The day a regression pack can
assert "this screen maps to exactly these refs", most of this file moves left
and the advice applies unchanged.

[SETUP](SETUP.md) lists what each substrate
cannot do at all.

---

## Android — a booted Pixel 7 AVD

Setup is in [SETUP.md](SETUP.md), or [WINDOWS.md](WINDOWS.md) for Windows.
Start the emulator, then `mobium daemon stop` so nothing serves a stale build.

- [ ] `mobium devices` lists the emulator
- [ ] `mobium map` on the launcher returns app icons as `button`, not `link`
- [ ] `mobium launch com.android.settings && mobium tap "text=Network & internet"`
      with **no sleep between them** — the implicit wait is what makes this work
- [ ] `mobium wait "text=Network & internet"` returns a ref that `mobium tap`
      then accepts without an intervening `map`
- [ ] `mobium scroll-to "text=About emulated device"` reaches it, and reports a
      scroll count above zero
- [ ] `mobium scroll-to "text=Definitely Not Here"` stops at the end of the
      list in a few swipes, not fifteen
- [ ] `mobium grant com.android.chrome all` grants every declared permission,
      confirmed with `adb shell dumpsys package com.android.chrome | grep granted=false`
- [ ] `mobium --driver uiautomator map` works on an ordinary screen and
      refuses the About page by name (see defect 25)
- [ ] `mobium screenshot -o /tmp/x.png` writes a PNG whose coordinates agree
      with what `map` reported
- [ ] `mobium appearance dark` then `light`, each confirmed by reading it back
- [ ] `mobium apps` lists what is installed; `--system` includes the platform's
- [ ] After a `--driver uiautomator` run, `adb shell ls /data/local/tmp` has
      no mobium file in it
- [ ] `mobium uninstall com.android.settings` **fails**, naming
      DELETE_FAILED_INTERNAL_ERROR rather than reporting success

## iOS — a booted iPhone simulator

- [ ] `mobium --driver wda map` on the home screen returns icons
- [ ] Wait for something already on screen, and across a cold app launch
- [ ] `mobium scroll-to` reaches a Settings row below the fold, and tapping it
      opens that screen
- [ ] `mobium grant com.apple.Preferences photos` succeeds and says it could
      not be verified
- [ ] `mobium grant <anything> camera` is refused, naming the missing service
- [ ] Coordinates from `map` land where the screenshot says they should —
      iOS reports points, screenshots are pixels, and a 3x error is silent
- [ ] `mobium appearance dark` and a screenshot that is actually dark; `auto`
      is refused
- [ ] `mobium apps` lists WebDriverAgentRunner; uninstalling it works and the
      next command reinstalls it unaided
- [ ] `./docs/checks/ios-webview.sh` passes — WKWebViews over Remote Web
      Inspector, including that a tap in Safari's page, placed from text both
      sides report (CHALLENGES 248), opens the page its link points to. Stop the daemon first: a page's inspector target belongs to one
      debugger at a time, so a session left switched into a page blocks it
- [ ] Switch into a WebView, leave, and switch back in **on the same daemon
      session**. This is the one that breaks silently — a page's target is
      announced once per connection, so a missing `_rpc_forwardDidClose:`
      makes the second attach fail on a page that is plainly there
- [ ] `./docs/checks/frames.sh <udid>`, `shadow-dom.sh <udid>`, `web-twins.sh <udid>`, `web-secrets.sh <udid>`,
      `console-load.sh <udid>`, `safari-zoom.sh <udid>` and
      `zoomed-page.sh <udid>` pass — a WebView's frames with the console
      captured from each load (CHALLENGES 430), web components (426, 432), refs to look-alikes (511), secret fields (512), a
      page's console from its start (427), and taps on a page Safari zoomed
      into a field (429) or zoomed and panned (433). All but the first serve
      their own pages from the Mac. Run them on an emulator too:
      `shadow-dom.sh`, `web-twins.sh`, `web-secrets.sh`, `console-load.sh`, `zoomed-page.sh` and `frames.sh`
      take an Android serial
- [ ] `./docs/checks/app-list.sh <udid>` and `app-list.sh <emulator>`
      pass — an app list refuses another app's launch and a link that would
      open elsewhere, and on Android lets the store's own link through
      (CHALLENGES 434). Needs Morpho Market on both

## A real iPhone

Paired, unlocked, and with Developer Mode on — see [SETUP.md](SETUP.md). The
first command builds and signs WebDriverAgent, which takes a minute or two.

- [ ] `./docs/checks/ios-device.sh <udid>` passes — app switches timed against
      the 61-second stall (defect 71), rows with no bounds, typing read back,
      and every refusal a phone owes
- [ ] `./docs/checks/third-party-app-ios.sh <udid>` passes — Wikipedia from the
      App Store, one of two third-party apps driven on iOS; the other,
      NetNewsWire, is `netnewswire-ios.sh`, below
- [ ] `MOBIUMAPP_BUNDLE=<path>/MobiumApp.app ./docs/checks/mobium-app.sh <udid>`
      passes, WebViews included — the phone's reach them over lockdown, not the
      simulator's socket
- [ ] `./docs/checks/crashes.sh <udid>` passes with MobiumApp installed: its
      logged line is in the captured log, and its Crash Demo's report is listed,
      read in full, and its cause found in the log rather than the report
- [ ] `mobium --device <udid> current`, **without** `--driver`, names the
      wda backend rather than saying there is no such device
      (defect 88)

## End-to-end

- [ ] `./docs/checks/calculator.sh <serial>` passes on an emulator
- [ ] `./docs/checks/clock-timer.sh <serial>` passes on an emulator
- [ ] Both pass on a real device, unchanged
- [ ] `./docs/checks/external-driver.sh <serial>` passes — the third-party
      driver protocol, with the reference driver's map diffed against the
      built-in backend's on the same screen
- [ ] `./docs/checks/device-state.sh <serial>` passes — all four orientations
      read back, the hierarchy follows the rotation, a tap lands in landscape,
      and an app pinned to `ja-JP` renders in Japanese with no split characters
- [ ] `./docs/checks/third-party-app.sh <serial> wikipedia.apk` passes —
      Wikipedia, the first app driven here that nobody at Google wrote; F-Droid
      and Aegis followed, and Seal is `compose-app.sh`, below. If a labeling
      change is in this release, these are the checks that catch it
- [ ] `./docs/checks/gestures.sh` and `./docs/checks/zoom.sh` pass on the
      emulator, the simulator and the phone — each gesture asserted against
      the one it could be mistaken for, and the refusals where a platform
      cannot send one (defects 84–86)
- [ ] `./docs/checks/mobium-app.sh` passes on the emulator and the simulator
- [ ] `./docs/checks/crashes.sh` passes on the emulator and the simulator —
      device logs and crash reports, each against a crash caused on purpose

### Not in the last full run

These checks are in [checks/](checks/) but were not on this list for the
last full run (2026-09-25), and most were written after it, so that run
vouches for none of them. The list below is not complete: every check in
[checks/](checks/) belongs in a release run, and
[checks/README.md](checks/README.md) lists them all, with what each proves
and the devices it runs on.

- [ ] Third-party apps: `netnewswire-ios.sh <udid>` (NetNewsWire, iOS) and
      `compose-app.sh <serial>` (Seal, the first Jetpack Compose app)
- [ ] MobiumApp's demos: `login.sh`, `keyboard.sh`, `otp.sh`, `dialogs.sh`,
      `autowait.sh`, `obstruction.sh`, `hit-test.sh`, `wait-states.sh`,
      `map-diff.sh`, `source.sh`, `clear-data.sh`, `files.sh`, `battery.sh`,
      `biometric.sh`, `accessibility.sh` and, on Android, `screen-reader.sh`
- [ ] Inside a WebView: `web-actionability.sh`, `web-type.sh` and
      `web-storage.sh`; and `ios-webview-probe.sh <simulator-udid>`, the
      platform assumption with no Mobium code
- [ ] Back: `back.sh <android-serial | simulator-udid | iphone-udid>`
- [ ] Files at a path: `device-paths.sh <android-serial | simulator-udid |
      iphone-udid>`, with `MOBIUM_DEBUGGABLE_APP` on an emulator
- [ ] A PWA from the Play Store: `twa.sh <android-serial>`, with OYO Lite
      installed from Play
- [ ] Flutter: `flutter.sh <android-serial | simulator-udid | iphone-udid>`,
      with MobiumApp's `flutter/` demo installed
- [ ] A mobile browser and a PWA: `chrome.sh <emulator-serial | android-serial>`
      and `pwa.sh <emulator-serial | android-serial | simulator-udid>`, both
      with the network
- [ ] Device state: `orientation.sh`, `network.sh <android-serial>`, `proxy.sh <android-serial>`,
      `shake.sh`, `console-silent.sh <emulator-serial>`, and on iOS `locale-ios.sh`, `timezone-ios.sh`,
      `notifications-ios.sh` and `audit.sh`
- [ ] Recording: `record.sh`, `trace.sh` and `codegen.sh`
- [ ] Audio: `audio.sh <emulator-serial>` and `audio-sim.sh <simulator-udid>`
- [ ] Devices started and stopped: `boot.sh <avd> [simulator-udid]`
- [ ] The test runner: `test-runner.sh`, `test-ui.sh` (needs Vibium), and
      `MOBIUM_GRID=<node> test-grid.sh`

## Third-party drivers

The extension point is a published protocol, so a break here is a break in
somebody else's code that we cannot see.

- [ ] `examples/drivers/mobium-driver-adb` still imports nothing but the Python
      standard library. If a reference driver needs anything from this
      repository, the extension point is not open
- [ ] `examples/drivers/PROTOCOL.md`'s method table matches what `internal/mobiumdriver`
      actually sends, field for field
- [ ] Every capability in `mobiumdriver.KnownCapabilities` has a matching `As*`
      helper, and nothing above `internal/mobiumdriver` asserts a capability
      interface directly (`grep 's\.driver\.(mobiumdriver\.'` finds only
      `Capable`, `Keys` and `PhoneHomeScreen`, which are not capabilities)
- [ ] `mobium doctor` lists a driver placed on PATH, and says none are there
      when none are

## Clients

Each client covers the whole tool surface, and `make ci` proves that by
name. `./docs/checks/clients.sh <serial>` proves it by driving: the same flow
through each client's own API against a booted Android device — reading,
acting, waiting, scrolling, lifecycle, permissions, the device log and crash
reports, and a failure that must arrive as that client's own exception.

- [ ] Python
- [ ] JavaScript
- [ ] Go
- [ ] Java
- [ ] .NET

## The environment itself

- [ ] `mobium doctor` on a healthy machine reports no problems and exits 0
- [ ] With `PATH` stripped of adb it names the fix and exits 1
- [ ] It still runs with `MOBIUM_HOME` set to something over the socket length
      limit — that is the case the first version could not report

## Cross-cutting

- [ ] `mobium daemon stop` followed immediately by any command works (defect 28)
- [ ] One SIGTERM stops an idle daemon and removes its PID file; a stuck call
      can no longer hold it up past about 85 seconds — 10 for calls, 75 for
      sessions ([SHUTDOWN.md](SHUTDOWN.md)) (defect 89 — the case itself
      is `TestShutdownIsBoundedWhenClosingHangs`, since nothing on a device can
      be made to hang on purpose)
- [ ] Quit the emulator mid-session; the next command recovers rather than
      failing until the daemon is restarted (defect 9)
- [ ] `--json` output carries structured fields, not wrapped prose
- [ ] The MCP server answers `tools/list` and one `tools/call` over stdio

## Afterwards

- [ ] `./docs/checks/clean-stop.sh` reports clean

## Pinned agents

- [ ] The [Pinned agents](../.github/workflows/pinned-agents.yml) workflow has
      passed recently, or run `MOBIUM_NETWORK_TESTS=1 go test ./internal/device/ -run Network`
- [ ] If a pin was bumped, both checksums were regenerated from the download
      rather than edited by hand

## Windows

Not declared supported. Devices have been driven from Windows since
2026-10-22, and the at-the-machine items below were run on v0.1.0-rc1. What
is left is a full sweep of the device checks on an emulator that Windows
hosts ([WINDOWS.md](WINDOWS.md), Status). Windows becomes supported when that
passes, and only then.

- [ ] `make crosscompile` passes (CI does this)
- [ ] On Windows: `go test ./internal/daemon/ ./internal/paths/` passes (CI
      does this, five times over, in the `go-windows` job), and the CLI
      auto-starts a daemon (CI does this too, and reads its status back) that
      survives its terminal closing (still by hand: no runner has a terminal
      to close)

## Client packages

A `v*` tag builds the Python and JavaScript clients, stamped with the tag's
version, and installs each into an empty project to read the version back
(`packaging/clients.sh`). The release workflow then publishes the Python
client to PyPI and stages the JavaScript client on npm, both by trusted
publishing, so no token is stored anywhere. A staged npm version goes live
only when a maintainer approves it with 2FA. A version is
`<major>.<minor>.<patch>` and nothing more: the workflow refuses a tag with a
suffix. What is to be released is checked before the tag, from the `packages`
and `dist` artifacts of the pull request that names the version. A version number MUST
NOT be reused: neither registry takes it again, even after a deletion.

Both carry the binary. PyPI gets a wheel per platform, from the release
archives, beside the pure wheel and the sdist, which pip takes only where no
platform wheel matches. npm gets `@mobium/<os>-<cpu>` for each
platform, staged before `mobium`, which lists them as optional
dependencies: approve them first, or `npm install mobium` finds no binary.
`packaging/clients.sh` installs this machine's wheel and npm package and
runs `mobium --version` from each.

**Published** from the `v0.1.0` tag (2026-12-07): `0.1.0` on PyPI by the
workflow, and `0.1.0` on npm, staged by the workflow and approved by hand.
Each is byte for byte the tag run's package. `pip install mobium` and
`npm install mobium` took 0.1.0, and each ran its quick start on an
Android emulator with the release's macOS arm64 binary. So did the Go
client at `clients/go/v0.1.0`. The first candidates, from `v0.1.0-rc2`
(2026-12-05), went to npm by hand. npm also lists `0.0.0-stage`, a
placeholder from its processing.

Once, before the first release that publishes them:

- [ ] npm: each of the six `@mobium/<os>-<cpu>` platform packages
      published once by hand, so a trusted publisher can be set on it. The
      `mobium` organization owns the `@mobium` scope. Use the first
      tag's own build. Its npm job fails on the first platform
      package, which does not exist yet, so nothing is staged:

      gh run download <release run id> -R mobiumdev/mobium -n packages
      npm login
      for p in darwin-arm64 darwin-x64 linux-arm64 linux-x64 win32-arm64 win32-x64; do
        npm publish ./npm/mobium-$p-<version>.tgz --access public
      done

      The `./` is needed: npm reads `npm/<file>` as a GitHub repository,
      `github.com/npm/<file>`, and fails on git over SSH.

      Then set each one's trusted publisher, as for `mobium` below, and
      re-run the failed npm job. It skips the six with a notice and stages
      `mobium`. A trusted publisher that is not used within two days lapses,
      so re-run the job the same day.

- [ ] PyPI: an account with two-factor authentication, and a pending
      publisher (Account, Publishing): project `mobium`, owner `mobiumdev`,
      repository `mobium`, workflow `release.yml`, environment `pypi`. A
      pending publisher reserves nothing until it is used.
- [ ] npm: an account with two-factor authentication. A trusted publisher is
      set on a package that exists, so the first version is published by
      hand, and the workflow's npm job skips it with a notice. Publish the
      tag's own build, never a local one:

      gh run download <release run id> -R mobiumdev/mobium -n packages
      npm login
      npm publish ./npm/mobium-<version>.tgz

- [ ] npm, after that: the package's settings, Trusted Publisher, GitHub
      Actions: `mobiumdev`, `mobium`, `release.yml`, environment `npm`, with
      neither `npm publish` nor `npm dist-tag` allowed, so it can only stage.
      Then disallow tokens in its publishing access. A new trusted publisher MUST
      publish within two days or it lapses, so set it just before the next
      tag. Until it is set, the workflow's npm job fails.
- [ ] GitHub: environments `pypi` and `npm`, each deployable from tags
      matching `v*` only. `pypi` exists; `npm`:

      gh api -X PUT repos/mobiumdev/mobium/environments/npm -F 'deployment_branch_policy[protected_branches]=false' -F 'deployment_branch_policy[custom_branch_policies]=true'
      gh api -X POST repos/mobiumdev/mobium/environments/npm/deployment-branch-policies -f name='v*' -f type=tag

Each release, after the workflow's `pypi` and `npm` jobs:

- [ ] Approve the staged npm versions with 2FA, on npmjs.com or with npm 12:
      the six `@mobium/<os>-<cpu>` first, then `mobium`, which depends on
      them. `npm stage list <name>`, then `npm stage approve <stage-id>`. Check
      what was staged first: `npm stage download <stage-id>` gives the
      tarball, which MUST match the tag run's `packages` artifact

- [ ] `git tag clients/go/v<version> && git push origin clients/go/v<version>`
      on the same commit; then `go list -m github.com/mobiumdev/mobium/clients/go@v<version>`
      resolves
- [ ] `pip install mobium==<version>` in a clean venv, `npm install mobium@<version>`
      in an empty folder, and `go get github.com/mobiumdev/mobium/clients/go@v<version>`,
      each followed by its quick start in [quickstart/](quickstart/), with no
      other `mobium` on PATH. The pip and npm installs MUST bring the binary:
      `mobium --version` from the venv and `npx mobium --version` report
      `<version>`. Do this on macOS, Linux and Windows.
- [ ] `npm view mobium dist-tags`: `latest` is this version

## The MCP Registry

The release workflow attaches `mobium-<version>.mcpb` — the MCP bundle for
macOS and Linux — and `server.json`, the registry entry pointing at it,
after checking both ([packaging/mcp](../packaging/mcp/README.md)). Publishing
the entry is a person's step, under the name `dev.mobium/mobium`, which the
registry grants to whoever proves control of `mobium.dev`.

**Not yet published** (checked 2026-12-07): the registry has no
`dev.mobium/mobium`, and `mobium.dev`, on Spaceship's name servers, has no
TXT record of any kind. v0.1.0's release carries both files. Publish it
first with a final version, not a release candidate: an rc that is the only
version listed may be what the registry shows as the latest, and a
published version cannot be published again with other contents.

Once, before the first publish — these are the domain owner's, since the key
is what proves control of the domain:

- [ ] An Ed25519 key, made with OpenSSL 3 (macOS's own `openssl` cannot),
      kept out of every repository:

      mkdir -p ~/.config/mcp-registry && cd ~/.config/mcp-registry
      /opt/homebrew/opt/openssl@3/bin/openssl genpkey -algorithm Ed25519 -out mcp-registry.pem
      chmod 600 mcp-registry.pem

- [ ] Its public key, for the DNS record:

      /opt/homebrew/opt/openssl@3/bin/openssl pkey -in mcp-registry.pem -pubout -outform DER | tail -c 32 | base64

- [ ] A TXT record on the **apex** of `mobium.dev` (host `@`, not a
      selector or subdomain): `v=MCPv1; k=ed25519; p=<public key>`
- [ ] Seen from outside: `dig +short TXT mobium.dev @1.1.1.1` prints it

Each release, after the release workflow has attached the assets:

- [ ] `mcp-publisher` v1.8.1 or later, checked against the release's
      checksums before it is run:

      b=https://github.com/modelcontextprotocol/registry/releases/download/v1.8.1
      curl -fsSLO "$b/mcp-publisher_darwin_arm64.tar.gz" && curl -fsSLO "$b/registry_1.8.1_checksums.txt"
      grep ' mcp-publisher_darwin_arm64.tar.gz$' registry_1.8.1_checksums.txt | shasum -a 256 -c
      tar -xzf mcp-publisher_darwin_arm64.tar.gz mcp-publisher

- [ ] Log in, the private key read from its file so it never reaches the
      shell's history:

      ./mcp-publisher login dns --domain mobium.dev --private-key \
        "$(/opt/homebrew/opt/openssl@3/bin/openssl pkey -in ~/.config/mcp-registry/mcp-registry.pem -outform DER | tail -c 32 | xxd -p -c 64)"

- [ ] The release's own `server.json`, never one built locally, published
      from its folder:

      gh release download v<version> -R mobiumdev/mobium -p server.json
      ./mcp-publisher publish

- [ ] The entry is there:
      `curl -s "https://registry.modelcontextprotocol.io/v0/servers?search=mobium" | grep -o '"dev.mobium/mobium"[^}]*"version":"[^"]*"'`
      shows the new version. Search matches the part of a name after the
      slash, so searching for `dev.mobium` finds nothing, measured with the
      registry's own `io.modelcontextprotocol/everything`
