# Tests

Mobium's own tests of MobiumApp, run by `mobium test` — and the suite that
holds the runner to its word. The format is in the
[test runner guide](../docs/guides/test-runner.md).

```sh
cd tests
mobium test --project android                       # emulator-5554; edit mobium.config.json for another serial
MOBIUM_IOS_DEVICE=<simulator-udid> mobium test      # and an iOS simulator
mobium test --reporter list,junit,html && mobium show-report
mobium test --ui --open                             # pick, run and watch on a page
```

- `mobiumapp/` is the suite: the Login and Form Demos — the Form in the
  step shorthand, the Login in the long form — each test from a
  freshly launched app. The Login's refusals are one test over three cases
  (`"each"`), each with its own message.
- `audio/` hears MobiumApp's Audio Demo and asserts it at each capture's
  stop. An Android emulator only, so it is not under `mobiumapp/`: run it
  with `mobium test audio --project android`.
- `controls/` are for the runner, not the app, and are not run by default:
  `must-fail.test.json` must fail, every test of it, and `flaky.test.json`
  must pass only on a retry, from cleared app data, and `soft.test.json`
  must fail with two soft failures and still reach its last step, and
  `audio-must-fail.test.json` must fail both its tests, each saying what
  was heard, with its capture saved — `docs/checks/audio.sh` runs it.
  `docs/checks/test-runner.sh` runs the first three and says whether they did.
- `mobium.config.json` names the projects. The iOS one takes its device from
  `MOBIUM_IOS_DEVICE`: a simulator's id is one Mac's, and a phone's is
  somebody's, so neither is written here.
