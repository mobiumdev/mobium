#!/bin/sh
# A web ref acts on the control map listed under it when others look the same,
# judged by what the page received (CHALLENGES 511):
#
# - rows whose buttons share a data-testid, and rows whose buttons have
#   nothing but the same text: the second's ref presses the second;
# - the first row taken away: its ref is refused and presses nothing, and the
#   second's still presses the second;
# - two components whose fields share an id: a fill of the second's ref
#   reaches the second, and again after it holds a value;
# - a row's checkbox given to the next row, as a list that reuses its
#   elements does: the old refs are refused and check nothing;
# - two fields with no name: a ref to one fills it twice, and is refused once
#   the page gives its element the next row's text;
# - a step hidden and the next shown, each with its Next: the hidden one's
#   ref is refused;
# - the page loaded again: the old refs to look-alikes are refused, and the
#   ref to a button there is one of works.
#
#   docs/checks/web-twins.sh <android-emulator | ios-simulator>
#
# The page is the check's own, served on the Mac: an emulator reaches it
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
TOKEN="twins$$"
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

cat > "$TMP/twins.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Twins</title></head>
<body style="font-size:20px">
<h1>Look-alikes</h1>
<p>One of a kind, and pairs that are not.</p>
<p id="mug">Mug <button data-testid="remove">Remove</button></p>
<p>Shirt <button data-testid="remove">Remove</button></p>
<p id="tea">Tea <button>Drop</button></p>
<p>Rice <button>Drop</button></p>
<my-field name="Email"></my-field><my-field name="City"></my-field>
<p id="rows"><label><input type="checkbox"><span>Mug</span></label> <label><input type="checkbox"><span>Shirt</span></label>
<label><input type="checkbox"><span>Hat</span></label></p>
<p id="tools"><input value="Hammer" style="font-size:16px"><input value="Saw" style="font-size:16px"></p>
<p id="one">One <button>Next</button></p><p id="two" style="display:none">Two <button>Next</button></p>
<p><button id="pay">Pay</button></p>
<p id="out">nothing yet</p>
<script>
document.querySelectorAll('p button').forEach(b => b.onclick = () => {
  out.textContent = b.textContent + ' ' + b.parentNode.firstChild.textContent.trim(); });
customElements.define('my-field', class extends HTMLElement {
  constructor() { super(); this.attachShadow({mode: 'open'}).innerHTML =
    '<input id="input" aria-label="' + this.getAttribute('name') + '" style="font-size:16px">'; } });
</script></body></html>
EOF
check_serve "$TMP"
if [ "$KIND" = android ]; then adb -s "$DEV" reverse "tcp:$PORT" "tcp:$PORT" >/dev/null; fi

$M open "http://localhost:$PORT/twins.html?$TOKEN" >/dev/null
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

# press <ref> <what the page must write>, or with "refused", nothing written.
press() {
  $M eval 'document.getElementById("out").textContent = "nothing yet"' >/dev/null
  out=$($M tap "$1" 2>&1) && code=0 || code=$?
  got=$($M eval 'document.getElementById("out").textContent')
  if [ "$2" = refused ]; then
    [ "$code" != 0 ] || fail "$1 was not refused; the page wrote: $got"
    echo "$out" | grep -q "app_map" || fail "the refusal of $1 does not say to map again: $out"
    [ "$got" = "nothing yet" ] || fail "$1 was refused and still pressed: $got"
  else
    [ "$code" = 0 ] || fail "$1: $out"
    [ "$got" = "$2" ] || fail "$1 pressed \"$got\", not \"$2\""
  fi
}
# ref <n> <line>: the ref of the nth mapped line that reads so.
ref() { echo "$map" | grep -F "$2" | sed -n "$1p" | awk '{print $1}'; }

map=$($M map)
press "$(ref 1 'Remove (button)')" "Remove Mug"
press "$(ref 2 'Remove (button)')" "Remove Shirt"
row "test id" "two rows with one data-testid, each its own"
press "$(ref 1 'Drop (button)')" "Drop Tea"
press "$(ref 2 'Drop (button)')" "Drop Rice"
row "same text" "two buttons with nothing else, each its own"

values='[...document.querySelectorAll("my-field")].map(f => f.getAttribute("name") + "=" + f.shadowRoot.querySelector("input").value).join(" ")'
$M fill "$(ref 1 'City (input)')" Oslo >/dev/null || fail "the second field was not filled"
got=$($M eval "$values"); [ "$got" = "Email= City=Oslo" ] || fail "a fill of City's ref left: $got"
$M fill "$(ref 1 'City (input)')" Rome >/dev/null || fail "the second field was not filled again"
got=$($M eval "$values"); [ "$got" = "Email= City=Rome" ] || fail "a second fill of City's ref left: $got"
row "same id" "the second of two fields, filled twice by one ref"

$M eval 'document.getElementById("mug").remove(); document.getElementById("tea").remove(); "gone"' >/dev/null
press "$(ref 1 'Remove (button)')" refused
press "$(ref 1 'Drop (button)')" refused
press "$(ref 2 'Remove (button)')" "Remove Shirt"
press "$(ref 2 'Drop (button)')" "Drop Rice"
row "row gone" "its ref is refused, and the other row's still its own"

$M eval '[...document.querySelectorAll("#rows span")].forEach((s, i) => s.textContent = ["Shirt", "Hat", "gone"][i]); "reused"' >/dev/null
for name in Mug Shirt; do
  out=$($M set "$(ref 1 "$name (checkbox")" 2>&1) && fail "$name's old ref was not refused: $out"
  echo "$out" | grep -q "app_map" || fail "$name's old ref failed for another reason: $out"
done
got=$($M eval 'String(document.querySelectorAll("#rows input:checked").length)')
[ "$got" = 0 ] || fail "a refused ref checked a box"
row "row reused" "a checkbox now another row's is refused"

tools='[...document.querySelectorAll("#tools input")].map(e => e.value).join(" ")'
for text in Axe Drill; do
  $M fill "$(ref 1 'Hammer (input)')" "$text" >/dev/null || fail "a field with no name was not filled with $text"
  got=$($M eval "$tools"); [ "$got" = "$text Saw" ] || fail "a fill of the first field's ref left: $got"
done
$M eval 'document.querySelectorAll("#tools input")[0].value = "Saw"; document.querySelectorAll("#tools input")[1].remove(); "reused"' >/dev/null
out=$($M fill "$(ref 1 'Hammer (input)')" Axe 2>&1) && fail "a field now another row's was filled: $out"
echo "$out" | grep -q "app_map" || fail "the field's old ref failed for another reason: $out"
row "no name" "a field filled twice, then refused as another row's"

$M eval 'one.style.display = "none"; two.style.display = ""; "step"' >/dev/null
press "$(ref 1 'Next (button)')" refused
row "step hidden" "its ref does not press the next step's"

$M eval 'window.before = true; location.reload(); "again"' >/dev/null
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
  sleep 1
  up=$($M eval 'String(!window.before && document.readyState === "complete" && !!document.getElementById("out"))' 2>/dev/null) || up=
  [ "$up" = true ] && break
done
[ "$up" = true ] || fail "the page did not load again"
press "$(ref 2 'Remove (button)')" refused
press "$(ref 2 'Drop (button)')" refused
press "$(ref 1 'Pay (button)')" "Pay Pay"
row "loaded again" "look-alikes refused, and the one of a kind found"
echo "--- passed"
