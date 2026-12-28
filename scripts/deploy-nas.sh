#!/bin/sh
# Deploy the Aurelia daemon to the NAS (systemd user unit aurelia.service).
# Flow (openspec change harden-nas-deploy, design D1-D13): one SSH session takes the lock,
# reconciles the last manifest, checks runs and cron, and only then answers READY. This
# script streams the binary on that same connection after READY. The remote side rechecks
# its SHA and the activity evidence, backs up, records a manifest, swaps with the utility
# that holds a probe proof for this boot, restarts and checks health. A failed health check
# never rolls back here; use scripts/rollback-nas.sh by hand.
# Usage: deploy-nas.sh <linux-amd64-binary> [ssh-host] [nas-user]
set -eu

LOCAL_BIN="${1:-}"
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
REPO_DIR="$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)"
if [ -z "$LOCAL_BIN" ] || [ ! -f "$LOCAL_BIN" ]; then
	echo "usage: $0 <linux-amd64-binary> [ssh-host] [nas-user]" >&2
	exit 2
fi
. "$SCRIPT_DIR/deploy-nas-lib.sh"

SESSION=""
IO_DIR=""
cleanup_local() {
	[ -z "$IO_DIR" ] || rm -rf "$IO_DIR"
	[ -z "$SESSION" ] || rm -f "$SESSION"
}
trap cleanup_local EXIT HUP INT TERM

file_host=""
file_user=""
if [ -z "${AURELIA_DEPLOY_SANDBOX_ROOT:-}" ] && [ "$(uname -s)" = "Darwin" ] && [ -f "$SCRIPT_DIR/macos/env-nas.sh" ]; then
	ENV_NAS_FILE="${AURELIA_ENV_FILE:-${HOME}/Workspaces/aurelia/.env.nas}"
	sh "$SCRIPT_DIR/macos/env-nas.sh" --file "$ENV_NAS_FILE" --legacy-fallback --check
	file_host="$(sh "$SCRIPT_DIR/macos/env-nas.sh" --file "$ENV_NAS_FILE" --legacy-fallback --get AURELIA_NAS_HOST)"
	file_user="$(sh "$SCRIPT_DIR/macos/env-nas.sh" --file "$ENV_NAS_FILE" --legacy-fallback --get AURELIA_NAS_USER)"
fi
if [ $# -ge 2 ]; then HOST="$2"; else HOST="${AURELIA_NAS_HOST:-${file_host:-aurelia-nas}}"; fi
if [ $# -ge 3 ]; then NAS_USER="$3"; else NAS_USER="${AURELIA_NAS_USER:-${file_user:-aurelia}}"; fi
nas_validate_user "$NAS_USER" || nas_refuse 2 "NAS user is empty or outside the allowed pattern"
nas_validate_host "$HOST" || nas_refuse 2 "SSH host is empty or outside the allowed pattern"
if [ -n "${AURELIA_DEPLOY_SANDBOX_ROOT:-}" ] && [ "$HOST" != "sandbox-nas-test" ]; then
	nas_refuse 2 "the sandbox root is only valid with the sandbox test host"
fi
nas_require_tools
case "$(file -b "$LOCAL_BIN")" in
*ELF*) ;;
*) nas_refuse 1 "refusing a non-ELF binary" ;;
esac

ID="$(nas_new_id)"
nas_set_paths "$NAS_USER" "$ID"
LOCAL_SHA="$(nas_sha256 "$LOCAL_BIN")"
LOCAL_SIZE="$(wc -c <"$LOCAL_BIN" | tr -d ' ')"
VERSION="$(nas_expected_version "$REPO_DIR")"
nas_require_version "$VERSION"
SESSION="$(mktemp "${TMPDIR:-/tmp}/aurelia-deploy-session.XXXXXX")"
IO_DIR="$(mktemp -d "${TMPDIR:-/tmp}/aurelia-deploy-io.XXXXXX")"
nas_render deploy.sh.in "$SESSION"
mkfifo "$IO_DIR/in" "$IO_DIR/out"
echo "deploy-nas: $LOCAL_BIN -> $NAS_USER@$HOST:$BIN (id $ID)"
nas_ssh "$HOST" "$(nas_remote_command "$SESSION")" <"$IO_DIR/in" >"$IO_DIR/out" &
SSH_PID=$!
exec 3>"$IO_DIR/in"
READY=""
IFS= read -r READY <"$IO_DIR/out" || true
if [ "$READY" != READY ]; then
	exec 3>&-
	SSH_RC=0
	wait "$SSH_PID" || SSH_RC=$?
	nas_refuse 1 "remote session did not reach READY (ssh exit $SSH_RC); nothing was uploaded"
fi
UPLOAD_RC=0
cat "$LOCAL_BIN" >&3 || UPLOAD_RC=$?
exec 3>&-
SSH_RC=0
wait "$SSH_PID" || SSH_RC=$?
[ "$SSH_RC" = 0 ] || nas_refuse "$SSH_RC" "remote session failed after READY (upload exit $UPLOAD_RC); see the staging path in the remote output"
echo "deploy-nas: deployment session finished on $HOST"
