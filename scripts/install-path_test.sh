#!/usr/bin/env bash
# Focused, portable regression tests for scripts/install-path.sh.
# Runs on macOS (BSD stat) and Linux (GNU stat); simulates the other flavor.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SCRIPT="$ROOT/scripts/install-path.sh"
TMP="$(mktemp -d "${TMPDIR:-/tmp}/au-install-path-test.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

fail() { printf 'FAIL: %s\n' "$1" >&2; exit 1; }
pass() { printf 'PASS: %s\n' "$1"; }
has_tmp_files() {
	[ -n "$(find "$1" \( -name '.aurelia-rc.*' -o -name '*.tmp.*' -o -name '*.block.*' \) -print)" ]
}
file_mode() {
	local value
	value="$(stat -f '%Lp' "$1" 2>/dev/null || true)"
	case "$value" in
		'' | *[!0-7]*) value="$(stat -c '%a' "$1" 2>/dev/null || true)" ;;
	esac
	case "$value" in
		'' | *[!0-7]*) return 1 ;;
	esac
	printf '%s' "$value"
}
expected_env_path() {
	if [ "$(uname -s)" = "Darwin" ]; then
		printf '%s' "$1/Library/Application Support/Aurelia/env"
	else
		printf '%s' "$1/.aurelia/env"
	fi
}

# --- actual platform (BSD on macOS, GNU on Linux): update, consolidate, tail, rerun ---
ACTUAL_HOME="$TMP/actual-home"
mkdir -p "$ACTUAL_HOME"
cat >"$ACTUAL_HOME/.zshrc" <<'EOF'
# head
# >>> aurelia path >>>
# old first block
# <<< aurelia path <<<
# middle
# >>> aurelia path >>>
# old second block
# <<< aurelia path <<<
# tail
EOF
chmod 640 "$ACTUAL_HOME/.zshrc"
cp -p "$ACTUAL_HOME/.zshrc" "$TMP/actual-orig"
HOME="$ACTUAL_HOME" SHELL=/bin/sh bash "$SCRIPT" >"$TMP/actual.out" 2>&1 || fail "actual platform install-path failed"
[ "$(grep -cxF '# >>> aurelia path >>>' "$ACTUAL_HOME/.zshrc" || true)" = "1" ] || fail "actual platform did not consolidate blocks"
grep -qF "$(expected_env_path "$ACTUAL_HOME")" "$ACTUAL_HOME/.zshrc" || fail "actual platform block missing env path"
grep -qx '# head' "$ACTUAL_HOME/.zshrc" || fail "actual platform lost head"
grep -qx '# middle' "$ACTUAL_HOME/.zshrc" || fail "actual platform lost middle"
grep -qx '# tail' "$ACTUAL_HOME/.zshrc" || fail "actual platform lost tail"
if grep -q 'old first block\|old second block' "$ACTUAL_HOME/.zshrc"; then fail "actual platform kept old blocks"; fi
[ "$(file_mode "$ACTUAL_HOME/.zshrc")" = "640" ] || fail "actual platform changed rc mode"
cp -p "$ACTUAL_HOME/.zshrc" "$TMP/actual-first"
HOME="$ACTUAL_HOME" SHELL=/bin/sh bash "$SCRIPT" >>"$TMP/actual.out" 2>&1 || fail "actual platform rerun failed"
cmp -s "$TMP/actual-first" "$ACTUAL_HOME/.zshrc" || fail "actual platform rerun not idempotent"
has_tmp_files "$ACTUAL_HOME" && fail "actual platform left temp files"
pass "actual platform updates, consolidates, preserves tail/mode and reruns idempotently"

# --- symlink + malformed marker safety on actual platform ---
SYM_HOME="$TMP/sym-home"
mkdir -p "$SYM_HOME/dotfiles"
cat >"$SYM_HOME/dotfiles/zshrc" <<'EOF'
# sym head
# >>> aurelia path >>>
old body
# <<< aurelia path <<<
# sym tail
EOF
chmod 600 "$SYM_HOME/dotfiles/zshrc"
ln -s dotfiles/zshrc "$SYM_HOME/.zshrc"
sym_before="$(readlink "$SYM_HOME/.zshrc")"
HOME="$SYM_HOME" SHELL=/bin/sh bash "$SCRIPT" >"$TMP/sym.out" 2>&1 || fail "symlink install-path failed"
[ -L "$SYM_HOME/.zshrc" ] || fail "rc symlink was replaced"
[ "$(readlink "$SYM_HOME/.zshrc")" = "$sym_before" ] || fail "rc symlink target changed"
grep -qx '# sym tail' "$SYM_HOME/dotfiles/zshrc" || fail "symlink target tail lost"
[ "$(file_mode "$SYM_HOME/dotfiles/zshrc")" = "600" ] || fail "symlink target mode changed"
has_tmp_files "$SYM_HOME" && fail "symlink update left temp files"

BAD_HOME="$TMP/bad-home"
mkdir -p "$BAD_HOME"
cat >"$BAD_HOME/.zshrc" <<'EOF'
# head
# >>> aurelia path >>>
unterminated body
EOF
chmod 640 "$BAD_HOME/.zshrc"
cp -p "$BAD_HOME/.zshrc" "$TMP/bad-orig"
if HOME="$BAD_HOME" SHELL=/bin/sh bash "$SCRIPT" >"$TMP/bad.out" 2>&1; then fail "malformed rc accepted"; fi
cmp -s "$TMP/bad-orig" "$BAD_HOME/.zshrc" || fail "malformed rc changed"
[ -s "$TMP/bad.out" ] || fail "malformed rc gave no diagnostic"
has_tmp_files "$BAD_HOME" && fail "malformed rc left temp files"
pass "actual platform preserves symlinks/mode and rejects malformed markers untouched"

# --- simulated non-native stat flavor (explicit cross-platform coverage) ---
REAL_STAT="$(command -v stat)"
export REAL_STAT
FAKE_BIN="$TMP/fake-stat-bin"
mkdir -p "$FAKE_BIN"
if [ "$(uname -s)" = "Darwin" ]; then
	SIM_FLAVOR="GNU"
	cat >"$FAKE_BIN/stat" <<'EOF'
#!/bin/sh
if [ -n "${STAT_LOG:-}" ]; then printf '%s\n' "$*" >>"$STAT_LOG"; fi
if [ "$1" = "-c" ]; then
	case "$2" in
		'%u') exec "$REAL_STAT" -f '%u' "$3" ;;
		'%a') exec "$REAL_STAT" -f '%Lp' "$3" ;;
		'%g') exec "$REAL_STAT" -f '%g' "$3" ;;
		*) exit 1 ;;
	esac
fi
printf '?'
exit 0
EOF
	SIM_LOG_GREP='^-c %a '
else
	SIM_FLAVOR="BSD"
	cat >"$FAKE_BIN/stat" <<'EOF'
#!/bin/sh
if [ -n "${STAT_LOG:-}" ]; then printf '%s\n' "$*" >>"$STAT_LOG"; fi
if [ "$1" = "-f" ]; then
	case "$2" in
		'%u') exec "$REAL_STAT" -c '%u' "$3" ;;
		'%Lp') exec "$REAL_STAT" -c '%a' "$3" ;;
		'%g') exec "$REAL_STAT" -c '%g' "$3" ;;
		*) exit 1 ;;
	esac
fi
printf '?'
exit 0
EOF
	SIM_LOG_GREP='^-f %Lp '
fi
chmod +x "$FAKE_BIN/stat"
SIM_HOME="$TMP/sim-home"
mkdir -p "$SIM_HOME"
cat >"$SIM_HOME/.zshrc" <<'EOF'
# sim head
# >>> aurelia path >>>
old
# <<< aurelia path <<<
# sim tail
EOF
chmod 640 "$SIM_HOME/.zshrc"
STAT_LOG="$TMP/sim-stat.log"
: >"$STAT_LOG"
HOME="$SIM_HOME" PATH="$FAKE_BIN:$PATH" STAT_LOG="$STAT_LOG" REAL_STAT="$REAL_STAT" SHELL=/bin/sh \
	bash "$SCRIPT" >"$TMP/sim.out" 2>&1 || fail "simulated $SIM_FLAVOR stat failed"
grep -q "$SIM_LOG_GREP" "$STAT_LOG" || fail "simulated $SIM_FLAVOR stat fallback not exercised"
grep -qF "$(expected_env_path "$SIM_HOME")" "$SIM_HOME/.zshrc" || fail "simulated $SIM_FLAVOR stat missing env path"
grep -qx '# sim tail' "$SIM_HOME/.zshrc" || fail "simulated $SIM_FLAVOR stat lost tail"
[ "$(file_mode "$SIM_HOME/.zshrc")" = "640" ] || fail "simulated $SIM_FLAVOR stat changed mode"
has_tmp_files "$SIM_HOME" && fail "simulated $SIM_FLAVOR stat left temp files"
pass "simulated $SIM_FLAVOR stat interface works without losing rc/mode"

# --- stat failures are fail-safe (all reads and temp group read) ---
FAIL_BIN="$TMP/fail-stat-bin"
mkdir -p "$FAIL_BIN"
cat >"$FAIL_BIN/stat" <<'EOF'
#!/bin/sh
printf '?'
exit 0
EOF
chmod +x "$FAIL_BIN/stat"
FAIL_HOME="$TMP/stat-fail-home"
mkdir -p "$FAIL_HOME"
cat >"$FAIL_HOME/.zshrc" <<'EOF'
# head
# >>> aurelia path >>>
old
# <<< aurelia path <<<
# tail
EOF
chmod 640 "$FAIL_HOME/.zshrc"
cp -p "$FAIL_HOME/.zshrc" "$TMP/stat-fail-orig"
if HOME="$FAIL_HOME" PATH="$FAIL_BIN:$PATH" SHELL=/bin/sh bash "$SCRIPT" >"$TMP/stat-fail.out" 2>&1; then
	fail "install-path accepted unreadable stat values"
fi
cmp -s "$TMP/stat-fail-orig" "$FAIL_HOME/.zshrc" || fail "stat failure modified rc"
[ -s "$TMP/stat-fail.out" ] || fail "stat failure gave no diagnostic"
has_tmp_files "$FAIL_HOME" && fail "stat failure left temp files"

TEMPFAIL_BIN="$TMP/tempfail-stat-bin"
mkdir -p "$TEMPFAIL_BIN"
cat >"$TEMPFAIL_BIN/stat" <<'EOF'
#!/bin/sh
last=""
for arg in "$@"; do last="$arg"; done
case "$last" in
	*/.aurelia-rc.*) printf '?'; exit 0 ;;
esac
exec "$REAL_STAT" "$@"
EOF
chmod +x "$TEMPFAIL_BIN/stat"
TEMPFAIL_HOME="$TMP/temp-stat-fail-home"
mkdir -p "$TEMPFAIL_HOME/dotfiles"
cat >"$TEMPFAIL_HOME/dotfiles/zshrc" <<'EOF'
# tempfail head
# >>> aurelia path >>>
old
# <<< aurelia path <<<
# tempfail tail
EOF
chmod 640 "$TEMPFAIL_HOME/dotfiles/zshrc"
cp -p "$TEMPFAIL_HOME/dotfiles/zshrc" "$TMP/tempfail-orig"
ln -s dotfiles/zshrc "$TEMPFAIL_HOME/.zshrc"
tempfail_link="$(readlink "$TEMPFAIL_HOME/.zshrc")"
if HOME="$TEMPFAIL_HOME" PATH="$TEMPFAIL_BIN:$PATH" REAL_STAT="$REAL_STAT" SHELL=/bin/sh bash "$SCRIPT" >"$TMP/tempfail.out" 2>&1; then
	fail "install-path accepted unreadable temp stat"
fi
[ -L "$TEMPFAIL_HOME/.zshrc" ] || fail "temp stat failure altered rc symlink"
[ "$(readlink "$TEMPFAIL_HOME/.zshrc")" = "$tempfail_link" ] || fail "temp stat failure changed symlink target"
cmp -s "$TMP/tempfail-orig" "$TEMPFAIL_HOME/dotfiles/zshrc" || fail "temp stat failure modified rc target"
[ -s "$TMP/tempfail.out" ] || fail "temp stat failure gave no diagnostic"
grep -Eqi 'temp.*group|group.*temp' "$TMP/tempfail.out" || fail "temp stat failure occurred at wrong stat read"
has_tmp_files "$TEMPFAIL_HOME" && fail "temp stat failure left temp files"
pass "stat read failures are fail-safe for rc, symlink and temp cleanup"

echo "PASS: install-path portable tests"
