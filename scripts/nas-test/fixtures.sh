# Shared sandbox and command fakes for deploy-nas_test.sh.
fake_aurelia() { # build marker
	cat <<EOF
#!/bin/sh
case "\$1" in
version) echo "aurelia version \$FAKE_VERSION" ;;
*) exit 1 ;;
esac
# BUILD=$1
EOF
}

fake_transport() {
	cat >"$b/ssh" <<'EOF'
#!/bin/sh
while [ "$1" = -o ]; do shift 2; done
[ "$1" = -T ] && [ "$2" = "sandbox-nas-test" ] || { echo "fake ssh: refusing host" >&2; exit 99; }
printf '%s\n' "$*" >>"$FAKE_LOG/ssh.log"
b64=$(printf '%s' "$3" | sed -n "s/.*printf '%s' '\([^']*\)'.*/\1/p")
printf '%s' "$b64" | base64 -d >"$FAKE_LOG/session" || exit 99
if [ -n "${FAKE_MISSING:-}" ]; then
	sed "s/command -v $FAKE_MISSING /command -v nonexistent_test_command /" "$FAKE_LOG/session" >"$FAKE_LOG/without-tool"
	exec sh "$FAKE_LOG/without-tool"
fi
cat "$FAKE_LOG/session" >>"$FAKE_LOG/sessions.txt"
[ -n "${FAKE_SESSION_CRASH:-}" ] || exec sh -c "$3"
# Inject a crash in the session shell itself, with no children left holding fd 9.
awk -v point="$FAKE_SESSION_CRASH" '
function crash() { print "if flock -n 8 8>>\"$AURELIA_DEPLOY_SANDBOX_ROOT/tmp/aurelia-deploy.lock\"; then exit 91; fi; kill -9 $$" }
/aurelia-swap. swap / && point == "before" { crash() }
{ print }
/aurelia-swap. swap / && point == "after" { crash() }
/^systemctl --user restart / && point == "restart" { crash() }
' "$FAKE_LOG/session" >"$FAKE_LOG/interrupted"
exec sh "$FAKE_LOG/interrupted"
EOF
}

fake_lock_and_clock() {
	cat >"$b/flock" <<'EOF'
#!/bin/sh
[ -z "${FAKE_LOCK_BUSY:-}" ] || exit 1
[ -n "${FAKE_KERNEL_LOCK:-}" ] || exit 0
exec python3 - "$@" <<'PY'
import fcntl, sys
try:
    fcntl.flock(int(sys.argv[2]), fcntl.LOCK_EX | fcntl.LOCK_NB)
except BlockingIOError:
    sys.exit(1)
PY
EOF
	# Distinct, ordered timestamps even when several sessions run in the same second.
	cat >"$b/date" <<'EOF'
#!/bin/sh
case "$*" in
*'%Y%m%dT%H%M%SZ'*)
	n=$(cat "$FAKE_LOG/tick" 2>/dev/null || echo 0)
	echo $((n+2)) >"$FAKE_LOG/tick"
	printf '20261228T1200%02dZ\n' "$n" ;;
*) exec /bin/date "$@" ;;
esac
EOF
}

fake_files() {
	cat >"$b/cat" <<'EOF'
#!/bin/sh
if [ -n "${FAKE_TRUNCATE_UPLOAD:-}" ] && [ "$#" = 1 ] && [ "$1" = "$FAKE_CANDIDATE" ]; then
	head -c "$FAKE_TRUNCATE_UPLOAD" "$1"
	exit 0
fi
exec /bin/cat "$@"
EOF
	cat >"$b/file" <<'EOF'
#!/bin/sh
echo "ELF 64-bit LSB executable, x86-64"
EOF
	cat >"$b/sha256sum" <<'EOF'
#!/bin/sh
case "$*" in
*/proc/4242/exe) shasum -a 256 "$FAKE_LIVE_BIN" ;;
*slot*)
	if [ -n "${FAKE_BAD_SLOT:-}" ]; then echo "0000000000000000000000000000000000000000000000000000000000000000  x"; else shasum -a 256 "$@"; fi ;;
*) shasum -a 256 "$@" ;;
esac
EOF
	cat >"$b/findmnt" <<'EOF'
#!/bin/sh
case "$*" in *backups* | *slot*) echo "$FAKE_MNT_SLOT" ;; *) echo "$FAKE_MNT_TARGET" ;; esac
EOF
}

fake_service() {
	cat >"$b/systemctl" <<'EOF'
#!/bin/sh
echo "systemctl $*" >>"$FAKE_LOG/systemctl.log"
restarts=$(cat "$FAKE_LOG/restarts" 2>/dev/null || echo 0)
case "$*" in
*is-active*) echo "${FAKE_ACTIVE:-active}" ;;
*NRestarts*) echo "${FAKE_NRESTARTS:-0}" ;;
*InvocationID*) [ -z "${FAKE_BAD_INV:-}" ] || exit 0; printf '%032x\n' "$restarts" ;;
*ControlGroup*) echo /app.slice/aurelia.service ;;
*MainPID*) echo "${FAKE_PID-4242}" ;;
*restart*)
		for f in "${FAKE_COLLIDE:-/nonexistent}"/*.1-pending.json; do [ -f "$f" ] && printf 'sentinel\n' >"${f%.1-pending.json}.2-healthy.json"; done
		[ -n "${FAKE_INV_SAME:-}" ] || echo $((restarts + 1)) >"$FAKE_LOG/restarts" ;;
esac
EOF
	cat >"$b/sleep" <<'EOF'
#!/bin/sh
[ "$1" = 1 ]
EOF
	cat >"$b/journalctl" <<'EOF'
#!/bin/sh
echo "$*" >>"$FAKE_LOG/journal.log"
if [ -n "${FAKE_DELAY_BRIDGE:-}" ] && [ "$(wc -l <"$FAKE_LOG/journal.log")" -lt 3 ]; then exit 0; fi
current=$(printf '%032x' "$(cat "$FAKE_LOG/restarts" 2>/dev/null || echo 0)")
case "$*" in
*"_SYSTEMD_INVOCATION_ID=$current"*) echo "${FAKE_JOURNAL-bridge started — waiting for commands on stdin}" ;;
*"_SYSTEMD_INVOCATION_ID=00000000000000000000000000000000"*) echo "${FAKE_JOURNAL_OLD-}" ;;
esac
EOF
}

fake_sqlite() {
	cat >"$b/sqlite3" <<'EOF'
#!/bin/sh
for a; do sql=$a; done
db=$2
case "$sql" in
*.backup*) dst=${sql#*.backup \'}; dst=${dst%\'*}; : >"$dst" ;;
*integrity_check*) echo "${FAKE_INTEGRITY:-ok}" ;;
*run_journal*) [ -z "${FAKE_SQLITE_FAIL:-}" ] || exit 1; echo "${FAKE_RUNS-0}" ;;
*cron_executions*)
	[ -z "${FAKE_SQLITE_FAIL:-}" ] || exit 1
	n=$(cat "$FAKE_LOG/cron_reads" 2>/dev/null || echo 0); n=$((n + 1)); echo "$n" >"$FAKE_LOG/cron_reads"
	if [ -n "${FAKE_CRON_AT:-}" ] && [ "$n" -ge "$FAKE_CRON_AT" ]; then echo 1; exit 0; fi
	if [ "$n" -ge 2 ] && [ -n "${FAKE_CRON_SECOND:-}" ]; then echo "$FAKE_CRON_SECOND"; else echo "${FAKE_CRON_RUNNING:-0}"; fi ;;
*cron_job_approvals*) echo 2 ;;
*cron_jobs*)
	case "$db" in
	*/backups/*) echo "${FAKE_BACKUP_JOBS:-3}" ;;
	*)
		n=$(cat "$FAKE_LOG/job_reads" 2>/dev/null || echo 0); n=$((n + 1)); echo "$n" >"$FAKE_LOG/job_reads"
		if [ -n "${FAKE_JOBS_AFTER:-}" ] && [ "$(cat "$FAKE_LOG/restarts" 2>/dev/null || echo 0)" -ge 1 ]; then echo "$FAKE_JOBS_AFTER"; elif [ "$n" -ge 2 ] && [ -n "${FAKE_JOBS_SECOND:-}" ]; then echo "$FAKE_JOBS_SECOND"; else echo 3; fi ;;
	esac ;;
esac
EOF
}

fake_swap() {
	cat >"$b/aurelia-swap-fake" <<'EOF'
#!/bin/sh
echo "$*" >>"$FAKE_LOG/swap.log"
[ -z "${FAKE_SWAP_OUTPUT:-}" ] || echo 'aurelia-swap: check or swap succeeded'
[ "$6" = --probe-dir ] || { echo "fake swap: --probe-dir missing" >&2; exit 2; }
[ -z "${FAKE_SWAP_REFUSE:-}" ] || { echo "fake swap refusal" >&2; exit "$FAKE_SWAP_REFUSE"; }
[ "$1" = check ] && exit 0
[ -z "${FAKE_EXCHANGE_FAIL:-}" ] || { echo "fake exchange interrupted" >&2; exit 1; }
slot=$2; target=$3; tmp="$target.xchg"
mv "$target" "$tmp" && mv "$slot" "$target" && mv "$tmp" "$slot"
[ -z "${FAKE_SWAP_CORRUPT:-}" ] || printf 'corrupt' >"$target"
EOF
}

write_fakes() {
	b="$CASE/bin"
	fake_transport
	fake_lock_and_clock
	fake_files
	fake_service
	fake_sqlite
	fake_swap
	chmod +x "$b"/*
}
new_case() {
	unset FAKE_CRON_RUNNING FAKE_CRON_SECOND FAKE_ACTIVE FAKE_JOURNAL FAKE_JOURNAL_OLD FAKE_SWAP_REFUSE FAKE_EXCHANGE_FAIL FAKE_NRESTARTS FAKE_RUNS FAKE_INTEGRITY FAKE_SQLITE_FAIL FAKE_JOBS_SECOND FAKE_BACKUP_JOBS FAKE_VERSION FAKE_SWAP_CORRUPT FAKE_LOCK_BUSY FAKE_BAD_SLOT FAKE_TRUNCATE_UPLOAD FAKE_PID FAKE_INV_NEW FAKE_INV_SAME FAKE_LIVE_BIN FAKE_CRON_AT FAKE_JOBS_AFTER FAKE_COLLIDE FAKE_SESSION_CRASH FAKE_KERNEL_LOCK FAKE_MISSING FAKE_BAD_INV FAKE_SWAP_OUTPUT FAKE_DELAY_BRIDGE FORCE
	CASE=$(mktemp -d "${TMPDIR:-/tmp}/deploy-nas-test.XXXXXX")
	ROOT="$CASE/nas"; NHOME="$ROOT/home/maneschy"; BK="$NHOME/backups/aurelia-deploy"
	mkdir -p "$NHOME/.aurelia/data" "$NHOME/.aurelia/bin" "$BK/bin" "$BK/state" "$BK/slot" "$ROOT/tmp" "$CASE/bin" "$CASE/log"
	FAKE_LOG="$CASE/log"; FAKE_VERSION="$EXPECTED_VERSION"; FAKE_MNT_SLOT=995; FAKE_MNT_TARGET=995
	FAKE_LIVE_BIN="$NHOME/.aurelia/bin/aurelia"
	mkdir -p "$ROOT/proc/4242"
	ln -s "$FAKE_LIVE_BIN" "$ROOT/proc/4242/exe"
	export FAKE_LOG FAKE_VERSION FAKE_MNT_SLOT FAKE_MNT_TARGET FAKE_LIVE_BIN
	export AURELIA_DEPLOY_SANDBOX_ROOT="$ROOT"
	FAKE_CANDIDATE="$CASE/candidate"; export FAKE_CANDIDATE
	PATH="$CASE/bin:$ORIGINAL_PATH"; export PATH
	write_fakes
	mv "$CASE/bin/aurelia-swap-fake" "$BK/bin/aurelia-swap"
	fake_aurelia OLD >"$NHOME/.aurelia/bin/aurelia"
	fake_aurelia NEW >"$CASE/candidate"
	fake_aurelia OLD >"$CASE/stale-old"
	chmod +x "$NHOME/.aurelia/bin/aurelia" "$CASE/candidate" "$CASE/stale-old"
	: >"$NHOME/.aurelia/data/cron.db"; : >"$NHOME/.aurelia/data/runlog.db"; : >"$NHOME/.aurelia/data/project_bindings.db"
	: >"$ROOT/tmp/aurelia-deploy.lock"
}

drop_case() { rm -rf "$CASE"; }
deploy() { RC=0; sh "$DEPLOY" "$CASE/candidate" "$SANDBOX_HOST" maneschy >"$CASE/out" 2>&1 || RC=$?; }
rollback() { RC=0; sh "$ROLLBACK" "$1" "$SANDBOX_HOST" maneschy >"$CASE/out" 2>&1 || RC=$?; }
installed_build() { grep -o 'BUILD=[A-Za-z0-9]*' "$NHOME/.aurelia/bin/aurelia"; }
out_has() { grep -qF -- "$1" "$CASE/out" || fail "$2: output lacks '$1'"; }
no_swap() { [ ! -s "$FAKE_LOG/swap.log" ] || fail "$1: swap exchange was attempted"; }
no_staging() { [ -z "$(ls -A "$ROOT/tmp" | grep '^aurelia-deploy-' || true)" ] || fail "$1: staging was written"; }
no_backup_dirs() { [ -z "$(ls -A "$BK" | grep -v -e '^state$' -e '^slot$' -e '^bin$' || true)" ] || fail "$1: backup directory was written"; }
no_remote_write_commands() {
	if grep -Eq '(^|[[:space:];])(rm|mv|rsync)([[:space:]]|$)' "$FAKE_LOG/sessions.txt" 2>/dev/null; then fail "$1: session contains rm/mv/rsync"; fi
}
expect_rc() { [ "$RC" = "$1" ] || fail "$2: exit $RC, want $1 ($(tail -n 2 "$CASE/out" | tr '\n' ' '))"; }
expect_build() { [ "$(installed_build)" = "BUILD=$1" ] || fail "$2: installed build is $(installed_build), want BUILD=$1"; }
manifest_count() { ls "$BK/state" | grep -c "$1" || true; }
latest_deploy_id() { ls "$BK/state" | grep '^[0-9]' | sed 's/[.].*//' | sort -u | tail -n 1; }
put_manifest() { printf '%s\n' "$2" >"$BK/state/$1"; }
json_manifest() { # id state installed previous backup-path backup-sha
	printf '{"id":"%s","state":"%s","installed_sha256":"%s","previous_sha256":"%s","backup_path":"%s","backup_sha256":"%s","installed_version":"%s","previous_version":"%s","invocation_before":"%s","restart_epoch":"0"}' \
		"$1" "$2" "$3" "$4" "$5" "$6" "$EXPECTED_VERSION" "$EXPECTED_VERSION" "$OLD_INV"
}
fixed_id() { # forces a predictable deploy id: 20260101T000000Z-deadbeef
	cat >"$CASE/bin/od" <<'EOF'
#!/bin/sh
echo " de ad be ef"
EOF
	cat >"$CASE/bin/date" <<'EOF'
#!/bin/sh
case "$*" in *'%Y%m%dT%H%M%SZ'*) echo 20260101T000000Z ;; *) exec /bin/date "$@" ;; esac
EOF
	chmod +x "$CASE/bin/od" "$CASE/bin/date"
}

sha_of() { shasum -a 256 "$1" | cut -d' ' -f1; }
