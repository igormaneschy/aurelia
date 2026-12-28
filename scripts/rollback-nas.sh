#!/bin/sh
# Manual rollback of the Aurelia binary on the NAS. Never called by deploy-nas.sh.
# Usage: rollback-nas.sh <backup-dir-absolute> [ssh-host] [nas-user]
# The backup dir is <nas-home>/backups/aurelia-deploy/<deploy-id>. Its aurelia.previous must
# match the latest manifest for that id. Data is never restored.
set -eu

SRC_ARG="${1:-}"
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
REPO_DIR="$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)"
[ -n "$SRC_ARG" ] || { echo "usage: $0 <backup-dir-absolute> [ssh-host] [nas-user]" >&2; exit 2; }
. "$SCRIPT_DIR/deploy-nas-lib.sh"

HOST="${2-${AURELIA_NAS_HOST:-aurelia-nas}}"
NAS_USER="${3-${AURELIA_NAS_USER:-aurelia}}"
nas_validate_user "$NAS_USER" || nas_refuse 2 "NAS user is empty or outside the allowed pattern"
nas_validate_host "$HOST" || nas_refuse 2 "SSH host is empty or outside the allowed pattern"
if [ -n "${AURELIA_DEPLOY_SANDBOX_ROOT:-}" ] && [ "$HOST" != "sandbox-nas-test" ]; then
	nas_refuse 2 "the sandbox root is only valid with the sandbox test host"
fi
nas_require_tools
nas_require_literal "$SRC_ARG" "backup directory"
SRC_ID="${SRC_ARG##*/}"
nas_require_id "$SRC_ID"
nas_set_paths "$NAS_USER" "$(nas_new_id)" "$SRC_ARG"
[ "$SRC_ARG" = "$BK/$SRC_ID" ] || nas_refuse 2 "backup directory must be $BK/<deploy-id>"
VERSION="$(nas_expected_version "$REPO_DIR")"
nas_require_version "$VERSION"
LOCAL_SHA=""
LOCAL_SIZE=0
echo "rollback-nas: restoring the binary from $SRC_ARG on $HOST"

SESSION="$(mktemp "${TMPDIR:-/tmp}/aurelia-rollback-session.XXXXXX")"
trap 'rm -f "$SESSION"' EXIT HUP INT TERM
nas_render rollback.sh.in "$SESSION"
nas_ssh "$HOST" "$(nas_remote_command "$SESSION")" </dev/null
echo "rollback-nas: session finished on $HOST"
