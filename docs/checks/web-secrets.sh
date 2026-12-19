#!/bin/sh
# What a web page's secret fields hold is in nothing Mobium prints
# (CHALLENGES 512): a password, a PIN the page draws as dots, and an editable
# element drawn so. Each is filled, and the page says it holds the text, while
# fill, map, find, text and source are searched for it. Then again after the
# page's own button has shown the password, and in a trace of it all. A field that is not secret is the
# control: its text is printed.
#
#   docs/checks/web-secrets.sh <android-emulator | ios-simulator>
#
# The page is the check's own, served on the Mac. A real iPhone cannot reach
# the Mac's loopback and is refused; an Android phone's browser is its
# owner's, so it needs ALLOW_PHONE=1. Needs python3 on the Mac.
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
TOKEN="secret$$"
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

# Every secret begins with zq7-, which is nowhere else on the page. The questions
# put to the page spell it in two, since a trace keeps them; its images are
# base64, which has letters enough for zq7 and no hyphen. x-grows adds to itself
# when it is copied, which put source's copy out of step with the page.
cat > "$TMP/secret.html" <<'EOF'
<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Secrets</title>
<style>input,[contenteditable]{font-size:16px;display:block;margin:6px;border:1px solid}.dots{-webkit-text-security:disc}</style></head>
<body style="font-size:20px">
<h1>Sign in</h1>
<x-grows label="a"></x-grows>
<script>customElements.define('x-grows', class extends HTMLElement {
  static observedAttributes = ['label'];
  attributeChangedCallback() { this.append(document.createElement('span')); }
})</script>
<label for="pw">Password</label><input id="pw" type="password" placeholder="Enter your password">
<button onclick="pw.type = 'text'">Show it</button>
<input id="np" type="text" autocomplete="new-password" aria-label="New password">
<input id="pin" class="dots" value="zq7-markup" aria-label="PIN">
<div id="note" class="dots" contenteditable="true" title="Note">zq7-note</div>
<input id="city" value="Bergen" aria-label="City">
<p>End of the form.</p>
</body></html>
EOF
check_serve "$TMP"
if [ "$KIND" = android ]; then adb -s "$DEV" reverse "tcp:$PORT" "tcp:$PORT" >/dev/null; fi

$M open "http://localhost:$PORT/secret.html?$TOKEN" >/dev/null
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

# quiet <what>: nothing Mobium says of the page has a secret in it.
quiet() {
  for cmd in "map" "map --json" "find css=input" "find css=input --json" "text" "source"; do
    said=$($M $cmd 2>&1) || fail "$cmd: $said"
    echo "$said" | grep -q zq7- && fail "$1: $cmd printed a secret: $(echo "$said" | grep -o 'zq7[-a-z]*' | sort -u | tr '\n' ' ')"
  done
  return 0
}

map=$($M map)
for want in "Enter your password (input)" "New password (input)" "PIN (input)" "Note (" "Bergen (input)"; do
  echo "$map" | grep -qF "$want" || fail "the map does not list $want: $map"
done
$M source | grep -q 'id="city" value="Bergen"' || fail "source does not give a plain field's value, so a secret's absence shows nothing"
$M text | grep -q "End of the form" || fail "text does not give the page's text"
quiet "as loaded"
row "as loaded" "each field named, and the secrets in the markup left out"

$M trace start >/dev/null || fail "no trace was started"
for id in pw np pin note; do
  said=$($M fill "css=#$id" "zq7-$id-typed" 2>&1) || fail "fill $id: $said"
  echo "$said" | grep -q zq7- && fail "the fill of $id printed it: $said"
done
held='["pw","np","pin","note"].every(i => { const e = document.getElementById(i); return (e.value || e.textContent) === "zq" + "7-" + i + "-typed"; })'
[ "$($M eval "String($held)")" = true ] || fail "the page does not hold what was filled"
quiet "filled"
row "filled" "the page holds all four, and nothing printed one"

$M tap 'text="Show it"' >/dev/null
[ "$($M eval 'pw.type')" = text ] || fail "the page's button did not show the password"
quiet "shown"
said=$($M fill css=#pw zq7-again 2>&1) || fail "fill of the shown password: $said"
echo "$said" | grep -q zq7- && fail "the fill of the shown password printed it: $said"
[ "$($M eval 'String(pw.value === "zq" + "7-again")')" = true ] || fail "the shown password was not filled"
$M tap css=#pw >/dev/null || fail "the shown password could not be tapped"
for say in "keyboard" "keyboard --text zq7-keys" "keyboard --json"; do
  said=$($M $say 2>&1) || fail "$say: $said"
  echo "$said" | grep -q zq7- && fail "$say printed the shown password: $said"
done
said=$(echo '[{"name": "app_fill", "arguments": {"target": "css=#pw", "text": "zq7-keys-batch"}}]' | $M batch - 2>&1) || fail "batch: $said"
echo "$said" | grep -q zq7- && fail "a batch's fill of the shown password printed it: $said"
[ "$($M eval 'String(pw.value.includes("zq" + "7-keys"))')" = true ] || fail "the keyboard did not type into the shown password"
quiet "shown and filled"
row "shown" "still left out after the page's own button showed it"
$M trace stop -o "$TMP/steps.zip" >/dev/null || fail "no trace was saved"
python3 -I - "$TMP/steps.zip" <<'EOF' || fail "the trace holds a secret, or not the steps"
import sys, zipfile
z = zipfile.ZipFile(sys.argv[1])
held = [n for n in z.namelist() if b"zq7-" in z.read(n)]
steps = any(b"app_fill" in z.read(n) for n in z.namelist())
print("in", held) if held else None
sys.exit(bool(held) or not steps)
EOF
row "trace" "every step above traced, and no secret in it"
echo "--- passed"
