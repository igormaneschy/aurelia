#!/bin/sh
# Section 2 tests for scripts/deploy-nas.sh and scripts/rollback-nas.sh. Every remote command is a
# fake: fake ssh accepts only the sandbox host and runs the rendered session locally under
# AURELIA_DEPLOY_SANDBOX_ROOT. No NAS, SSH, .env or production path is read or written.
set -u

REPO=${AURELIA_DEPLOY_TEST_REPO:-$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)}
DEPLOY="$REPO/scripts/deploy-nas.sh"
ROLLBACK="$REPO/scripts/rollback-nas.sh"
LIB="$REPO/scripts/deploy-nas-lib.sh"
EXPECTED_VERSION=$(sed -n 's/^const Version = "\(.*\)"/\1/p' "$REPO/internal/version/version.go")
SANDBOX_HOST=sandbox-nas-test
OLD_INV=00000000000000000000000000000000
NEW_INV=00000000000000000000000000000001
ORIGINAL_PATH=$PATH
FAILS=0
PASSES=0
CASE=""

fail() { printf 'FAIL: %s\n' "$1" >&2; FAILS=$((FAILS + 1)); }
pass() { PASSES=$((PASSES + 1)); }

. "$REPO/scripts/nas-test/fixtures.sh"
. "$REPO/scripts/nas-test/recovery.sh"
. "$REPO/scripts/nas-test/health.sh"

# ---- happy path and evidence (2.1-2.11 areas) ----

test_happy_deploy_installs_new_build_and_records_healthy_manifest() {
	new_case; deploy
	expect_rc 0 "happy deploy"; expect_build NEW "happy deploy"
	[ "$(manifest_count '[.]2-healthy[.]json$')" = 1 ] || fail "happy deploy: no healthy manifest"
	no_remote_write_commands "happy deploy"
	drop_case
}

test_upload_happens_only_after_ready_and_lock_busy_writes_nothing() {
	new_case; FAKE_LOCK_BUSY=1; export FAKE_LOCK_BUSY
	deploy; expect_rc 1 "lock busy"; out_has "did not reach READY" "lock busy"
	no_staging "lock busy"; no_backup_dirs "lock busy"; no_swap "lock busy"; expect_build OLD "lock busy"
	drop_case
}

test_active_run_refuses_before_any_upload() {
	new_case; FAKE_RUNS=1; export FAKE_RUNS FORCE=1
	deploy; expect_rc 1 "active run"; out_has "running" "active run"
	no_staging "active run"; no_backup_dirs "active run"; no_swap "active run"
	drop_case
}

test_running_cron_execution_refuses_before_any_upload() {
	new_case; FAKE_CRON_RUNNING=1; export FAKE_CRON_RUNNING
	deploy; expect_rc 1 "cron running"; no_staging "cron running"; no_swap "cron running"
	drop_case
}

test_cron_started_after_upload_is_rechecked_before_swap() {
	new_case; FAKE_CRON_SECOND=1; export FAKE_CRON_SECOND
	deploy; expect_rc 72 "cron after upload"; out_has "remote session failed after READY" "cron after upload"
	no_swap "cron after upload"; expect_build OLD "cron after upload"
	drop_case
}

test_missing_evidence_database_refuses_before_any_upload() {
	new_case; rm -f "$NHOME/.aurelia/data/cron.db"
	deploy; expect_rc 1 "missing db"; no_staging "missing db"; no_swap "missing db"; expect_build OLD "missing db"
	drop_case
}

test_failed_evidence_query_refuses_before_any_upload() {
	new_case; FAKE_SQLITE_FAIL=1; export FAKE_SQLITE_FAIL
	deploy; expect_rc 1 "failed query"; no_staging "failed query"; no_swap "failed query"
	drop_case
}

test_non_numeric_or_binary_run_count_refuses() {
	for runs in '' 'abc' '-1' "$(printf 'x\001')"; do
		new_case; FAKE_RUNS="$runs"; export FAKE_RUNS
		deploy; expect_rc 1 "run count [$runs]"; no_staging "run count [$runs]"; no_swap "run count [$runs]"
		drop_case
	done
}

test_integrity_failure_refuses_before_swap() {
	new_case; FAKE_INTEGRITY=bad; export FAKE_INTEGRITY
	deploy; expect_rc 75 "integrity"; no_swap "integrity"; expect_build OLD "integrity"
	drop_case
}

test_backup_copy_counts_must_match_the_live_database() {
	new_case; FAKE_BACKUP_JOBS=9; export FAKE_BACKUP_JOBS
	deploy; expect_rc 75 "backup counts"; out_has "backup copy counts differ" "backup counts"
	no_swap "backup counts"; expect_build OLD "backup counts"
	drop_case
}

test_truncated_upload_refuses_and_reports_staging() {
	new_case; FAKE_TRUNCATE_UPLOAD=10; export FAKE_TRUNCATE_UPLOAD
	deploy; expect_rc 75 "truncated upload"; out_has "staging left" "truncated upload"
	no_swap "truncated upload"; expect_build OLD "truncated upload"
	drop_case
}

test_slot_digest_mismatch_refuses_before_swap() {
	new_case; FAKE_BAD_SLOT=1; export FAKE_BAD_SLOT
	deploy; expect_rc 75 "slot digest"; no_swap "slot digest"; expect_build OLD "slot digest"
	drop_case
}

test_precreated_slot_is_residue_and_is_never_overwritten() {
	new_case; fixed_id
	printf 'keep\n' >"$BK/slot/aurelia.slot-20260101T000000Z-deadbeef"
	deploy; expect_rc 1 "pre-created slot"; out_has "residue" "pre-created slot"
	grep -q '^keep$' "$BK/slot/aurelia.slot-20260101T000000Z-deadbeef" || fail "pre-created slot was overwritten"
	no_swap "pre-created slot"
	drop_case
}

test_precreated_backup_directory_is_refused_without_overwrite() {
	new_case; fixed_id
	mkdir -p "$BK/20260101T000000Z-deadbeef"; printf 'keep\n' >"$BK/20260101T000000Z-deadbeef/aurelia.previous"
	deploy; expect_rc 75 "pre-created backup"; no_swap "pre-created backup"; expect_build OLD "pre-created backup"
	grep -q '^keep$' "$BK/20260101T000000Z-deadbeef/aurelia.previous" || fail "pre-existing backup was overwritten"
	drop_case
}

test_precreated_staging_directory_is_refused_without_overwrite() {
	new_case; fixed_id
	mkdir -p "$ROOT/tmp/aurelia-deploy-20260101T000000Z-deadbeef"; printf 'keep\n' >"$ROOT/tmp/aurelia-deploy-20260101T000000Z-deadbeef/marker"
	deploy; expect_rc 1 "pre-created staging"; no_swap "pre-created staging"
	grep -q '^keep$' "$ROOT/tmp/aurelia-deploy-20260101T000000Z-deadbeef/marker" || fail "pre-existing staging was overwritten"
	drop_case
}

test_paths_inside_dot_aurelia_are_refused() {
	new_case; AURELIA_DEPLOY_SANDBOX_ROOT="$CASE/x/.aurelia/root"; export AURELIA_DEPLOY_SANDBOX_ROOT
	deploy; expect_rc 2 "inside .aurelia"; no_swap "inside .aurelia"
	drop_case
}

test_host_outside_pattern_is_refused_before_ssh() {
	new_case; RC=0; sh "$DEPLOY" "$CASE/candidate" "-oProxyCommand=x" maneschy >"$CASE/out" 2>&1 || RC=$?
	expect_rc 2 "option-like host"; [ ! -s "$FAKE_LOG/ssh.log" ] || fail "option-like host reached ssh"
	drop_case
}

test_post_swap_digest_mismatch_stops_before_restart() {
	new_case; FAKE_SWAP_CORRUPT=1; export FAKE_SWAP_CORRUPT
	deploy; expect_rc 78 "post-swap mismatch"
	if grep -q restart "$FAKE_LOG/systemctl.log" 2>/dev/null; then fail "service restarted after a failed post-swap check"; fi
	drop_case
}

test_utility_refusal_before_exchange_writes_no_pending_manifest() {
	new_case; FAKE_SWAP_REFUSE=1; export FAKE_SWAP_REFUSE
	deploy; expect_rc 76 "utility refusal"; out_has "probe proof rejected" "utility refusal"
	[ "$(manifest_count '1-pending')" = 0 ] || fail "utility refusal wrote a pending manifest"
	expect_build OLD "utility refusal"
	drop_case
}

test_probe_is_never_run_by_deploy_and_continuity_is_not_created() {
	new_case; deploy; expect_rc 0 "no probe"
	if grep -Eq '(prepare|probe) ' "$FAKE_LOG/swap.log"; then fail "deploy invoked a probe operation"; fi
	grep -q -- '--probe-dir' "$FAKE_LOG/swap.log" || fail "swap did not receive --probe-dir"
	[ ! -e "$NHOME/.aurelia/data/continuity.db" ] || fail "continuity.db was created"
	drop_case
}

# ---- pure helpers sourced from the library ----

test_library_path_and_version_guards() {
	RC=0; sh -c ". '$LIB'; nas_require_under '/x/.aurelia/a' '/x/.aurelia' label" >/dev/null 2>&1 || RC=$?
	[ "$RC" = 2 ] || fail "nas_require_under accepted a path under ~/.aurelia"
	RC=0; sh -c ". '$LIB'; nas_require_under '/x/backups/a' '/y' label" >/dev/null 2>&1 || RC=$?
	[ "$RC" = 2 ] || fail "nas_require_under accepted a path outside its root"
	RC=0; sh -c ". '$LIB'; nas_require_version '0.72.1x'" >/dev/null 2>&1 || RC=$?
	[ "$RC" = 1 ] || fail "nas_require_version accepted a non-semver value"
	RC=0; sh -c ". '$LIB'; nas_require_under '/home/x/aurelia/stage' '/tmp' label" >/dev/null 2>&1 || RC=$?
	[ "$RC" = 2 ] || fail "nas_require_under accepted a staging path outside /tmp"
	sh -c ". '$LIB'; nas_validate_host 'aurelia-nas'" >/dev/null 2>&1 || fail "valid host refused"
	sh -c ". '$LIB'; nas_validate_host 'bad host'" >/dev/null 2>&1 && fail "host with a space accepted"
	return 0
}


test_invalid_user_and_multiline_host_refused_locally() {
	new_case
	for user in '' 'bad user' '-x'; do
		RC=0; sh "$DEPLOY" "$CASE/candidate" "$SANDBOX_HOST" "$user" >"$CASE/out" 2>&1 || RC=$?
		expect_rc 2 "invalid user"
	done
	sh -c '. "$1"; nas_validate_host "$2"' sh "$LIB" "$(printf 'valid\nextra')" && fail "multiline host accepted"
	[ ! -s "$FAKE_LOG/ssh.log" ] || fail "invalid input reached ssh"
	drop_case
}

test_missing_target_refuses_even_with_force() {
	new_case; export FORCE=1
	mv "$FAKE_LIVE_BIN" "$CASE/original"
	deploy; expect_rc 1 "missing target"; no_swap "missing target"; no_staging "missing target"
	drop_case
}

test_mount_mismatch_refuses_before_any_upload() {
	new_case; FAKE_MNT_SLOT=54; export FAKE_MNT_SLOT
	deploy; expect_rc 1 "mount mismatch"; out_has "did not reach READY" "mount mismatch"
	no_staging "mount mismatch"; no_swap "mount mismatch"
	drop_case
}

test_cron_started_after_the_post_upload_check_is_rechecked_before_swap() {
	new_case; FAKE_CRON_AT=3; export FAKE_CRON_AT
	deploy; expect_rc 72 "pre-swap recheck"; no_swap "pre-swap recheck"; expect_build OLD "pre-swap recheck"
	drop_case
}

test_count_divergence_after_restart_is_unhealthy() {
	new_case; FAKE_JOBS_AFTER=9; export FAKE_JOBS_AFTER
	deploy; expect_rc 77 "count divergence after restart"; expect_build NEW "count divergence after restart"
	[ "$(manifest_count '[.]2-unhealthy[.]json$')" = 1 ] || fail "count divergence: no unhealthy manifest"
	drop_case
}

test_swap_output_does_not_break_ready_channel() {
	new_case; export FAKE_SWAP_OUTPUT=1
	deploy; expect_rc 0 "utility prints to stdout"; expect_build NEW "swap with stdout"
	drop_case
}

test_bad_invocation_refused_before_swap() {
	new_case; export FAKE_BAD_INV=1
	deploy; expect_rc 73 "invalid invocation"; no_swap "invalid invocation"
	drop_case
}

test_remote_prerequisites_before_writes() {
	for tool in flock jq; do
		new_case; export FAKE_MISSING="$tool"
		deploy; expect_rc 1 "missing $tool"; out_has "$tool is missing" "missing $tool"
		no_staging "missing $tool"; no_swap "missing $tool"
		drop_case
	done
}

run_all() {
	for t in $(grep -h -o '^test_[a-z_0-9]*' "$0" "$REPO/scripts/nas-test/recovery.sh" "$REPO/scripts/nas-test/health.sh" | sort -u); do
		if [ -n "${ONLY:-}" ] && [ "$t" != "$ONLY" ]; then continue; fi
		before=$FAILS
		"$t"
		if [ "$FAILS" = "$before" ]; then pass; fi
	done
	printf 'passed=%s failed=%s\n' "$PASSES" "$FAILS"
	[ "$PASSES" -gt 0 ] && [ "$FAILS" = 0 ]
}

run_all
