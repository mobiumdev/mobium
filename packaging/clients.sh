#!/usr/bin/env bash
# Builds the Python and JavaScript client packages for a release into
# <out>/python and <out>/npm, stamped with the release's version, then
# installs each into an empty project and reads the version back. Each
# carries the mobium binary: a wheel per platform, and an npm package per
# platform that the mobium package depends on, built from the archives in
# <dist>. The install check runs `mobium --version` from each.
#
#   packaging/clients.sh <version> <out> <dist>
#
# <version> is the tag's, without its v: 0.1.0, or 0.1.0-rc2. <dist> is what
# `make dist VERSION=<version>` wrote. It works on a copy of the clients, so
# the tree keeps its own versions. Needs python3 and node with npm.
set -euo pipefail

[ $# -eq 3 ] || { echo "usage: $0 <version> <out> <dist>" >&2; exit 2; }
v=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
dist=$(cd "$3" && pwd)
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
# Every platform package, at exactly this version.
node -e "
const fs = require('fs'), p = process.argv[1], j = JSON.parse(fs.readFileSync(p))
const deps = Object.keys(j.optionalDependencies)
if (deps.length !== 6) throw new Error('expected 6 platform packages, found ' + deps.length)
for (const d of deps) j.optionalDependencies[d] = process.argv[2]
fs.writeFileSync(p, JSON.stringify(j, null, 2) + '\\n')
" "$work/javascript/package.json" "$v"

echo "== Python $pyv"
python3 -m venv "$work/build-env"
"$work/build-env/bin/pip" install -q build==1.6.1 twine==7.0.0
"$work/build-env/bin/python" -m build -q --outdir "$out/python" "$work/python"
python3 "$root/packaging/platform_wheels.py" "$out/python/mobium-$pyv-py3-none-any.whl" "$dist" "$v" "$out/python"
"$work/build-env/bin/twine" check --strict "$out/python/"*
ls "$out/python/mobium-$pyv-py3-none-any.whl" "$out/python/mobium-$pyv.tar.gz"
[ "$(ls "$out/python/"*.whl | wc -l)" -eq 7 ] || { echo "expected 7 wheels"; exit 1; }

# pip picks this machine's platform wheel over the pure one, by itself.
python3 -m venv "$work/py-env"
"$work/py-env/bin/pip" install -q --no-index --find-links "$out/python" "mobium==$pyv"
got=$("$work/py-env/bin/mobium" --version)
[ "$got" = "mobium version $v" ] || { echo "the wheel's mobium says '$got', not $v"; exit 1; }
echo "the wheel installed bin/mobium: $got"
# Found without the environment on PATH, as from an IDE's interpreter.
(cd "$work" && PATH=/usr/bin:/bin "$work/py-env/bin/python" -I -c "
import os, mobium
from mobium._rpc import find_binary
assert mobium.__version__ == '$pyv', mobium.__version__
assert callable(mobium.start)
found = find_binary()
assert os.path.realpath(found) == os.path.realpath('$work/py-env/bin/mobium'), found
print('installed and imported mobium', mobium.__version__, '- client found', found)
")

echo "== npm $v"
mkdir -p "$out/npm"
python3 "$root/packaging/npm_platforms.py" "$dist" "$v" "$work/npm-platforms"
for d in "$work/npm-platforms/"*/; do
  (cd "$d" && npm pack --silent --pack-destination "$out/npm" >/dev/null)
done
(cd "$work/javascript" && npm pack --silent --pack-destination "$out/npm" >/dev/null)
ls "$out/npm/mobium-$v.tgz"
tar -tzf "$out/npm/mobium-$v.tgz" | sort
[ "$(ls "$out/npm/"mobium-*-"$v".tgz | wc -l)" -eq 6 ] || { echo "expected 6 platform packages"; exit 1; }
host=$(node -p "process.platform + '-' + process.arch")

mkdir "$work/js-env"
(cd "$work/js-env" \
  && npm init -y >/dev/null \
  && npm install --silent --no-audit --no-fund "$out/npm/mobium-$v.tgz" "$out/npm/mobium-$host-$v.tgz" \
  && got=$(npx --no-install mobium --version) \
  && { [ "$got" = "mobium version $v" ] || { echo "npx mobium says '$got', not $v"; exit 1; }; } \
  && echo "npx mobium: $got" \
  && PATH=/usr/bin:/bin:$(dirname "$(command -v node)") node --input-type=module -e "
import { readFileSync, realpathSync } from 'node:fs'
import { start, findBinary } from 'mobium'
const got = JSON.parse(readFileSync('node_modules/mobium/package.json')).version
if (got !== '$v') throw new Error('installed ' + got)
if (typeof start !== 'function') throw new Error('no start()')
const found = realpathSync(findBinary())
if (!found.includes('@mobium/$host')) throw new Error('client found ' + found)
console.log('installed and imported mobium', got, '- client found', found)
")
