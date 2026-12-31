#!/bin/sh
# What an emulator command did when the console did not answer, held to Android
# (CHALLENGES 570).
#
# Appium empties ~/.emulator_console_auth_token when it sends an emulator
# command. `adb emu` then prints nothing, and the emulator still does as told.
#
#   docs/checks/console-silent.sh <emulator-serial>
#
# With the file as it was, then empty: a text is in the inbox once, a call
# rings and hangs up, and each command says so. With the file empty, adb must
# answer nothing, or the run shows nothing, and a shake, which has to read the
# sensor first, is refused naming the file. With a finger enrolled (biometric.sh
# enrolls one, and removes it) and MobiumApp installed, the finger signs in too.
#
# The file is this computer's, for every emulator on it. It is put back.
set -e
DEV="$1"
case "$DEV" in emulator-*) ;; *) echo "usage: $0 <emulator-serial>" >&2; exit 2 ;; esac
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
check_lock "$DEV"
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-14s %-56s ok\n' "$1" "$2"; }
M="$ROOT/bin/mobium --device $DEV"
ADB="${ANDROID_HOME:+$ANDROID_HOME/platform-tools/}adb -s $DEV"
TOKEN="$HOME/.emulator_console_auth_token"
APP=dev.mobium.mobiumapp
echo "--- $DEV"

[ -s "$TOKEN" ] || fail "$TOKEN is missing or empty already: delete it and restart the emulator"
cp -p "$TOKEN" "$CHECK_TMP/token"
at_exit 'cat "$CHECK_TMP/token" > "$TOKEN"'

texts() { $ADB shell content query --uri content://sms/inbox --projection body | grep -c "body=$1" || true; }
state() { $ADB shell dumpsys telephony.registry | grep -m1 -o 'mCallState=[0-9]'; }

FINGER=no
if $M biometric | grep -q '^a .*enrolled'; then FINGER=yes; fi

for file in kept empty; do
  if [ "$file" = empty ]; then
    : > "$TOKEN"
    [ -z "$($ADB emu avd name 2>&1)" ] || fail "adb still answers with the file empty, so this run shows nothing"
  fi
  text="silent-$$-$file"
  [ "$(texts "$text")" = 0 ] || fail "the inbox held $text before it was sent"
  $M sms "$text" >/dev/null || fail "$file: sms said it failed"
  sleep 1
  [ "$(texts "$text")" = 1 ] || fail "$file: the inbox holds $text $(texts "$text") times"
  row "$file" "sms: in the inbox once"
  $M call >/dev/null || fail "$file: call said it failed"
  [ "$(state)" = mCallState=1 ] || fail "$file: not ringing: $(state)"
  $M call hang >/dev/null || fail "$file: call hang said it failed"
  [ "$(state)" = mCallState=0 ] || fail "$file: still ringing: $(state)"
  row "$file" "call: rang, and hung up"
  if [ "$FINGER" = yes ]; then
    $M terminate $APP >/dev/null 2>&1 || true
    $M launch $APP >/dev/null
    $M scroll-to testid=biometricsBtn >/dev/null
    $M tap testid=biometricsBtn >/dev/null
    $M tap testid=bioSignIn >/dev/null
    $M wait 'text="Sign in to MobiumApp"' >/dev/null
    $M biometric match >/dev/null || fail "$file: biometric match said it failed"
    $M wait testid=bioOutcome --text success >/dev/null || fail "$file: the app did not sign in"
    row "$file" "biometric match: the app signed in"
  fi
done
[ "$FINGER" = yes ] || echo "    no finger is enrolled, so biometric match was not checked"

set +e; out=$($M shake 2>&1); status=$?; set -e
[ "$status" = 3 ] || fail "shake with no answer exited $status: $out"
echo "$out" | grep -q "auth_token is empty" || fail "shake does not name the file: $out"
row "empty" "shake: refused, naming the file"
echo PASS
