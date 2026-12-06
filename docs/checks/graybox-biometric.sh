#!/bin/sh
# A real phone's biometric sign-in, answered through the app's gray box:
# MobiumApp's Biometrics Demo signs in with GrayBox.authenticate, and in a
# gray-box launch of a test build (MOBIUM_GRAYBOX_BIOMETRICS=1) on a real
# phone the test answers it. Every row is held to the app's own outcome line,
# never to what the tool reports.
#
#   docs/checks/graybox-biometric.sh <serial|udid>            # a test build
#   docs/checks/graybox-biometric.sh <serial|udid> release    # a build without the flag
#
# On a test build:
#   - answered: the app says the test answers its sign-in;
#   - match:    the sign-in succeeds, and the answer says it went to the app,
#               never to the phone's sensor;
#   - nomatch:  not recognized twice, the sign-in still waiting; the third
#               locks out;
#   - cancel:   the sign-in ends canceled;
#   - silence:  a sign-in nobody answers fails after a minute, never succeeds
#               (skipped with QUICK=1);
#   - normal:   launched without the gray box, the app uses the platform's
#               prompt and app_biometric refuses, before anything is tapped.
# On a release build, the control: in a gray-box launch the app still uses
# the platform's prompt, and an answer is refused. The phone's own prompt
# comes up — cancel it on the phone; nothing here touches it, and an answer
# the owner gives it counts too.
#
# A simulator or an emulator is refused: there app_biometric presents to the
# OS itself (biometric.sh), and the library leaves the prompt to it.
#
# Nothing outside MobiumApp changes: no enrollment, no setting.
set -e
DEV="$1"; MODE="${2:-test}"
if [ -z "$DEV" ]; then echo "usage: $0 <serial|udid> [release]" >&2; exit 2; fi
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
case "$DEV" in
  emulator-*|*-*-*-*-*)
    echo "graybox-biometric.sh: $DEV is virtual; its biometrics are biometric.sh's" >&2; exit 2 ;;
esac
check_lock "$DEV"
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-9s %-62s ok\n' "$1" "$2"; }
APP=dev.mobium.mobiumapp
M="$ROOT/bin/mobium --device $DEV"
echo "--- $MODE build"

open_demo() {
  $M terminate "$APP" >/dev/null 2>&1 || true
  out=$($M launch $1 "$APP" 2>&1) || fail "launch: $out"
  $M scroll-to 'label=Biometrics Demo' >/dev/null 2>&1 || true
  $M tap 'label=Biometrics Demo' >/dev/null
  $M wait testid=bioAnsweredBy >/dev/null
}
outcome() { $M text testid=bioOutcome; }
# sign_in taps the sign-in and waits for the app to say it is waiting.
sign_in() {
  $M tap testid=bioSignIn >/dev/null
  $M wait testid=bioPending --for text --text "prompt: up, waiting" >/dev/null
}
settled() { $M wait testid=bioPending --for text --text "prompt: none" --timeout "${1:-10s}" >/dev/null; }

if [ "$MODE" = release ]; then
  open_demo --gray-box
  by=$($M text testid=bioAnsweredBy)
  [ "$by" = "answered by: the platform" ] || fail "a release build in a gray-box launch says \"$by\""
  # The phone's own sheet covers the app, so the app is not read while it is up.
  echo "    the phone's own Face ID or fingerprint prompt comes up: cancel it on the phone"
  $M tap testid=bioSignIn >/dev/null
  if out=$($M biometric match 2>&1); then fail "a release build was answered: $out"; fi
  echo "$out" | grep -q "no sign-in is asking" || fail "the refusal: $out"
  settled 120s || fail "the platform's prompt was not closed in 2 minutes"
  # Whatever the phone's own prompt answered — a cancel, or the owner's face
  # or finger — is the platform's, never the gray box's no_answer.
  o=$(outcome)
  echo "$o" | grep -q "#[0-9]*: " && ! echo "$o" | grep -q "no_answer" ||
    fail "the app's outcome after the phone's prompt: $o"
  row "control" "a gray-box launch of a release build is never answered"
  $M terminate "$APP" >/dev/null 2>&1 || true
  echo "graybox-biometric.sh: ok"
  exit 0
fi

open_demo --gray-box
by=$($M text testid=bioAnsweredBy)
[ "$by" = "answered by: the test, through the gray box" ] ||
  fail "the app says \"$by\": it is not a test build (MOBIUM_GRAYBOX_BIOMETRICS=1), or the launch was not gray-box"
row "answered" "the app says the test answers its sign-in"

sign_in
said=$($M biometric match) || fail "match: $said"
echo "$said" | grep -q "accepted — to the app, through its gray box" || fail "match said: $said"
echo "$said" | grep -q "is never presented" || fail "match did not say the sensor was not used: $said"
settled
outcome | grep -q ": success$" || fail "the app's outcome after match: $(outcome)"
row "match" "signed in; the answer says it went to the app, not the sensor"

sign_in
for i in 1 2; do
  said=$($M biometric nomatch) || fail "nomatch $i: $said"
  echo "$said" | grep -q "not recognized" || fail "nomatch $i said: $said"
  $M text testid=bioPending | grep -q "up, waiting" || fail "the sign-in ended after nomatch $i"
done
said=$($M biometric nomatch) || fail "nomatch 3: $said"
echo "$said" | grep -q "locked out" || fail "nomatch 3 said: $said"
settled
outcome | grep -q "failed (lockout)" || fail "the app's outcome after three: $(outcome)"
row "nomatch" "not recognized twice, still waiting; the third locked out"

sign_in
said=$($M biometric cancel) || fail "cancel: $said"
settled
outcome | grep -q "failed (user_cancel)" || fail "the app's outcome after cancel: $(outcome)"
row "cancel" "the sign-in ended canceled"

if [ -z "$QUICK" ]; then
  sign_in
  settled 75s || fail "a sign-in nobody answered was still waiting after 75 s"
  outcome | grep -q "failed (no_answer)" || fail "a sign-in nobody answered ended: $(outcome)"
  row "silence" "nobody answered: failed after a minute, not success"
fi

open_demo ""
by=$($M text testid=bioAnsweredBy)
[ "$by" = "answered by: the platform" ] || fail "launched normally, the app says \"$by\""
if out=$($M biometric match 2>&1); then fail "a phone without the gray box was answered: $out"; fi
echo "$out" | grep -q "nothing outside a real phone" || fail "the refusal: $out"
row "normal" "without the gray box: the platform's prompt, and a refusal"
$M terminate "$APP" >/dev/null 2>&1 || true
echo "graybox-biometric.sh: ok"
