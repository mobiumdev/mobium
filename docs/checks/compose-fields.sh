#!/bin/sh
# Filling Jetpack Compose fields, on Morpho Market (CHALLENGES 509).
#
#   docs/checks/compose-fields.sh <android-serial>
#
# A Compose field takes text without focus, so a fill does not tap it. What
# a person's tap would have left must still hold: Enter after a fill presses
# the field's Done, delete takes the last letter, and text is added to it.
# Judged by what the store says, not by what the command reports.
#
# Needs Morpho Market installed (mobiumdev/morpho-market). Its data is
# cleared at the start and the end.
set -e
DEV="${1:?usage: compose-fields.sh <android-serial>}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
check_platform android "$DEV"
check_lock "$DEV"
APP=dev.mobium.shop
M="$ROOT/bin/mobium --device $DEV"
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-8s %-58s ok\n' "$1" "$2"; }
echo "--- $DEV"

$M apps | grep -q "$APP" || fail "$APP is not installed — install Morpho Market first"
$M clear-data $APP >/dev/null
$M launch $APP >/dev/null
for id in product_tee size_M addToCart tab_cart; do $M tap "testid=$id" >/dev/null; done

$M fill testid=codeField WELCOME10 >/dev/null
$M wait testid=codeField --for focused --not --timeout 2s >/dev/null || fail "the fill gave the field focus"
$M keyboard | grep -q "is hidden" || fail "the fill raised the keyboard"
row "fill" "the field holds the text, with no focus and no keyboard"

$M keyboard --key enter >/dev/null
$M wait testid=codeMessage --for text --text "WELCOME10 applied" --timeout 5s >/dev/null ||
  fail "Enter after the fill did not apply the code"
row "enter" "the store applied the code"

LONG="The quick brown fox jumps over the lazy dog again and again"
$M fill testid=codeField "$LONG" >/dev/null
$M keyboard --key delete >/dev/null
$M wait testid=codeField --for value --text "${LONG%?}" --timeout 5s >/dev/null ||
  fail "delete after a long fill did not take the last letter"
row "delete" "the last letter went, not one under the click"

$M tap testid=tab_cart >/dev/null
$M fill testid=codeField WEL >/dev/null
$M keyboard --text COME10 >/dev/null
$M wait testid=codeField --for value --text WELCOME10 --timeout 5s >/dev/null || fail "text after a fill was not added to it"
row "text" "added to the field just filled"

$M clear-data $APP >/dev/null
echo "    passed"
