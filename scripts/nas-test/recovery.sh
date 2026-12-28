# Recovery, interrupted sessions, manual rollback and manifest integrity.
# ---- interruption and reconciliation (2.20, 2.21) ----

test_interrupted_exchange_leaves_pending_manifest_and_next_run_reconciles() {
	new_case; FAKE_EXCHANGE_FAIL=1; export FAKE_EXCHANGE_FAIL
	deploy; expect_rc 76 "interrupted exchange"; expect_build OLD "interrupted exchange"
	[ "$(manifest_count '[.]1-pending[.]json$')" = 1 ] || fail "interrupted exchange: no pending manifest"
	unset FAKE_EXCHANGE_FAIL; : >"$FAKE_LOG/swap.log"
	deploy; expect_rc 0 "reconcile after interrupted exchange"; out_has "interrupted swap did not happen" "reconcile"
	expect_build NEW "reconcile after interrupted exchange"
	drop_case
}

test_ambiguous_target_after_pending_is_refused() {
	new_case; FAKE_EXCHANGE_FAIL=1; export FAKE_EXCHANGE_FAIL
	deploy; expect_rc 76 "pending for ambiguity"
	unset FAKE_EXCHANGE_FAIL; printf 'unknown-binary\n' >"$NHOME/.aurelia/bin/aurelia"; : >"$FAKE_LOG/swap.log"
	deploy; expect_rc 1 "ambiguous target"; out_has "ambiguous" "ambiguous target"; no_swap "ambiguous target"
	drop_case
}

test_unhealthy_last_deploy_requires_operator_decision() {
	new_case; FAKE_LIVE_BIN="$CASE/stale-old"; export FAKE_LIVE_BIN
	deploy; expect_rc 77 "unhealthy first"; expect_build NEW "unhealthy first"
	unset FAKE_LIVE_BIN; : >"$FAKE_LOG/swap.log"
	deploy; expect_rc 1 "unhealthy previous"; out_has "operator decision" "unhealthy previous"; no_swap "unhealthy previous"
	drop_case
}

test_interrupted_healthy_pending_is_reconciled_as_healthy() {
	new_case; deploy; expect_rc 0 "first deploy"
	BKID=$(latest_deploy_id); NEWSHA=$(sha_of "$NHOME/.aurelia/bin/aurelia")
	OLDSHA=$(sha_of "$BK/$BKID/aurelia.previous")
	put_manifest "20261228T120001Z-cccccccc.1-pending.json" "$(json_manifest 20261228T120001Z-cccccccc installed-pending-health "$NEWSHA" "$OLDSHA" "$BK/$BKID/aurelia.previous" "$OLDSHA")"
	mv "$BK/slot/aurelia.slot-$BKID" "$BK/slot/aurelia.slot-20261228T120001Z-cccccccc"
	deploy; expect_rc 0 "reconcile healthy"; out_has "reconciled as healthy" "reconcile healthy"
	drop_case
}

# ---- rollback (2.25) ----

test_rollback_restores_previous_build_and_preserves_failed_binary() {
	new_case; deploy; expect_rc 0 "setup"
	BKID=$(latest_deploy_id); : >"$FAKE_LOG/swap.log"
	rollback "$BK/$BKID"; expect_rc 0 "rollback"; expect_build OLD "rollback"
	ls "$BK/$BKID" | grep -q '^failed-' || fail "rollback did not preserve the failed binary"
	[ "$(manifest_count '[.]2-healthy[.]json$')" -ge 2 ] || fail "rollback wrote no healthy manifest"
	no_remote_write_commands "rollback"
	drop_case
}

test_rollback_refused_when_run_active() {
	new_case; deploy; BKID=$(latest_deploy_id); FAKE_RUNS=1; export FAKE_RUNS
	rollback "$BK/$BKID"; expect_rc 72 "rollback run active"; expect_build NEW "rollback run active"
	drop_case
}

test_rollback_refused_when_cron_running() {
	new_case; deploy; BKID=$(latest_deploy_id); FAKE_CRON_RUNNING=1; export FAKE_CRON_RUNNING
	rollback "$BK/$BKID"; expect_rc 72 "rollback cron"; expect_build NEW "rollback cron"
	drop_case
}

test_rollback_refused_on_invalid_evidence() {
	new_case; deploy; BKID=$(latest_deploy_id); FAKE_SQLITE_FAIL=1; export FAKE_SQLITE_FAIL
	rollback "$BK/$BKID"; expect_rc 72 "rollback evidence"; expect_build NEW "rollback evidence"
	drop_case
}

test_rollback_refused_on_incerto_manifest() {
	new_case; deploy; BKID=$(latest_deploy_id)
	printf '{broken' >"$BK/state/$BKID.2-healthy.json"
	rollback "$BK/$BKID"; expect_rc 73 "rollback incerto"; expect_build NEW "rollback incerto"
	drop_case
}

test_rollback_refused_when_backup_sha_diverges() {
	new_case; deploy; BKID=$(latest_deploy_id); printf 'x' >>"$BK/$BKID/aurelia.previous"
	rollback "$BK/$BKID"; expect_rc 73 "rollback sha"; expect_build NEW "rollback sha"
	drop_case
}

test_rollback_refused_when_utility_has_no_proof() {
	new_case; deploy; BKID=$(latest_deploy_id); FAKE_SWAP_REFUSE=3; export FAKE_SWAP_REFUSE
	rollback "$BK/$BKID"; expect_rc 76 "rollback no proof"; expect_build NEW "rollback no proof"
	drop_case
}

test_rollback_with_wrong_restored_version_is_unhealthy() {
	new_case; deploy; BKID=$(latest_deploy_id); FAKE_VERSION=9.9.9; export FAKE_VERSION
	rollback "$BK/$BKID"; expect_rc 77 "rollback version"
	drop_case
}

test_second_rollback_from_the_same_backup_is_refused() {
	new_case; deploy; BKID=$(latest_deploy_id)
	rollback "$BK/$BKID"; expect_rc 0 "first rollback"
	rollback "$BK/$BKID"; expect_rc 73 "second rollback"; out_has "not for this backup" "second rollback"
	drop_case
}

test_pending_without_its_slot_is_incerto_and_nothing_is_swapped() {
	new_case; deploy; expect_rc 0 "first deploy"
	BKID=$(latest_deploy_id); NEWSHA=$(sha_of "$NHOME/.aurelia/bin/aurelia"); OLDSHA=$(sha_of "$BK/$BKID/aurelia.previous")
	put_manifest "99991231T235959Z-dddddddd.1-pending.json" "$(json_manifest 99991231T235959Z-dddddddd installed-pending-health "$NEWSHA" "$OLDSHA" "$BK/$BKID/aurelia.previous" "$OLDSHA")"
	: >"$FAKE_LOG/swap.log"
	deploy; expect_rc 1 "pending without slot"; out_has "incerto" "pending without slot"; no_swap "pending without slot"
	drop_case
}

test_pending_with_previous_target_and_no_slot_is_incerto() {
	new_case; deploy; expect_rc 0 "first deploy"
	BKID=$(latest_deploy_id); NEWSHA=$(sha_of "$NHOME/.aurelia/bin/aurelia"); OLDSHA=$(sha_of "$BK/$BKID/aurelia.previous")
	cp "$BK/$BKID/aurelia.previous" "$NHOME/.aurelia/bin/aurelia"
	put_manifest "99991231T235959Z-eeeeeeee.1-pending.json" "$(json_manifest 99991231T235959Z-eeeeeeee installed-pending-health "$NEWSHA" "$OLDSHA" "$BK/$BKID/aurelia.previous" "$OLDSHA")"
	: >"$FAKE_LOG/swap.log"
	deploy; expect_rc 1 "previous target without slot"; out_has "incerto" "previous target without slot"; no_swap "previous target without slot"
	drop_case
}

crash_deploy() {
	new_case; export FAKE_KERNEL_LOCK=1 FAKE_SESSION_CRASH="$1"
	deploy; expect_rc 137 "session killed $1"
	[ "$(manifest_count '1-pending')" = 1 ] || fail "missing pending manifest"
	[ "$(manifest_count '[.]2-')" = 0 ] || fail "unexpected final manifest"
	unset FAKE_SESSION_CRASH; : >"$FAKE_LOG/swap.log"
}

test_session_killed_before_exchange_leaves_pending_and_rerun_reconciles() {
	crash_deploy before; expect_build OLD "killed before exchange"
	deploy; expect_rc 0 "rerun before exchange"; out_has "did not happen" "rerun before exchange"
	expect_build NEW "rerun before exchange"
	drop_case
}

test_session_killed_after_exchange_without_proven_health_is_incerto() {
	crash_deploy after; expect_build NEW "killed after exchange"
	deploy; expect_rc 1 "rerun after exchange"; out_has "not healthy" "rerun after exchange"
	no_swap "rerun after exchange"
	[ "$(ls "$ROOT/tmp" | grep -c '^aurelia-deploy-')" = 1 ] || fail "new staging before health"
	drop_case
}

test_session_killed_after_restart_records_reconciliation_before_deploy() {
	crash_deploy restart; BKID=$(latest_deploy_id)
	deploy; expect_rc 0 "rerun after restart"; out_has "reconciled as healthy" "rerun after restart"
	jq -e --arg id "$BKID" '.id == $id and .state == "healthy"' "$BK/state"/reconciled-*.json >/dev/null || fail "missing reconciliation"
	drop_case
}

test_rollback_reconciles_interrupted_deploy() {
	crash_deploy restart; BKID=$(latest_deploy_id)
	rollback "$BK/$BKID"; expect_rc 0 "rollback after restart"; expect_build OLD "manual recovery"
	out_has "reconciled as healthy" "rollback after restart"
	drop_case
}

test_rollback_rejects_pending_without_exchange() {
	crash_deploy before; BKID=$(latest_deploy_id)
	rollback "$BK/$BKID"; expect_rc 73 "rollback before exchange"
	out_has "did not happen" "rollback before exchange"; no_swap "rollback before exchange"
	drop_case
}

test_legacy_and_known_previous_state() {
	new_case; deploy; expect_rc 0 "legacy"
	BKID=$(latest_deploy_id)
	jq -e '.previous_state == "legado-sem-historico"' "$BK/state/$BKID.2-healthy.json" >/dev/null || fail "legacy state"
	fake_aurelia NEXT >"$CASE/candidate"
	deploy; expect_rc 0 "known"
	jq -e '.previous_state == "conhecido"' "$BK/state/$(latest_deploy_id).2-healthy.json" >/dev/null || fail "known state"
	drop_case
}
test_rollback_rejects_nonliteral_source() {
	new_case
	for src in 'relative' '/home/$USER/backups'; do
		rollback "$src"; expect_rc 2 "nonliteral source"
	done
	[ ! -s "$FAKE_LOG/ssh.log" ] || fail "invalid source reached ssh"
	drop_case
}

test_manifest_with_missing_backup_file_is_incerto() {
	new_case; OLDSHA=$(sha_of "$NHOME/.aurelia/bin/aurelia")
	put_manifest "20260101T000000Z-aaaaaaaa.2-healthy.json" "$(json_manifest 20260101T000000Z-aaaaaaaa healthy "$OLDSHA" "$OLDSHA" "$BK/20260101T000000Z-aaaaaaaa/aurelia.previous" "$OLDSHA")"
	deploy; expect_rc 1 "missing backup"; out_has "backup missing" "missing backup"; no_swap "missing backup"
	drop_case
}

test_interrupted_pending_with_unhealthy_target_is_incerto() {
	new_case; deploy; expect_rc 0 "first deploy"
	BKID=$(latest_deploy_id); NEWSHA=$(sha_of "$NHOME/.aurelia/bin/aurelia"); OLDSHA=$(sha_of "$BK/$BKID/aurelia.previous")
	put_manifest "20261228T120001Z-cccccccc.1-pending.json" "$(json_manifest 20261228T120001Z-cccccccc installed-pending-health "$NEWSHA" "$OLDSHA" "$BK/$BKID/aurelia.previous" "$OLDSHA")"
	mv "$BK/slot/aurelia.slot-$BKID" "$BK/slot/aurelia.slot-20261228T120001Z-cccccccc"
	FAKE_JOURNAL=""; export FAKE_JOURNAL; : >"$FAKE_LOG/swap.log"
	deploy; expect_rc 1 "pending unhealthy"; out_has "not healthy" "pending unhealthy"; no_swap "pending unhealthy"
	drop_case
}
test_missing_slot_and_state_dirs_are_created_before_the_copy() {
	new_case; rm -rf "$BK/slot" "$BK/state"
	deploy; expect_rc 0 "missing slot and state dirs"; expect_build NEW "missing slot and state dirs"
	[ -n "$(ls "$BK/slot" 2>/dev/null | grep '^aurelia[.]slot-')" ] || fail "slot was not created under the new slot directory"
	[ -n "$(ls "$BK/state" 2>/dev/null | grep '[.]2-healthy[.]json$')" ] || fail "manifest was not written under the new state directory"
	drop_case
}

test_manifest_collision_at_restart_keeps_existing_file() {
	new_case; FAKE_COLLIDE="$BK/state"; export FAKE_COLLIDE
	deploy; expect_rc 75 "manifest collision"; out_has "already exists" "manifest collision"
	[ "$(cat "$BK/state/"*.2-healthy.json)" = sentinel ] || fail "existing healthy manifest was overwritten"
	drop_case
}

test_retry_manual_rollback_after_session_loss() {
	new_case; deploy; expect_rc 0 "setup"; BKID=$(latest_deploy_id)
	export FAKE_KERNEL_LOCK=1 FAKE_SESSION_CRASH=before
	rollback "$BK/$BKID"; expect_rc 137 "interrupted rollback"; expect_build NEW "before rollback swap"
	unset FAKE_SESSION_CRASH
	rollback "$BK/$BKID"; expect_rc 0 "retry rollback"; expect_build OLD "retry rollback"
	drop_case
}

test_interrupted_restart_preserves_count_check() {
	crash_deploy restart; export FAKE_JOBS_AFTER=9
	deploy; expect_rc 1 "counts after interrupted restart"; no_swap "counts after interrupted restart"
	out_has "not healthy" "divergent counts"
	drop_case
}

test_corrupt_manifest_is_incerto_without_writes() {
	new_case; put_manifest "20260101T000000Z-aaaaaaaa.2-healthy.json" "{not json"
	deploy; expect_rc 1 "corrupt manifest"; out_has "incerto" "corrupt manifest"
	no_backup_dirs "corrupt manifest"; no_swap "corrupt manifest"; expect_build OLD "corrupt manifest"
	drop_case
}

test_manifest_whose_id_differs_from_its_name_is_refused() {
	new_case; put_manifest "20260101T000000Z-aaaaaaaa.2-healthy.json" "$(json_manifest 20251231T000000Z-cccccccc healthy "$(sha_of "$NHOME/.aurelia/bin/aurelia")" x "$BK/x/aurelia.previous" x)"
	deploy; expect_rc 1 "foreign id"; no_swap "foreign id"
	drop_case
}

test_manifest_backup_outside_backup_root_is_refused() {
	new_case; OLDSHA=$(sha_of "$NHOME/.aurelia/bin/aurelia")
	put_manifest "20260101T000000Z-aaaaaaaa.2-healthy.json" "$(json_manifest 20260101T000000Z-aaaaaaaa healthy "$OLDSHA" "$OLDSHA" /tmp/aurelia.previous "$OLDSHA")"
	deploy; expect_rc 1 "backup outside root"; out_has "outside the backup root" "backup outside root"; no_swap "backup outside root"
	drop_case
}

test_missing_bindings_refuses_before_upload() {
	new_case
	mv "$NHOME/.aurelia/data/project_bindings.db" "$CASE/missing-bindings"
	deploy; expect_rc 1 "missing bindings"; no_staging "missing bindings"
	no_backup_dirs "missing bindings"; no_swap "missing bindings"
	drop_case
}

test_unresponsive_session_before_ready_closes_fifo() {
	new_case
	# Shorten only the local deadline; the fake transport blocks reading the
	# upload that a client waiting for READY must never send.
	export REAL_TIMEOUT
	REAL_TIMEOUT=$(command -v timeout)
	cat >"$CASE/bin/timeout" <<'EOF'
#!/bin/sh
[ "$1 $2 $3 $4" = "-k 5 330 ssh" ] || exit 98
shift 3
exec "$REAL_TIMEOUT" -k 1 1 "$@"
EOF
	cat >"$CASE/bin/ssh" <<'EOF'
#!/bin/sh
printf 'waiting\n' >"$FAKE_LOG/waiting"
exec /bin/cat >/dev/null
EOF
	chmod +x "$CASE/bin/timeout" "$CASE/bin/ssh"
	RC=0
	"$REAL_TIMEOUT" -k 1 8 sh "$DEPLOY" "$CASE/candidate" "$SANDBOX_HOST" maneschy >"$CASE/out" 2>&1 || RC=$?
	expect_rc 1 "stalled READY"; out_has "ssh exit 124" "stalled READY"
	[ -s "$FAKE_LOG/waiting" ] || fail "stalled transport was never started"
	no_staging "stalled READY"; no_swap "stalled READY"
	drop_case
}

test_older_id_is_refused_before_upload() {
	new_case; deploy; expect_rc 0 "initial deploy"
	fixed_id; : >"$FAKE_LOG/swap.log"
	deploy; expect_rc 1 "older id"; out_has "not newer" "older id"
	no_swap "older id"; expect_build NEW "older id"
	[ "$(ls "$ROOT/tmp" | grep -c '^aurelia-deploy-')" = 1 ] || fail "staging created for older id"
	drop_case
}

test_delayed_bridge_does_not_repeat_restart() {
	new_case; export FAKE_DELAY_BRIDGE=1
	deploy; expect_rc 0 "bridge startup delay"
	[ "$(cat "$FAKE_LOG/restarts")" = 1 ] || fail "restart repeated while waiting for bridge"
	[ "$(grep -c -- '_SYSTEMD_INVOCATION_ID=' "$FAKE_LOG/journal.log")" = 3 ] || fail "expected third journal read"
	drop_case
}
