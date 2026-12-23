#!/bin/sh
# Typing inside a WebView, end to end: app_type fills a page's field the way
# Vibium's fill does — after the page says it can take text — and the page is
# asked what each field holds, never the tool's own report.
#
# The text input's listener mirrors it, so the check can tell "the value
# changed" from "the page heard it change". Read-only, aria-readonly and
# disabled fields must refuse, a checkbox is not a text field at all, and a
# password is confirmed by the page without ever being printed (CHALLENGES
# 119).
#
#   docs/checks/web-type.sh <serial|udid>
#
# Needs MobiumApp installed (mobiumdev/mobium-app). Runs on emulators,
# simulators and phones: nothing on the device is changed.
set -e
DEV="$1"
if [ -z "$DEV" ]; then echo "usage: $0 <serial|udid>" >&2; exit 2; fi
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
check_lock "$DEV"
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-22s %-52s ok\n' "$1" "$2"; }
APP=dev.mobium.mobiumapp

case "$DEV" in
  ????????-????????????????|*-*-*-*-*) PLATFORM=ios; M="$ROOT/bin/mobium --driver wda --device $DEV" ;;
  *)                                   PLATFORM=android; M="$ROOT/bin/mobium --device $DEV" ;;
esac
echo "--- $DEV ($PLATFORM)"
APPS=$($M apps 2>&1) || fail "could not list the apps: $APPS"
echo "$APPS" | grep -q "$APP" || fail "$APP is not installed — build it first (see mobium-app.sh's header)"
at_exit '$M context NATIVE_APP >/dev/null 2>&1; $M terminate "$APP" >/dev/null 2>&1 || true'

$M terminate "$APP" >/dev/null 2>&1 || true
$M launch "$APP" >/dev/null
$M tap testid=webviewhubBtn >/dev/null
$M scroll-to testid=webformBtn --direction down >/dev/null 2>&1 || true
$M tap testid=webformBtn >/dev/null
sleep 3
CTX=$($M contexts | awk '/^WEBVIEW_/{print $1; exit}')
[ -n "$CTX" ] || fail "no WebView context: $($M contexts 2>&1 | grep -m1 "^error:" || echo "mobium listed none for this app")"
$M context "$CTX" >/dev/null
MAP=$($M map)

ref() { r=$(echo "$MAP" | awk -v l="$1" 'index($0, l" (") {print $1; exit}'); [ -n "$r" ] || fail "\"$1\" is not in the page's map"; echo "$r"; }
field() { $M eval "formState().$1" | sed 's/^"//; s/"$//'; }

# A checkbox is named by its label, not by its value "on". Its state
# follows the role (CHALLENGES 432, 466).
echo "$MAP" | grep -qE "A checkbox \(checkbox(, (un)?checked)?\)" || fail "the checkbox is not named by its label: $(echo "$MAP" | grep checkbox)"
row "map" "names the checkbox by its label"

# --- text that shell input would mangle, exactly ---------------------------
VALUE="O'Brien & café — naïve"
$M type "$(ref "text input")" "$VALUE" >/dev/null
[ "$(field text)" = "$VALUE" ] || fail "the text field holds \"$(field text)\", not \"$VALUE\""
[ "$(field mirror)" = "mirror: $VALUE" ] || fail "the page did not hear the change: $(field mirror)"
row "text" "quotes, & and non-ASCII exactly; the page heard it"
$M type "$(ref "email input")" "a@b.co" >/dev/null
[ "$(field email)" = "a@b.co" ] || fail "the email field holds \"$(field email)\""
$M type "$(ref "notes")" "two words" >/dev/null
[ "$(field area)" = "two words" ] || fail "the textarea holds \"$(field area)\""
row "email, textarea" "hold what was typed"

# --- type adds, fill replaces, as Vibium's do -------------------------------
$M type "$(ref "notes")" " more" >/dev/null
[ "$(field area)" = "two words more" ] || fail "type did not add to the textarea: \"$(field area)\""
$M fill "$(ref "notes")" "replaced" >/dev/null
[ "$(field area)" = "replaced" ] || fail "fill did not replace the textarea: \"$(field area)\""
row "type, fill" "type added to the field, fill replaced it"

# --- clearing ------------------------------------------------------------
SAID=$($M type "$(ref "notes")" "")
echo "$SAID" | grep -q "cleared" || fail "an empty type did not say it cleared: $SAID"
[ -z "$(field area)" ] || fail "the textarea still holds \"$(field area)\" after clearing"
row "clear" "empty text clears the field"

# --- fields that must refuse ---------------------------------------------
refuse() { # refuse <label> <check> <reason words>
  if SAID=$($M type "$(ref "$1")" "nope" 2>&1); then fail "\"$1\" took text: $SAID"; fi
  echo "$SAID" | grep -q "failed check $2" || fail "\"$1\" was refused for the wrong reason: $SAID"
  echo "$SAID" | grep -q "$3" || fail "\"$1\"'s refusal does not say \"$3\": $SAID"
}
refuse "fixed" editable "readonly"
[ "$(field readonly)" = "fixed" ] || fail "the read-only field changed to \"$(field readonly)\""
refuse "aria-readonly" editable "aria-readonly"
refuse "disabled" enabled "disabled"
refuse "A checkbox" editable "not a text field"
row "refusals" "read-only, aria-readonly, disabled, checkbox"

# --- a password, confirmed and never printed ------------------------------
SECRET="s3cret!"
SAID=$($M type "$(ref "password")" "$SECRET")
echo "$SAID" | grep -q "$SECRET" && fail "the result printed the password: $SAID"
echo "$SAID" | grep -q "not echoed" || fail "the result does not say the password was not echoed: $SAID"
[ "$($M eval "passwordIs('$SECRET')")" = "true" ] || fail "the password field does not hold what was typed"
SAID=$($M map; $M find css=input; $M map --json)
echo "$SAID" | grep -q "$SECRET" && fail "map or find printed the password the field holds"
row "password" "confirmed by the page, not echoed, and not in the map"

# --- with the keyboard up --------------------------------------------------
# A tap on a field raises the keyboard, which shrinks the page's viewport and
# not the WebView; every action after it was refused as "the page does not
# fill its host", the check written for mobile Safari (CHALLENGES 230). Each
# tap here must land on its field, as the page's focus says.
focused() { $M eval "(() => { const a = document.activeElement; return a ? (a.getAttribute('data-testid') || a.id || a.name || a.tagName) : '' })()" | tr -d '"'; }
$M tap "$(ref "email input")" >/dev/null
$M tap "$(ref "text input")" >/dev/null || fail "a tap with the keyboard up was refused"
T=$(focused)
$M tap "$(ref "email input")" >/dev/null || fail "a second tap with the keyboard up was refused"
E=$(focused)
[ -n "$T" ] && [ -n "$E" ] && [ "$T" != "$E" ] || fail "taps with the keyboard up did not move focus between the fields: $T, $E"
$M fill "$(ref "email input")" "k@up.io" >/dev/null || fail "filling with the keyboard up was refused"
[ "$(field email)" = "k@up.io" ] || fail "the email field holds \"$(field email)\" after filling with the keyboard up"
row "keyboard up" "taps land on their fields, a fill goes in ($T, $E)"

echo PASS
