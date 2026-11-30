#!/bin/sh
# Taps on a page zoomed in and panned (CHALLENGES 433).
#
# Chrome's rectangles are the layout viewport's, and a page zoomed and panned
# shows part of it: a tap on one button went to the button now drawn where
# it had been, reported done. The page here loads at twice its size, is
# panned sideways by a drag, and each of four buttons, on and off the part
# shown, is tapped; the page's own handler must say that button each time.
# In Safari a tap it cannot place is refused, and may be; one that reaches
# another button fails the check on both platforms.
#
#   docs/checks/zoomed-page.sh <android-emulator | ios-simulator>
#
# The page is the check's own, served on the Mac: an emulator reaches it
# through adb reverse, a simulator on the Mac's own loopback. A real iPhone
# cannot reach the Mac's loopback and is refused; an Android phone's browser
# is its owner's, so it needs ALLOW_PHONE=1. Needs python3 on the Mac.
set -e
DEV="$1"
if [ -z "$DEV" ]; then echo "usage: $0 <android-emulator | ios-simulator>" >&2; exit 2; fi
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
case "$DEV" in
  *-*-*-*-*) KIND=ios ;;
  ????????-????????????????) echo "a real iPhone cannot reach this Mac's loopback; use a simulator" >&2; exit 2 ;;
  emulator-*) KIND=android ;;
  *) [ -n "${ALLOW_PHONE:-}" ] || { echo "a phone's browser is its owner's: run with ALLOW_PHONE=1" >&2; exit 2; }
     KIND=android ;;
esac
check_lock "$DEV"
M="$ROOT/bin/mobium --device $DEV"
PORT=18892
TOKEN="zoomed$$"
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-12s %-58s ok\n' "$1" "$2"; }
echo "--- $DEV"

TMP=$(mktemp -d)
PID=
cleanup() {
  [ -n "$PID" ] && { kill "$PID" 2>/dev/null || true; wait "$PID" 2>/dev/null || true; }
  $M context NATIVE_APP >/dev/null 2>&1 || true
  if [ "$KIND" = android ]; then adb -s "$DEV" reverse --remove "tcp:$PORT" >/dev/null 2>&1 || true; fi
  rm -rf "$TMP"
}
at_exit cleanup

cat > "$TMP/zoomed.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=2"><title>Zoomed</title></head>
<body style="font-size:20px;margin:8px"><h1>Zoomed page</h1>
<div style="display:flex;justify-content:space-between"><button onclick="out.textContent='left'">Left one</button>
<button onclick="out.textContent='middle'">Middle one</button><button onclick="out.textContent='right'">Right one</button></div>
<div style="height:200px"></div>
<div style="display:flex;justify-content:space-between"><button onclick="out.textContent='low left'">Low left</button>
<button onclick="out.textContent='low right'">Low right</button></div>
<p id="out">nothing yet</p></body></html>
EOF
python3 -I -m http.server "$PORT" --bind 127.0.0.1 --directory "$TMP" >/dev/null 2>&1 & PID=$!
sleep 1
if [ "$KIND" = android ]; then adb -s "$DEV" reverse "tcp:$PORT" "tcp:$PORT" >/dev/null; fi

$M open "http://localhost:$PORT/zoomed.html?$TOKEN" >/dev/null
if [ "$KIND" = android ]; then
  for b in "Stay signed out" "No thanks"; do $M tap "text=\"$b\"" >/dev/null 2>&1 || true; done
fi
ctx=
for _ in 1 2 3 4 5 6 7 8 9 10; do
  ctx=$($M contexts 2>/dev/null | grep "$TOKEN" | awk '{print $1}' | head -1)
  [ -n "$ctx" ] && break
  sleep 1
done
[ -n "$ctx" ] || fail "the page never became a context"

# Pan sideways by a drag across the middle of the screen.
size=$($M screen 2>/dev/null | grep -o '[0-9]*x[0-9]*' | head -1)
w=${size%x*}; h=${size#*x}
[ -n "$w" ] && [ -n "$h" ] || fail "the screen's size could not be read: $size"
$M swipe $((w * 5 / 6)) $((h / 2)) $((w / 6)) $((h / 2)) >/dev/null
sleep 1
$M context "$ctx" >/dev/null
view=$($M eval 'JSON.stringify([visualViewport.scale, Math.round(visualViewport.offsetLeft)])' | tr -d '"')
case "$view" in \[1,*) fail "the page is not zoomed, so nothing here is tested: $view" ;; esac
case "$view" in *,0\]) fail "the drag did not pan the zoomed page, so nothing here is tested: $view" ;; esac
row "zoomed" "scale and pan $view"

for pair in "Middle one:middle" "Left one:left" "Right one:right" "Low left:low left"; do
  b=${pair%%:*}; want=${pair#*:}
  before=$($M text | grep -E '^(left|middle|right|low left|low right|nothing yet)$' | head -1)
  if ! out=$($M tap "text=\"$b\"" 2>&1); then
    # Safari zoomed and panned may show too little text to place the page,
    # and refuses rather than guess. A refusal is allowed there; a tap
    # reported done that reached another button never is.
    [ "$KIND" = ios ] || fail "$b: the tap was refused: $out"
    got=$($M text | grep -E '^(left|middle|right|low left|low right|nothing yet)$' | head -1)
    [ "$got" = "$before" ] || fail "$b: refused, yet the page changed to \"$got\""
    row "$b" "refused, as Safari could not place it; nothing touched"
    continue
  fi
  got=$($M text | grep -E '^(left|middle|right|low left|low right|nothing yet)$' | head -1)
  [ "$got" = "$want" ] || fail "$b: $out, and the page got \"$got\""
  row "$b" "reached it"
done
echo "--- passed"
