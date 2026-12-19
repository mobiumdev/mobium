# Sourced by every check, right after it sets ROOT:
#
#   . "$ROOT/docs/checks/lib.sh"
#
# so that two checks cannot reach into each other.
#
#   - A daemon of its own. Checks shared one daemon, and on one evening a
#     check left it on the uiautomator backend, which every later check
#     inherited, and a sweep's `daemon stop` killed a trace another device
#     was recording. MOBIUM_SESSION names a daemon and its socket; a check
#     gets one unless its caller chose one (a grid run, mobium test), and it
#     is stopped when the check ends, since two daemons driving one device
#     invalidate each other's session on it.
#   - One check per device: check_lock "$DEV" once the device is known, and
#     a second check on the same device is refused, naming the first.
#   - CHECK_TMP, a folder of its own, removed at the end.
#   - check_serve, a server on a port of its own: the system picks one that
#     is free, and the server says which.
#   - at_exit, in place of `trap ... EXIT`: a shell has one EXIT trap, and a
#     check's own would replace this file's. Handlers run last-registered
#     first, before the daemon stops, since they often still need it.
#     at_exit_clear drops the check's handlers — where it once wrote
#     `trap - EXIT` — and keeps this file's.
#   - On Windows, under Git Bash: MSYS2_ARG_CONV_EXCL, or a device path such
#     as /data/local/tmp/x reaches adb as C:/Program Files/Git/data/local/tmp/x
#     — device prefixes only, since a check's own /tmp paths must still be
#     converted for mobium.exe, and MSYS_NO_PATHCONV stopped both; and
#     PYTHONUTF8, or a check's Python reads Mobium's UTF-8 output as cp1252.
#     Both mean nothing anywhere else.
#
# POSIX sh, as every check is.

if [ -z "${CHECK_LIB:-}" ]; then
CHECK_LIB=1

if [ -z "${MOBIUM_SESSION:-}" ]; then
  # Short: the session names a socket path, which the OS caps at ~104 bytes.
  MOBIUM_SESSION="ck$$"
  CHECK_OWN_DAEMON=1
fi
export MOBIUM_SESSION
export MSYS2_ARG_CONV_EXCL="/data/;/sdcard/;/storage/;/system/;/proc/" PYTHONUTF8=1

CHECK_TMP="$(mktemp -d "${TMPDIR:-/tmp}/mobium-check.XXXXXX")"
# Python on Windows ends each printed line with \r\n. Git Bash drops the \r
# inside $(...) but not on a pipe, so `python3 ... | grep -x Button` matched
# nothing for a line that read Button (speech.sh, measured 2026-10-27). A
# sitecustomize of the check's own puts Python's output on \n, as on a Mac.
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    mkdir -p "$CHECK_TMP/py"
    printf 'import sys\nfor s in (sys.stdout, sys.stderr):\n    s.reconfigure(newline="\\n")\n' > "$CHECK_TMP/py/sitecustomize.py"
    PYTHONPATH="$(cygpath -w "$CHECK_TMP/py")${PYTHONPATH:+;$PYTHONPATH}"
    export PYTHONPATH
    # On a clean Windows `python3` is the Microsoft Store's placeholder,
    # which exits 49 under Git Bash saying Python is not installed, and
    # python.org's installer provides `python` alone: clients.sh failed its
    # Python client, which passed under `python` (Windows on ARM,
    # 2026-10-28). Every check says python3, so the check's own python3
    # runs python.
    if ! python3 -c '' >/dev/null 2>&1 && python -c '' >/dev/null 2>&1; then
      mkdir -p "$CHECK_TMP/bin"
      printf '#!/bin/sh\nexec python "$@"\n' > "$CHECK_TMP/bin/python3"
      chmod +x "$CHECK_TMP/bin/python3"
      PATH="$CHECK_TMP/bin:$PATH"
      export PATH
    fi ;;
esac
CHECK_LOCK=""
_check_handlers=""

# shows <locator>: whether `$M find` matched it. find answers "No element
# matches" with status 0, so a check that branches on its status cannot fail.
shows() {
  ! $M find "$1" 2>&1 | grep -q '^No element matches'
}

at_exit() {
  # Newest first.
  _check_handlers="$1
$_check_handlers"
}

at_exit_clear() {
  _check_handlers=""
}

_check_exit() {
  _check_status=$?
  if [ "$_check_status" = 0 ] && [ -n "$CHECK_SUM" ] && [ "$(cksum < "$CHECK_SELF")" != "$CHECK_SUM" ]; then
    echo "$CHECK_SELF changed while it ran, and sh reads a script as it goes: its result means nothing" >&2
    _check_status=2
  fi
  trap - EXIT INT TERM
  _check_rest="$_check_handlers"
  _check_handlers=""
  while [ -n "$_check_rest" ]; do
    _check_cmd="${_check_rest%%
*}"
    case "$_check_rest" in
      *"
"*) _check_rest="${_check_rest#*
}" ;;
      *) _check_rest="" ;;
    esac
    # In a subshell: a handler that fails and exits — a check's own fail —
    # ends only itself. One did, restoring TalkBack's log level behind a
    # dialog, and the handler after it, the one turning TalkBack off on a
    # phone, never ran.
    [ -n "$_check_cmd" ] && (eval "$_check_cmd") || true
  done
  if [ -n "${CHECK_OWN_DAEMON:-}" ] && [ -n "${ROOT:-}" ] && [ -x "$ROOT/bin/mobium" ]; then
    "$ROOT/bin/mobium" daemon stop >/dev/null 2>&1 || true
  fi
  [ -n "$CHECK_LOCK" ] && rm -rf "$CHECK_LOCK"
  rm -rf "$CHECK_TMP"
  exit "$_check_status"
}
trap _check_exit EXIT
trap 'exit 130' INT TERM

# A check must parse before it runs. Under set -e, macOS's sh (bash 3.2)
# hands an EXIT trap a syntax error as status 0, and this trap exits with
# the status it is given: audio.sh died at line 266 and reported a pass.
# The checksum catches the other way there: a check edited while it ran.
# Absolute: a check may cd away from where $0 points (CHALLENGES 483).
CHECK_SELF="$0"
case "$CHECK_SELF" in
  /*) ;;
  */*) CHECK_SELF="$(cd "$(dirname "$CHECK_SELF")" && pwd)/$(basename "$CHECK_SELF")" ;;
esac
CHECK_SUM=""
if [ -f "$CHECK_SELF" ]; then
  sh -n "$CHECK_SELF" || { echo "$CHECK_SELF does not parse, so it was not run" >&2; exit 2; }
  CHECK_SUM=$(cksum < "$CHECK_SELF")
fi

# kill_matching PATTERN ends this machine's processes whose command line
# contains PATTERN, and fails when there were none. pkill -f does it on
# macOS and Linux; Git Bash on Windows has no pkill, and its ps shows no
# arguments, so there the command line is read from Windows itself.
kill_matching() {
  case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*)
      PATTERN="$1" powershell.exe -NoProfile -Command '$n = 0; Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -and $_.CommandLine.Contains($env:PATTERN) -and $_.ProcessId -ne $PID } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue; $n++ }; if ($n -eq 0) { exit 1 }' ;;
    *) pkill -f "$1" ;;
  esac
}

# check_platform android|ios|macos|windows DEV refuses a device of the other kind, by name,
# with exit 2. An Android check given a simulator tried to launch Google's
# Calculator there, and an iOS one given an emulator failed listing its apps
# under the wrong driver: failures that named the wrong cause, in a sweep that
# ran every check on both (CHALLENGES 291). A simulator's UDID is five groups
# and an iPhone's two; anything else is an Android serial.
check_platform() {
  case "$2" in
    ????????-????????????????|*-*-*-*-*) _check_kind=ios ;;
    macos|windows) _check_kind=$2 ;;
    *) _check_kind=android ;;
  esac
  [ "$_check_kind" = "$1" ] && return 0
  case "$1" in
    ios) _check_want="an iOS device" ;;
    macos) _check_want="this Mac (macos)" ;;
    windows) _check_want="this Windows computer (windows)" ;;
    *) _check_want="an Android device" ;;
  esac
  echo "$(basename "$0") is for $_check_want, and $2 is not one" >&2
  exit 2
}

# seed_clipboard TEXT writes TEXT to the device's clipboard through $M. It
# answers 0 when the write held, and 1 when the device dropped it: an iOS 26.5
# simulator under Xcode 27.1 keeps this Mac's clipboard and drops every write
# (CHALLENGES 487), so the step is reported NOT CHECKED rather than failed.
# Any other error fails the check. What the clipboard held is never printed.
seed_clipboard() {
  _seed_err=$($M clipboard "$1" 2>&1 >/dev/null) && return 0
  case "$_seed_err" in *"dropped the write"*) return 1 ;; esac
  fail "the clipboard could not be seeded: $_seed_err"
}

# check_serve FOLDER serves a folder to the device, and check_serve COMMAND...
# runs a server of the check's own, which binds port 0 on 127.0.0.1 and prints
# "port N" first. PORT is the port, CHECK_SERVE_LOG the file its output goes
# to, and it is stopped when the check ends. Called plainly, not in $(...),
# which would keep PORT to itself.
#
# Checks had fixed ports and threw a failed bind away: run on two devices, the
# second was served the first's pages until that one ended and took them with
# it (CHALLENGES 510).
check_serve() {
  # -u, or Python keeps the line that says the port to itself.
  [ -d "$1" ] && set -- python3 -I -u -m http.server 0 --bind 127.0.0.1 --directory "$1"
  CHECK_SERVE_LOG=$(mktemp "$CHECK_TMP/serve.XXXXXX")
  # From a subshell, or the shell announces that its job was terminated.
  _serve_pid=$("$@" > "$CHECK_SERVE_LOG" 2>&1 & echo $!)
  at_exit "_serve_stop $_serve_pid"
  PORT=
  _serve_tries=0
  while [ "$_serve_tries" -lt 100 ]; do
    PORT=$(sed -n 's/.*port \([0-9][0-9]*\).*/\1/p;1q' "$CHECK_SERVE_LOG")
    [ -n "$PORT" ] && return 0
    kill -0 "$_serve_pid" 2>/dev/null || break
    sleep 0.1
    _serve_tries=$((_serve_tries + 1))
  done
  echo "FAIL: the check's server did not start: $(tail -1 "$CHECK_SERVE_LOG")" >&2
  exit 1
}

# Waited for, since Windows does not remove a folder whose file is open.
_serve_stop() {
  kill "$1" 2>/dev/null || return 0
  _serve_tries=0
  while kill -0 "$1" 2>/dev/null && [ "$_serve_tries" -lt 30 ]; do
    sleep 0.1
    _serve_tries=$((_serve_tries + 1))
  done
}

# check_lock DEV takes the device for this check, or refuses: two checks on
# one device fight over its session. A lock whose holder has gone is taken.
#
# A check run by another — third-party-app.sh hands an iPhone to its iOS
# half — shares its caller's lock rather than being refused by it: the
# holder's pid is passed down as CHECK_LOCK_OWNER, and the lock stays the
# caller's to release.
check_lock() {
  _check_dir="${MOBIUM_HOME:-$HOME/.mobium}/locks"
  mkdir -p "$_check_dir"
  _check_name=$(printf '%s' "$1" | tr -c 'A-Za-z0-9._-' '_')
  _check_lockdir="$_check_dir/$_check_name"
  if [ -n "${CHECK_LOCK_OWNER:-}" ] && [ "$(cat "$_check_lockdir/pid" 2>/dev/null)" = "$CHECK_LOCK_OWNER" ]; then
    return 0
  fi
  if ! mkdir "$_check_lockdir" 2>/dev/null; then
    _check_pid=$(cat "$_check_lockdir/pid" 2>/dev/null || true)
    if [ -n "$_check_pid" ] && kill -0 "$_check_pid" 2>/dev/null; then
      echo "FAIL: $1 is in use by another check ($(cat "$_check_lockdir/check" 2>/dev/null), pid $_check_pid) — run one check per device at a time" >&2
      exit 2
    fi
    rm -rf "$_check_lockdir"
    mkdir "$_check_lockdir" || { echo "FAIL: could not lock $1" >&2; exit 2; }
  fi
  echo $$ > "$_check_lockdir/pid"
  basename "$0" > "$_check_lockdir/check"
  CHECK_LOCK="$_check_lockdir"
  CHECK_LOCK_OWNER=$$
  export CHECK_LOCK_OWNER
}

fi
