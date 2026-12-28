# ai-jail is the unit's MainPID. Only the installed executable in that
# unit's cgroup can satisfy the daemon identity check.
jailed_case() {
	new_case
	group="$ROOT/sys/fs/cgroup/app.slice/aurelia.service"
	mkdir -p "$group" "$ROOT/proc/4243" "$ROOT/proc/4244" "$ROOT/usr/local/bin"
	printf 'wrapper\n' >"$ROOT/usr/local/bin/ai-jail"
	export FAKE_PID=4243
	ln -s "$ROOT/usr/local/bin/ai-jail" "$ROOT/proc/4243/exe"
	ln -s "$FAKE_LIVE_BIN" "$ROOT/proc/4244/exe"
	printf '4243\n4244\n' >"$group/cgroup.procs"
}

test_jailed_daemon_deploy_and_rollback() {
	jailed_case
	deploy; expect_rc 0 "jailed deploy"
	rollback "$BK/$(latest_deploy_id)"; expect_rc 0 "jailed rollback"
	expect_build OLD "jailed rollback"
	drop_case
}

test_jailed_daemon_requires_both_processes_in_unit() {
	for only in 4243 4244; do
		jailed_case
		printf '%s\n' "$only" >"$group/cgroup.procs"
		deploy; expect_rc 77 "missing process in cgroup"
		drop_case
	done
}

test_jailed_daemon_ambiguous_is_unhealthy() {
	jailed_case
	mkdir -p "$ROOT/proc/4245"
	ln -s "$FAKE_LIVE_BIN" "$ROOT/proc/4245/exe"
	printf '4245\n' >>"$group/cgroup.procs"
	deploy; expect_rc 77 "ambiguous daemon"
	drop_case
}

test_unknown_wrapper_is_unhealthy() {
	jailed_case
	export FAKE_PID=4246
	mkdir -p "$ROOT/proc/4246"
	ln -s "$CASE/stale-old" "$ROOT/proc/4246/exe"
	printf '4246\n' >>"$group/cgroup.procs"
	deploy; expect_rc 77 "unknown wrapper"
	drop_case
}

# ---- health: invocation, epoch, process, version, marker (2.23 and health area) ----

test_journal_from_previous_invocation_is_not_accepted() {
	new_case; FAKE_JOURNAL=""; export FAKE_JOURNAL; FAKE_JOURNAL_OLD="bridge started — waiting for commands on stdin"; export FAKE_JOURNAL_OLD
	deploy; expect_rc 77 "old marker"; expect_build NEW "old marker"
	drop_case
}

test_same_invocation_as_before_restart_is_unhealthy() {
	new_case; FAKE_INV_SAME=1; export FAKE_INV_SAME
	deploy; expect_rc 77 "same invocation"
	drop_case
}

test_stale_process_binary_is_unhealthy() {
	new_case; FAKE_LIVE_BIN="$CASE/stale-old"; export FAKE_LIVE_BIN
	deploy; expect_rc 77 "stale exe"
	drop_case
}

test_main_pid_zero_is_unhealthy() {
	new_case; FAKE_PID=0; export FAKE_PID
	deploy; expect_rc 77 "pid zero"
	drop_case
}

test_version_prefix_does_not_satisfy_expected_version() {
	new_case; FAKE_VERSION="${EXPECTED_VERSION}0"; export FAKE_VERSION
	deploy; expect_rc 77 "version prefix"
	drop_case
}

test_journal_query_uses_the_manifest_restart_epoch_and_current_invocation() {
	new_case; deploy; expect_rc 0 "journal query"
	ID=$(latest_deploy_id); EP=$(jq -r .restart_epoch "$BK/state/$ID.2-healthy.json")
	[ -n "$EP" ] && [ "$EP" -gt 0 ] || fail "manifest lacks a restart epoch"
	grep -q -- "--since @$EP" "$FAKE_LOG/journal.log" || fail "journal query did not use the manifest restart epoch $EP"
	grep -q -- "_SYSTEMD_INVOCATION_ID=$NEW_INV" "$FAKE_LOG/journal.log" || fail "journal query lacks the current invocation"
	drop_case
}

revalidated_case() {
	jailed_case; export FAKE_JOURNAL=""
	deploy; expect_rc 77 "original unhealthy"
	unset FAKE_JOURNAL
	BKID=$(latest_deploy_id)
	original="$BK/state/$BKID.2-unhealthy.json"
	receipt="$BK/state/$BKID.3-revalidated.json"
	original_sha=$(sha_of "$original")
	jq --arg inv "$NEW_INV" '.state="healthy" | .revalidated_invocation=$inv | .revalidated_at=(.restart_epoch | tonumber | todateiso8601)' "$original" >"$receipt"
	: >"$FAKE_LOG/swap.log"
}

test_revalidated_deploy_preserves_unhealthy_record() {
	revalidated_case
	fake_aurelia NEXT >"$CASE/candidate"
	deploy; expect_rc 0 "approved revalidation"; expect_build NEXT "after revalidation"
	[ "$(sha_of "$original")" = "$original_sha" ] || fail "changed original manifest"
	drop_case
}

test_revalidated_deploy_allows_manual_rollback() {
	revalidated_case
	rollback "$BK/$BKID"; expect_rc 0 "rollback after revalidation"
	expect_build OLD "rollback after revalidation"
	drop_case
}

test_revalidation_requires_matching_unhealthy_manifest() {
	for problem in missing changed; do
		revalidated_case
		case "$problem" in
		missing) mv "$original" "$CASE/hidden" ;;
		changed) jq '.previous_version="1.2.3"' "$original" >"$CASE/changed"; cat "$CASE/changed" >"$original" ;;
		esac
		deploy; expect_rc 1 "invalid revalidation"; no_swap "invalid revalidation"
		out_has "incerto" "invalid revalidation"
		drop_case
	done
}
