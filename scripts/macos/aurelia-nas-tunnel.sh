#!/bin/sh
# SSH streamlocal tunnel to the Aurelia daemon running on the NAS.
# Installed by scripts/install-macos-nas-tunnel.sh and kept alive by launchd.
set -eu
umask 077

HOME="${HOME:?HOME is not set}"

SELF_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
ENV_HELPER=""
for candidate in "$SELF_DIR/aurelia-env-nas" "$SELF_DIR/env-nas.sh"; do
    if [ -f "$candidate" ]; then
        ENV_HELPER="$candidate"
        break
    fi
done
if [ -z "$ENV_HELPER" ]; then
    echo "aurelia-nas-tunnel: env helper not found next to $0" >&2
    exit 1
fi

ENV_FILE="${AURELIA_ENV_FILE:-$HOME/aurelia/.env.nas}"
env_nas_get() {
    /bin/sh "$ENV_HELPER" --file "$ENV_FILE" --legacy-fallback --get "$1"
}

/bin/sh "$ENV_HELPER" --file "$ENV_FILE" --legacy-fallback --check
file_host="$(env_nas_get AURELIA_NAS_HOST)"
file_user="$(env_nas_get AURELIA_NAS_USER)"
file_remote="$(env_nas_get AURELIA_NAS_REMOTE_SOCKET)"
file_local="$(env_nas_get AURELIA_NAS_LOCAL_SOCKET)"
NAS_HOST="${AURELIA_NAS_HOST:-${file_host:-aurelia-nas}}"
NAS_USER="${AURELIA_NAS_USER:-${file_user:-aurelia}}"
LOCAL_SOCKET="${AURELIA_NAS_LOCAL_SOCKET:-${file_local:-$HOME/Library/Caches/Aurelia/nas.sock}}"
REMOTE_SOCKET="${AURELIA_NAS_REMOTE_SOCKET:-${file_remote:-/home/$NAS_USER/.aurelia/aurelia.sock}}"
LOG_DIR="$HOME/Library/Logs/Aurelia"
LOG="$LOG_DIR/nas-tunnel.log"

/bin/mkdir -p "$LOG_DIR" "$(/usr/bin/dirname "$LOCAL_SOCKET")"
/bin/chmod 700 "$LOG_DIR"
if [ "$LOCAL_SOCKET" = "$HOME/Library/Caches/Aurelia/nas.sock" ]; then
    /bin/chmod 700 "$(/usr/bin/dirname "$LOCAL_SOCKET")"
fi
if [ -f "$LOG" ] && [ "$(/usr/bin/wc -c <"$LOG")" -gt 1048576 ]; then
    /bin/mv -f "$LOG" "$LOG.1"
fi
: >>"$LOG"
/bin/chmod 600 "$LOG"
exec >>"$LOG" 2>&1

# A local daemon, if one is running, owns its own socket. The NAS tunnel uses
# a separate socket under Library/Caches, but refuse to start if a local
# daemon is active so a stale forward can never be mistaken for local state.
if /usr/bin/pgrep -x aurelia >/dev/null 2>&1; then
    echo "$(/bin/date -u +%Y-%m-%dT%H:%M:%SZ) local aurelia daemon is running; refusing to replace $LOCAL_SOCKET"
    exit 1
fi
if [ -L "$LOCAL_SOCKET" ]; then
    echo "$(/bin/date -u +%Y-%m-%dT%H:%M:%SZ) refusing symlink socket path: $LOCAL_SOCKET"
    exit 1
fi
if [ -S "$LOCAL_SOCKET" ]; then
    /bin/rm -f "$LOCAL_SOCKET"
fi

echo "$(/bin/date -u +%Y-%m-%dT%H:%M:%SZ) connecting $NAS_HOST -> $REMOTE_SOCKET (local $LOCAL_SOCKET)"
exec /usr/bin/ssh -N -T \
    -o BatchMode=yes \
    -o UseKeychain=yes \
    -o IdentitiesOnly=yes \
    -o PreferredAuthentications=publickey \
    -o PasswordAuthentication=no \
    -o KbdInteractiveAuthentication=no \
    -o StrictHostKeyChecking=yes \
    -o ExitOnForwardFailure=yes \
    -o ServerAliveInterval=30 \
    -o ServerAliveCountMax=3 \
    -o TCPKeepAlive=yes \
    -o ConnectTimeout=15 \
    -o ControlMaster=no \
    -o ControlPath=none \
    -o StreamLocalBindUnlink=no \
    -L "$LOCAL_SOCKET:$REMOTE_SOCKET" \
    "$NAS_HOST"
