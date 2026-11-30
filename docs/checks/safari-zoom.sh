#!/bin/sh
# A tap in Safari after it zoomed in on a field (CHALLENGES 429).
#
# Safari zooms into a field whose text is under 16px when it takes focus, and
# pans so the field is in view. The page's text then runs off the screen to
# the left, where the native tree clips its frames to x 0, and a tap that
# placed the page by them went to x 2140 of a screen 1320 wide, reported as
# done. Three times over a fresh page:
#
# - a fill into the small field, which zooms;
# - a tap on the button beside it, which the page's own handler must receive.
#
#   docs/checks/safari-zoom.sh <ios-simulator>
#
# The page is the check's own, served on the Mac's loopback, which a
# simulator reaches and a real iPhone does not. Needs python3 on the Mac.
set -e
DEV="$1"
if [ -z "$DEV" ]; then echo "usage: $0 <ios-simulator>" >&2; exit 2; fi
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
check_platform ios "$DEV"
case "$DEV" in
  *-*-*-*-*) ;;
  *) echo "a real iPhone cannot reach this Mac's loopback; use a simulator" >&2; exit 2 ;;
esac
check_lock "$DEV"
M="$ROOT/bin/mobium --device $DEV"
PORT=18895
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-12s %-58s ok\n' "$1" "$2"; }
echo "--- $DEV"

TMP=$(mktemp -d)
PID=
cleanup() {
  [ -n "$PID" ] && { kill "$PID" 2>/dev/null || true; wait "$PID" 2>/dev/null || true; }
  $M context NATIVE_APP >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
at_exit cleanup

# The field sits 150px in, so the zoom pans the page sideways.
cat > "$TMP/zoom.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Zoom</title></head>
<body style="font-size:22px"><h1>Zoom DOM</h1><span style="display:inline-block;width:150px"></span><input id="email"
aria-label="Light email"> <button id="go" onclick="out.textContent='light clicked: '+email.value">Light submit</button>
<p id="out">nothing yet</p></body></html>
EOF
python3 -I -m http.server "$PORT" --bind 127.0.0.1 --directory "$TMP" >/dev/null 2>&1 & PID=$!
sleep 1

for run in 1 2 3; do
  token="zoom$$x$run"
  $M context NATIVE_APP >/dev/null 2>&1 || true
  $M open "http://localhost:$PORT/zoom.html?$token" >/dev/null
  ctx=
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    ctx=$($M contexts 2>/dev/null | grep "$token" | awk '{print $1}' | head -1)
    [ -n "$ctx" ] && break
    sleep 1
  done
  [ -n "$ctx" ] || fail "run $run: the page never became a context"
  $M context "$ctx" >/dev/null
  $M fill 'label="Light email"' "run$run@example.com" >/dev/null
  # The zoom is animated: it is there a moment after the fill.
  scale=1
  for _ in 1 2 3 4 5 6; do
    scale=$($M eval 'String(visualViewport.scale)' | tr -d '"')
    case "$scale" in 1|1.0) sleep 0.5 ;; *) break ;; esac
  done
  case "$scale" in 1|1.0) fail "run $run: Safari did not zoom in on the field, so nothing here is tested" ;; esac
  out=$($M tap 'label="Light submit"' 2>&1) || fail "run $run: the tap was refused: $out"
  got=$($M text)
  echo "$got" | grep -q "light clicked: run$run@example.com" || fail "run $run: $out, and the page got nothing: $got"
  row "run $run" "zoomed $scale, and the tap reached the button"
done
echo "--- passed"
