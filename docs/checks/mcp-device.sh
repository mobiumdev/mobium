#!/bin/sh
# mobium mcp --device holds a call that names another device (CHALLENGES 485).
#
# With two devices running, the store stopped on the second, and the server
# pinned to the first:
#
# - an app_launch and an app_text that name the second are refused as
#   not_permitted, and the store is still not running there;
# - an app_launch that names no device, and one that names the first, launch
#   the store on the first, by the launch's own answer;
# - the control: a server started without --device launches the store on the
#   second when the call names it, so the refusal is the limit's, not a
#   device the server cannot reach.
#
# Whether the store runs is asked of adb or simctl, never through a second
# Mobium session: on a simulator one restarts WebDriverAgent, which closes
# the app in front.
#
#   docs/checks/mcp-device.sh <pinned> <other>
#
# Each is an Android emulator or an iOS simulator with Morpho Market
# (dev.mobium.shop) installed.
set -e
PIN="$1" OTHER="$2"
if [ -z "$PIN" ] || [ -z "$OTHER" ]; then echo "usage: $0 <pinned> <other>" >&2; exit 2; fi
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
for d in "$PIN" "$OTHER"; do
  case "$d" in
    ????????-????????????????) echo "use a simulator, not $d: this check launches apps on both devices" >&2; exit 2 ;;
    *-*-*-*-* | emulator-*) ;;
    *) echo "use an emulator, not $d: this check launches apps on both devices" >&2; exit 2 ;;
  esac
done
[ "$PIN" != "$OTHER" ] || { echo "name two different devices" >&2; exit 2; }
check_lock "$PIN"
check_lock "$OTHER"
APP=dev.mobium.shop
B="$ROOT/bin/mobium"
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-12s %-58s ok\n' "$1" "$2"; }
echo "--- $PIN pinned, $OTHER other"

# runs DEV: whether the store is running on DEV.
runs() {
  case "$1" in
    emulator-*) [ -n "$(adb -s "$1" shell pidof "$APP" </dev/null | tr -d '\r')" ] ;;
    *) xcrun simctl spawn "$1" launchctl list 2>/dev/null | grep -q "UIKitApplication:$APP" ;;
  esac
}
stop() {
  case "$1" in
    emulator-*) adb -s "$1" shell am force-stop "$APP" </dev/null ;;
    *) xcrun simctl terminate "$1" "$APP" 2>/dev/null || true ;;
  esac
}
installed() {
  case "$1" in
    emulator-*) adb -s "$1" shell pm path "$APP" </dev/null | grep -q package: ;;
    *) xcrun simctl get_app_container "$1" "$APP" >/dev/null 2>&1 ;;
  esac
}
for d in "$PIN" "$OTHER"; do
  installed "$d" || { echo "Morpho Market ($APP) is not on $d" >&2; exit 2; }
done
stop "$OTHER"
stop "$PIN"

# mcp PINNED CALLS...: one MCP server, started with --device PINNED unless it
# is "-", makes each call (NAME DEVICE, DEVICE "-" for none) and prints one
# line per call: its code when refused, else the device its answer names.
mcp() {
  python3 - "$B" "$@" <<'EOF'
import json, subprocess, sys
b, pin, calls = sys.argv[1], sys.argv[2], sys.argv[3:]
cmd = [b, "mcp"] + (["--device", pin] if pin != "-" else [])
p = subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
def call(i, method, params):
    p.stdin.write(json.dumps({"jsonrpc": "2.0", "id": i, "method": method, "params": params}) + "\n")
    p.stdin.flush()
    while True:
        r = json.loads(p.stdout.readline())
        if r.get("id") == i:
            return r
call(1, "initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "check", "version": "0"}})
p.stdin.write(json.dumps({"jsonrpc": "2.0", "method": "notifications/initialized"}) + "\n")
for n in range(0, len(calls), 2):
    name, dev = calls[n], calls[n + 1]
    args = {"app": "dev.mobium.shop"} if name == "app_launch" else {}
    if dev != "-":
        args["device"] = dev
    r = call(n + 2, "tools/call", {"name": name, "arguments": args}).get("result", {})
    sc = r.get("structuredContent") or {}
    print(sc.get("code", "error") if r.get("isError") else sc.get("device", "no-device"))
p.stdin.close()
p.wait(timeout=60)
EOF
}

out=$(mcp "$PIN" app_launch "$OTHER" app_text "$OTHER")
[ "$out" = "$(printf 'not_permitted\nnot_permitted')" ] || fail "calls naming $OTHER under --device $PIN: $out"
runs "$OTHER" && fail "refused, yet the store runs on $OTHER"
row "other" "a launch and a read naming it refused; store not started"

out=$(mcp "$PIN" app_launch - app_launch "$PIN")
[ "$out" = "$(printf '%s\n%s' "$PIN" "$PIN")" ] || fail "launches naming no device, then $PIN, went to: $out"
runs "$PIN" || fail "the launches answered $PIN, yet the store is not running there"
row "pinned" "a launch naming none, or it, reaches it"

out=$(mcp - app_launch "$OTHER")
[ "$out" = "$OTHER" ] || fail "control: a launch naming $OTHER without --device went to: $out"
runs "$OTHER" || fail "control: the launch answered $OTHER, yet the store is not running there"
row "control" "without --device, the same call reaches the other"
