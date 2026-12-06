#!/usr/bin/env bash
# Builds the Python and JavaScript client packages for a release into
# <out>/python and <out>/npm, stamped with the release's version, then
# installs each into an empty project and reads the version back.
#
#   packaging/clients.sh <version> <out>
#
# <version> is the tag's, without its v: 0.1.0, or 0.1.0-rc2. It works on a
# copy of the clients, so the tree keeps its own versions. Needs python3 and
# node with npm.
set -euo pipefail

[ $# -eq 2 ] || { echo "usage: $0 <version> <out>" >&2; exit 2; }
v=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
root=$(cd "$(dirname "$0")/.." && pwd)

# PEP 440 spells a prerelease 0.1.0rc2, and a pull request's 0.0.0-pr12 is a
# development release.
case $v in
  *-pr*) pyv=${v/-pr/.dev} ;;
  *-rc*) pyv=${v/-rc/rc} ;;
  *-*) echo "$v has no PEP 440 spelling here" >&2; exit 1 ;;
  *) pyv=$v ;;
esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R "$root/clients/python" "$root/clients/javascript" "$work/"
rm -rf "$work/python/build" "$work/python/"*.egg-info "$work/javascript/node_modules"

# Replaces text that must occur exactly once, so a version moved or added
# elsewhere fails the build instead of shipping unstamped.
stamp() {
  python3 - "$@" <<'PY'
import sys
path, old, new = sys.argv[1:]
with open(path) as f:
    s = f.read()
if s.count(old) != 1:
    sys.exit(f"{path}: expected {old!r} once, found it {s.count(old)} times")
with open(path, "w") as f:
    f.write(s.replace(old, new))
PY
}

cur=$(node -p "require('$work/javascript/package.json').version")
stamp "$work/python/pyproject.toml" "version = \"$cur\"" "version = \"$pyv\""
stamp "$work/python/mobium/__init__.py" "__version__ = \"$cur\"" "__version__ = \"$pyv\""
stamp "$work/python/mobium/_rpc.py" "\"mobium-python\", \"version\": \"$cur\"" "\"mobium-python\", \"version\": \"$pyv\""
stamp "$work/javascript/package.json" "\"version\": \"$cur\"" "\"version\": \"$v\""
stamp "$work/javascript/index.js" "name: 'mobium-js', version: '$cur'" "name: 'mobium-js', version: '$v'"

echo "== Python $pyv"
python3 -m venv "$work/build-env"
"$work/build-env/bin/pip" install -q build==1.6.1 twine==7.0.0
"$work/build-env/bin/python" -m build -q --outdir "$out/python" "$work/python"
"$work/build-env/bin/twine" check --strict "$out/python/"*
ls "$out/python/mobium-$pyv-py3-none-any.whl" "$out/python/mobium-$pyv.tar.gz"

python3 -m venv "$work/py-env"
"$work/py-env/bin/pip" install -q --no-index "$out/python/mobium-$pyv-py3-none-any.whl"
(cd "$work" && "$work/py-env/bin/python" -I -c "
import mobium
assert mobium.__version__ == '$pyv', mobium.__version__
assert callable(mobium.start)
print('installed and imported mobium', mobium.__version__)
")

echo "== npm $v"
mkdir -p "$out/npm"
(cd "$work/javascript" && npm pack --silent --pack-destination "$out/npm" >/dev/null)
ls "$out/npm/mobium-$v.tgz"
tar -tzf "$out/npm/mobium-$v.tgz" | sort

mkdir "$work/js-env"
(cd "$work/js-env" \
  && npm init -y >/dev/null \
  && npm install --silent --no-audit --no-fund "$out/npm/mobium-$v.tgz" \
  && node --input-type=module -e "
import { readFileSync } from 'node:fs'
import { start } from 'mobium'
const got = JSON.parse(readFileSync('node_modules/mobium/package.json')).version
if (got !== '$v') throw new Error('installed ' + got)
if (typeof start !== 'function') throw new Error('no start()')
console.log('installed and imported mobium', got)
")
