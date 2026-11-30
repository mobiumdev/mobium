#!/bin/sh
# Controls inside web components: a page whose input and button are in an
# open shadow root, a checkbox in a shadow root nested in it, and a button in
# a closed one. Judged by what the page received (CHALLENGES 426):
#
# - the light-DOM button is mapped, so the map works at all;
# - each control in an open root is mapped, the nested one too;
# - the closed root's button is not, since no page script can reach it;
# - a fill and a tap through the shadow root reach the page's own handler,
#   which writes what it received;
# - the nested checkbox is checked, the map says so before and after
#   (CHALLENGES 432), and checking it again changes nothing.
#
#   docs/checks/shadow-dom.sh <android-emulator | ios-simulator>
#
# The page is the check's own, served on the Mac: an emulator reaches it
# through adb reverse, a simulator on the Mac's own loopback. Opened in
# Chrome or Safari. A real iPhone cannot reach the Mac's loopback and is
# refused; an Android phone's browser is its owner's, so it needs
# ALLOW_PHONE=1. Needs python3 on the Mac.
#
# The input's text is 16px: Safari zooms into a smaller field it focuses,
# and a tap after that zoom can land off the screen, shadow root or not.
# That is its own defect, kept out of this check.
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
PORT=18898
TOKEN="shadow$$"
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

cat > "$TMP/shadow.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Shadow</title></head>
<body style="font-size:22px">
<h1>Shadow DOM</h1>
<button id="light" onclick="out.textContent='light clicked'">Light button</button>
<open-box></open-box>
<closed-box></closed-box>
<p id="out">nothing yet</p>
<script>
customElements.define('open-box', class extends HTMLElement {
  constructor() { super(); const r = this.attachShadow({mode: 'open'});
    r.innerHTML = '<input id="email" aria-label="Shadow email" style="font-size:16px"> ' +
      '<button id="go">Shadow submit</button><nested-box></nested-box>';
    r.getElementById('go').onclick = () => { out.textContent = 'shadow clicked: ' + r.getElementById('email').value; }; } });
customElements.define('nested-box', class extends HTMLElement {
  constructor() { super(); this.attachShadow({mode: 'open'}).innerHTML =
    '<label><input type="checkbox" id="agree"> Nested agree</label>'; } });
customElements.define('closed-box', class extends HTMLElement {
  constructor() { super(); this.attachShadow({mode: 'closed'}).innerHTML = '<button>Closed button</button>'; } });
</script></body></html>
EOF
python3 -I -m http.server "$PORT" --bind 127.0.0.1 --directory "$TMP" >/dev/null 2>&1 & PID=$!
sleep 1
if [ "$KIND" = android ]; then adb -s "$DEV" reverse "tcp:$PORT" "tcp:$PORT" >/dev/null; fi

$M open "http://localhost:$PORT/shadow.html?$TOKEN" >/dev/null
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

map=$($M map)
echo "$map" | grep -q "Light button (button)" || fail "the light-DOM button is not mapped, so nothing below can be judged: $map"
row "light" "the page's own button is mapped"
for want in "Shadow email (input)" "Shadow submit (button)" "Nested agree (checkbox"; do
  echo "$map" | grep -q "$want" || fail "not mapped from an open shadow root: $want"
done
row "open roots" "an input, a button and a nested checkbox are mapped"
if echo "$map" | grep -q "Closed button"; then fail "a closed shadow root's button was mapped"; fi
row "closed root" "its button is out of reach, and not mapped"

$M fill 'label="Shadow email"' "check@example.com" >/dev/null
$M tap 'label="Shadow submit"' >/dev/null
got=$($M text)
echo "$got" | grep -q "shadow clicked: check@example.com" || fail "the page did not receive the fill and the tap: $got"
row "act" "a fill and a tap reached the page's handler"

$M map | grep -q "Nested agree (checkbox, unchecked)" || fail "the map does not say the nested checkbox is unchecked"
$M set 'label="Nested agree"' | grep -q "now checked" || fail "the nested checkbox was not checked"
$M set 'label="Nested agree"' | grep -q "already checked" || fail "checking it again was not a no-op"
$M map | grep -q "Nested agree (checkbox, checked)" || fail "the map does not say the nested checkbox is checked"
row "nested" "checked, read back from the map, and checking again a no-op"
echo "--- passed"
