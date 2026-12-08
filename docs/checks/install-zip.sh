#!/bin/sh
# mobium install takes an iOS app as a .zip (CHALLENGES 486).
#
# On an iOS simulator or an iPhone, with the app removed first:
#
# - the control: the app is not installed, by simctl or devicectl;
# - `mobium install <zip>` installs it, by simctl or devicectl;
# - the same zip sent as content, as a client on another machine sends it,
#   installs it too;
# - a zip that holds no .app is refused as invalid_argument.
#
#   docs/checks/install-zip.sh <simulator-or-iphone> <app.zip> [bundle-id]
#
# The zip holds one .app built for the device: for a simulator, Morpho
# Market's release asset MorphoMarket-ios-simulator.zip. bundle-id defaults
# to dev.mobium.shop. On an iPhone this uninstalls and reinstalls that app,
# so its data goes; nothing else on the phone is touched.
set -e
DEV="$1" ZIP="$2" APP="${3:-dev.mobium.shop}"
if [ -z "$DEV" ] || [ ! -f "$ZIP" ]; then echo "usage: $0 <simulator-or-iphone> <app.zip> [bundle-id]" >&2; exit 2; fi
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$ROOT/docs/checks/lib.sh"
case "$DEV" in
  ????????-????-????-????-????????????) KIND=simulator ;;
  ????????-????????????????) KIND=iphone ;;
  *) echo "$DEV is not an iOS device: Android installs a .apk" >&2; exit 2 ;;
esac
check_lock "$DEV"
ZIP="$(cd "$(dirname "$ZIP")" && pwd)/$(basename "$ZIP")"
export MOBIUM_SESSION=install-zip-check
B="$ROOT/bin/mobium"
at_exit '"$B" daemon stop >/dev/null 2>&1'
fail() { echo "FAIL: $*" >&2; exit 1; }
row() { printf '    %-10s %-56s ok\n' "$1" "$2"; }

# installed: whether APP is on DEV, asked of simctl or devicectl.
installed() {
  if [ "$KIND" = simulator ]; then
    xcrun simctl get_app_container "$DEV" "$APP" >/dev/null 2>&1
  else
    out="$CHECK_TMP/apps.json"
    xcrun devicectl device info apps --device "$DEV" --bundle-id "$APP" --json-output "$out" >/dev/null 2>&1 || return 1
    python3 -I -c 'import json, sys; sys.exit(0 if json.load(open(sys.argv[1]))["result"]["apps"] else 1)' "$out"
  fi
}
remove() {
  if [ "$KIND" = simulator ]; then
    xcrun simctl uninstall "$DEV" "$APP" >/dev/null 2>&1 || true
  else
    xcrun devicectl device uninstall app --device "$DEV" "$APP" >/dev/null 2>&1 || true
  fi
  ! installed || fail "$APP is still installed after uninstalling it"
}

echo "--- $KIND, $(basename "$ZIP")"
remove
row control "$APP is not installed"

"$B" --device "$DEV" install "$ZIP" >/dev/null || fail "mobium install $(basename "$ZIP") failed"
installed || fail "mobium install answered, and $APP is not installed"
row path "mobium install <zip> installs $APP"

remove
MOBIUM_FILES=content "$B" --device "$DEV" install "$ZIP" >/dev/null || fail "mobium install, sent as content, failed"
installed || fail "mobium install answered, sent as content, and $APP is not installed"
row content "the same zip sent as content installs $APP"

EMPTY="$CHECK_TMP/no-app.zip"
(cd "$CHECK_TMP" && echo x > README.txt && zip -q "$EMPTY" README.txt)
code=$("$B" --device "$DEV" --json install "$EMPTY" 2>&1 | sed -n 's/.*"code": "\([a-z_]*\)".*/\1/p' | head -1)
[ "$code" = invalid_argument ] || fail "a zip with no .app answered ${code:-no code}, not invalid_argument"
row refused "a zip that holds no .app is invalid_argument"
echo "PASS"
