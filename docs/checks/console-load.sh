#!/bin/sh
# A page's console from the start of every load: what a page logs and throws
# while it loads, after a link and after a reload, is read back by `logs`
# (CHALLENGES 427).
#
# - entered, the log is emptied, and a link is followed to a page that logs
#   an error and throws in its own scripts as it loads: both are read back;
# - the page reloaded, both are read back again;
# - a warning logged after that is read back, so capture goes on after a load.
#
#   docs/checks/console-load.sh <android-emulator | ios-simulator>
#
# The pages are the check's own, served on the Mac: an emulator reaches them
# through adb reverse, a simulator on the Mac's own loopback. Opened in
# Chrome or Safari. A real iPhone cannot reach the Mac's loopback and is
# refused; an Android phone's browser is its owner's, so it needs
# ALLOW_PHONE=1. Needs python3 on the Mac.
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
PORT=18897
TOKEN="console$$"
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

cat > "$TMP/first.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>First</title></head>
<body style="font-size:22px"><h1>First</h1><a id="next" href="second.html">Second page</a></body></html>
EOF
cat > "$TMP/second.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Second</title>
<script>console.error("load-time error 123");</script></head>
<body style="font-size:22px"><h1>Second</h1>
<script>throw new Error("thrown at load 456");</script></body></html>
EOF
python3 -I -m http.server "$PORT" --bind 127.0.0.1 --directory "$TMP" >/dev/null 2>&1 & PID=$!
sleep 1
if [ "$KIND" = android ]; then adb -s "$DEV" reverse "tcp:$PORT" "tcp:$PORT" >/dev/null; fi

$M open "http://localhost:$PORT/first.html?$TOKEN" >/dev/null
# Chrome's first run asks about an account before it shows the page.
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
$M context "$ctx" >/dev/null
$M logs >/dev/null

loaded() {
  got=$($M logs)
  echo "$got" | grep -q "load-time error 123" || fail "$1: the error logged while loading is not read back: $got"
  echo "$got" | grep -q "thrown at load 456" || fail "$1: the error thrown while loading is not read back: $got"
}
$M tap 'text="Second page"' >/dev/null
sleep 2
loaded "after a link"
row "link" "the next page's load-time error and throw are read back"

$M eval 'location.reload(); "reloading"' >/dev/null
sleep 2
loaded "after a reload"
row "reload" "both read back again"

$M eval 'console.warn("later 789"); "warned"' >/dev/null
$M logs | grep -q "later 789" || fail "a warning after the load was not read back"
row "after" "a warning logged later is read back"
echo "--- passed"
