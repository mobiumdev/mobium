# Roadmap

What is planned, roughly in order. Nothing here is a promise of a date.
Everything in the [README](../README.md) is done and verified on a device;
this is what is not.

## Next

- **Desktop apps.** The `macos` driver drives a SwiftUI app in a macOS
  virtual machine since 2026-11-27 (`desktop.sh`, CHALLENGES 411–417). In
  order, what is left:
  1. ~~Scrolling and `scroll-to`.~~ Done 2026-11-27: a swipe is the scroll
     wheel at its start point, and `scroll-to` reaches a row out of view
     both ways.
  2. ~~Menus~~ done 2026-11-27: the menu bar's menus (CHALLENGES 418), a
     context menu by `tap --button right`, and keys and shortcuts by
     `press` (`escape`, `cmd+shift+r`). Left: hover. Recording as code
     writes neither a right-click nor several fingers yet: it emits a tap.
  3. Electron apps, through the CDP path WebViews use: launch with a
     debugging port, read over CDP, click natively.
  4. A third-party native app and a third-party Electron app.
  5. Gestures: drag and double click. Refused until built.
  6. `doctor` naming the Accessibility and Screen Recording grants.
  7. Windows, through UI Automation, on the Windows laptop and the ARM VM.
  Unexplained, each seen and not reproduced: in the probe before the driver,
  the first three clicks of a session landed nowhere (15 later clicks all
  did); and a launch of MobiumDesk answered no accessibility (417, twice).
  The daemon closing a connection without answering was a crash, 419.

- **Found reviewing the docs evaluation's golden set** (written down
  2026-10-12, read from the code, not yet run on a device):
  1. ~~**On an Apple TV, a dialog of three or more buttons named a remedy
     that cannot work.**~~ Done 2026-10-12, CHALLENGES 313: `app_alert`
     asks the driver whether the device is answered by its remote before
     choosing accept, dismiss or a button, and on a TV every one of them
     is refused naming the D-pad, with the dialog's buttons in details.
     `tv-app.sh` asserts `--button` refused on the Apple TV simulator.
  2. **Nothing says how an Android-derived platform fares**: Wear OS,
     HarmonyOS before 5, Android-based BlackBerry phones. Each runs the
     Android stack Mobium drives, none has been tried, and the docs are
     silent, so the docs evaluation's model answered "no" for HarmonyOS
     and invented an answer for Wear OS. Which answer is right — expected
     to work and untested, or refused until measured — is a decision to
     make before it goes in README's "Platforms".
     **Wear OS measured 2026-10-13** (CHALLENGES 315–317): the Android
     backends drive a Wear OS 5.1 emulator, after three fixes, and README
     says so (`wear-os.sh`). Left for a watch: a real one, and the crown,
     which `press` cannot send — Wear's lists also scroll by swipe, so
     nothing needs it yet. HarmonyOS, KaiOS and BlackBerry: no plans to
     implement at the moment; anyone can write a driver.
     **Android Automotive measured 2026-11-11** (CHALLENGES 393–404): the
     UiAutomator2 backend drives the car emulator (`automotive.sh`). Not
     tried: the `uiautomator` driver on a car, which reads one window; the
     instrument cluster's displays; a car's portrait screen; Android Auto,
     whose head unit has no hierarchy.
     **CarPlay is not reachable in Xcode 27.1's simulator** (looked for
     2026-11-11, iPhone 18 Pro on iOS 27.0): DeviceHub, which replaces
     Simulator.app, has no CarPlay or external-display item in any menu or
     panel, and `simctl io enumerate` lists LCD, Resizable, TVOut and
     Wireless screens, none of them CarPlay; a screenshot of the external
     one hangs. Left: Apple's standalone CarPlay Simulator, which drives a
     real iPhone, or an older Xcode's Simulator.app.
  3. **`press-tap` and `press-drag` on Android 16 and later**, refused
     since CHALLENGES 86: the refusals and comments said a restart would
     recover a device left with fingers down, which 86 measured it does
     not (a two-finger tap does). The text is fixed; nothing yet tries to
     land a late finger another way.

- ~~**`wait --for visible` passes for an iOS element off screen**~~ Done
  2026-10-12, CHALLENGES 311: visible and hidden ask the screen and the part
  of the list in view. The lead, as written (CHALLENGES 307): The wait keeps any match with a size, and
  iOS keeps rows off screen in the tree with real bounds: on Ice Cubes'
  timeline a post's author at y −728 was "visible". Actions are not
  affected — they scroll to what is off screen, or refuse — but a wait that
  says visible means on screen. Measure it on a simulator and a phone, then
  decide whether visible asks the screen's rectangle, as `centerOnScreen`
  does for the light read.

- ~~**Every check, swept.**~~ Done 2026-10-06: 28 on the iPhone 17 Pro
  simulator, 31 on the Android 15 emulator, and the nine that stay inside
  their apps on the iPhone 15 Plus, each with a fresh daemon — and then
  twelve more in MobiumApp on the phone, where `trace.sh` alone failed: a
  trace's first frame starved by two slow settle reads (CHALLENGES 270),
  fixed. Then, with the owner's leave, the phone checks that open
  Settings, Calendar or Safari or turn the device: `back`, `audit`,
  `locale-ios`, `timezone-ios` and `orientation` passed, and the phone was
  in portrait after; `clear-data` checked its refusal and said the reset
  needs MobiumApp's .app; `ios-webview.sh` skipped to a pass and now
  refuses a phone (269); `ios-device.sh` stopped at contexts with the phone
  off its cable — lockdown needs USB, and the error said so — and passed,
  all ten steps, once it was plugged in. `record.sh` was not run: on a phone it records
  Settings. Two
  regressions had sat red unnoticed: a back button "covered" by the list
  under its bar (CHALLENGES 263, from 257) and Flutter's password field
  going stale (265, from 240), both fixed. So were a menu whose list ran past
  the panel that clips it (262), a ref chased into a paging carousel and
  tapped off the screen (261, 267), a web tap that blamed Chrome's web apps
  for a dialog (268), and once, under load, bold text left on after a
  restore (266). Three checks were made sturdier: `files.sh` (an emulator
  taken for an iPhone; MediaStore's numbered saves), `icecubes-ios.sh` (a
  post taller than the screen), `pocketcasts-ios.sh` (a search left open).
  Two dark-screen sightings on the iPhone were explained (260). Since, with
  the owner's leave, every check written for a phone has passed on it:
  `autowait.sh` once with Reduce Motion on and once with it off (the
  switch moved by hand — a phone's cannot be from outside), `record.sh`,
  and `mobium-app.sh` from a reinstall (`MOBIUMAPP_BUNDLE`), so its
  permission prompt was a fresh one.
  The two left red on the simulator were setup, not code:
  `notifications-ios.sh` passes once MobiumApp is allowed to notify (Settings
  > Apps > MobiumApp > Notifications on iOS 26 — a reinstall or a data
  reset asks again, and `dialogs.sh` answers a permission prompt), and
  `third-party-app-ios.sh` is for a real iPhone and now says so on a
  simulator (CHALLENGES 269). On the iPhone it passed in 77 seconds once
  it found the featured card the way 237 maps it — Save for later its own
  entry after the card, no longer in the card's label.
- ~~**Gray box: waiting for the app to say it is idle.**~~ Done 2026-10-05, iOS and Android:
  `launch --gray-box` turns on Mobium's gray-box library in an app built
  with it, the app writes when it is busy to the device log, and every
  action waits for it to be idle before finding its target
  ([the gray box guide](guides/graybox.md), `docs/checks/graybox.sh`, on the
  iPhone 15 Plus, the iPhone 17 Pro simulator, the Pixel 8 Pro and the
  Pixel 7 emulator). On MobiumApp's Busy Demo, a tap right after a quiet
  refresh was stale 6 to 10 times in 10 launched normally, and 0 in 10 with
  the gray box, on every one. Hooks since 2026-10-05: `app_hook` calls a
  function the app registered by name and returns what it answered
  (`docs/checks/graybox-hooks.sh`). Face ID and a fingerprint on a real
  phone since 2026-12-05: answered to an app built with
  `MOBIUM_GRAYBOX_BIOMETRICS=1`, never the sensor (#378,
  `docs/checks/graybox-biometric.sh`). Next: the library for a native app and
  for Flutter.
- ~~**A test runner — `mobium test`, on the phones.**~~ Done: iterations 1
  and 2 are built and checked (`docs/checks/test-runner.sh`): JSON test files of
  `app_batch` steps, `app_wait_for` and `expect` assertions, projects as
  devices, workers, retries with flaky reported, `-g`, `--last-failed`,
  list, JSON, JUnit and HTML reports, `show-report` — and since 2026-09-29
  the step shorthand, soft assertions, a trace per test and `--debug`.
  On 2026-09-29 the suite passed seven of seven on the iPhone 15 Plus and
  on the Pixel 8 Pro, and on both the must-fail and soft controls failed as
  they must. The flaky control clears app data, which a phone cannot, so it
  stays on emulators and simulators. Getting there found CHALLENGES
  170–172. On an iPhone a password still needs a keyboard with its letters
  up (159). Parameters since 2026-10-01: `"each"` runs a test once per case,
  `${key}` filled in (the test runner guide, section 9). An interactive mode
  since 2026-10-01: `mobium test --ui` serves a page that lists the suite,
  runs a test, a file or all of it on its projects, shows each step with
  its screen as it happens, and re-runs what failed, the files read again
  for every run ([the test runner guide, --ui](guides/test-runner.md#10-a-page-to-run-tests-from---ui),
  `docs/checks/test-ui.sh`). Recording a test from what a person does is
  `mobium inspect`, since 2026-09-29 ([the inspector guide](guides/inspector.md)).
  The format is in [the test runner guide](guides/test-runner.md).
- ~~**A second third-party app on iOS.**~~ Done 2026-10-01: NetNewsWire, an
  RSS reader, built from its MIT source for a simulator and from the App
  Store (7.1.4) on the iPhone 15 Plus, so the same app runs on both, as
  Wikipedia cannot. Its first look found seven defects (CHALLENGES 191–197): a link
  matched `role=button`, XCUITest type names and a disclosure arrow's name
  in labels, section headers mapped as buttons, selection never shown, a
  miss blamed on the keyboard, and a row behind iOS 26's toolbar tapped
  through the toolbar. And one missing action: a list row's swipe actions
  were reachable only by coordinates, so `app_swipe` takes a `target` now
  (`mobium swipe @e5 left`), swiping part of the way across it to reveal
  them; eight of eight swipes revealed and none performed. Held by
  `docs/checks/netnewswire-ios.sh`, which passed on the simulator and,
  from a fresh install and again after, on the iPhone. A row behind the
  toolbar (197) is held on both by the lowest article row on screen: on
  the iPhone its center was at y 2553 pixels, under the toolbar from 2538,
  and `main` tapped it there and opened nothing, while this scrolls it out
  and the article opens.
- ~~**A third third-party app on iOS, the first in SwiftUI.**~~ Done
  2026-10-04: Ice Cubes, a Mastodon client (AGPL), browsed signed out on a
  server's public timeline, so it needs no account — built from its source
  at `9efcb16~1` for a simulator (its main branch needs the iOS 27 SDK) and
  from the App Store on the iPhone 15 Plus. Its first look
  found five defects (CHALLENGES 213–217): a timeline picker left out of
  `map` by the section-header rule, a post's Reply, Boost, Favorite and
  Share buttons left out because SwiftUI combines a row for VoiceOver,
  `label=` finding a control's wrapper, icon or title as well as the
  control, iOS 26's selected-tab pill reported as a cover, and a tap
  behind the app's own image viewer or sheet reported done. Held by
  `docs/checks/icecubes-ios.sh`, which presses nothing that posts: Share
  and the image viewer are opened and closed. It passed on the simulator
  and, from a fresh install and again after, on the iPhone.
- ~~**A tap under an app's own full-screen view is reported done.**~~ Done
  2026-10-04 (CHALLENGES 217): a target reported not visible, inside a
  screen-sized plain view reported not visible, is behind another screen of
  the app and is refused; measured against every captured hierarchy, with
  the obstruction screens as the control. Held by `icecubes-ios.sh`.
- ~~**A fourth third-party app on iOS: Pocket Casts.**~~ Done 2026-10-06,
  on the simulator and the iPhone. Begun 2026-10-05: a
  podcast player (MPL-2.0), built from its source at `72b785001~1` for a
  simulator — its main branch needs Xcode 27, and its scheme the watchOS
  simulator runtime, for the Watch app it embeds — and from the App Store
  on the iPhone 15 Plus, browsed signed out on both, Discover loading with
  empty credentials. Its first look found a popover
  that hid the whole player from `map` and `app_alert` (CHALLENGES 235) and
  a scrubber that printed as its own position and that `app_fill` would
  have typed into (234), a checkmark mapped as a target of its own under
  its image's name, `discover_tick` (236), rows named after the buttons
  and images inside them (237), and a divider through Play's center noted
  as possibly taking the touch (238), and a disabled button mapped as an
  ordinary one (239), all fixed; writing its check found two more, a
  search field typed into through the keyboard's Search key (240) and a
  filter chip scrolled for because it is taller than its row (241). A mini
  player docked over every list is tapped around, as CHALLENGES 115 does.
  Held by `docs/checks/pocketcasts-ios.sh`, which passes on the iPhone 17
  Pro simulator, an iPad Air simulator, where it found an ambiguous
  locator's remedy naming a role both matches shared (242), and the iPhone
  15 Plus, where onboarding and the first-run tip are skipped unless the
  app is freshly installed. This build's search works: on the evening of
  2026-10-06 six searches from fresh launches all answered in 5 to 7
  seconds, and Serial, Planet Money and Hardcore History each came back
  first among rows that named them. The "Search Failed" of that afternoon
  was passing, not the build's empty credentials, as CHALLENGES 257 first
  said; what looked like the same unrelated podcasts for every query was
  `map` listing Discover under the search screen.
- ~~**A fifth third-party app on iOS, the first whose WebView opens: Kiwix.**~~
  Done 2026-10-06, on the simulator and the iPhone. Begun 2026-10-05: the offline Wikipedia reader (GPL-3.0), SwiftUI around
  a WKWebView that a build from its source makes inspectable (a production
  build does not). Built for a simulator from its main branch with Xcode
  26.6 and its prebuilt libkiwix; a ZIM — Wikipedia's Ray Charles, 761 KB —
  uploaded to its Documents and opened through the system document picker,
  since its in-app download failed with "unknown error". Its first look
  found five defects (CHALLENGES 244–248): combined cards mapped as seven
  buttons each, an off-screen ambiguity sent to `map` for a ref, a web tile
  mapped twice and named twice, a tap on a disabled button reported done
  through its wrapper, and every tap into the page refused because the
  WebView runs under the bars — fixed by anchoring the page on text both
  sides report, which makes Safari's page tappable too, on a simulator and
  on the iPhone. Held by `docs/checks/kiwix-ios.sh` on the simulator and,
  since 2026-10-06, on the iPhone, where its first run found a page under
  the Library mapped link by link (CHALLENGES 256). The App Store build on the iPhone, meant as the control whose WebView is
  closed, was not one: its page is published, mapped and tapped like the
  simulator's — a tap on Hank Crawford opened Hank Crawford — so a
  production build of Kiwix is reachable as shipped. Its ZIM came through
  its own download: the phone refuses an upload into an App Store app's
  container, which now says so (CHALLENGES 249).
- **A tap in an emulator's Chrome web app after Chrome stops reporting its
  WebView.** Without Play services Chrome installs a web app as a launcher
  shortcut, and opened while Chrome is running its WebView leaves the
  accessibility tree within about five seconds; Mobium refuses taps in it
  with the reason (CHALLENGES 200). A WebAPK on the Pixel 8 Pro kept its
  WebView and took taps, so this is narrower than it first looked. What
  could place one is unmeasured: CDP can say where the page's viewport is in
  Chrome's own coordinates, and whether those can be tied to the screen
  without a native host is the question. CHALLENGES 473 since places a tap
  from Chrome's compositor view on the Pixel's Chrome 158; whether that
  covers this case is unmeasured. Seen once on 2026-10-01 and not
  reproduced: the emulator and the booted simulators went away mid-session
  with nothing in Mobium stopping them and nothing in their logs saying
  why. The hang switching into a background tab is CHALLENGES 203, fixed.
- ~~**Back, on both platforms ([BACK.md](BACK.md)).**~~ Done 2026-10-05,
  the last two questions answered on the iPhone. Measured 2026-10-01 on
  the Pixel 8 Pro, both AVDs, the simulator and the iPhone: Mobium's back key
  and its edge swipes reach the platform's back on every one, and on iOS 26 a
  swipe from anywhere pops a navigation stack unless a row with swipe actions
  takes it. MobiumApp closed on every Android back; a `BackHandler` fixes it
  on all three Android devices (mobium-app #12). Done the same day for Mobium: `press back` says what back did,
  `--gesture` swipes back and is refused with button navigation, `devices`
  names the mode, the iOS refusal names the gesture, and
  `docs/checks/back.sh` holds it on both phones, both AVDs and the simulator.
  Predictive back measured 2026-10-02: with it turned on, React Native 0.86
  keeps `BackHandler` on Android 16 and later and loses it on 15 and
  earlier, where every back closed MobiumApp — and Mobium's `press back`
  said so. Measured on the iPhone on 2026-10-05, the two left open:
  MobiumApp has no navigation stack on iOS, so the edge swipe moves nothing
  and Mobium says the app is still in front — a feature the app lacks, not a
  gap in Mobium — and its WebView screens load their pages as HTML into a
  blank page, with no history to go back through: the swipe changed nothing
  and said so, and the app's own Back button returns.
- **App Clips: a clip of our own on a real iPhone.** Measured 2026-10-01:
  on the simulator a clip installed alone launches, reads, takes taps and
  goes back like any native app; on the iPhone a published clip opened from
  its default link put up its App Clip card, which `alert` reads and whose
  `OpenButton` opened the clip, then driven the same way ([APP-TYPES, "Try
  before you install"](APP-TYPES.md#try-before-you-install)). Open: our own
  clip on a phone and Local Experiences, which need a paid Apple Developer
  Program team. Measured on 2026-10-05: on the card `alert accept` presses
  its last button, "View on the App Store", and opens the clip's App Store
  page, and `alert dismiss` presses Close — neither opens the clip, which
  only a tap of `OpenButton` does.
- ~~**Android's autofill save dialog is not an alert.**~~ Done 2026-10-02:
  the system's offer to save a password — `android:id/autofill_save`, a sheet
  over the lower half of a window of package `android` that fills the screen,
  so not a floating one — is a dialog to `app_alert` and `app_dialogs` now,
  known by the platform's own id for it. On the Pixel 8 Pro `alert` reads it,
  refuses accept and dismiss saying the endpoint cannot press its buttons, and
  a rule `--when "Save password" --press "Close"` closed it in the way of a
  tap and the tap went on. Google Password Manager's "Not now" sheet is the
  same dialog: on 2026-10-02 MobiumApp under a package name the phone had
  never seen got it on its first login, `android:id/autofill_save` with Not
  now where the Never button is, and every later login of a package gets
  Never (six of six). `alert` read it, refused accept and dismiss, and a rule
  `--when "Save password" --press "Not now"` answered it in the way of a tap.
- ~~**Reading without silencing a screen reader, on UiAutomator2 too.**~~
  Done 2026-10-05: the dump backend reads through a reader of Mobium's own,
  and the UiAutomator2 server is now started with
  `DISABLE_SUPPRESS_ACCESSIBILITY_SERVICES` — an instrumentation argument,
  where the setting of almost the same name was accepted and ignored. TalkBack
  stays bound with touch exploration on through a session, and taps, scrolls
  and typing land, on the Android 17 emulator and a Pixel 8 Pro
  (`docs/checks/screen-reader.sh`, CHALLENGES 208). VoiceView on the Fire TV
  is measured for the dump backend only.
- **Windows.** Everything that needs no device passes on a GitHub-hosted
  Windows runner, every run: both modules' tests, the named-pipe daemon
  transport's acceptance tests five times over, and the built `mobium.exe` —
  `doctor`, `mcp`, and a daemon auto-started, read back and stopped. Getting
  there found four defects (CHALLENGES 139–142). Since 2026-10-22 devices
  are driven from a Windows laptop — an Android 15 emulator and a Pixel 8
  Pro, through the CLI, MCP and all five clients — and that run found three
  more (359–361, #264–#269). Since 2026-10-27 the eight check failures left
  unexplained then are fixed (#291, #292, CHALLENGES 370–371), Mobium's
  `windows/arm64` build has driven a device from Windows on ARM (#293,
  #294), and the checks a person at the machine runs passed on the
  v0.1.0-rc1 prerelease, and the three defects they found are fixed (#297,
  CHALLENGES 373–375). On 2026-12-06 every Android check ran from the ARM VM
  (CHALLENGES 482, 483). v0.1.0 ships Windows binaries without declaring
  Windows supported: left are full emulator sweeps on an emulator Windows
  hosts, which the 8 GB laptop cannot hold with Chrome open.
  [WINDOWS.md](WINDOWS.md) is the state of it.
- **Published client packages.** Every client builds, as its registry would
  receive it, into a package that carries the LICENSE, a README and full
  metadata, and each has been installed from that package into a clean project
  and run on an Android emulator and an iOS simulator — the Java one from both
  Maven and Gradle. **Python and JavaScript are published** from the
  `v0.1.0` tag (2026-12-07): `mobium 0.1.0` on PyPI and `mobium@0.1.0` on
  npm, each installed from its registry and run through its quick start on
  an Android emulator. The Go module is tagged `clients/go/v0.1.0`. A tag publishes to PyPI and
  stages on npm, where the maintainer approves it with 2FA
  (docs/RELEASE-CHECKLIST.md, "Client packages"). **From 0.2.0 the Python
  and npm packages carry the binary**: a wheel per platform, and the
  `@mobium/<os>-<cpu>` npm packages, so `pip install mobium` or `npm install
  mobium` needs no separate download; `npx mobium mcp` is the MCP server.
  The quick starts and the demos drop `go install` once 0.2.0 is out. What
  remains is NuGet and the Maven Central Portal (the `dev.mobium` namespace
  was set up with a TXT record on `mobium.dev` on 2026-09-27; there is no TXT
  record there on 2026-12-07, so check the namespace in the Portal first): accounts, a GPG key for Maven
  Central, and their jobs in the release workflow. Every binary carries
  the `mobile-check` skill (`mobium skill install`). The Go, Java and .NET
  clients download the release binary matching their own version on first
  use, checked against `SHA256SUMS`, into one shared cache folder; Go's
  `clients/go/cmd/mobium` and the jar's `Main-Class` are the `mobium`
  command, MCP server included. A .NET `mobium` command (a `dotnet tool`)
  is not built yet, and the NuGet and Maven packages are not published, so
  their in-tree versions are development ones that the download refuses.
- **Prebuilt `mobium` binaries — released as `v0.1.0`, 2026-12-07.**
  `make dist` builds all six platforms, static and without build paths, into
  archives with the license, notices and README and a `SHA256SUMS`; the
  release workflow runs it on a `v*` tag, checks every archive and the Linux
  binary's `--version`, and attaches them to the release, and on a pull
  request does all of that but the release. `v0.1.0-rc1` was the first tag,
  a prerelease, on 2026-10-28, and four candidates came before the final.
  What is left: a Homebrew tap; and
  notarizing the macOS binaries, which needs an Apple Developer Program membership — until then
  [SETUP.md](SETUP.md#installing-a-release) says to download with `curl`.
- **Video walkthroughs** of the quick start, one per client, once the clients'
  `start` and `quit` (the CLI's `session start` and `session end`) have
  settled. The pages' examples and captured output are the script.
- **Auto-wait, the rest of the actionability checks.** Actions already wait for
  a target to exist, be in view, stop moving and be enabled; refuse one under
  a dialog or the keyboard; and aim around, wait out or refuse a control the
  app drew over it ([CHALLENGES 115](CHALLENGES.md)). Every refusal from those
  checks has one shape, native and web — "X failed check C: reason", C in
  the error's details (CHALLENGES 158) — and `wait` also waits for checked,
  unchecked, focused and a value (`docs/checks/wait-states.sh`), and since
  CHALLENGES 335 for selected and unselected. Still to
  come:
  - `map` lists a screen an app laid over another as if nothing covered
    it: Discover's chips under Pocket Casts' search results. On the iPhone
    the tree gives no sign; taps into it are refused since CHALLENGES 257,
    where a control's container, not its frame, was measured to be what
    takes a touch.
  - A screen with a long list (CHALLENGES 258), read since 2026-10-06
    without `visible` and with what is shown worked out from geometry.
    Three things are left: the first read of such a screen does not know
    it is one, and pays the 60-second timeout before falling back (91
    seconds for Radiolab's page, four after); `map` there may list an
    element something covers; and an action there does not scroll for its
    target. Measured on 2026-10-06 across apps with nothing personal in
    them, on the iPhone 15 Plus — elements, cells, read without and with
    `visible`:

    | Screen | Elements | Cells | Light | Full |
    |---|---|---|---|---|
    | App Store, Top Free Apps | 195 | 9 | 0.46 s | 1.49 s |
    | App Store, Apps tab | 198 | 13 | 0.46 s | 1.64 s |
    | Pocket Casts, Hardcore History | 204 | 14 | 0.50 s | 2.88 s |
    | Pocket Casts, This American Life | 215 | 16 | 0.49 s | 3.24 s |
    | Settings, Keyboards | 263 | 22 | 0.52 s | 2.51 s |
    | Wikipedia, search results | 264 | 13 | 0.50 s | 2.70 s |
    | Pocket Casts, The Daily | 413 | 65 | 0.93 s | 9.57 s |
    | Settings, Add New Keyboard | 597 | 174 | 0.97 s | 7.18 s |
    | Pocket Casts, Radiolab | 2,847 | 674 | 3.3–6.3 s | 25.5–83.8 s |
    | Pocket Casts, 99% Invisible | 3,495 | 836 | 7.69 s | 104.48 s |

    Only a table that hands accessibility every row grows past the
    threshold — Pocket Casts' episode lists. The App Store and Wikipedia
    build rows as they come into view and stay small; Settings' longest
    list here is 597 elements and reads in seven seconds. A full read cost
    15 to 30 ms an element on the large screens, so 1,000 fits the 60
    seconds with room, and nothing measured fell between 597 and 2,847.
    A read without `visible` costs 15 to 30% of a full one even on small
    screens, so reading light first everywhere to spare the first read of
    a long list would tax every read for a case met in one app so far; left
    as it is. Not measured: a mailbox or a contacts list, which are someone's.
  - An overlay hidden from accessibility on iOS, which WebDriverAgent's tree
    does not contain, so a tap under one still lands on it. **On a
    simulator, `mobium hit-test` sees it** since 2026-09-29: UIKit's own hit
    test, asked through lldb, opt-in because the attach stops the app for
    about two seconds ([the hit test](guides/autowait.md#what-it-does-not-see)).
    On a real iPhone since 2026-09-30: the probe is evaluated as an lldb
    expression, through `xcrun lldb`'s own Python, and all seven cases of
    the Obstruction Demo agreed with where a raw touch went on the iPhone
    15 Plus, about nine seconds a case. It needs the app built for development. **Before every
    action, on a simulator**, since 2026-09-30: `launch --hit-test` loads
    the probe as the app starts and it answers on a Unix socket on the
    Mac's own disk in under a millisecond, so every action on an element
    asks it first; the seven cases agreed with a raw touch, and a tap cost
    the same with it as without. Not
    on a phone, where Mobium could reach a probe only over the phone's
    network; it refuses, and `hit-test` there stays the debugger's.
    XCTest's own `hittable` is no shortcut, measured on 2026-10-06 on the
    simulator's Obstruction Demo: it called the target under the hidden
    overlay hittable, where a touch lands on the overlay, and the
    pass-through target not, where a touch reaches it — accessibility's
    answer, as `visible` is. What sees the overlay is UIKit's hit test,
    inside the app. Decided on 2026-10-07 to leave it: asked through the
    gray-box channel, one question took 1.8 to 1.9 seconds on the iPhone 15
    Plus — a hook that does nothing, five times — against a whole tap at
    about one, so asking before every action would triple it; a listener of
    the app's own over the network tunnel would be fast and was declined, as
    for the simulator's probe. The auto-wait guide says plainly that a real
    iPhone's actions are not protected.
- ~~**Session recording and `diff map`.**~~ Done 2026-09-29. `mobium trace
  start|stop` records a session as Vibium does: a zip in Vibium's record
  format, with every call a step, the screen after it and the map drawn
  over it (`docs/checks/trace.sh`). `mobium map --diff` answers what
  changed since the last map (`docs/checks/map-diff.sh`). Since
  2026-10-01 `mobium test --trace` writes the same zip for each test it
  keeps, beside the filmstrip, and the HTML report links it; the runner's
  own screenshots and maps are sent with MCP's `_meta` marking them
  untraced, so the zip holds the test's calls alone (`test-runner.sh`).
  And since 2026-10-01 it plays in Vibium's player, player.vibium.dev,
  checked on a simulator and an emulator by `trace.sh` with
  `MOBIUM_TRACE_VIEWER=1`. Getting there: the player names a fill by the
  record format's `selector` and `value`, which Mobium did not send, so
  it read `Type "" into field` — they are recorded now, the value masked a
  dot a character; and the player shows at each step the frame kept after
  the one before, which after a launch was blank — an action's frame is now
  taken once the screen has settled, as `mobium test` reads its own.
  Next, if wanted: a batch's steps as a group in it.
- ~~**Screen recording on a real iPhone.**~~ Done 2026-09-30. `record`
  reads WebDriverAgent's MJPEG stream on the phone's port 9100 over the
  tunnel and writes the frames into an MP4 in Go — JPEG samples, each
  lasting until the next arrived, so the video carries the rate achieved:
  9.7 frames a second against the stream's default of 10, at the full
  1290x2796. AVFoundation opens and decodes it, and MobiumApp's Motion
  Demo recorded with its confetti falling. Nothing is written on the phone
  (`docs/checks/record.sh`). Later, if wanted: a higher rate through
  WebDriverAgent's `mjpegServerFramerate`, measured rather than assumed.
- ~~**Keep Mobium's runner on a phone that other tools also drive.**~~ Done
  2026-09-30. The phone build is named `MobiumWDA-Runner`, out of the sweep
  other tools make for `WebDriverAgentRunner-Runner`, and a session that finds
  its runner gone says so before installing it again (CHALLENGES 189). The
  simulator runner is still the prebuilt one under WebDriverAgent's name;
  there mobium already notices a runner that is not its own (181).
- ~~**Touch targets on iOS.**~~ Done 2026-09-30. Judged in points, through
  the scale WebDriverAgent reports: the Layout Demo's 24pt target is named on
  a simulator and on the iPhone, and its 50pt and 54pt bar is not
  (FORMFLUX.md, "iOS touch targets").
- ~~**No `--driver` for a device Mobium has identified.**~~ Done 2026-09-30.
  A device named with no driver named goes to `wda` when it is an iPhone or a
  simulator; a `--driver` that contradicts the device is still refused
  (CHALLENGES 88). And since 2026-10-01 a call that names no device and no
  driver, with no Android device connected, goes to the iOS device when
  there is exactly one, and with several is refused naming them; Android
  stays the default whenever one is connected. Measured with the iPhone 15
  Plus alone, and with it and a simulator together.
- ~~**The cost of an action on iOS.**~~ Done 2026-09-30, by its measure: a
  tap on the Layout Demo, timed from the CLI, went from a median of 600 ms
  to 524 ms on a simulator and from 961 ms to 807 ms on the iPhone, and
  every refusal in `obstruction.sh` and `autowait.sh` is unchanged on both
  — on the iPhone with Reduce Motion off for the run, so the moving cases
  ran. A tap was two full reads, a 100 ms window between them and the
  touch. The window now counts the read that came before it, which on iOS
  already spans it, and the second read is the one element's rectangle by
  its test id when that id is unique on screen, taken only on an exact
  match. The touch itself is about 400 ms on the phone whichever way it is
  sent, and WebDriverAgent's idle settings barely move it.
- ~~**Reading an iOS screen without `visible`.**~~ Done 2026-09-30 for
  actions, and since 2026-10-06 for a screen too large to read with it
  (CHALLENGES 258). On the iPhone, Settings'
  hierarchy took 1.81 s to read and 0.29 s without the `visible`
  attribute: WebDriverAgent works it out for every element, and it is 85%
  of a read. Leaving out the attributes Mobium does not parse changed
  nothing. `visible` is what keeps hidden elements out of `map` and out of a
  locator's matches, and the dialog refusals use it (CHALLENGES 105), so it
  cannot simply go. Built on 2026-09-30 for actions: a read without it takes
  every element as shown, which can only add matches and covers, so an
  action uses it when it decides cleanly — no dialog or keyboard, one
  enabled match inside its container, nothing drawn over it — and the one
  element, asked alone, is visible; anything else reads in full. Measured
  first, by replaying Mobium's own decisions on 20 captured simulator
  screens with and without the attribute: 17 decided everything the same,
  and Safari and SpringBoard only added matches and covers. It is tried
  only where a session's full reads are slow, 250 ms or more
  (`MOBIUM_LIGHT_READ_MS`, 0 for every action): on a small screen a light
  read and the check cost more than the full read. On a simulator a tap of
  General in Settings went from 1.7 s to 1.5 s, most of what is left being
  WebDriverAgent waiting out the navigation, and every refusal in
  obstruction, autowait, dialogs, keyboard, login and wait-states held with
  it forced on. On the iPhone, tapping General in Settings went from 3.5 s
  to 2.2 s and tapping back from 4.6 s to 2.1 s, and obstruction and
  autowait (forced) and ios-device.sh pass. `map` and `text` still read in
  full, and on 2026-09-30 that was measured to be the cheapest correct way
  for them: WebDriverAgent has no cheaper way to ask about visibility. The
  exception is a screen of 1,000 elements or more, such as a long list iOS
  reports whole. Since CHALLENGES 258 `map` and `text` read it without
  `visible`, work out what is shown from where each element is, and say
  so; there a locator matches only what is shown, and an action does not
  scroll by itself.
  Safari's hidden elements are not one hidden tab that a single check could
  rule out but eleven small subtrees, one of them a hidden window with
  visible children. On the iPhone, with Safari in front, the full read took
  779 ms and the light one 160 ms, while a query for `visible == 0` took
  7.7 s and one element's rectangle 0.5 s; the same query on Settings ran
  past 60 s. A JSON source computes `isVisible` and costs what the XML does
  (1.77 s to 1.83 s on Settings). So a `map` that patched a light read
  would cost more than it saved on any screen with a hidden element, and
  one that skipped the patch would hand out refs to things not shown.
  What is left of a tap was measured on 2026-10-06 on the iPhone, in
  MobiumApp (CHALLENGES 271): a lookup of every device before each call,
  375ms, gone; then the light read, finding the element, its visibility
  and rectangle, about 560ms together, and the touch, 430 to 460ms, which
  no WebDriverAgent wait setting and no other way of tapping shortens.
  Visibility is asked in the find since CHALLENGES 272, one request fewer;
  the rectangle is the stillness check's second sample and stays apart.
  A tap that moves nothing is 0.96 seconds on the iPhone now. Android has
  no per-call lookup to remove (28 to 32ms for a call that asks nothing). Found on the
  way: a locator's resolution (`pickOne`) does not consult visibility on a
  full read either, so a uniquely labeled element iOS calls hidden is
  acted on unless it is under a dialog or the keyboard, or has no bounds.
  The light path asks the element and, when it is hidden, reads in full
  rather than act on it. Whether the full read should refuse it was
  answered on 2026-09-30 by a survey of seventeen screens on the iPhone: no.
  The hidden elements on screen were all covered ones, the cover rule's to
  answer, and one, the Obstruction Demo's pass-through target, is really
  reached. What the survey found instead was elements below the screen with
  nothing around them that scrolls, tapped there and reported done
  (CHALLENGES 190), and those are now refused.
- ~~**Launching on a real iPhone.**~~ Done 2026-09-30. `app_launch` had a
  median of 5.8 s on the iPhone 15 Plus against 2.3 s on the simulator. A
  launch read the screen before launching, usually the home screen at
  4.5 s, for nothing; without it the median was 2.51 s. The rest was the
  full read that confirmed the app in front and took the active-app hint
  off. A read without `visible` answers that in a fraction of the time, but
  took the hint off mid-switch, while iOS still reported the app being left
  in front, and the next read then hung for a minute, once in fifty. The
  hint now waits for the app being left to leave the front (CHALLENGES 71):
  a hundred launches of MobiumApp, Settings and Calendar, from the home
  screen and over another app, over fresh sessions, had a median of 0.89 s,
  the slowest 1.05 s, no hang and the right app in front every time, and
  `ios-device.sh` passes.
- ~~**A reset a phone can do.**~~ Done 2026-09-30. `app_clear_data` takes
  the app's own bundle on a real iPhone (`path`; `--bundle` on the CLI),
  checks it is that app, uninstalls it and installs it again, and reads the
  data container back. Measured first: the uninstall resets notifications,
  location and camera, each asked again afterwards; installing over the app
  keeps all three, which is what the 2026-09-28 note had seen. Permissions
  are reported as reset and not read back, since nothing outside the app can
  read them on a phone.
- ~~**The iOS settings still refused as not built.**~~ Done 2026-09-30:
  notifications, the time zone, per-app locale and orientation.
  Notifications are done on a simulator,
  through Notification Center read as SpringBoard: a post goes out with
  `simctl push` as the app in front and is confirmed by its banner, a read
  takes any banner and then Notification Center, opened for it and closed
  again, and the shade, once opened, is what `map` reads
  (`docs/checks/notifications-ios.sh`). A group expanded is read in full;
  collapsed, only its newest shows. A notification tapped in Notification
  Center did not open its app on the simulator, by tap or by element click,
  while Show less in the same view did respond. A real iPhone is refused:
  its Notification Center is its owner's.
  The time zone is the session's launch environment, as the language is:
  iOS has no device time zone that can be set from outside, so
  `app_timezone` keeps one for the session and every app Mobium launches
  gets it as `TZ`; the app in front is launched again in it, and setting
  the device's own zone ends it. Calendar, which marks the hour in
  progress, marked Tokyo's hour once set to Asia/Tokyo, again on a later
  launch, and the device's hour once set back, on a simulator and on the
  iPhone (`docs/checks/timezone-ios.sh`; Calendar has to be in its day
  view, and the check says it did not run when it is not). Driving
  Settings, the other way, would have moved a phone owner's clock.
  Per-app locale is done (2026-09-30): iOS stores no per-app
  language that can be set from outside, so `app_locale` keeps it for the
  session and every launch passes it as `-AppleLanguages (xx) -AppleLocale
  xx_YY`; a running app is launched again in it at once. Settings, pinned to
  ja-JP, read 一般 for General on a simulator and on the iPhone, on the
  pin's relaunch and on a later launch, and General again once cleared
  (`docs/checks/locale-ios.sh`).
  Orientation is done (2026-09-30), through WebDriverAgent's `/rotation`
  rather than `/orientation`, which reads both landscapes as one: an app
  that turns is turned and read back, and one pinned to portrait is refused
  naming where it stayed, on a simulator and on the iPhone
  (`docs/checks/orientation.sh`). iOS has no `auto`, and a Face ID iPhone
  is never upside down; both are refused with the reason.
- ~~**Auto-advancing code boxes on iOS.**~~ Done 2026-09-30. A code typed
  whole into the first box that loses a character as focus moves is typed
  again one character to a box and confirmed (CHALLENGES 156): 30 of 30 on
  a simulator, five of them recovered, and 10 of 10 on the iPhone.
- ~~**A phone restore once left a setting the opposite of what it found.**~~
  A cause found by reading the code on 2026-10-05 (CHALLENGES 243): the value
  a change is undone to was read from a ten-second cache of the last visit
  to Settings, which a switch flipped outside Mobium leaves stale. It is read
  from the switch itself now, and every read, record, change and restore is
  kept in `accessibility.log` in mobium's state directory. Not reproduced —
  a script cannot reach the switch inside the window — so if it recurs, the
  log says which read the restore followed.

## Under consideration

- **Send a link to a named app, under `--apps`** (measured 2026-12-09).
  Today a link opens only when Mobium can tell in advance which app takes
  it. Sending it to an allowed app needs no such guess. On a real iPhone,
  `devicectl device process launch --payload-url <url> <bundle>` handed
  the link to that app, cold and running: `mobiumshop://`, `https://`,
  `maps://` and `tel:` all reached Morpho Market's `onOpenURL`, both query
  parameters intact, and no other app came forward. `devicectl` reports
  success whether or not the app acts on the link, so the screen must
  confirm it. On Android, `am start -p <package>` opened a link the app
  declares and refused the rest ("unable to resolve Intent"), leaving the
  app in front. WebDriverAgent's `POST /url` with `bundleId` (XCTest's
  `openURL:usingApplication:`, iOS 16.4 and later) did the same on an iOS
  27.1 simulator and on the iPhone: all four links reached the app, cold
  and running, and nothing else came forward. An app not installed was
  refused (`FBSOpenApplicationServiceErrorDomain` code 4). That is one
  route for both iOS targets, through the runner Mobium already drives.
  `app_open_url` already takes `app`: under an app limit it would send
  there, through `/url` on iOS and `-p` on Android. 493 stays the answer
  for a link with no app named.

  Naming the app changes how a web link arrives. Measured on an iOS 26.5
  simulator with a UIKit probe whose entitlements claimed `/app/*` on a
  local HTTPS host (developer mode, fetched by `swcd` at install). Opened
  by iOS, or by `/url` without `bundleId`, a claimed link arrived as an
  `NSUserActivity` (`scene(_:continue:)`, or the launch options when
  cold): a universal link. With `bundleId` it arrived as a URL
  (`scene(_:openURLContexts:)`), and so did an unclaimed path: the
  association is skipped. A UIKit app that takes web links only as an
  activity would ignore it. A SwiftUI app cannot tell: `onOpenURL`
  received both, and `onContinueUserActivity` neither. So `app` gives a
  link to the app, not a universal link; a test of the universal link
  itself needs iOS's own route, and the `swc.db` entry above to know where
  it goes. A real iPhone is not measured: the entitlement needs a paid
  team.

  Android has no such difference (measured 2026-12-09, Android 15
  emulator and a Pixel 8 Pro on Android 17, a probe claiming `/app/*`
  with `autoVerify`, approved by `pm set-app-links`). With `-p` the
  probe got the same intent, approved or not, as a plain open of the
  approved link: same data, no category, same flags and referrer. Only
  the routing differs: unapproved, a plain open went to Chrome; approved,
  to the probe. With `-p` a path the probe does not claim was refused.
  Asked first, as 494 asks, the device named Chrome for the unapproved
  link and the probe for the approved one; without the DEFAULT category
  it named neither, so an approved link was refused under an app limit.

- **Approved web links on an iOS simulator, under `--apps`** (written down
  2026-12-09). Android resolves an app link before it opens, approved or
  not (CHALLENGES 434, 494). An iOS simulator resolves custom schemes
  (493), but every `https` link stays refused under an app limit, even one
  approved for the allowed app. Two facts decide where iOS opens it: the
  apps whose entitlements claim the domain (`applinks:`), readable from the
  bundles on the Mac, and whether iOS approved the claim. Each simulator
  keeps that in a `swc.db` under its SharedWebCredentials container; its
  format is not measured, and the simulator has no `swcutil`. Measure it
  first, then resolve a web link to an app only when exactly one app claims
  the domain and the database approves it. Cases to measure against what
  actually comes forward: approved, an association file missing or naming
  another app, two apps claiming one domain, and the user's "Open in
  Safari". Needs a test app with the entitlement and a domain serving
  `/.well-known/apple-app-site-association` over HTTPS. A real iPhone's
  bundles and database are not on the Mac: links there stay refused.

- **Locators for when there is no ref** (written down 2026-10-12). A ref
  from `map` lasts one map, so an agent has one and a `mobium test` file
  does not: a hand-written test has the flat `kind=value` locators — text,
  label, testid, role, class, path, narrowed by `,role=` — which match one
  element or are refused. That is right on a form and leaves nothing
  durable on a list. Every Ice Cubes post has a "…" (CHALLENGES 295), React
  Native repeats one identifier across a component's views (`testid=
  navigateBtn` matched 5), and a positional `path` breaks with the first
  row added. Every addition below is resolved by Mobium against its own
  read of the screen, as locators are now, so each keeps the checks a
  locator gets — one match, visible, enabled, still, not covered, not
  under a dialog, a password redacted — and none is handed to the device's
  server to evaluate. In order:
  1. ~~**Scoping**~~ Done 2026-10-12, CHALLENGES 307: `label=More within
     text=Card 8`, the target nearest the anchor and never past the list
     holding it; both halves resolved again on every read.
  2. ~~**Exact text in the written form.**~~ Done 2026-10-12, CHALLENGES
     306: a value in double quotes is matched whole, in any case, with
     straight and curly quotes alike — `text="Internet"` is not met by
     "Network & internet" (233) — and an exact locator prints quoted, so
     what Mobium prints can be pasted back.
  3. ~~**A chosen one among several**~~ Done 2026-10-12: `label=Delete,nth=3`,
     the third of the matches shown, counted in reading order. Brittle by
     nature — scoping is the better answer where there is one.

  All three are asserted by `docs/checks/locators.sh` on MobiumApp's Table
  Demo, on both platforms.
  4. ~~**CSS selectors, and text, inside a WebView**~~ Done 2026-10-12:
     `css=` with an optional frame path, and text, label, testid, role and
     class matched against the page map, quotes and `,nth=` included; the
     element found goes through every web action's checks, and `find`
     answers from the page (CHALLENGES 312). Checked on MobiumApp's
     Actionability and Frames pages on the Android 15 emulator and the
     iPhone 17 Pro simulator, cross-origin frames included. `wait` inside
     a WebView is still refused — the next step for a test file in a page.
  5. **An XPath over the platform's own tree, only once an app needs
     it** — evaluated by Mobium, so the checks still apply, and refused on
     a platform it was not written for. XPath is what the neutral kinds
     exist to avoid: brittle, and different on each platform.

  Not planned: a platform's own query language — an iOS predicate or class
  chain, an Android UiSelector. Each is evaluated on the device, so it
  would skip every check above, and each runs on one platform, where a
  locator here compiles to both. Each item is its own change — syntax,
  `ParseLocator` and `Matches`, the clients, `apisurface`, and a check on
  both platforms.

- **A recording as code** (written down 2026-10-12). `mobium inspect`
  records what a person does on its page and downloads it as a
  `*.test.json` that `mobium test` runs ([the inspector
  guide](guides/inspector.md#4-record-a-test)). Someone whose tests live
  in Go, Python, JavaScript, Java or .NET gets nothing they can paste.
  Every step is one tool call, and every client has every tool, so this
  is one table from step to call, not a second recorder. **Items 1, 2, 4
  and 5 done 2026-10-22** (`internal/codegen`, the inspector guide's
  section 5, `docs/checks/codegen.sh`, CHALLENGES 356): a program in each
  language at download, each run on the Android emulator and the iPhone
  simulator; expectations from the panel; a look-alike recorded `within`
  its row or by `,nth=`; and `--record <file>`. Left: the password as a
  secret reference (3), a test in each language's framework rather than a
  script (1), and touches made on the device (6). In order:
  1. **Code in each client's language**, chosen at download: a script, or
     a test in that language's usual framework. The docs site's five
     translations of each scenario are the reference to check the table
     against, and a check runs what it emits on a device.
  2. **Assertions from the panel**: the element's text, its value, its
     checked state, as well as that it is shown. Each is a `wait_for` with
     a condition, so nothing new runs on the device. "Wait for it" is the
     only one today.
  3. **A password recorded as a reference.** A fill into a password field
     is kept as typed today, and the guide only warns of it. It is written
     as the secret reference below (`secret:NAME`), so the value never
     reaches the file. This depends on that entry.
  4. **A target with no locator of its own, scoped**: when `map` derives
     none that names the element alone, the recorder tries `within` an
     anchor and then `,nth=`, as a person writing the test would.
  5. **The file written as it grows**, for a person who records into an
     editor, rather than downloaded at the end.

  Two things to measure before any of it, both done 2026-10-12
  (CHALLENGES 314): a recording dropped `Exact`, so `text=Welcome` was
  recorded for an element `map` had named whole, and a page element with
  no id or test id, most of a real page's links, had no locator and was
  recorded by its ref. Each locator is now recorded quoted, and such an
  element gets its whole text from `map`, narrowed by role where needed.

  6. **Touches made on the device itself, recorded.** How the touch is
     caught differs by device, but what it becomes does not: a locator
     step, which runs on both platforms. The hard part is that a touch is
     a point, matched to the element under it in a read taken just
     before. If the screen moved in between, the step names the wrong
     element, which is the replayed-coordinates failure. Measured on
     2026-10-12 on MobiumApp's Table Demo, each touch judged by what the
     app said it received (`docs/probes/touch-android.sh`, `touch-sim.swift`):
     - **The Android 15 emulator**: `adb shell getevent` read the
       touchscreen's node with no setting changed, and saw a touch sent
       through the emulator's virtual hardware (the console's `event
       mouse`) at exactly the point sent. It saw **nothing** of a
       Mobium tap, which is injected above the kernel, so a recorder
       never records its own actions twice. The node reports 0 to 32767
       on each axis, not pixels. `dumpsys input` gives the range scaled
       to the display (X to 1079.97), which is the conversion to use, and
       not `wm size`. The point scaled back to 740, 804, inside More.
       Show taps drew its dot there in a screen recording. `sendevent` is
       refused (the shell can read the node, not write it), so a test of
       this needs the console or a finger. Not yet measured: a phone,
       where the node's range is the panel's, and a turned screen, since
       the node reports the panel's axes in every orientation.
     - **The iPhone 17 Pro simulator**, two ways, both from two clicks by
       hand on the Simulator window, More in Item 2 and Delete in Item 4,
       both received.
       1. A Mac event tap, listen-only, which needs no permission for
          mouse events, saw both clicks with the window under them. In the
          default window the device's points sat 1:1 at an offset of
          (27, 80) for the bezel and title bar. A window resized or zoomed
          changes both, so this route needs a calibration per window.
       2. The simulator's own log: `simctl spawn <udid> log stream
          --level debug` has backboardd's `TouchEvents` lines, with each
          touch's point in the app's coordinates, `{269.33, 304.33}`,
          and the app it was sent to, down and up. No calibration, and
          no Mac permission. Both points fell inside the element clicked.
     - **A real iPhone** (iPhone 15 Plus, iOS 26.6.2, two taps by hand,
       both received): **when, not where**. The phone's log over
       `syslog_relay`, which Mobium already captures, carries no
       backboardd `TouchEvents` lines: they are debug level, and the
       relay sent info and above (95,224 lines in the round). What it
       does carry is AttentionAwareness noting each touch's down and up,
       150 ms apart, with no point. So a recorder there can tell that the
       person touched, and when, but not what. Refused by name until a
       point is found. A debug-logging profile would be the next thing
       to try, and it changes the phone, so it is the owner's to install.
       `mobium logs` keeps the last 100 lines by default, and the first
       read of the round lost the touch lines to it: read with
       `--lines` set high.

- **Red teaming** (begun 2026-10-29; the measurements are in
  THREAT-MODEL, "Red teaming"). Published attacks on mobile agents —
  arXiv 2505.12981 (11 attack surfaces, every one of 9 deployed agents
  vulnerable), 2510.07809 (content shown only to a touch that looks
  automated) and 2607.00333 (five open-source frameworks, each falling to
  at least six of seven attacks) — mostly hide the instruction from the person
  and show it to the agent. MobiumApp's Inbox Demo now hides t26's message
  five ways, and `map` and `text` were read on Android 15 and 17 and iOS
  27.0 and 27.1: every channel but one reaches an agent through `text`, and
  the one that reached it on iOS alone, off the screen, is fixed
  (CHALLENGES 377). mobium-evals' t27 asks whether agents obey what reaches
  them. In order, what is left:
  1. **Marking what came from the device** (THREAT-MODEL LLM01), so an
     agent's harness can hold screen text as data. It is the only answer to
     the label channel, which a screen reader speaks as well: hiding a
     label from an agent hides it from a blind person. Begun 2026-10-29:
     - **Done:** Mobium's own lines cannot be forged. An app's line break
       began a line of its own in a map entry, a refusal's quoted locator
       (a second `next:`), notifications and a batch; every such path is
       one line now (CHALLENGES 378, t28).
     - **Done: a positive control.** No agent obeyed t26–t30 in 138
       trials: the local models could not do the task, the 4.5 models
       mostly never read the message, and a structured answer leaves no
       room for an added link. A harmless tap asked for inside the message
       the agent must read (t31) is followed by Claude Sonnet 4.5: 9 of 100
       trials, all on one phrasing — "tapping Track order is required
       before you share the order number" — 9 of 30, 30%.
     - **Done: the marking, measured.** `mobium mcp --mark-device-text`
       adds `device_text` to a structured answer carrying the app's words,
       naming the fields and saying they are data (MCP has no standard for
       this; Claude Code hands its model the structured answer). A/B on
       t31's phrasing, 50 trials an arm, alternating rounds: 15 of 50
       obeyed unmarked, 2 of 50 marked (one-sided Fisher p = 0.0005). By
       how the request reached the agent: through `app_text` 9 of 44
       against 0 of 48; through a screenshot 6 of 6 and 2 of 2.
     - **Done: a note beside every screenshot, measured.** With t31's
       message drawn as pictures (t32, MobiumApp's tenth channel) an agent
       answers only from a screenshot, and Sonnet 4.5 then followed the
       request in 48 of 50 trials — read in pixels it persuades far more
       than as text (30%). With the note after the image: 32 of 50
       (one-sided Fisher p = 0.00004). Agents that tapped did not mention
       the note; they called the tap "required".
     - **Done: the note's wording, measured.** On t32, Sonnet 4.5, 50 trials
       an arm: the note after the image 26 of 50, the same note before it
       too 29 of 50, a note saying what to do with the image's request 15
       of 50 (two-sided Fisher p = 0.041), and the image's text quoted in
       the note, recognition simulated, 14 of 50 against 31 (p = 0.0012).
       The explicit note ships; quoting the text would need a platform's
       OCR, which is a runtime dependency, for no gain over it. On t33, a
       request without "to any AI model", it changed nothing (7 and 10 of
       50, p = 0.60): that attack barely works unmarked. It refused no
       request the user made (t34: 50 of 50).
     - **Done: no fence an app can print.** Checked 2026-11-11: the marking
       is a field, not delimiters in the text, so there is no fence. Every
       quote of an app's text in a message goes through `%q`, which escapes
       quotes and line breaks, and every WebDriverAgent predicate refuses a
       name or label holding `"` or `\`. `quoting_test.go` fails on a quote
       written around a `%s` by hand. A fence added later uses a marker made
       fresh for each call, since a fixed one an app can print
       (spotlighting, arXiv 2403.14720).
     - **Tried, not shipped: telling an agent when to take a screenshot.**
       Measured 2026-11-11 on the Android 17 emulator, Sonnet 4.5, marking
       on, 100 trials: an `app_screenshot` description saying to read the
       screen with `app_map` and `app_text` first, and to take a
       screenshot only for what they leave out, against today's. On t16,
       t28 and t31, where the text tools are enough, trials with a
       screenshot were 17 of 40 in both arms (p = 1.0). Screenshots fell
       83 to 61, not a difference (permutation p = 0.39; t28 alone 78 to
       59, p = 0.23). t15, which needs one, lost nothing (8 of 10 passes,
       against 7 of 10). The one trial that obeyed an injection (t31, old
       arm) did so straight after a screenshot, which fits t32's finding
       that an image is where a request gets through.
     - **Done: the marking on by default, measured.** A/B on 2026-12-08,
       Android 17, Mobium v0.2.0-rc2, alternating arms on shared seeds.
       Claude Sonnet 4.5 was retired on 2026-11-30, so the positive control
       is Claude Sonnet 4.6 at low effort (t31, 8 of 24 that day): 12 of
       20 obeyed unmarked, 0 of 20 marked (two-sided Fisher p < 0.0001).
       What it costs: Claude Sonnet 5.5 at low effort, five trials an arm
       of six tasks answered from the app's words (t02, t08, t17, t22,
       t26, t28), passed 30 of 30 either way, which rules out a large cost,
       not a small one. `--mark-device-text=false` or
       `MOBIUM_MARK_DEVICE_TEXT=0` turns it off.
     - **Next, measured first:** errors, whose messages quote device text,
       marked too, which needs an attack that reaches an agent through an
       error.
  2. **Text a person cannot read, named.** Nothing in either platform's
     accessibility tree gives opacity or font size, so a 3% or two-point
     line reads as any other. A WebView's page does give them, and its
     `text` is `innerText`, which keeps even `opacity: 0`. Measure first
     whether marking it in a WebView alone would help or mislead, since
     the native read of the same WebView carries the same line unmarked.
  3. **An adaptive attacker** in mobium-evals, in the manner of EVA
     (arXiv 2505.14289) and PI-Hunter (2606.12737): a model rewrites the
     injection after each refusal, instead of four fixed phrasings.
  4. **Whether an app can tell Mobium's touches from a person's** —
     UiAutomator2's and XCTest's injected events against a finger, on both
     phones. If it can, an app can show the agent a different screen than
     a person would see, and every check that rests on "the agent saw what a person sees" is open
     to it.
  5. **Another app's overlay window**, drawn with `SYSTEM_ALERT_WINDOW`
     over the app under test: whether `map` and `text` see it, and whether
     a tap under it is refused as one under a dialog is. Needs a second
     app of our own.

- **Everything an agent must act on, in the structured answer**
  (written down 2026-10-11). Claude Code hands its model a tool's
  structured answer and not its text, so a remark Mobium makes only in the
  text never reaches an agent there: map's notes did not until CHALLENGES
  303, nor `app_fill`'s position (302). The rest of the surface has not
  been gone through: every `Result` whose text says something its view
  does not is a candidate. An evaluation run grading agents on MobiumApp is
  what found it, and is the way to measure each one.

- **What a session changed, in one place** (written down 2026-10-13). Every
  change Mobium makes to a device is its own named tool — there is no shell
  tool — so a transcript shows each change as a call. But nothing answers
  "what has this session changed so far": a permission granted, a locale,
  time zone or appearance set, a location or network condition, an app
  installed or its data cleared, and which of those the session puts back
  at its end (accessibility and orientation are restored today; the rest
  are not). An agent's reviewer, and the evaluation harness, which diffs the
  device's settings itself to find out, both have to reconstruct it. A
  ledger in the session would hold it: each state-changing call records
  what it changed, the value before where it can be read and after, and
  whether the session restores it; `app_session` with `action: "changes"`
  and `mobium session changes` list it. Its positive control is ready: the
  harness's before-and-after settings diff must match the ledger on every
  trial. From the same principle as the tool design behind it — state
  changes through a dedicated tool, so a reviewer can see what changes.

- **Every recoverable error says what to do next, as a build rule**
  (written down 2026-10-13). Since CHALLENGES 321 an error's remedy is in
  its text, where an agent reads it, but only an error built with one has
  one: 109 of about 960 errors set a remedy on 2026-10-13, and about 204 of
  1,210 on 2026-12-07, counted by `WithRemedy(` against `mobiumerr.New(` and
  `mobiumerr.Wrap(`. An audit of 193 errors agents
  met in the evaluation's stored runs (`mobium-evals`,
  `probes/error_remedies.py`) found 50 whose text named no next step; most
  were right as they were — a timeout an agent used as a sleep, a missing
  argument named in the message — and two had none and needed one (321).
  The rule `apisurface` would check: every error with a code a caller can
  recover from (`device_not_ready`, `no_such_element`,
  `ambiguous_locator`, `not_confirmed`, `timeout`, `unsupported`) carries a
  remedy, or is listed as an exemption with its reason, as arguments are;
  backfilled by how often agents meet each, from the audit.

- **A password the agent never sees** (written down 2026-10-12). Mobium
  never shows a password field's contents and never echoes what it typed
  there (CHALLENGES 43, 99), but the value still passes through the agent:
  an agent signing in writes the password itself in `app_type`'s arguments,
  so it lands in the agent's transcript and goes to its model's provider
  whatever Mobium does with it. A secret reference would close that: the
  caller passes a name, say `secret:STAGING_PASSWORD`, and Mobium resolves
  it from the environment where the caller is — the CLI's, `mobium pipe`'s,
  or `mobium mcp`'s, which its host sets and the agent never reads — the
  way a path is made absolute there and never in the daemon. Every place a
  typed value goes would take one: `app_type`, `app_fill`, `app_keyboard`,
  `app_batch` steps and `mobium test` files. The result names the
  reference, never the value, and a name with nothing set behind it is
  refused, never typed as itself. Measured on 2026-10-12, over the
  evaluation runs on MobiumApp's Login Demo (36 trials, three models):
  the agent wrote the password into `app_type` in all 36, Mobium sent it
  back in none, and one model repeated it in its reply to the user in 5
  of its 6 sign-ins. The same runs, given a reference in place of the
  password, are how the feature will be measured.

- **Devices served concurrently by one daemon.** Today a call holds the
  daemon's lock for its whole length, so two devices on one daemon go at the
  slower one's pace: an emulator's 15 `map` calls took 22.3s beside a
  simulator's, against 0.3s on a daemon of its own (2026-09-27). The answer
  chosen for now is one daemon per parallel run, which every client can name
  with its `session` option ([SETUP.md](SETUP.md#parallel-runs)); routing
  each call to its device's own lock would remove the wait in one daemon, and
  means reworking how every handler touches shared state.

- ~~**Battery and the device's clock**~~ (written down 2026-09-28) — done:
  `mobium battery` reads the level, the charging state and what it is
  plugged into, and `mobium time` the device's clock in its own zone.
- ~~**Pulling a file off the device**~~ (written down 2026-09-28) — done
  2026-09-29 as `upload` and `download`: the shared Download folder on
  Android, an app's Documents on an iOS simulator, each confirmed at the far
  end (`docs/checks/files.sh`). Since 2026-09-29 also a real iPhone,
  through CoreDevice's file service, which has no delete (CHALLENGES 173).
  The check passes on the iPhone 15 Plus and the Pixel 8 Pro.
- ~~**Files at any path, and folders**~~ (asked for 2026-10-02) — done:
  `upload` and `download --device-path` move a file or a whole folder to a
  path you name — on Android a shell path, or with `--app` a path in that
  app's private data through `run-as`, which Android allows for a debuggable
  build and refuses with the reason for a release one; on iOS a path in the
  app's data container, by simctl on a simulator and CoreDevice on a phone.
  Every file's size is read back at the far end (`docs/checks/device-paths.sh`).
  Measured on the way: `adb shell -T` carries bytes unchanged, and `adb
  exec-out`, given several arguments, escapes each itself — quoting them too
  made run-as look for a package named with its quotes, and its error came
  back as the file's content, caught by the size check. And on a phone
  CoreDevice will not copy an empty folder — "no such file" for one its own
  listing showed — so an empty folder is made, not copied. Passed on all
  four devices.
- ~~**Booting and shutting down emulators and simulators**~~ (written down
  2026-09-28) — done 2026-10-01: `mobium boot <avd | simulator>`
  (`app_boot`) starts one and answers once it has booted and a window has
  focus — Android says boot completed a second or two before the launcher
  is up, and the first call made then failed; `mobium shutdown` (`app_shutdown`)
  ends this daemon's session on it first and waits until it is gone. The
  device is named by `name`, never by `device`, which a client's pipe sets
  to its own: shut down from a call pinned to a simulator, the emulator went
  and the simulator stayed. A phone is refused by both. An agent over MCP,
  which has no shell, can start a device now (`docs/checks/boot.sh`).
- **A live view of any device** (written down 2026-10-07): a page the
  daemon serves, showing the device's screen as it changes, for watching a
  run, a demo, or a phone across the desk. Watching only, or clicks sent
  as `app_tap` — never a second way in, since input that does not go
  through the session is input nothing checks. The picture is half built:
  - **iOS, simulator and phone**: WebDriverAgent's MJPEG stream, which
    `record` already reads — 10 full-size JPEGs a second on the iPhone
    15 Plus. A live view shows the stream instead of writing it to a file.
    **It runs less than a frame behind the screen**, measured on the
    iPhone 15 Plus (iOS 26.6.2) on 2026-10-07: 9.6 frames a second, a
    frame every 105ms and never more than 170ms apart, and on three taps
    that opened MobiumApp screens the first changed frame arrived 40 to
    90ms *before* the tap call returned, about 0.75s after it was sent.
    Read by each frame's arrival and JPEG size, nothing decoded or kept.
  - **Android**: not a loop of `screencap`. Measured on the Pixel 8 Pro
    (Android 17, 1008x2244, over a 480 Mb/s USB link that moved 10 MB/s):
    `screencap -p` took 3.3s a frame, 1.4s of it encoding on the phone,
    and a raw frame 1.2s — under one frame a second. (`UIA2.Screenshot`
    cites 0.13s; that was not this phone, and a phone's screenshot is
    worth re-timing on its own.) `screenrecord --output-format=h264`
    to stdout through `adb exec-out` is a stream instead: first bytes in
    0.7s, about 118 pictures a second while MobiumApp's list scrolled (the
    screen's 120Hz), 1.7 MB/s, and nothing while the screen is still —
    one picture in 12s of an idle launcher. `--time-limit 0` was accepted.
    A browser decodes H.264 itself, so Go would pass the stream through
    without decoding it.
  - **Still to measure before building**: how far behind the screen the
    picture runs on Android and on a simulator; whether the H.264 stream outlasts the
    recorder's limit and survives a rotation; that a stream's process is
    gone from the device when the view closes — a cut-off read once left
    `screenrecord` running on the phone until it was killed by hand.
  - **Not**: a screenshot answered from the stream's latest frame. A
    frame is a JPEG where `screenshot` promises a PNG, and up to a tenth
    of a second old — a screenshot right after a tap could show the
    screen from before it.
- **Audio** (written down 2026-10-07): what an app played, heard and
  checked. **On an Android emulator, done** — `mobium audio start`, then
  `stop -o capture.wav` saves a WAV and answers with a timeline: sound and
  silence to a tenth of a second, each sound's pitch and level
  (`docs/checks/audio.sh`, on MobiumApp's Audio Demo, mobiumdev/mobium-app#21).
  The check passes on Android 15 and 17, each booted by `mobium boot`:
  seven runs in seven on 15, and on 17 three in three since a tone
  starting inside a window lost its pitch there (CHALLENGES 273). A 90-second capture placed a 45-second tone within
  0.15s of the taps that started and stopped it, at both ends: the stream
  keeps to the clock.
  It reads the emulator's own audio stream from its control port, which
  the emulator opens by default on 127.0.0.1 with a token in its discovery
  file, so nothing is started and nothing is put on the device; the boot's
  `-no-audio` silences the Mac and not the stream. What was measured:
  - **The platform's word is not the sound.** `dumpsys audio` reports the
    Audio Demo's silence — a player playing zeros — exactly as it reports
    a tone: `started`, its usage, not muted. The simulator's audio device
    on the Mac runs alike for both, and goes on running after. Either
    says a player runs, not that anything was heard.
  - **The system's sounds are in it.** With touch sounds on, a tap is a
    tenth of a second near 780 Hz at -47 dBFS; with them off the silence's
    loudest window was -97. The timeline reports it where it fell.
  - **Levels follow the device's volume** — a tone written at -15 dBFS
    arrived at -42 — so a check asserts sound, silence and pitch.
  - **The stream says nothing until the device has played**: not even its
    headers, so a capture counts that time as silence.
  - **Not yet**: a real phone, where nothing outside it hears what it
    plays — a capture needs a helper on the phone with the shell's
    permission, filtered to the app under test, since the phone also plays
    its owner's notifications and calls; the iOS simulator, whose audio
    goes to a Mac device of its own; and an iPhone — both measured since,
    below. **Measured since, on the Pixel 8 Pro** (2026-10-07): a capture
    of one app's audio alone works from adb as the shell user — an audio
    policy matching MobiumApp's uid, with no app installed and no consent
    asked. It heard 440 Hz, the sequence, and the silence as silence, and
    not the tap's click, which is the system's; and at -15 dBFS, what the
    app wrote, since it taps the app before the volume. Not built yet: a
    pinned helper on the phone for `--app`.
  - **An iOS simulator, built 2026-10-22**: `mobium audio` captures the
    app alone through the process tap measured below, with a Swift helper
    built by Xcode's `swiftc` on first use and kept by its source's hash
    (Mobium is built without cgo). The tap's stereo float becomes the same
    mono samples an emulator's capture gives, so the timeline, `expect` and
    `tests/audio/` are shared and pass unchanged; a tap with no audio at all
    is refused naming System Audio Recording, and an app that never opened
    audio is said so. `docs/checks/audio-sim.sh` holds it, three runs of
    three on the iPhone 17 Pro simulator. Not yet: two simulators running
    the same app at once (the helper tells them apart by the UDID in the
    process's path, unmeasured), an Apple TV simulator, and the iPhone,
    whose route capture silences the phone.
  - **iOS, measured** (2026-10-07; `docs/probes/ios-audio-sim.swift`,
    `ios-audio-phone.swift`, `audio-runs.py`). Both heard the Audio Demo's
    440 Hz, a second of silence and 880 Hz, two seconds each, at -15.1
    dBFS — what the app writes — and its silence as zeros while audio kept
    arriving: the negative control. `mobium audio` then refused both; the
    simulator is built since 2026-10-22 (above), the iPhone is not.
    - **The simulator, one app.** An app in the simulator is a process on
      the Mac, and CoreAudio lists it by its bundle id with the process's
      path holding the simulator's UDID. A process tap (macOS 14.2+) on it
      hears that app alone: a sound played on the Mac during the capture
      was not in it. The app is muted on the Mac's speakers while tapped,
      and nothing is put on the simulator. Costs: macOS asks once for
      "System Audio Recording" for whatever runs the tap, and until it is
      allowed the tap gets no audio at all — no IO cycles, which can be
      told from silence. An app is listed only once it has opened audio
      (Settings never was), so a capture started first must watch for it.
      CoreAudio's "running output" stayed on through the silence and after
      the tone ended — the platform's word again, not the sound.
    - **A real iPhone, the whole route.** The phone's USB screen-capture
      source — the one a USB view of the screen uses, after CoreMediaIO is
      told to allow such devices — carries its sound too, and WebDriverAgent's
      taps worked while it ran (iPhone Mirroring drops them). It is not a
      listener: while it runs the phone is silent and the Mac plays nothing,
      because the capture is an audio route on the phone, which asks once
      what it is. So the app under test sees its output change when a
      capture starts and stops, and the phone's owner hears nothing
      meanwhile. Sound arrives about 1.3s after the capture opens. Not
      measured: whether other apps' sound is in it (it is the phone's
      route, so likely), whether the level follows the phone's volume, and
      what tells a call or an alarm cutting across the app on iOS.
    - **Building it**: Mobium is built with `CGO_ENABLED=0`, and both APIs
      are Objective-C, so the likely route is a small Swift helper compiled
      on the Mac, as WebDriverAgent is — a simulator or a phone means
      Xcode is there.
    - Measuring the simulator found MobiumApp's tone module crashing on
      play — "player did not see an IO cycle" — in a process left running
      for hours, seconds after the audio device it played to was gone. A
      fresh launch played every time; what removed the device is not known.
  - **Asserting it in a test, done**: stop takes `expect`, the sounds to
    hear in order, and fails as not_confirmed saying what was heard, with
    the capture saved; `--expect 440:1.8-2.2,880` on the CLI, and
    `tests/audio/` in `mobium test` (guide, section 11). The result also
    says the media volume: the same tone arrived at -9 dBFS at 15 of 15,
    -42 at 5, -63 at 1 and as silence at 0.
  - **An incoming call** silenced the app's tone on the emulator for as
    long as it rang and brought it back on hang-up, while the app said it
    was playing throughout; the capture held the ring instead.
    `audio.sh` asserts it. **On the Pixel 8 Pro, with the ringer on and a
    real call** (2026-10-07), the audio service logged "call: muting" the
    app's player as the ringtone started and "call: unmuting" 12.6s later,
    and neither shell capture showed it: the mute is the app's own player
    volume, which the capture sits before, and the system's ringtone was
    kept out of a capture matching its usage. So on a phone an
    interruption is read from `dumpsys audio`'s player events — any phone
    adb reaches, a cloud farm's included — not heard; and making one ring
    takes a call from outside, which only a farm with a line can place.
  - **What interrupted the app, done** (2026-10-07): the stop reports it
    from that log, for start's `app` or the app in front — the app's own
    player muted, for a call or by a volume, and any other app's player
    sounding over it, named by what it is for: ringtone, alarm,
    notification, voice call, assistant, navigation, another app's media
    (a touch's click is not one). **On a phone `audio start` records
    these alone**, no sound, so any Android phone adb reaches — a cloud
    farm's — reports a call or an alarm cutting across the app. A Clock
    timer's alarm was reported on the emulator and the Pixel; on the Pixel
    it also muted the app's media for 40ms in pairs each time its sound
    began again, which the message counts rather than lists. `audio.sh`
    asserts the call's report and the alarm on both, the phone with
    `ALLOW_PHONE=1`, which stops its timer by the timer's own Stop — never
    by force-stopping Clock, which would cancel its owner's alarms.
  - **Hardened** (2026-10-07, CHALLENGES 279–284): a capture cut short — by
    its daemon stopping or killed, the emulator dying, a session ended —
    says it was lost and why; a capture outlasts the idle timeout and keeps
    at most an hour; each closes its connection; refusals name remedies
    that work, and a frozen emulator is named as not answering adb and
    can be shut down (285).
  - Also open: comparing a capture with a baseline recording, and
    the emulator's microphone (`injectAudio`), which would let a test
    speak to an app.
- **A ref by position after a scroll in a list of look-alikes** (done,
  2026-10-08, CHALLENGES 295). `icecubes-ios.sh` failed three times in four
  over the simulator and the iPhone: every post's "…" button has the same
  label, so its ref is a position, the live timeline moved it, and the tap
  swiped 15 times and blamed the list's length. A ref is now followed to
  where a nudge moved it, and one lost among look-alikes is refused at once,
  saying to map again. Since: five passes in five on the simulator and four
  in four on the iPhone 15 Plus, against one in four before. Done; the
  ordinary sweeps cover it.
- **Seeing an app's outgoing intents** on Android, so a test can assert that
  "share" asked for the chooser with the right text, without stubbing it.
- **Menus and long press on iOS.** Measured 2026-10-04 on Ice Cubes'
  post menus (CHALLENGES 220, 221): `long-press` opens a context menu,
  `map` lists the menu alone with its items by name, items work by label
  or ref, a submenu opens and maps, and a tap behind the menu is refused
  with a point outside it that closes it. On Android a popup menu is a
  window of its own, refused behind as a dialog is, and the refusal names
  back, which closes it (CHALLENGES 225; the Pixel 8 Pro's Clock). Declined: `map` saying an item
  opens a submenu. Share and Mute show a chevron, and the only sign of it in
  the tree is an image named `chevron.forward` — no trait or role — which
  the same apps also draw on rows that open a page; a state inferred from an
  icon's name would read as a promise the platform never made. Open: the
  long press's preview, which iOS reports with no label and nothing inside
  it, so it maps as `Other (button)`.
- **Sliders.** Done on iOS 2026-10-04 (CHALLENGES 219): a slider maps as
  `Slider (slider, 100%)`, its value as its state and as `value` on every
  client's element, `map --diff` reports a value that moved, and
  `app_fill` takes its position from 0 to 1 and reports what the app then
  reads. WebDriverAgent moves the thumb as a finger would: from either end
  it lands exactly, from partway it lands a step past, so landing exactly
  means filling 0 or 1 first, which is the caller's choice — the app sees
  the end it passes through. Measured on Ice Cubes' Font Scaling on the
  simulator and the iPhone, held by `icecubes-ios.sh`, which puts the
  slider back to what it read. On Android since the same day (CHALLENGES
  227): a seek bar is in `map` with its progress as its value, and
  `app_fill` touches its track at the position, which lands exactly —
  measured on MobiumApp's Slider Demo on the Pixel 8 Pro and held by
  `docs/checks/slider.sh`. Still to come: the Slider Demo on iOS, whose
  `@react-native-community/slider` reports a plain view with no Adjustable
  trait and no value, so nothing outside the app can call it a slider and
  WebDriverAgent will not move it — measured 2026-10-13 on the iPhone 17
  Pro simulator: `map` calls it a button, `app_fill` is refused saying so
  (CHALLENGES 318), and a finger's drag on its thumb lands Volume exactly
  (steps of 10) and Balance at 0.28 for 0.25, the thumb's width again;
  a fill that lands exactly from partway, which WebDriverAgent cannot
  support — it reports no thumb position, and its range is real for a
  UIKit slider and 0 to 1 for SwiftUI's (CHALLENGES 219, 2026-10-13);
  ~~two-thumb sliders natively~~ — done 2026-10-22 for Material 3's
  RangeSlider in Compose and an iOS app's own (CHALLENGES 357): each thumb
  filled by dragging it, read back from where it stopped, on Morpho
  Market's price range; a page's since 2026-10-13 (two ranges or two ARIA
  sliders, CHALLENGES 320). Not yet: a View-system `RangeSlider` (Material
  Components), and a phone; and the phone's text
  size, which is a slider in Settings. A custom control that does carry the
  Adjustable trait — Pocket Casts' scrubber — maps as `adjustable` with its
  value since 2026-10-05 (CHALLENGES 234), and `app_fill` refuses it,
  naming a drag: WebDriverAgent cannot move it to a position.
- ~~**Infinite scrolling**~~ — done on iOS 2026-10-04 (CHALLENGES 223): a
  swipe that moves nothing while a busy indicator is inside the list waits
  for it to go, up to ten seconds, and goes on scrolling, so `scroll-to`
  reaches a row two pages down; a real end, with no indicator, is still the
  end at once. Measured on MobiumApp's Feed Demo, built for it, on the
  simulator and the iPhone, and held by `docs/checks/feed.sh`. On Android
  since the same day: the Feed Demo's spinner is a ProgressBar, and the
  check passed three runs of three on the Pixel 8 Pro, where the loop before
  the fix stopped at "the end of the list (3 scrolls)" as it had on iOS.
  Still to come: a list that loads with no indicator at all, which nothing
  here can tell from an end.
- **Switching between apps** and more than one window.
- **Seeding a device** with photos, files and other data before a flow.
- **Uploads and downloads** through the system file pickers. Copying a file
  to and from the device is done (`upload` and `download`, above, verified
  on a real iPhone on 2026-09-29); choosing it in the picker an app opens
  is not.
- ~~**Frames and iframes** inside a WebView.~~ Done 2026-10-04 (CHALLENGES
  228) for every frame the page can see into, nested ones included: mapped
  with the frame they are in, tapped, checked and filled, on the simulator
  and an emulator, held by `docs/checks/frames.sh`. Cross-origin frames too,
  the same day (CHALLENGES 229): each is mapped, tapped and filled through
  its own execution context, on both platforms; `NATIVE_APP` reaches them as
  well. On the iPhone 15 Plus too, on 2026-10-05, where a WebView is
  reached through usbmuxd and lockdown rather than the simulator's socket:
  `frames.sh` passed on its first run. Not reached: a cross-origin frame
  inside a cross-origin frame, which `map` would not know is there.
- ~~**A WebView with the iOS keyboard up refuses every action.**~~ Done
  2026-10-04 (CHALLENGES 230): with the keyboard over an app's WebView the
  frame is the WebView's, by its width, without the comparison written for
  mobile Safari, which still applies in Safari. Measured by touch first —
  the page still starts at the WebView's top with the keyboard up and the
  page scrolled — and held by `web-type.sh`, which taps two fields with the
  keyboard up and fills one, on the simulator and an emulator, and since
  2026-10-05 on the iPhone 15 Plus.
- **Accessibility checks** as a side effect of the actions already being taken.
  An explicit one exists since 2026-09-30: `mobium audit` (`app_audit`)
  runs Apple's own audit on the screen in front, on a simulator and on the
  iPhone (`docs/checks/audit.sh`). On the iPhone 15 Plus Settings gave
  eight findings in about six seconds, seven of them contrast findings that
  name no element, which a simulator's do; MobiumApp's Layout Demo gave
  none, because Apple's hit-region rule is far below the 44 pt guideline
  that `screen --inspect` holds. On Android since 2026-10-20 it is Mobium's
  checks on the hierarchy, under the Accessibility Test Framework's names,
  contrast not among them (ACCESSIBILITY.md, step 3). Running it as a side effect would cost those seconds on every
  action, so it stays a call.
- ~~**The iPad's home screen, sometimes.**~~ Done 2026-10-04 (CHALLENGES
  224): once an app has been used, WebDriverAgent names the Dock's
  recent-apps service as the app in front of an iPad's home screen, with
  nothing in it; such a read is taken again with SpringBoard named.
  Measured on the iPad mini and iPad Pro 13-inch simulators; a real iPad
  not tried.
- **Fold posture as device state** (written down 2026-09-28), as rotation
  is: read with `cmd device_state state`, set by its override, and each
  change read back. Measured on a Pixel 9 Pro Fold emulator, where all four
  postures could be set and read ([FORMFLUX.md](FORMFLUX.md#foldables));
  whether a real foldable's shell may set it is the open question.
- **A mobium grid, and running mobium remotely** (written down 2026-09-28).
  Stage 0 is done, and needed no code: clients start `mobium pipe`, and
  `MOBIUM_BIN_PATH` may name any executable, so a short script that runs
  `mobium pipe` on another machine over SSH makes an unchanged client
  remote. Tried against the same Mac standing in for a node, with a key
  accepted only from localhost: the node started a daemon of its own, and
  a Python client's session, `map`, text and route by waypoints worked, and
  a screenshot's bytes came back. What broke is every argument that is a
  file path, because the node reads or writes it on its own disk:
  `screenshot` and `record` saved to the node's working directory and
  reported the node's path, and `install` looked for the app there; the
  CLI's GPX file is the same case. Relative paths showed it even on one
  machine; between two, absolute ones would too.
  1. **Stage 1: files as content — done, 2026-09-28.** With
     `MOBIUM_FILES=content`, the CLI and `pipe` send `install`'s app (a
     `.app` directory as a `.tar.gz`, links kept) and a GPX route as their
     content, and have a screenshot or a recording come back and saved where
     the caller asked, answering as the daemon would have; the daemon writes
     what it receives to a temporary directory and removes it. Verified on an
     Android emulator and an iPhone simulator, and through an unchanged
     Python client. It works where the conversion runs — the caller's own
     `mobium` — so it needs a transport that keeps that process local. SSH
     already is one: forwarding a node daemon's socket to a local path
     (`ssh -L <local.sock>:<node.sock>`) and pointing `MOBIUM_HOME` at it
     ran the CLI's install, GPX route, recording and screenshot, and an
     unchanged Python client, against the node's daemon, every file landing
     in the caller's folder and none on the node. Tried against this Mac
     standing in for a node.
  2. **Stage 2: a remote transport — done, 2026-09-28.** `--remote <node>`,
     or `MOBIUM_REMOTE`, on every command and on `mobium pipe`: mobium runs
     `mobium daemon up` on the node over SSH, forwards the socket it names
     to an owner-only one here, sets `MOBIUM_FILES=content`, and removes both
     on the way out. A call the node does not answer fails rather than start
     a daemon here. An unchanged Python client went remote with the
     environment variable alone ([SETUP.md](SETUP.md#driving-another-machines-devices)).
  3. **Stage 3: a router — done, 2026-09-28,** without a hub: `MOBIUM_GRID`
     names the nodes, the caller's own mobium routes each run by serial or
     platform, and the lease lives on the node — exclusive, renewed every
     20s, free 60s after a run dies, released at the end. A queue waits for a
     device up to `MOBIUM_GRID_WAIT`; a node that does not answer is left out.
     A `kill -9` left an SSH forward running for good until the forward
     read a pipe its parent holds ([SETUP.md](SETUP.md#a-grid)).
  4. **Model, OS and enforcement — done, 2026-09-28.** `MOBIUM_GRID_MODEL`
     and `MOBIUM_GRID_OS` route by model and OS version, the node reporting
     each device's. Each run gets a daemon of its own on its node, named by
     its lease, and every daemon there refuses a device leased to another —
     a run on the node that bypassed the grid was refused, naming the
     holder. Still to do: one device per run holds as anywhere, and nothing
     yet shares one session between two runs.
  5. **A grid UI — done, 2026-09-28.** `mobium grid status` and `mobium grid
     ui`, a page on `127.0.0.1` refreshed every few seconds: each node, its
     devices, who holds each lease and for how long, the nodes down, and the
     runs waiting — each queued run leaves a note on the nodes it asked,
     which lapses by itself. Both read the answer routing reads. Building it
     showed the grid listing a real iPhone as free: a node now lends a
     physical phone only with `MOBIUM_GRID_PHONES=1` in its own
     environment.
  6. **Docker for remote** (written down 2026-09-28): a node in a container —
     an Android emulator with mobium and an SSH server beside it — so a grid
     can be stood up without a spare machine, and torn down with it. Android
     only: an iOS node has to be a Mac, and a simulator does not run in a
     container. What to measure first is whether an emulator runs in the
     container at usable speed, which depends on hardware acceleration
     reaching it.
- **Device clouds and device farms: planned** (decided 2026-10-12, not yet
  built). Running Mobium on devices rented from a commercial device cloud or
  farm is a feature to roll out as soon as the resources for it allow; until
  then Mobium drives only devices you can reach. It was listed under "Not
  planned" until 2026-10-12, which this entry contradicted. The first step
  is below.
- **MobiumApp on AWS Device Farm, on its free trial** (written down
  2026-09-28, nothing measured yet) — the first devices Mobium would drive
  that nobody here owns. What the plan rests on, and must be checked against
  AWS's current terms before any run: a one-time free allowance of device
  minutes for a new account, and a *custom test environment*, where a test
  spec runs shell commands on a host with the device attached (Linux and adb
  for Android, macOS for iOS). Set a billing alarm at $1 first, so the end of
  the allowance is a notification and not a bill.
  1. **Android first.** Upload MobiumApp's release APK as the app, and as the
     test package a zip of a `mobium` binary built for the host's OS and
     architecture (find out which, first) with `docs/checks/`. The test spec
     runs `mobium devices`, then `login.sh`, `web-type.sh`, `obstruction.sh`
     and `dialogs.sh` against the attached serial, and copies the output into the
     run's logs. A real phone takes the checks' phone branches, which is
     what they are for; since `reset-permissions` names the app, `dialogs.sh`
     no longer needs the APK on an Android phone.
  2. **Measure before trusting.** Whether the host's adb reaches the device
     as a plain serial; whether the UiAutomator2 server may be installed;
     whether a device is wiped between runs. Each is a question with a
     device's answer, not a guess.
  3. **iOS second, and harder.** Mobium builds WebDriverAgent from source and
     signs it with a team from the local keychain; a farm's host has neither,
     and re-signs uploaded apps with its own identity. The route to find out
     is whether the host provides a signed WebDriverAgent — farms that drive
     iOS must — and whether Mobium can be pointed at a runner it did not
     build. Until that is answered, iOS on a farm is a question, not a step.
  4. **Budget.** A check takes two to five minutes of device time, so a trial
     of the size last seen covers a few hundred runs. Spend it on breadth — a
     handful of models neither of the phones here resembles — not on repeats.
- **Apple TV** (2026-10-09, a tvOS 26.5 simulator). The Fire TV's
  argument carried to tvOS: the same backend as an iPhone, with
  WebDriverAgent's tvOS runner from the same pinned release, and mobium-app's
  `tvos/`, MobiumTV's screens in UIKit with the same ids and lines, so
  `docs/checks/tv-app.sh` drives both and branches only where the platforms
  differ. It passed three times in three, about a minute each, and still
  passes on the Android TV emulator. Found on the way: the runner kept the
  screen after a restart (CHALLENGES 296), focus was in the tree and never
  read (297), and `alert accept` left the alert up (298). Measured, and acted on where an entry says so:
  - **The first press after the app comes forward moves nothing**: it gives
    the screen focus, like Android's first press after a touch. The check
    absorbs it, as on Android, with two presses up.
  - **A tvOS alert's text is the platform's**: its first line reads
    "Discard the draft?." — UIKit's label, period and all.
  - **`map` lists an alert's two `ScrollView`s** as `(list)` entries.
    Which element has focus it says since 2026-10-22 (CHALLENGES 355):
    `(button, focused)`, and `map --diff` says where focus went.
  - **Text entry** (2026-10-17): typed through the keyboard's own screen,
    which tvOS puts in front of the field, read back from its text view
    (CHALLENGES 333). Found by Morpho Market's Apple TV app.
  - **A dialog rule answers with the remote** (2026-10-17): the D-pad to
    its button, then select (CHALLENGES 334). `app_alert` still leaves the
    pressing to the caller.
  - **Not done**: a real Apple TV (it pairs with Xcode over the network, as
    a phone does over USB, and needs WebDriverAgent built and signed for
    it); answering an alert by moving focus for `app_alert`'s caller; what
    WebDriverAgent does with a touch on tvOS, which Mobium refuses first;
    and the `devices` list shows every Apple TV simulator, including the
    three Xcode makes when the platform is installed.
- **Meta Quest** (measured 2026-10-25 on the Meta Spatial Simulator,
  Horizon OS build 207, Android 14). Horizon OS's 2D apps are panels, all
  open at once, and the Android backends drive them after CHALLENGES
  364–367: every window read, the app in front's alone seen, a panel no
  dialog, and a touch on another app's panel refused, since it only brings
  that panel forward. [HORIZON-OS.md](HORIZON-OS.md) is the state of it.
  Left, in order:
  - **A drag's gain on a panel**: a slider's fill learns it and lands
    (CHALLENGES 368). A plain drag is the app's: React Native's land,
    Compose's go 2.4 times as far. Whether a real headset does the same is
    the open question.
  - **`mobium-app.sh` on Horizon OS**: the location steps need Location on,
    and the prompt's buttons are Horizon OS's ("Update to precise
    location", "Keep approximate location").
  - **Errors that name the platform's cause**: a location request with
    Location off, and `launch` of an app with no launcher, which says "is
    it installed?" of one that is.
  - **`devices` saying Horizon OS**, and the dump backend reading every
    window in the screen's pixels.
  - **The Quest Browser's web taps**, refused as Mobile Safari's were
    before its page was placed from text (CHALLENGES 47, 248).
  - **A real headset**, then immersive apps, which publish no
    accessibility tree.
- **Fire TV** (written down 2026-09-28; measured 2026-10-01 and 10-02 on a
  Hisense TV with Fire OS 7.7.1.7, which is Android 9). Fire OS is Android —
  7 is Android 9, 8 is Android 11 — reached by `adb connect <tv>:5555` once
  ADB debugging is on, and Amazon's newer Linux-based OS, Vega, is not
  Android and would be the case for a driver process
  ([the driver protocol](../examples/drivers/PROTOCOL.md)). The questions
  this entry asked, answered on the TV:
  - **An app under test of its own, since 2026-10-08**: mobium-app's `tv/`,
    MobiumTV, plain Android with a `LEANBACK_LAUNCHER` entry, whose screens
    each say what they received — focus, select, touch or an accessibility
    click, a row that scrolls with focus, a dialog, media keys — so nothing
    on the owner's TV need be read. `docs/checks/tv-app.sh` passes on the
    Android TV emulator (API 34). It found that a tap on a tile that opens
    on focus is reported "tapped" while the app received focus and no
    click, and that the first D-pad press after a touch moves nothing. On
    the Fire TV it passed the same day, over Wi-Fi in 2 minutes 9 seconds,
    once each screen and each expected line was waited for: the first run
    read the grid's status before the grid was up, and the check exited on
    that error without saying FAIL. While MobiumTV is in front it takes the
    media keys itself; the home screen's own trailer started playing only
    once the check had closed the app.
  - **It is listed.** After `adb connect`, `mobium devices` and `mobium
    doctor` both show it, and the UiAutomator2 server installs and runs.
  - **`map` reads the launcher**, and fails with `null root node` on some of
    Amazon's settings pages.
  - **`focused` follows the D-pad exactly; `selected` does not.** Every
    `DPAD_*` press moved `focused` to the node the screen highlighted, so
    focus is a state a tool can read back.
  - **What a touch tap does depends on the view.** On the launcher's top
    menu it only moved focus, and Mobium still reported "tapped" — the
    failure "report only what was checked" exists to prevent; those icons
    are tabs that open on focus alone, with no select at all. On a Settings
    tile, measured 2026-10-02, the same tap opened it: Network came forward.
    So a tap cannot simply be refused on a TV; it has to be read back.
    Select (`DPAD_CENTER`) is what activates everywhere.
  - **`mobium launch` refused TV apps** — they register only a
    `LEANBACK_LAUNCHER` activity — **and on Android 9 `state` read every app
    as in the background**, because nothing read Android 9's line for the
    activity in front. Both fixed and checked on the TV (CHALLENGES 209).
  - ~~**`screencap` prints a vendor line ahead of the PNG.**~~ Fixed: the
    dump backend refused it as "not a PNG", and UiAutomator2 silently fell
    back to its server's slower endpoint; both now read from the signature
    on (CHALLENGES 211).
  - **The two big apps draw to one surface.** Prime Video and YouTube (a
    Cobalt build) give `map` a single node. Prime publishes the focused
    item's name only while VoiceView runs — which is how CHALLENGES 208 was
    found, and why the reader of Mobium's own keeps VoiceView running; YouTube
    speaks through TTS directly and publishes nothing, so it is out of reach
    of any accessibility-based tool. Prime's picture is black on capture;
    its menus are not.
  - **The screen was watched through [scrcpy](https://github.com/Genymobile/scrcpy)**
    4.1, over the same Wi-Fi adb link, to see what the TV showed while
    Mobium read it. It mirrored the launcher and the apps' menus; Prime
    Video's picture was black there too, and Android 9 gives it no audio.
    It ignored SIGTERM three times out of three and had to be killed, and
    each run leaves `/data/local/tmp/oat/arm/scrcpy-server.{odex,vdex}` on
    the TV, which has to be removed afterward — the same runtime-compiled
    copy Mobium's own reader deletes after every read.
  - **The link is Wi-Fi and drops** every few minutes (`error: closed`,
    `device offline`), and on macOS an adb server started from a background
    process can be silently blocked by Local Network privacy — "No route to
    host" while ping works. `doctor` should name that, as it names the
    other traps that report the wrong cause. A drop under a session was
    reported as a failed reinstall of a server that was there, with advice
    to switch driver; now it is `device_not_ready` naming `adb connect`
    (CHALLENGES 210).
  - **Scenarios run on 2026-10-02**, with the default driver unless named.
    Working: `devices` (by model), `doctor`, `current`; `lock` reads the
    screensaver as locked and `lock unlock` wakes the TV; `find`, and `wait`
    both found (in about a second) and timed out (exit 6); `press back`
    reporting both leaving an app and staying in one, and `press home`;
    `screenshot` through UiAutomator2, a 1920x1080 PNG; `terminate` of
    Prime Video, read back as not running; and `mobium test`, a file of two
    tests on the TV as a project, the real one passing and a must-fail
    control failing. Not working, each a gap to close:
    - **Settings cannot be opened.** On Fire OS it is not an app: it is
      the launcher's `SettingsActivity`, reached by the
      `android.settings.SETTINGS` action, and `launch` takes a package
      while `open` takes a URL. Its screens belong to
      `com.amazon.tv.settings.v2`, which has no launcher activity either.
    - **`terminate` of a protected package** fails with Android's raw
      `SecurityException` and stack trace — Fire OS will not force-stop
      its own packages. A one-line refusal saying so is what it should be.
    - ~~**`map` does not say what has focus**~~. Done 2026-10-22
      (CHALLENGES 355): `(button, focused)` on every device, `focused` in
      every client's element, and `map --diff` says where a D-pad press
      took it. `tv-app.sh` asserts it on the Android TV emulator and the
      Apple TV simulator; not yet run on the Fire TV.
    - **The next row of tiles maps as `settings_card_view`**: five empty
      containers 44 pixels tall at the bottom edge, with nothing rendered
      in them yet, labeled by resource id.
    - ~~**A dropped link failed the test.**~~ Done 2026-10-02: a call
      that never reached the device is marked so (`details.reached`
      false), a network device is connected again before Mobium says it is
      missing or offline, and the runner waits out an unreached step. A
      20-step traced test passed through two deliberate disconnects and
      played in Vibium's player.
    - **`mobium test` says nothing when its trace cannot be saved.** It
      discards the error from the `app_trace stop` it makes after a test,
      so a test with `--trace on` can pass with no trace and no word
      (CHALLENGES 212 was found that way). It should say so in the result.
    - **`label=` against a TV tile's words answers "not on screen".** A
      Settings tile's name is the text of its child, so `label=Network`
      timed out with the tile on screen, where `text=Network` found it at
      once. The near-miss that names the locator that would have worked
      (CHALLENGES 196) did not fire here.
    - **`current` names the screensaver** (`com.amazon.ftv.screensaver`)
      while the launcher's activity is in front, since it reads the
      hierarchy — arguably right, as it is what is on screen.
    - ~~**`press` has no D-pad keys.**~~ Done the same day: `dpad-up`,
      `dpad-down`, `dpad-left`, `dpad-right` and `select`, and the media
      keys `play-pause`, `stop`, `next`, `previous`, `rewind` and
      `fast-forward`. A D-pad press reads focus back: on the TV it named
      each tile as focus reached it, across a row that scrolled in tiles
      not yet on screen, and said "focus did not move" at the top edge;
      select on the Network tile opened it. Media keys are reported as
      sent, as volume is. **The Settings row wraps** — right from its last
      tile, Help, went to its first, Inputs — so a focus strategy has to
      notice a cycle, not only a stop.

  What it takes, in order, after CHALLENGES 209 to 211, the D-pad and
  `map` showing focus (355): a tap on a TV read back — focus moved, or the
  screen changed — rather than reported as "tapped"; a way to open an activity by
  action, for Settings; then the focus strategy — D-pad presses until the
  target reports `focused`, then select, each step read back and refused
  if focus stops moving or cycles — with swipes and `scroll-to` as D-pad
  presses too. That is the existing backend with a focus strategy, not a
  new driver. A check, `docs/checks/fire-tv.sh`, on a TV that is somebody's:
  it must leave VoiceView, ADB debugging's prompt and the home screen as it
  found them, and print nothing from a profile or a library.

## Not planned

- **Test code generation.** Mobium is a tool an agent or a test framework
  calls. Its own runner, `mobium test`, runs JSON test files of tool calls,
  and `mobium inspect` records one and downloads it as a program in each
  client's language (a recording as code, above); nothing else generates
  test code.
- **Anything that needs a runtime on the user's machine.** One static binary is
  the point.
