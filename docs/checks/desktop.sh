#!/bin/sh
# macOS: the macos driver on a SwiftUI app, inside a macOS virtual machine.
#
# Builds MobiumDesk (desktop-app.swift) with swiftc, then drives it through
# every path the driver adds. Each step has its control:
#   - map lists the login and the window's own buttons, and not a row the
#     list has scrolled out of view;
#   - a tap is counted by the app, twice;
#   - fill is read back, and a password by its caret; a second fill after
#     the first proves no modifier was left held (CHALLENGES 412);
#   - a wrong password is refused by the app before the right one passes;
#   - under a sheet a tap is refused and the counter does not move, then
#     app_alert and a dialog rule answer it (CHALLENGES 414);
#   - a screenshot is the window's PNG.
#
# The Mac MUST be a virtual machine, or MOBIUM_DESKTOP_HOST=1 must be set:
# this moves the real pointer and types on the real keyboard.
#
#   docs/checks/desktop.sh macos
set -e
DEV="$1"
if [ -z "$DEV" ]; then echo "usage: $0 macos" >&2; exit 2; fi
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
check_platform macos "$DEV"
check_lock "$DEV"
M="$ROOT/bin/mobium --device $DEV"
APP=dev.mobium.desk

fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf "  %-10s ok — %s\n" "$1" "$2"; }
count() { $M text | sed -n 's/^Count: //p'; }

WORK="$CHECK_TMP"
BUNDLE="$WORK/MobiumDesk.app"
mkdir -p "$BUNDLE/Contents/MacOS"
swiftc -O -parse-as-library -o "$BUNDLE/Contents/MacOS/MobiumDesk" "$ROOT/docs/checks/desktop-app.swift"
cat > "$BUNDLE/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>$APP</string>
<key>CFBundleName</key><string>MobiumDesk</string>
<key>CFBundleExecutable</key><string>MobiumDesk</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>NSPrincipalClass</key><string>NSApplication</string>
</dict></plist>
EOF
codesign -s - --force "$BUNDLE" 2>/dev/null

echo "--- $DEV"
$M terminate $APP >/dev/null 2>&1 || true
# The first open registers the bundle, so app_launch can find it by id.
open "$BUNDLE"
$M wait 'testid=username' --timeout 15s >/dev/null || fail "MobiumDesk did not show its login:
$($M map 2>&1)"

out=$($M map) || fail "map: $out"
for want in "Username (input" "password (password" "Sign In (button)" "Close (button)" "Row 1 (button)"; do
  echo "$out" | grep -qF "$want" || fail "map has no \"$want\":
$out"
done
echo "$out" | grep -qF "Row 30" && fail "map lists Row 30, which the list has not scrolled to:
$out"
row "map" "the login, the window's buttons, rows in view and none out of it"

before=$(count)
[ -n "$before" ] || fail "no count to compare"
$M tap testid=increment >/dev/null
$M tap testid=increment >/dev/null
[ "$(count)" = "$((before + 2))" ] || fail "two taps on Increment moved Count from $before to $(count)"
row "tap" "two taps, counted by the app"

$M fill testid=username mobium >/dev/null || fail "fill username was not confirmed"
$M fill testid=password wrong >/dev/null || fail "fill password was not confirmed"
$M tap 'label=Sign In,role=button' >/dev/null
$M wait 'text=Wrong username or password' --timeout 5s >/dev/null || fail "a wrong password was not refused by the app"
$M fill testid=password hunter2 >/dev/null || fail "a second fill of the password was not confirmed"
$M tap 'label=Sign In,role=button' >/dev/null
$M wait 'text=Signed in as mobium' --timeout 5s >/dev/null || fail "the right password did not sign in"
row "fill" "read back, the password by its caret; wrong refused, right signed in"

# While the sheet is up, text reads only the sheet, so the count is read
# before it opens and after it closes.
before=$(count)
[ -n "$before" ] || fail "no count to compare"
$M tap testid=show-sheet >/dev/null
$M wait 'testid=dismiss' --timeout 5s >/dev/null || fail "the sheet did not open"
if out=$($M tap testid=increment 2>&1); then fail "a tap under the sheet was not refused: $out"; fi
echo "$out" | grep -qF '"A sheet"' || fail "the refusal does not name the sheet: $out"
$M alert | grep -qF '"Dismiss"' || fail "app_alert does not list the sheet's Dismiss"
$M alert --button Dismiss >/dev/null || fail "app_alert could not press Dismiss"
$M alert | grep -qF "no dialog" || fail "the sheet is still up after Dismiss"
[ "$(count)" = "$before" ] || fail "a refused tap moved Count from $before to $(count)"
row "sheet" "a tap under it refused and not counted; app_alert read and answered it"

before=$(count)
$M tap testid=show-sheet >/dev/null
$M wait 'testid=dismiss' --timeout 5s >/dev/null || fail "the sheet did not open again"
$M dialogs --when "A sheet" --press Dismiss >/dev/null
out=$($M tap testid=increment) || fail "the rule did not clear the way: $out"
$M dialogs --clear >/dev/null
echo "$out" | grep -qF 'pressed "Dismiss"' || fail "the tap does not say the rule answered: $out"
[ "$(count)" = "$((before + 1))" ] || fail "the tap after the rule moved Count from $before to $(count)"
row "rule" "a dialog rule answered the sheet on the way, and the tap counted"

$M screenshot -o "$WORK/shot.png" >/dev/null || fail "screenshot was refused"
file "$WORK/shot.png" | grep -q "PNG image data" || fail "the screenshot is not a PNG"
row "shot" "the window, as a PNG"

$M terminate $APP >/dev/null || fail "terminate was refused"
echo "PASS"
