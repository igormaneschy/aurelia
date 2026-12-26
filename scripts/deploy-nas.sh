#!/bin/sh
# Deploy the Aurelia daemon to the NAS over SSH.
#
# Production runs on the NAS as a systemd user unit (aurelia.service), not on
# this Mac's launchd agent. This is the only deploy path that reaches the bot.
# The binary is uploaded to a staging name and swapped with mv so the running
# daemon keeps its old inode until the service is restarted.
#
# Usage: deploy-nas.sh <linux-amd64-binary> [ssh-host] [nas-user]
set -eu

LOCAL_BIN="${1:-}"
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
file_host=""
file_user=""
if [ "$(uname -s)" = "Darwin" ] && [ -f "${SCRIPT_DIR}/macos/env-nas.sh" ]; then
    ENV_NAS_FILE="${AURELIA_ENV_FILE:-${HOME}/Workspaces/aurelia/.env.nas}"
    sh "${SCRIPT_DIR}/macos/env-nas.sh" --file "$ENV_NAS_FILE" --legacy-fallback --check
    file_host="$(sh "${SCRIPT_DIR}/macos/env-nas.sh" --file "$ENV_NAS_FILE" --legacy-fallback --get AURELIA_NAS_HOST)"
    file_user="$(sh "${SCRIPT_DIR}/macos/env-nas.sh" --file "$ENV_NAS_FILE" --legacy-fallback --get AURELIA_NAS_USER)"
fi
HOST="${2:-${AURELIA_NAS_HOST:-${file_host:-aurelia-nas}}}"
NAS_USER="${3:-${AURELIA_NAS_USER:-${file_user:-aurelia}}}"

if [ -z "$LOCAL_BIN" ] || [ ! -f "$LOCAL_BIN" ]; then
    echo "usage: $0 <linux-amd64-binary> [ssh-host] [nas-user]" >&2
    exit 2
fi

case "$(file -b "$LOCAL_BIN")" in
    *ELF*) ;;
    *) echo "refusing to deploy a non-ELF binary: $(file -b "$LOCAL_BIN")" >&2; exit 1 ;;
esac

BIN="/home/$NAS_USER/.aurelia/bin/aurelia"

echo "deploy-nas: $LOCAL_BIN -> $NAS_USER@$HOST:$BIN"

# Upload through the SSH stdin pipe, not scp: on this NAS the SFTP subsystem
# starts in a different filesystem namespace than the login shell (scp fails
# with "dest open ... No such file or directory", while shell writes work).
LOCAL_SIZE=$(wc -c < "$LOCAL_BIN" | tr -d ' ')
ssh -T "$HOST" "cat > '$BIN.new'" < "$LOCAL_BIN"
REMOTE_SIZE=$(ssh -T "$HOST" "wc -c < '$BIN.new'" | tr -d ' ')
if [ "$REMOTE_SIZE" != "$LOCAL_SIZE" ]; then
    echo "deploy-nas: upload size mismatch (local=$LOCAL_SIZE remote=$REMOTE_SIZE)" >&2
    exit 1
fi

# The heredoc is executed by a remote shell; arguments arrive via `sh -s --`.
ssh -T "$HOST" sh -s -- "$BIN" <<'REMOTE'
set -eu
BIN="$1"
test -d "$(dirname "$BIN")"
test -f "$BIN.new"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
if [ -f "$BIN" ]; then
    cp -p "$BIN" "$BIN.pre-deploy-$STAMP"
fi
mv "$BIN.new" "$BIN"
chmod 755 "$BIN"
systemctl --user restart aurelia.service
systemctl --user is-active aurelia.service
"$BIN" version 2>/dev/null || true
REMOTE

echo "deploy-nas: aurelia.service restarted on $HOST"
