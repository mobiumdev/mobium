#!/bin/sh
# A desktop: the macos driver on a SwiftUI app, or the windows one on a WPF
# app.
#
# Builds MobiumDesk (desktop-app.swift with swiftc, or desktop-app.cs with the
# C# compiler that ships with Windows), then drives it through
# every path the driver adds. Each step has its control:
#   - map lists the login and the window's own buttons, and not a row the
#     list has scrolled out of view;
#   - a tap is counted by the app, twice;
#   - fill is read back, and a password by its caret; a second fill after
#     the first proves no modifier was left held (CHALLENGES 412);
#   - a wrong password is refused by the app before the right one passes;
#   - under a sheet a tap is refused and the counter does not move, then
#     app_alert and a dialog rule answer it (CHALLENGES 414);
#   - a row out of view is scrolled to with the wheel, down and back up,
#     and a tap lands on it;
#   - an open menu's item resets the counter, a tap outside the menu is
#     refused and not counted, and its title closes it (CHALLENGES 418);
#   - a right-click opens Increment's context menu, a tap behind it is
#     refused and not counted, its item adds ten, and escape closes it;
#   - a double click opens the file once, and two single clicks do not;
#   - the file dragged into the tray is dropped there, and dragged elsewhere
#     is not;
#   - a hover shows the tip, which goes when the pointer leaves;
#   - cmd+shift+r (ctrl+shift+r on Windows), the Probe menu's shortcut,
#     resets the counter;
#   - a screenshot is the window's PNG, and says where the window is;
#   - a trace draws a tap's dot, and the outline of what it tapped, there;
#   - stopping the app once it is closed succeeds, and on a Mac a session
#     opens it (CHALLENGES 547);
#   - on a Mac with no other window open, a wait that begins before the app
#     has a window sees it open (CHALLENGES 548).
#
# By hand, since only a person unlocks a Mac: with text on screen, run
# `sleep 5; mobium --device macos wait text=<it> --for hidden --timeout 20s` and
# lock the Mac. It says the Mac is locked, not that the text is hidden
# (CHALLENGES 549).
#
# This moves the real pointer and types on the real keyboard: leave the
# computer alone until the check ends. On Windows, run it in Git Bash on the
# signed-in user's unlocked desktop.
#
#   docs/checks/desktop.sh macos|windows
set -e
DEV="$1"
if [ -z "$DEV" ]; then echo "usage: $0 macos|windows" >&2; exit 2; fi
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
case "$DEV" in
  windows) APP=MobiumDesk.exe KEYS=ctrl+shift+r ;;
  *) APP=dev.mobium.desk KEYS=cmd+shift+r ;;
esac
case "$DEV" in macos|windows) ;; *) check_platform macos "$DEV" ;; esac
check_lock "$DEV"
M="$ROOT/bin/mobium --device $DEV"

fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf "  %-10s ok — %s\n" "$1" "$2"; }
count() { $M text | sed -n 's/^Count: //p'; }
# want_count N MESSAGE waits for the app to show Count: N. An action returns
# when it is sent, before SwiftUI redraws.
want_count() {
  $M wait "text=Count: $1" --timeout 5s >/dev/null || fail "$2 (Count is $(count), want $1):
$($M map 2>&1)"
}

WORK="$CHECK_TMP"
if [ "$DEV" = windows ]; then
  # The compiler that ships with Windows, so nothing has to be installed.
  NET=""
  for d in FrameworkArm64 Framework64 Framework; do
    [ -x "/c/Windows/Microsoft.NET/$d/v4.0.30319/csc.exe" ] && { NET="/c/Windows/Microsoft.NET/$d/v4.0.30319"; break; }
  done
  [ -n "$NET" ] || { echo "no C# compiler in C:\\Windows\\Microsoft.NET" >&2; exit 2; }
  EXE="$(cygpath -w "$WORK/$APP")"
  "$NET/csc.exe" -nologo -target:winexe -out:"$EXE" -lib:"$(cygpath -w "$NET/WPF")" \
    -r:WindowsBase.dll -r:PresentationCore.dll -r:PresentationFramework.dll -r:System.Xaml.dll \
    "$(cygpath -w "$ROOT/docs/checks/desktop-app.cs")" || fail "the app did not compile"
else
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
fi

echo "--- $DEV"
$M terminate $APP >/dev/null 2>&1 || true
if [ "$DEV" = windows ]; then
  $M launch "$EXE" >/dev/null || fail "MobiumDesk did not start"
else
  # The first open registers the bundle, so app_launch can find it by id.
  open "$BUNDLE"
fi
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
$M click testid=increment >/dev/null
$M click testid=increment >/dev/null
want_count $((before + 2)) "two taps on Increment did not count"
row "tap" "two taps, counted by the app"

$M fill testid=username mobium >/dev/null || fail "fill username was not confirmed"
$M fill testid=password wrong >/dev/null || fail "fill password was not confirmed"
$M click 'label=Sign In,role=button' >/dev/null
$M wait 'text=Wrong username or password' --timeout 5s >/dev/null || fail "a wrong password was not refused by the app"
$M fill testid=password hunter2 >/dev/null || fail "a second fill of the password was not confirmed"
$M click 'label=Sign In,role=button' >/dev/null
$M wait 'text=Signed in as mobium' --timeout 5s >/dev/null || fail "the right password did not sign in"
row "fill" "read back, the password by its caret; wrong refused, right signed in"

# While the sheet is up, text reads only the sheet, so the count is read
# before it opens and after it closes.
before=$(count)
[ -n "$before" ] || fail "no count to compare"
$M click testid=show-sheet >/dev/null
$M wait 'testid=dismiss' --timeout 5s >/dev/null || fail "the sheet did not open"
if out=$($M click testid=increment 2>&1); then fail "a tap under the sheet was not refused: $out"; fi
echo "$out" | grep -qF '"A sheet"' || fail "the refusal does not name the sheet: $out"
$M alert | grep -qF '"Dismiss"' || fail "app_alert does not list the sheet's Dismiss"
$M alert --button Dismiss >/dev/null || fail "app_alert could not press Dismiss"
$M alert | grep -qF "no dialog" || fail "the sheet is still up after Dismiss"
want_count "$before" "a refused tap moved Count"
row "sheet" "a tap under it refused and not counted; app_alert read and answered it"

before=$(count)
$M click testid=show-sheet >/dev/null
$M wait 'testid=dismiss' --timeout 5s >/dev/null || fail "the sheet did not open again"
$M dialogs --when "A sheet" --press Dismiss >/dev/null
out=$($M click testid=increment) || fail "the rule did not clear the way: $out"
$M dialogs --clear >/dev/null
echo "$out" | grep -qF 'pressed "Dismiss"' || fail "the tap does not say the rule answered: $out"
want_count $((before + 1)) "the tap after the rule did not count"
row "rule" "a dialog rule answered the sheet on the way, and the tap counted"

$M map | grep -qF "Row 35" && fail "Row 35 is in map before any scroll"
out=$($M scroll-to "text=Row 35" 2>&1) || fail "scroll-to did not bring Row 35 into view: $out
$($M map 2>&1)"
$M map | grep -qF "Row 35 (button)" || fail "Row 35 is not in map after scroll-to"
$M click "text=Row 35" >/dev/null || fail "a tap on Row 35 was refused"
out=$($M scroll-to "text=Row 2" --direction up 2>&1) || fail "scroll-to up did not bring Row 2 back: $out"
$M map | grep -qF "Row 35" && fail "Row 35 is still in map after scrolling back up"
row "scroll" "the wheel brought Row 35 in and Row 2 back, and a tap landed"

[ "$(count)" != 0 ] || $M click testid=increment >/dev/null
before=$(count)
[ "$before" != 0 ] || fail "no count to reset"
$M click label=Probe >/dev/null
$M wait "label=Reset Counter" --timeout 5s >/dev/null || fail "the Probe menu did not open"
if out=$($M click testid=increment 2>&1); then fail "a tap outside the open menu was not refused: $out"; fi
echo "$out" | grep -qF '"Probe" menu is open' || fail "the refusal does not name the menu: $out"
$M click "label=Reset Counter" >/dev/null || fail "Reset Counter was refused"
want_count 0 "Reset Counter did not reset Count from $before"
$M click label=Probe >/dev/null
$M wait "label=Reset Counter" --timeout 5s >/dev/null || fail "the Probe menu did not open again"
$M click label=Probe >/dev/null
$M wait "label=Reset Counter" --for hidden --timeout 5s >/dev/null || fail "the menu's title did not close it"
$M click testid=increment >/dev/null
want_count 1 "a tap after the menu closed did not count"
row "menu" "its item acted, a tap outside it refused, and its title closed it"

before=$(count)
$M click testid=increment --button right >/dev/null || fail "the right-click was refused"
$M wait "label=Add Ten" --timeout 5s >/dev/null || fail "the context menu did not open"
if out=$($M click testid=show-sheet 2>&1); then fail "a tap behind the context menu was not refused: $out"; fi
echo "$out" | grep -qF "context menu is open" || fail "the refusal does not say a context menu is open: $out"
$M click "label=Add Ten" >/dev/null || fail "Add Ten was refused"
want_count $((before + 10)) "Add Ten did not add ten to $before"
$M click testid=increment --button right >/dev/null
$M wait "label=Add Ten" --timeout 5s >/dev/null || fail "the context menu did not open again"
$M press escape >/dev/null || fail "escape was refused"
$M wait "label=Add Ten" --for hidden --timeout 5s >/dev/null || fail "escape did not close the context menu"
row "context" "a right-click opened it, a tap behind it refused, Add Ten counted, escape closed it"

shows() { $M wait "text=$1" --timeout 5s >/dev/null || fail "$2:
$($M map 2>&1)"; }
$M click testid=file >/dev/null || fail "a click on the file was refused"
sleep 1
$M click testid=file >/dev/null
sleep 1
shows "Opened: 0" "two single clicks opened the file"
out=$($M click testid=file --double) || fail "the double click was refused: $out"
echo "$out" | grep -qF "double-clicked" || fail "the answer does not say double-clicked: $out"
shows "Opened: 1" "a double click did not open the file"
row "double" "a double click opened the file once; two single clicks did not"

$M drag testid=file testid=help >/dev/null || fail "the drag to Help was refused"
sleep 1
shows "Dropped: 0" "a drag that missed the tray was dropped in it"
$M drag testid=file testid=tray >/dev/null || fail "the drag to the tray was refused"
shows "Dropped: 1" "the file dragged to the tray was not dropped there"
row "drag" "the file dropped in the tray, and not when let go elsewhere"

$M hover testid=file >/dev/null || fail "the hover was refused"
$M wait testid=tip --for hidden --timeout 5s >/dev/null || fail "the tip shows before the pointer is on Help"
$M hover testid=help >/dev/null || fail "the hover on Help was refused"
$M wait testid=tip --timeout 5s >/dev/null || fail "a hover on Help did not show the tip"
$M hover testid=file >/dev/null
$M wait testid=tip --for hidden --timeout 5s >/dev/null || fail "the tip stayed after the pointer left"
row "hover" "the tip came with the pointer and went with it"

[ "$(count)" != 0 ] || fail "no count for the shortcut to reset"
$M press $KEYS >/dev/null || fail "$KEYS was refused"
want_count 0 "$KEYS did not reset the counter"
row "shortcut" "$KEYS, the menu's shortcut, reset the counter"

$M screenshot -o "$WORK/shot.png" >/dev/null || fail "screenshot was refused"
file "$WORK/shot.png" | grep -q "PNG image data" || fail "the screenshot is not a PNG"
# The picture is the window, and a tap's point is the screen's: the answer
# says where the window is, and a field is inside the picture put there.
$M --json screenshot -o "$WORK/shot.png" > "$WORK/shot.json"
$M --json find testid=username > "$WORK/field.json"
python3 - "$WORK/shot.png" "$WORK/shot.json" "$WORK/field.json" <<'EOF' || fail "the picture and the elements do not line up"
import json, struct, sys
w, h = struct.unpack(">II", open(sys.argv[1], "rb").read(24)[16:])
def find(v, key):
    if isinstance(v, dict):
        return v[key] if key in v else next((r for r in (find(x, key) for x in v.values()) if r), None)
    return next((r for r in (find(x, key) for x in v) if r), None) if isinstance(v, list) else None
at, b = find(json.load(open(sys.argv[2])), "window_at"), find(json.load(open(sys.argv[3])), "bounds")
print("  window at", at, "picture", w, "x", h, "field", b)
sys.exit(not (at and (at["x"] or at["y"]) and at["x"] < b["x1"] and b["x2"] < at["x"] + w
              and at["y"] < b["y1"] and b["y2"] < at["y"] + h))
EOF
row "shot" "the window, as a PNG, and where it is on the screen"

$M trace start >/dev/null || fail "trace start was refused"
$M map >/dev/null
$M tap testid=username >/dev/null || fail "a traced tap was refused"
$M trace stop -o "$WORK/trace.zip" >/dev/null || fail "trace stop was refused"
python3 - "$WORK/trace.zip" "$WORK/field.json" "$WORK/shot.json" <<'EOF' || fail "the trace draws the tap somewhere else"
import json, sys, zipfile
events = [json.loads(l) for l in zipfile.ZipFile(sys.argv[1]).read("trace.trace").decode().splitlines()]
def find(v, key):
    if isinstance(v, dict):
        return v[key] if key in v else next((r for r in (find(x, key) for x in v.values()) if r), None)
    return next((r for r in (find(x, key) for x in v) if r), None) if isinstance(v, list) else None
b, at = find(json.load(open(sys.argv[2])), "bounds"), find(json.load(open(sys.argv[3])), "window_at")
frame = [e for e in events if e["type"] == "screencast-frame"][-1]
dot = [e["point"] for e in events if e["type"] == "input"][-1]
x1, y1, x2, y2 = b["x1"] - at["x"], b["y1"] - at["y"], b["x2"] - at["x"], b["y2"] - at["y"]
outline = "left:%.3f%%;top:%.3f%%;" % (x1 * 100 / frame["width"], y1 * 100 / frame["height"])
drawn = outline in json.dumps([e for e in events if e["type"] == "frame-snapshot"][-1])
print("  dot", dot, "field", [x1, y1, x2, y2], "outline there:", drawn)
sys.exit(not (drawn and x1 < dot["x"] < x2 and y1 < dot["y"] < y2))
EOF
row "trace" "the tap's dot and its field's outline, on the picture"

$M terminate $APP >/dev/null || fail "terminate was refused"
$M terminate $APP >/dev/null || fail "terminate was refused with the app closed"
if [ "$DEV" = macos ]; then
  $M session start --app $APP >/dev/null || fail "a session did not open the closed app"
  $M wait testid=increment --timeout 5s >/dev/null || fail "the session opened, and the app did not"
  $M session end >/dev/null || fail "the session did not end"
  $M terminate $APP >/dev/null || fail "terminate was refused"
fi
row "closed" "stopped again without an error, and on a Mac a session opened it"

if [ "$DEV" = macos ]; then
  if $M map 2>&1 | grep -q "no app has a window on screen"; then
    $M wait testid=increment --for hidden --timeout 2s >/dev/null || fail "a wait for a button to go failed with no window on screen"
    (sleep 2; open "$BUNDLE") &
    $M wait testid=increment --timeout 15s >/dev/null || fail "a wait did not go on until the app opened"
    wait
    $M terminate $APP >/dev/null || fail "terminate was refused"
    row "empty" "a wait began with no window on screen, and saw the app open"
  else
    echo "  empty      NOT RUN: another app has a window on screen; close them all, or run it over SSH"
  fi
fi
echo "PASS"
