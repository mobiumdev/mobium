#!/bin/sh
# An app list holds a link to the app it would open in (CHALLENGES 434).
#
# Under an app list a link names no app, and a web link opened in the
# browser, reported done. Here, with the list set to Morpho Market:
#
# - launching Settings is refused;
# - a web link is refused, on Android because it would open in another app,
#   on iOS because which app is not known before it opens;
# - each refusal leaves the store in front;
# - on Android the store's own link, mobiumshop://reset, opens and empties
#   the cart; on iOS it is refused like any link.
#
#   docs/checks/app-list.sh <android-emulator | ios-simulator>
#
# Needs Morpho Market (dev.mobium.shop) installed. Its cart is emptied.
set -e
DEV="$1"
if [ -z "$DEV" ]; then echo "usage: $0 <android-emulator | ios-simulator>" >&2; exit 2; fi
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
case "$DEV" in
  ????????-????????????????) echo "use a simulator: this check empties the store's cart" >&2; exit 2 ;;
  *-*-*-*-*) KIND=ios; SETTINGS=com.apple.Preferences ;;
  emulator-*) KIND=android; SETTINGS=com.android.settings ;;
  *) echo "use an emulator: this check empties the store's cart" >&2; exit 2 ;;
esac
check_lock "$DEV"
APP=dev.mobium.shop
M="$ROOT/bin/mobium --device $DEV"
L="env MOBIUM_APPS=$APP $M"
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-12s %-58s ok\n' "$1" "$2"; }
echo "--- $DEV"

$M launch "$APP" >/dev/null || { echo "Morpho Market ($APP) is not installed" >&2; exit 2; }
$M wait testid=product_mug >/dev/null

# refused CMD... runs CMD under the list and requires not_permitted (exit 8),
# a message saying so, and the store still in front.
refused() {
  set +e
  out=$($L "$@" 2>&1)
  code=$?
  set -e
  [ "$code" = 8 ] || fail "$*: exit $code, want 8 (not_permitted): $out"
  echo "$out" | grep -q "may act only on $APP" || fail "$*: refused without saying why: $out"
  front=$($M current)
  [ "$front" = "$APP" ] || fail "$*: refused, yet $front is in front"
}

refused launch "$SETTINGS"
row "launch" "Settings refused; the store in front"

refused open "https://example.com"
if [ "$KIND" = android ]; then
  echo "$out" | grep -q "would open in" || fail "web link: not refused by the app it opens in: $out"
  row "web link" "refused: it would open in another app"
else
  echo "$out" | grep -q "cannot tell" || fail "web link: not refused as unknown: $out"
  row "web link" "refused: the app is not known before it opens"
fi

$M tap testid=product_mug >/dev/null
$M tap testid=addToCart >/dev/null
$M text | grep -q "Cart, 0 items" && fail "the mug was not added, so the reset tests nothing"
$L open "mobiumshop://reset" >/dev/null || fail "the store's own link was refused"
for _ in 1 2 3 4 5; do
  $M text | grep -q "Cart, 0 items" && break
  sleep 1
done
$M text | grep -q "Cart, 0 items" || fail "mobiumshop://reset was allowed but the cart was not emptied"
row "own link" "mobiumshop://reset opened in the store; the cart emptied"

if [ "$KIND" = ios ]; then
  # A scheme Maps declares resolves to Maps, and is refused by name.
  refused open "maps://?q=coffee"
  echo "$out" | grep -q "would open in com.apple.Maps" || fail "maps link: not refused as opening in Maps: $out"
  row "other link" "maps:// refused: it would open in Maps"
fi
echo "--- passed"
