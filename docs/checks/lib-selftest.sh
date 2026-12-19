#!/bin/sh
# The checks' prelude, lib.sh, tested without a device: handlers run newest
# first and before the daemon stops, a session of its own unless the caller
# gave one, its folder removed, the exit status kept, and one check per
# device — refused while the holder lives, taken from one that has gone,
# shared with a check it runs. Run by `make ci`.
#
#   docs/checks/lib-selftest.sh
set -e
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
LIB="$ROOT/docs/checks/lib.sh"
H=$(mktemp -d); export MOBIUM_HOME=$H; unset MOBIUM_SESSION CHECK_LOCK_OWNER
pass() { echo "ok   $1"; }; bad() { echo "FAIL $1"; exit 1; }
# 1. handlers run newest first, then the session is gone, tmp removed
out=$(sh -c '. "$1"; echo "$MOBIUM_SESSION" > "$2/sess"; echo "$CHECK_TMP" > "$2/tmp"; at_exit "echo first"; at_exit "echo second"' x "$LIB" "$H")
[ "$out" = "second
first" ] && pass "handlers newest first" || bad "handlers order: $out"
case "$(cat $H/sess)" in ck*) pass "own session ($(cat $H/sess))";; *) bad "no session";; esac
[ ! -d "$(cat $H/tmp)" ] && pass "CHECK_TMP removed" || bad "tmp left"
# 2. a caller's session is kept
s=$(MOBIUM_SESSION=given sh -c '. "$1"; echo $MOBIUM_SESSION' x "$LIB"); [ "$s" = given ] && pass "caller's session kept" || bad "session overridden: $s"
# 3. at_exit_clear drops the check's handlers
out=$(sh -c '. "$1"; at_exit "echo dropped"; at_exit_clear' x "$LIB"); [ -z "$out" ] && pass "at_exit_clear" || bad "clear: $out"
# 4. exit status kept
sh -c '. "$1"; at_exit "true"; exit 3' x "$LIB" || st=$?; [ "${st:-0}" = 3 ] && pass "exit status kept" || bad "status $st"
# 5. a second check on the same device is refused; a stale lock is taken; a nested check shares
sh -c '. "$1"; check_lock DEV1; sleep 3' x "$LIB" & holder=$!; sleep 1
if sh -c '. "$1"; check_lock DEV1' x "$LIB" 2>"$H/err"; then bad "second check not refused"; else grep -q "in use by another check" "$H/err" && pass "second check refused"; fi
wait $holder
[ ! -d "$H/locks/DEV1" ] && pass "lock released at exit" || bad "lock left"
mkdir -p "$H/locks/DEV2"; echo 999999 > "$H/locks/DEV2/pid"
sh -c '. "$1"; check_lock DEV2' x "$LIB" && pass "stale lock taken" || bad "stale lock refused"
out=$(sh -c '. "$1"; check_lock DEV3; sh -c ". \"\$1\"; check_lock DEV3 && echo nested-ok" y "$1"' x "$LIB"); [ "$out" = nested-ok ] && pass "nested check shares the lock" || bad "nested: $out"
# 6. a check that does not parse is refused, not passed: under set -e the
#    trap was handed a syntax error as status 0. One edited while it runs
#    is not a pass either.
mkdir -p "$H/r/docs/checks"; cp "$LIB" "$H/r/docs/checks/"
printf '#!/bin/sh\nset -e\nROOT="$(cd "$(dirname "$0")/../.." && pwd)"\n. "$ROOT/docs/checks/lib.sh"\necho ran\nif true; then\n  echo x )\nfi\n' > "$H/r/docs/checks/broken.sh"
out=$(sh "$H/r/docs/checks/broken.sh" 2>&1) && bad "a check that does not parse passed" || st=$?
[ "$st" = 2 ] && ! echo "$out" | grep -q '^ran$' && pass "a check that does not parse is refused" || bad "unparsable check: exit $st, $out"
printf '#!/bin/sh\nset -e\nROOT="$(cd "$(dirname "$0")/../.." && pwd)"\n. "$ROOT/docs/checks/lib.sh"\necho "# edited" >> "$0"\n' > "$H/r/docs/checks/edited.sh"
sh "$H/r/docs/checks/edited.sh" 2>/dev/null && bad "a check edited while it ran passed" || st=$?
[ "$st" = 2 ] && pass "a check edited while it ran is not a pass" || bad "edited check: exit $st"
rm -rf "$H"
# 7. a check given the other kind of device refuses it by name, exit 2
out=$(sh -c '. "$1"; check_platform android 457C7DC2-C706-45D9-8D68-1D26953E28B1' x "$LIB" 2>&1) && bad "an Android check took a simulator" || st=$?
[ "$st" = 2 ] && echo "$out" | grep -q "is for an Android device" && pass "an Android check refuses a simulator" || bad "platform: exit $st, $out"
out=$(sh -c '. "$1"; check_platform ios emulator-5554' x "$LIB" 2>&1) && bad "an iOS check took an emulator" || st=$?
[ "$st" = 2 ] && pass "an iOS check refuses an emulator" || bad "platform: exit $st"
sh -c '. "$1"; check_platform ios 00008120-0001234567890ABC' x "$LIB" && pass "an iPhone's UDID is iOS" || bad "an iPhone's UDID was refused"
# 7. shows reads find's answer, not its status: find answers "No element
#    matches" with status 0, and a check guarded on the status never failed.
out=$(sh -c '. "$1"; M=fake; fake() { echo "No element matches label=x"; }; shows label=x && echo shown || echo absent' x "$LIB")
[ "$out" = absent ] && pass "shows: no match is absent" || bad "shows: no match read as $out"
out=$(sh -c '. "$1"; M=fake; fake() { echo "@e3 x (button)"; }; shows label=x && echo shown || echo absent' x "$LIB")
[ "$out" = shown ] && pass "shows: a match is shown" || bad "shows: a match read as $out"
# 8. check_serve: two at once each serve their own page on their own port,
#    the one that ends first takes nothing from the other, none outlives its
#    check, and a server that does not start fails the check with its reason.
H=$(mktemp -d); export MOBIUM_HOME=$H; mkdir "$H/a" "$H/b"; echo page-a > "$H/a/p"; echo page-b > "$H/b/p"
get() { python3 -I -c 'import sys, urllib.request; print(urllib.request.urlopen("http://127.0.0.1:" + sys.argv[1] + "/p", timeout=5).read().decode().strip())' "$1" 2>/dev/null; }
trap 'touch "$H/a.end" "$H/b.end" 2>/dev/null || true' EXIT # or a failure here leaves both running
serve='. "$1"; check_serve "$2"; grep -q "on 127.0.0.1 " "$CHECK_SERVE_LOG" || exit 1; echo "$PORT" > "$2.port"; while [ ! -f "$2.end" ]; do sleep 0.1; done'
sh -c "$serve" x "$LIB" "$H/a" & one=$!; sh -c "$serve" x "$LIB" "$H/b" & two=$!
n=0; until [ -s "$H/a.port" ] && [ -s "$H/b.port" ]; do n=$((n + 1)); [ "$n" -lt 150 ] || bad "check_serve never gave a port"; sleep 0.1; done
pa=$(cat "$H/a.port"); pb=$(cat "$H/b.port")
[ "$pa" != "$pb" ] && [ "$(get "$pa")$(get "$pb")" = page-apage-b ] && pass "check_serve: two at once, each its own" || bad "check_serve: ports $pa and $pb"
touch "$H/a.end"; wait $one || bad "check_serve: the first check failed"
[ "$(get "$pb")" = page-b ] && pass "check_serve: one's end leaves the other's" || bad "check_serve: the second lost its page"
get "$pa" >/dev/null && bad "check_serve: a server outlived its check" || pass "check_serve: stopped with its check"
touch "$H/b.end"; wait $two || bad "check_serve: the second check failed"
trap - EXIT
grep -q 'http.server 0 --bind 127.0.0.1' "$LIB" || bad "check_serve: the port is not the system's pick"
out=$(sh -c '. "$1"; check_serve python3 -c "raise SystemExit(\"no port for you\")"; echo ran on' x "$LIB" 2>&1) && bad "a server that did not start passed" || true
[ "$out" = "FAIL: the check's server did not start: no port for you" ] && pass "check_serve: a failed start fails the check" || bad "check_serve: $out"
rm -rf "$H"
# 9. every check, but for these, and none sets its own EXIT
#    trap, which would replace the prelude's. clean-stop.sh stops the
#    caller's daemon, so it must not have one of its own; the grid and
#    test-ui checks test mobium test's own sessions, which it gives each
#    project only when none is set; the rest run no device check.
# The usual ways to pick one, not every way there is.
picks_port() {
  grep -qE '^([^#]*[^A-Za-z_#])?PORT=["'"'"']?([0-9]|\$\(\(|\$\(expr|\$\$|\$\{)|^[^#]*(-m http\.server|(bind|Server|listen)\(\(?[^)]*[1-9][0-9]{3}|nc -l)' "$1"
}
H=$(mktemp -d)
while IFS= read -r line; do
  echo "$line" > "$H/l"; picks_port "$H/l" || bad "not seen as picking a port: $line"
done <<'EOF'
PORT=18899
  export PORT="18899"
PORT=$((20000 + $$ % 10000))
PORT=${PORT:-18897}
PORT=$$
python3 -I -m http.server 8765 &
s.bind(("127.0.0.1", 8766)); s.listen(5)
s.bind(("0.0.0.0", 8766))
server.listen(18897)
nc -l 18897
EOF
while IFS= read -r line; do
  echo "$line" > "$H/l"; picks_port "$H/l" && bad "seen as picking a port: $line"
done <<'EOF'
PORT=
# PORT=18899 once
VIEWPORT=390
DOWN=$PORT
PORT=$(adb forward tcp:0 localabstract:x)
s.bind(("127.0.0.1", 0)); s.listen(5)
s = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
EOF
rm -rf "$H"
exempt=" clean-stop.sh test-grid.sh test-ui.sh lib.sh lib-selftest.sh ios-webview-probe.sh "
for f in "$ROOT"/docs/checks/*.sh; do
  n=$(basename "$f")
  case "$exempt" in *" $n "*) continue ;; esac
  sh -n "$f" || bad "$n does not parse"
  grep -q '^\. "\$ROOT/docs/checks/lib.sh"' "$f" || bad "$n does not source lib.sh"
  if grep -qE '^[^#]*trap [^-].* EXIT' "$f"; then bad "$n sets its own EXIT trap — use at_exit"; fi
  if picks_port "$f"; then bad "$n picks its own port — use check_serve"; fi
done
pass "every check is on the prelude"
echo "lib.sh: all ok"
