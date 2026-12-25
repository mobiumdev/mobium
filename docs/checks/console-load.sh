#!/bin/sh
# A page's console from the start of every load: what a page logs and throws
# while it loads, after a link and after a reload, is read back by `logs`
# (CHALLENGES 427).
#
# - entered, the log is emptied, and a link is followed to a page that logs
#   an error and throws in its own scripts as it loads: both are read back;
# - the page reloaded, both are read back again;
# - a warning logged after that is read back, so capture goes on after a load;
# - a page that assigns its own window.onerror has the error it throws as it
#   loads and one thrown by a tap read back, once each, its own handler still
#   called for both, and an image that fails to load is not read as an error;
# - a page that stops every error event, and has an ErrorEvent class of its
#   own, has its error read back too (CHALLENGES 521);
# - a link followed to another site, localhost to 127.0.0.1, and then back:
#   the page answers at once, and what it logged and threw as it loaded is
#   read back (CHALLENGES 522).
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
TOKEN="console$$"
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-12s %-58s ok\n' "$1" "$2"; }
echo "--- $DEV"

TMP=$(mktemp -d)
cleanup() {
  $M context NATIVE_APP >/dev/null 2>&1 || true
  if [ "$KIND" = android ]; then adb -s "$DEV" reverse --remove "tcp:$PORT" >/dev/null 2>&1 || true; fi
  rm -rf "$TMP"
}
at_exit cleanup

cat > "$TMP/first.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>First</title></head>
<body style="font-size:22px"><h1>First</h1><a id="next" href="second.html">Second page</a><p><a href="http://127.0.0.1:__PORT__/second.html">Other site</a></p></body></html>
EOF
cat > "$TMP/second.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Second</title>
<script>console.error("load-time error 123");</script></head>
<body style="font-size:22px"><h1>Second</h1>
<script>throw new Error("thrown at load 456");</script></body></html>
EOF
cat > "$TMP/own.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Own</title>
<script>window.seen = []; window.onerror = function (m) { window.seen.push(m); return false; };</script></head>
<body style="font-size:22px"><h1>Own handler</h1><img src="missing.png" alt="">
<button id="boom" onclick="setTimeout(function () { throw new Error('own tap 654') }, 0)">Throw</button>
<script>setTimeout(function () { throw new Error("own load 321"); }, 0);</script></body></html>
EOF
cat > "$TMP/stops.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Stops</title>
<script>class ErrorEvent {} window.addEventListener("error", function (e) { e.stopImmediatePropagation(); }, true);</script></head>
<body style="font-size:22px"><h1>Stops errors</h1>
<script>setTimeout(function () { throw new Error("stopped 987"); }, 0);</script></body></html>
EOF
check_serve "$TMP"
sed "s/__PORT__/$PORT/" "$TMP/first.html" > "$TMP/first.tmp" && mv "$TMP/first.tmp" "$TMP/first.html"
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

# once <text> <what>: the text is in $got exactly once.
once() {
  n=$(echo "$got" | grep -c "$1" || true)
  [ "$n" = 1 ] || fail "$2 is read back $n times, not once: $got"
}
$M eval 'location.href = "own.html"; "going"' >/dev/null
sleep 2
got=$($M logs)
once "own load 321" "the error thrown while loading"
# A failed image has no message and no file name to look for: count instead.
n=$(echo "$got" | grep -c '^\[error\]' || true)
[ "$n" = 1 ] || fail "$n errors read back, not the one thrown; an image failed to load as well: $got"
$M tap css=#boom >/dev/null
sleep 1
got=$($M logs)
once "own tap 654" "the error a tap threw"
seen=$($M eval 'String(window.seen)')
for e in "own load 321" "own tap 654"; do
  echo "$seen" | grep -q "$e" || fail "the page's own window.onerror was not called for \"$e\": $seen"
done
row "own handler" "both errors read back once, the page's handler called"

$M eval 'location.href = "stops.html"; "going"' >/dev/null
sleep 2
got=$($M logs)
once "stopped 987" "the error of a page that stops error events"
row "stopped" "an error whose event the page stops is read back"

# host <want>: the page answers with its host, and does not take 30 s to.
host() {
  start=$(date +%s)
  got=$($M eval 'location.host' 2>&1) || fail "after a link to another site the page does not answer: $got"
  [ "$got" = "$1:$PORT" ] || fail "the page is on $got, not $1:$PORT"
  took=$(($(date +%s) - start))
  [ "$took" -lt 10 ] || fail "the page took $took s to answer after a link to another site"
}
$M eval 'location.href = "first.html"; "going"' >/dev/null
sleep 2
$M logs >/dev/null
$M tap 'text="Other site"' >/dev/null
sleep 2
host 127.0.0.1
loaded "after a link to another site"
$M eval "location.href = 'http://localhost:$PORT/second.html'; 'going'" >/dev/null
sleep 2
host localhost
loaded "after going back to the first site"
row "other site" "answers at once, load-time error and throw read back, twice"
echo "--- passed"
