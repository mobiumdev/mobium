# Challenges

Platform behaviors found while building Mobium, what each one broke, how it
was caught and how it is handled now. Code comments cite entries here by
number — "CHALLENGES 105" — so each entry is the long form of a decision in
the source.

The pattern across them is the reason the document exists: **almost nothing
here was found by reading code or by a test written from imagination.** Of
560 defects, 406 were found only by running against a real device. Fifty-three
more — 255, 280, 282, 327, 329, 353, 355, 356, 359, 371, 375, 380, 382, 384, 386, 387, 388, 406, 430, 434, 436, 437, 439, 443, 457, 459, 460, 464, 466, 467, 470, 472, 474, 475, 476, 478, 479, 482, 483, 485, 490, 493, 494, 498, 506, 508, 510, 520, 537, 539, 545, 546 and 559 — were met while
running against one, though the fault lay in a check, the host or Mobium's own
design rather than in the platform. The other 101 — 4, 5, 6, 14, 23,
24, 32, 35, 36, 39, 44, 50, 53, 54, 57, 66, 89, 99, 100, 121, 123, 129, 130,
133, 134, 139, 140, 141, 142, 144, 150, 158, 162, 164, 165, 172, 222, 231, 232,
243, 274, 278, 279, 286, 287, 305, 306, 308, 309, 310, 313, 314, 321, 361, 362,
363, 372, 373, 374, 378, 381, 407, 409, 410, 420, 421, 422, 423, 425, 426, 427, 461, 484,
488, 489, 491, 492, 503, 505, 511, 513, 518, 519, 521, 525, 526, 527, 528, 529, 530, 531, 532, 533, 534, 535, 540, 541, 542, 544, 554 and 556 — came from reading code, the compiler, a test, a linter,
cross-checking a computed number against a screenshot, using the tooling on
itself, typing a negative number at a command line, and driving the clients
against a stand-in daemon, CI on Windows, following the quick start from
a fresh clone, checking a release's install lines, following the release checklist, type-checking — or writing — the documentation site's examples,
reviewing the questions of the documentation's evaluation set, synthesized
sounds, the host's own shell, a clean Windows machine, a person at a
Windows laptop's keyboard, scanning the public repositories, and the threat model.

Read it before writing a test that asserts platform behavior.

---

## The recurring pattern

Three times a carefully built fixture produced confident, wrong behavior that
a real screen corrected within minutes:

| Fixture said | The device said |
| --- | --- |
| clickable `TextView` is a link | every app icon on the launcher is one — they are buttons |
| one element per rectangle | widgets stack two actionable nodes on identical bounds |
| layout viewport == visual viewport | 1648 vs 412 CSS px on a wide page |
| iOS actionability is a set of element types | the home screen is 23 `XCUIElementTypeIcon`, which was not on the list — **zero elements mapped** |
| child bounds overflowing the parent reveal which way a container scrolls | Android clips child bounds to the parent; every scrollable on the launcher and in Settings reported **zero overflow in both axes** |
| if the screen reads the same, the list did not move | the About page shows an uptime counter, so it always read differently — 15 swipes at a list pinned to the bottom |
| `pm grant` reporting success means the app has the permission | it exits 0, prints nothing and changes nothing when the app never declared it |
| Apple's tooling reports failure properly | `simctl privacy` prints the error on stderr and exits 0, and grants to an app that is not installed |
| the captured hierarchies can say whether Android ever marks a node hidden | not one of the four carries a single `displayed="false"`, so the question was unanswerable from them; ten live screen states answered it — 39 |

The fixtures were not sloppy. The first was modeled on a real login screen and
included deliberate edge cases. It still encoded the author's assumptions,
because that is what a hand-written fixture is.

**Working rule:** a fixture may prove logic self-consistent. It may not
establish platform semantics. Anything of the form "elements of type X behave
like Y" needs a device.

**And its corollary, learned later:** a fixture cannot establish that something
*never* happens either. The absence of a value in four captures is not evidence
the platform never emits it — it is evidence that nobody captured a screen
where it does. Defect 39 needed ten deliberately-chosen live screens to turn
"we have not seen it" into "the server does not emit it".

---

## If you are seeing something odd, start here

Symptom first, because that is what you have. Every row points at the entry
with the evidence.

| What you are seeing | What it usually is |
| --- | --- |
| A command "succeeded" and nothing changed | Nothing here reports failure by exit code. `pm grant`, `simctl privacy`, `am start`, `adb uninstall` and `uiautomator dump` each fail differently — 25, 26, 27, 30 |
| An element is on screen but a locator says it is not | It matched more than once and the message said "no element matches" — 29; or it resolved but sits outside the container being judged — 33 |
| A tap lands slightly wrong | The element was still moving; actions now wait for stable bounds — 109 and 112, and 17 for iOS points against pixels |
| `map` shows nothing useful, or every icon is a "link" | Role inference — 1, 4, 15, 16 |
| Scrolling swipes forever, or refuses to scroll | A ticking clock defeating the progress check — 22; or a container the element is not inside — 33 |
| The dump backend cannot read a screen at all | It waits for idle, and some screens never are — 25 |
| A phone is plugged in and `adb devices` is empty | USB debugging, not the cable. `mobium doctor` says so — [SETUP.md](SETUP.md) |
| The first command after a rebuild fails | A daemon serving the old binary — [SHUTDOWN.md](SHUTDOWN.md) |
| Coordinates are out by 3x, or a quarter | iOS points against pixels — 17; or the layout viewport against the visual one — 6 |
| Something works on the emulator and not on a phone | Real hardware is ~10x slower, and apps ship at different versions — [the Clock entry](challenges/001-100.md#a-second-check-and-a-second-device-that-disagreed) |
| A read on a real iPhone takes a minute and shows the app you just left | The switch stall — 71. Mobium avoids it for `launch` and Home; after anything else that changes app, the first read can still stall |
| `scroll-to` refuses to swipe for a row you know is further down | A row off screen reported with no bounds — 72, fixed; if it is back, the refusal is being raised before the scroll |
| A check passes that should not | Read it again before believing it. 35 and 44 are both ours doing exactly that |
| A password, token or PIN appears in output | It should not. 43 — the platform marks these fields and Mobium now honors it; if you see one, the marking is missing or a new read path skipped `uitree.Redact` |
| `map` offers something that is not on screen | Visibility. Android never reports it, iOS does, and a driver may — 39 |
| A measurement comes back "zero" or "no difference" | Show it can report non-zero before believing it. A probe reported 0 for four apps and had never left the launcher — 39 |
| An app "launched" and the screen did not change | `monkey` is a fuzzer, not a launcher: chatter on stdout, exit 0 for a package that does not exist — 37. Resolve the activity and `am start -n` it |
| A third-party driver's answer is ignored | Only advertised capabilities are wired up; `mobium doctor` lists drivers found, and the refusal names the backend — [the driver protocol](../examples/drivers/PROTOCOL.md) |

---

## Defects found

By number, a hundred to a file. A new entry goes at the end of the last one. Past
its last number, start the next file and link it here.

- [1 to 100](challenges/001-100.md)
- [101 to 200](challenges/101-200.md)
- [201 to 300](challenges/201-300.md)
- [301 to 400](challenges/301-400.md)
- [401 to 500](challenges/401-500.md)
- [501 to 600](challenges/501-600.md)

## Findings that were not defects

Worth recording because each one closed off an approach that looked obvious.

- **A car's climate control drops a press.** On the Android Automotive 15
  emulator, ten presses of Lower temperature a second apart moved it nine
  steps, from `adb shell input tap` and from Mobium alike. A first count said
  `adb` lost two of ten raising; it had reached 82, the top, where a press
  does nothing. `automotive.sh` presses once more when a press is dropped,
  and says so.

- **Predictive back on Android 15 closes a React Native app.** MobiumApp
  built with predictive back turned on went back to closing on every back
  from a demo on the Android 15 AVD, `BackHandler` never called, while on
  Android 17 — the AVD and the Pixel 8 Pro — it went back to its home
  screen. React Native 0.86 registers the callback that replaces
  `onBackPressed()` only on Android 16 and later, and with predictive back
  on, Android 13 to 15 call neither. Not Mobium's: Mobium's `press back`
  reported "it left dev.mobium.mobiumapp", which is the report CHALLENGES
  204 added. MobiumApp stays opted out (docs/BACK.md).

- **Back skips a page `app_eval` navigated to.** In OYO Lite, a link tapped
  and then back returned to the page before; `location.assign` run through
  `app_eval` and then back left the app. Chrome skips, on back, history
  entries made without a user's gesture, and a script run over the
  debugging protocol has none. It is Chrome keeping a page from trapping
  back, not Mobium; a test that wants back to return must reach the page
  with a tap.

- **A button behind a sheet makes a locator ambiguous, safely.** On
  NetNewsWire's Add Feed sheet `label=Add,role=button` matched two: the
  sheet's Add, and the feed list's Add behind it, still in the tree as
  `visible="false"`. The refusal is right — it touches nothing and its
  remedy, a ref from `map`, works — and choosing the visible one would
  make visibility decide resolution, which CHALLENGES 190's survey found
  wrong for a pass-through target. Left as it is.

- **A reinstall resets a phone app's permissions — an install over it does
  not.** A note from 2026-09-28 said the iPhone kept a notification denial
  through a reinstall, which would have left a phone no way to reset
  permissions at all. Measured on the iPhone 15 Plus, iOS 26.6.2, with
  MobiumApp's notification, location and camera permissions denied: an
  uninstall and an install brought back all three prompts and emptied the
  data container (65 entries to 9); an install over the app, with no
  uninstall, kept all three denials. The second is an update, and is most
  likely what the earlier note saw. `app_clear_data` on a phone uninstalls
  first for that reason.

- **A biometric prompt, seen from outside, on each virtual device.** On an
  Android emulator the fingerprint service counts every touch it looks at —
  accepted, rejected, locked out — in `dumpsys fingerprint`, so a finger
  presented to no prompt moves nothing and can be told from one a prompt
  refused; five refusals lock the sensor out, which the service reports live
  as `timedLockout=true`. An emulator enrolls no fingerprint without a
  screen lock, and clearing the lock removes every print with it. On an iOS
  simulator nothing counts: the prompt is read from SpringBoard's tree
  instead, and while Face ID waits for a face the app's own tree reads as
  one bare scroll view. `app_alert dismiss` does not close Face ID's Not
  Recognized alert — WebDriverAgent's endpoint returns and the alert stays,
  which `app_alert` reports — while a tap on its Cancel does. Enrollment on a
  simulator is a notification's state, `com.apple.BiometricKit.enrollmentChanged`,
  and a running app hears the change within a second.

- **An emulator's fingerprint failures carry over, and nothing outside
  resets them but a restart.** On a freshly booted Pixel 7 AVD a prompt
  locked out on the fifth stranger. After that, failures from earlier prompts
  counted: the lockout came on the second or third, whatever came between —
  a finger accepted, the PIN at the lock screen, thirty seconds' wait. Twenty
  in all made it permanent, which the PIN at the lock screen cleared, and the
  next stranger locked it again. The touch that finds the sensor locked is
  counted as a lockout, so a match can be answered "locked out", and
  `app_biometric` says the failures carried over. `docs/checks/biometric.sh`
  asserts no count for that reason: each stranger is not recognized until one
  is locked out, the app hears lockout, and the finger signs in once it ends.

- **The emulator console's network throttling reads back and does
  nothing.** On emulator 37.1.11 with the Pixel 7 AVD (API 35), `network
  speed` and `network delay` were accepted, and `network status` read them
  back as set; 2MB from the Mac at a 1000 kbit/s limit still took 1.1s
  where 16s was due, a 500ms delay left a ping to the Mac at 1ms and a TCP
  connect to the internet at 490ms, over Wi-Fi and over emulated mobile data
  alike. Given at launch, `-netdelay` did slow outside traffic, and then the
  console could take the delay away but not put one back. So `app_network`
  does not use it: an emulator's Google APIs image is a userdebug build,
  and `tc` under `su` shapes every packet — a netem delay, and token buckets
  for upload and, through ifb0, download — measured by the traffic, not the
  settings. Two more things the traffic showed before this shipped: airplane
  mode removes the filter that feeds the download limit while the limit
  stays, so a read-back from the limit alone reported one nothing applied;
  and back from airplane mode the emulator is online on eth0 and moves to
  wlan0 seconds later, so a delay put on the default interface of that
  moment was on one nothing used. And on a phone with wireless debugging on,
  the network coming back raises "Allow wireless debugging on this
  network?" — a prompt only the owner should answer.

- **WebDriverAgent's `hittable` cannot see an overlay hidden from
  accessibility either.** The page source never emits it (see the step 4
  entry), but one element can be asked for it, and XCTest computes it with a
  hit test. On the Obstruction Demo, simulator: true for the target with a
  clear center, false under a pressable cover, a scrim and a plain view —
  and **true** under the overlay hidden from accessibility, where a tap
  lands on the overlay, and **false** for the pass-through target, where a
  tap reaches it. Its hit test is an accessibility hit test, so it misses
  what accessibility cannot see and refuses what a finger reaches. It
  closes nothing in CHALLENGES 115's blind spot and would break the case
  that works, so nothing consults it.

- **An iOS app read as in front all the way through being backgrounded.**
  While WebDriverAgent's `deactivateApp` held Settings away for four
  seconds, `apps/state` was asked once a second and answered 4 — running in
  the foreground — seven times in seven. Nothing was wrong with the
  backgrounding: WebDriverAgent answers one request at a time, so each
  reading waited for the deactivation to end. A `simctl` screenshot, which
  does not go through it, showed the home screen halfway through. To watch a
  WebDriverAgent action from the outside, use something that is not
  WebDriverAgent.

- **A tap on Log In above the keyboard reached the app, and the app moved the
  button.** On a headless Android emulator, with the soft keyboard up over
  MobiumApp's Login Demo, `tap testid=loginBtn` was reported as tapped and
  the login never ran, in some runs and not others. The layout differed
  between runs: when the password field's "meets the requirements" notice
  was not yet showing, it appeared on the field's blur — which the tap
  itself causes — and pushed Log In below the keyboard while the press was
  still down, and React Native cancels a press whose target slides out from
  under it. A finger does the same. Blurring the field first, the tap
  reached the app five runs in five. It is the app's layout shift, and a
  useful control for one.

- **Four things the Dialog Demo measured that are the platforms' own.**
  Android's share API resolves "shared" however its sheet closed — Back gave
  "shared" — so the app says only "closed" there. iOS 26's share sheet has
  no close button in the tree at all, only its targets; a swipe down closes
  it. An iOS notification prompt comes once per install, because simctl's
  privacy reset does not cover notifications; reinstalling brings it back.
  And a button's caption is its `text` on Android and its `label` on iOS:
  `map` prints it the same on both, but no one locator kind matches it on
  both, which the declared handlers will have to answer.
- **An app's own overlay hides what is under it from nothing.** The Dialog
  Demo's pinned button, drawn over the end of the list, covered the camera
  button; WebDriverAgent reported both `visible="true"`, and the tap landed
  on the overlay. A dialog and the keyboard are recognizable; an app's own
  view over another is only geometry and drawing order, and Mobium does not
  compute either. Fixed in the app by putting the button below the list;
  open in Mobium.

- **A simulator app's preferences outlive their file.** The obvious way to
  clear an iOS simulator app's data is to empty its data container. It leaves
  the preferences: a key written with `defaults` was not yet on disk at all,
  and after its plist was deleted cfprefsd went on serving it. Restarting the
  daemon did not clear it either — it came back under a new pid, still
  serving the value, most likely because app preferences sit with the
  per-user agent rather than the daemon launchctl names. `defaults delete`
  goes through cfprefsd, so it is what `app_clear_data` uses, first, and the
  preferences are read back through the same daemon afterwards.
- **Reinstalling an app moves its data container.** The same app's container
  was at one path before a rebuild installed over it and another after, so
  nothing may keep the path: it is asked of simctl every time.
- **`pm clear` revokes runtime permissions too.** A location grant flagged
  `USER_SET` read `granted=false` afterwards, on API 35. It is a reset to the
  defaults rather than a revocation, which the Pixel 8 Pro (Android 17)
  showed: `ACCESS_LOCAL_NETWORK` stayed granted through `pm clear`, flagged
  `REVOKE_WHEN_REQUESTED` and not `USER_SET` — a permission the platform
  grants by default, and one API 35 does not have. So `app_clear_data` reads
  the permissions back and reports the ones still granted rather than
  promising which survive. It also stops
  the app, and prints `Failed` with exit 1 for a package that is not
  installed as much as for one it would not clear, so installation is asked
  first. MobiumApp is a Release build and not debuggable, so `run-as` could
  not see its data; the external `Android/data/<pkg>` directory, which the
  shell may list without root, is emptied too, and is the part read back.

- **A recording's frame count is not how long it ran, and differs by
  platform.** Android's `screenrecord` writes a frame only when the screen
  changes: four still seconds were one frame of 0.00s. The simulator's
  recorder also wrote one frame for a still screen, and called it 3.92s. Both
  finish their file only on SIGINT; Android's, killed with SIGKILL, left
  3,232 bytes with no header, which nothing can play. So `app_record` stops
  with SIGINT, judges the saved file by its own header, reports frames,
  duration and wall time side by side, and says a single frame means the
  screen did not change rather than calling it a failure.

- **Android's keyboard cannot type at a cursor.** UiAutomator2's keys
  endpoint, and an element's value endpoint, replace the focused field's
  contents whatever they are asked: "ab" then "cd" left "cd", and so did
  `replace: false`, on API 35. So `app_keyboard` reads the field and writes
  back what it held plus the text — the end of the field, not the cursor,
  and it says "the end". A password field reads back as one bullet per
  character, so one that already holds something is refused rather than
  silently replaced.
- **An empty field reports its placeholder as its value, on both
  platforms**, with the same string as its `hint` on Android and its
  `placeholderValue` on iOS. Taken at its word it made every append look
  like a dropped keystroke, and on iOS the retry for one then wrote the
  placeholder into the field — `usernamemob ü"q's` — which the check now
  guards against.
- **An iPhone keyboard has no key that hides it.** WebDriverAgent says so —
  "Did not know how to dismiss the keyboard" — and pressing return, which a
  single-line React Native field answers by giving up focus, is what works.
  The refusal names it, and the check follows it.

- **An ANR's trace is available without root or a bug report.** The note
  [logcat vs bugreport](https://github.com/lana-20/android-crash-anr-logcat-bugreport)
  says a `bugreport.zip` is what to reach for when an ANR report is needed
  without root, because the trace in `/data/anr` is root-only. On a Pixel 8
  Pro (Android 17, a production build) the dropbox entry `app_crashes` reads
  carried the whole thread dump — the stuck main thread's stack included —
  so `mobium crashes <id>` answers that question in a second. A full ANR
  read now leads with its reason and the main thread, which in that entry
  was at line 73 of 1,582.

- **Android stops recording an app's crashes if it crashes often enough.**
  Running `crashes.sh` repeatedly on the emulator crashed MobiumApp ten
  times in nine minutes, all recorded; the next three crashes — the app
  visibly died each time, and Android showed "MobiumApp keeps stopping" —
  produced no record at all, and `app_crashes` honestly reported nothing
  new. The first record Android wrote afterwards, 7½ minutes after the last
  one before the gap, carried **`Dropped-Count: 3`**: exactly those three.
  That header is now read, and a listing says "(and 3 crashes before it
  Android did not record)". The exact limit is not measured here; the
  effect is. `crashes.sh` names it when the crash happened and no record
  appeared, since running the check repeatedly is how to reach it.

- **A frozen app's ANR has no stacks, and that is the platform's answer.**
  The controlled ANR — MobiumApp stopped with SIGSTOP, then touched — is
  Android's documented kind, input dispatching timed out after 5 seconds,
  and its dropbox entry has no thread dump: collecting one means asking the
  process, and a stopped process cannot answer, so Android lists each
  thread's wait channel (`do_signal_stop`) instead. The read says so rather
  than leading with nothing. The two real shapes, with and without stacks,
  are both fixtures.

- **On a phone, a JavaScript crash's cause is in the log, not the report.**
  MobiumApp's Crash Demo throws an unhandled error; the iPhone's report says
  `EXC_CRASH (SIGABRT)` and `abort() called` and nothing of the error, while
  the app's log has `Unhandled JS Exception: Error: mobium-crash-control …`.
  Android's report is the opposite: the same error, on a Pixel 7 AVD, is a
  `data_app_crash` whose text is the `JavascriptException` and its message.
  And a Release build sends `console.error` to the device log but not
  `console.warn` — a warn marker was simply absent while the app's other
  lines were there, which read as a filtering bug until the level was
  changed. Both are why `docs/checks/crashes.sh` reads the log and the
  report together on a phone.

- **A real iPhone keeps no log to ask for.** Its log is lockdown's
  `syslog_relay`, a live stream with no history, so it is captured from the
  session's start into a bounded buffer: on the iPhone 15 Plus, about 740
  lines a second at rest, NUL-separated, anything outside ASCII escaped with
  BSD `vis`. The phone stamps lines in whole seconds with no year, which
  cannot order two lines in one second, so Mobium stamps each as it arrives
  and says so. Its crash reports are files over AFC,
  `crashreportcopymobile`: 112 at the top level, 35 of them crashes — the
  rest resource reports, jetsam events and spindumps, told apart by the
  header's `bug_type` — and reading every header took 0.24s.

- **A simulator's crash report takes up to half a minute to exist.** Settings
  on an iPhone 17 Pro simulator, killed with SIGABRT from outside, produced no
  report after 6 seconds and none after 16 — which read as "an outside signal
  is not a crash", and would have gone into a comment as that. The report was
  written **34 seconds** after the kill; an abort inside the process, from a
  library injected at launch, after one second. So the answer was "not yet",
  not "no", and `docs/checks/crashes.sh` waits up to a minute for a new
  report. Nothing in a report's header names the simulator; its
  `coalitionName`, `com.apple.CoreSimulator.SimDevice.<UDID>`, does, and is
  the only way to keep two simulators' crashes of one app apart.

- **Dropbox, not logcat's crash buffer, is Android's crash record.** The
  buffer is a ring any noisy process can overrun; dropbox keeps each entry
  under its own id, `tag@epoch-millis`, and on the API 35 AVD still held
  crashes from three days and several boots earlier. Its search terms combine
  with AND, so each tag is its own search, in one shell round trip. It also
  held Mobium's own UiAutomator2 server crashing on disconnect, 30-odd times
  on that AVD — recorded here at first as the server's problem, and in fact
  Mobium's: see defect 93.

- **A shipped app's WebView stays shut on a real phone too.** With a phone's
  WebViews reachable, Wikipedia's App Store build still published no page:
  it does not set `isInspectable`. That had been measured on a simulator
  with another app; this is the same answer from a shipped app on
  real hardware, and why the Wikipedia check reads articles through the
  native tree.

- **A tooltip can hide a whole screen from accessibility, and `map` is right to
  follow it.** Wikipedia's first search raises an "Add languages" tooltip, and
  while it is up every search result reports `visible="false"` — on screen,
  under the finger, and not mapped. It is the platform's answer, not a
  WebDriverAgent failure: the tooltip is modal for accessibility, so VoiceOver
  cannot reach the results either. Closing it brought all nine back.

- **Reading a long article takes about 30 seconds on a phone.** Wikipedia's
  Bacteria article: 33s for every read, against 1.4s for Clock. WebDriverAgent
  asks each of a long page's elements whether it is visible, and a phone
  answers slowly. Not a defect, and not fixed: it is why the Wikipedia check
  allows two minutes for an article.

- **An unanswered permission prompt does not block WebDriverAgent on a phone.**
  On a simulator it does — the runner cannot launch behind one, and the error
  blames the install (62). The iPhone 15 Plus started the runner with
  MobiumApp's location prompt on screen, and `alert` and `map` both read it.
  62's remedy is a simulator's; a phone does not need one.

- **On a phone, an unanswered permission request outlives the app.** A run
  that died with MobiumApp's location prompt up left a request that iOS showed
  again every time the app came forward — **after an uninstall and a fresh
  install too**, over a home screen that had asked for nothing. Answering it
  cleared it. A phone has no `simctl privacy reset`, so reinstalling is how the
  check gets an unanswered permission for its interruption section, and the
  prompt has to be answered first or reinstalling does not help.

- **A WKWebView is unreachable unless the app opted in, and no amount of
  driving changes that.** On iOS 16.4+ WebKit only publishes a target for a
  `WKWebView` whose owner set `isInspectable`. Measured on TheApp
  v1.12.0, a third-party demo app — a real React Native hybrid app, installed and running on iOS 26.5,
  page loaded and rendering — which produces zero attachable contexts. Writing
  `WebKitDeveloperExtrasEnabledPreferenceKey` into the *app's own* defaults
  domain does nothing; that key is Safari's. So this is not something a better
  debugger client could solve, and it is not a simulator limitation either: a
  shipped App Store app that has not opted in is just as unreachable on real
  hardware. It is why the app under test had to be one we control
  ([MobiumApp](https://github.com/mobiumdev/mobium-app)).

  The measurement took three attempts to become valid, each failing the same
  way this project keeps documenting: the first read "no contexts" on a screen
  with no WebView, the second on a screen whose WebView had not loaded, and
  only the third — confirmed by screenshot that content was on screen — meant
  anything. The zero was correct all three times and only earned that the once.

- **React Native repeats an accessibility identifier across the views it
  renders for one component.** `label=Webview Demo` matched **14** nodes on a
  single screen and `testid=navigateBtn` matched 5. Nothing is broken: the
  locators `map` derives are still unique, which was checked rather than
  assumed, and mobium refuses the ambiguous hand-written ones rather than
  tapping the first. But it means a locator typed by hand is unreliable
  against any RN app, and the ref from `map` is the only durable way in. Worth
  knowing before writing a rule tuned on Settings, where one label is one node.

- **`map` labels an empty text input with its placeholder.** A URL field
  containing nothing printed as its placeholder URL followed by `(input)`, which reads
  exactly like a field already filled in. It cost two wrong turns here — a
  "Go" button was tapped twice against an empty field — before a screenshot
  showed the text was gray. Not wrong, since a placeholder is the best label an
  empty field has, and no locator is derived from it. But the map cannot
  currently be read to tell "empty, hinting X" from "contains X".

- **The platforms' own `scrollIntoView` does not take Mobium's locators.**
  UiAutomator2 offers one through the `-android uiautomator` selector strategy
  and WebDriverAgent through `/wda/element/{id}/scroll`, and either would be a
  single round trip instead of a swipe loop. But `UiSelector` covers text,
  description, resource-id and class and not `role` or `path`, and the WDA
  endpoint needs the element id that is being looked for. Mapping what fits and
  falling back for the rest would make scrolling behave differently depending
  on how the caller happened to name the element, so the loop is the whole
  implementation on every backend.
- **A canceled call cannot be resynchronized on one pipe.** The Go client
  takes a `context.Context`, as a Go caller expects. But replies are told apart
  only by id, so a call abandoned half-way would have its answer read as the
  answer to the next one. Canceling therefore ends the connection, and the
  next call says so plainly rather than quietly returning the wrong thing.
- **A JSON library would have been the wrong dependency.** The Java client
  carries a hand-written JSON reader rather than Jackson or Gson. Java is the
  ecosystem where a version collision on the classpath hurts most, and a test
  harness that forces one on the application under test has made the user's
  problem worse to save the author an afternoon. The reader is tested on the
  things that actually break — control characters, whole numbers staying
  whole so a coordinate does not arrive as `540.0`, and the non-breaking
  hyphen in Android's own "Wi‑Fi" surviving a round trip. Its tests have no
  framework either — a main method the Maven build runs in its `test` phase —
  so not even a test-scope dependency is needed, and the build's enforcer
  fails on any dependency at all.
- **iOS WebViews were written off too early.** The note that WKWebView needs
  "a third protocol, reached through `com.apple.webinspectord_sim`" was
  recorded without anyone checking what that is, and the phrase did the work
  of a decision for months. It is a Unix socket. Ten minutes of probing turned
  a wall into a specification — see
  [SETUP, "WebViews and Safari"](SETUP.md#webviews-and-safari). The lesson is
  the same one as the rest of this document, applied to an assumption rather
  than to code: **a name written down is not a finding until someone has run
  it.**
- **Chrome's page content is not in the native hierarchy.** Two different pages
  produced byte-identical hierarchies. This is defect 12 from a different
  angle, and it is why Chrome cannot be used to test anything that watches for
  a screen change.

---



## Environment traps

None of these is a Mobium defect; each cost real time and no error named
its cause.

- **Xcode 27.1 has no Simulator.app.** DeviceHub, in
  `Xcode.app/Contents/Applications`, replaces it, with no CarPlay or external
  display in any menu or panel; `simctl io enumerate` lists no CarPlay screen.
  Quitting DeviceHub shut down the simulator it showed.

- **`platform-tools` must be installed into the SDK root** with `sdkmanager`,
  not only as the Homebrew cask. The emulator validates the SDK root by looking
  for that directory and dies with `Broken AVD system path` — while `adb` is on
  `PATH` and working perfectly, which sends you looking in entirely the wrong
  place.
- **`avdmanager` prints `Could not load devices from .../devices.xml`** while
  creating an AVD. Harmless; the device profile is applied anyway. Check
  `hw.lcd.width` in the AVD's `config.ini` rather than believing the error.
- **A running daemon serves the old binary after a rebuild.** `mobium daemon
  stop` after `make build`, or debug code you are not running.
- **`xcodes install` is broken upstream as of 2026-09-11.** Apple removed the
  `/olympus/v1/app/config` endpoint xcodes uses to fetch its service key before
  login, so it 404s straight after the Apple ID prompt
  ([xcodes#490](https://github.com/XcodesOrg/xcodes/issues/490); fastlane hit
  the same thing the same day). This blocked iOS for a day; Xcode came from the
  Mac App Store instead and iOS is verified.
  Workarounds: install Xcode from the Mac App Store, which does not use that
  endpoint, or download the `.xip` from developer.apple.com and run
  `xcodes install 26.6 --path ~/Downloads/Xcode_26.6_Apple_silicon.xip`, which
  skips Apple auth entirely.
- **golangci-lint's own `install.sh` fails a checksum on a genuine download.**
  It greps the checksums file for the archive name, which also matches the
  `.sbom.json` line, so it compares the SBOM's hash against the tarball's and
  reports a mismatch. The download was fine — verified by hand against the
  release's published checksums. `make lint-install` does the same job with
  the match anchored to the end of the line. An integrity check that fails for
  the wrong reason is no better than one that passes for the wrong reason,
  because the next person learns to ignore it.
- **On a Windows machine set up for Android, three tests failed for the
  machine.** Found on the first Windows laptop, 2026-10-22. Git for Windows
  puts only `Git\cmd` on PATH, so every fake command — they run under Git's
  `sh` — failed with "a fake command needs sh on PATH": put
  `C:\Program Files\Git\usr\bin` on PATH for `go test`. `python3` there
  is the Microsoft Store's placeholder, which exits 9009 saying Python is not
  installed, while python.org's installer provides `python` alone; the plist
  and codegen tests now look for a Python that runs, and since 2026-10-28
  so do the checks: `lib.sh` gives a check a `python3` that runs `python`
  when the placeholder is all there is. And doctor's
  empty-machine test emptied PATH and `ANDROID_HOME` but not the home
  directory, where Android Studio puts the SDK, so it found adb there; it
  now hides `HOME` and `USERPROFILE` too. GitHub's Windows runner has none
  of the three.
- **`brew install --cask dotnet-sdk` exits 0 after failing.** It needs `sudo`
  to run the `.pkg` installer, there is no TTY in an agent session, and the
  cask purges itself and returns success. Nothing is installed and nothing
  says so. The official `dotnet-install.sh` installs to `~/.dotnet` with no
  administrator rights and is what `clients/dotnet/README.md` points at. Same
  shape as the Xcode trap above, and the same shape as every device tool here:
  **the exit code is not the result.**
- **The iOS 27 simulators cannot show the Allow Paste prompt.** Measured
  2026-11-03 on the iOS 27.0 (iPhone 18 Pro) and 27.1 (iPhone Duo)
  runtimes: `pasted` decides the read needs the user ("Paste requires user
  authorization. Prompting..."), SpringBoard refuses to post its alert
  ("Entitlement com.apple.springboard.CFUserNotification is required"),
  and the app's read fails as `PBErrorDomain Code=13`, an empty string with
  nothing on the screen. Not the seeding: text copied with Settings' own
  Copy did the same, and a `simctl pbcopy` round trip reads back. Not the
  app: MobiumApp on Expo SDK 57 and 58 alike, fresh installs. The iOS 26.5
  runtime prompts, and `dialogs.sh` passes its paste step there. So
  `dialogs.sh` reports the step NOT CHECKED on that log line only, and
  fails on any other missing prompt. A real iPhone is not measured: its
  clipboard cannot be seeded from outside, and the step is skipped there.

- **Overwriting a binary in place on macOS gets it killed.** Copying a new
  `mobium` over the old file in a macOS virtual machine made the next launch
  exit 137: the kernel's cached code signature no longer matched, and the
  crash report said "Code Signature Invalid". Remove the file, then copy.
- **`osascript` driving another app over SSH waits for a prompt nobody sees.**
  "sshd-keygen-wrapper wants access to control TextEdit" came up on the
  virtual machine's screen, `osascript` waited on it with no timeout, and the
  prompt took the keyboard (413). `desktop.sh` sends no Apple Events.

---
