#!/bin/sh
# Install or remove the launchd agent that keeps the Aurelia NAS tunnel up.
# macOS only: the tunnel uses ssh UseKeychain and a local Unix socket.
set -eu

LABEL="com.aurelia.nas-tunnel"
REPO_ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
ENV_HELPER="$REPO_ROOT/scripts/macos/env-nas.sh"
ENV_FILE="${AURELIA_ENV_FILE:-$HOME/Workspaces/aurelia/.env.nas}"
APP_SUPPORT="$HOME/Library/Application Support/Aurelia"
TARGET_DIR="$APP_SUPPORT/bin"
TARGET="$TARGET_DIR/aurelia-nas-tunnel"
HELPER_TARGET="$TARGET_DIR/aurelia-env-nas"
AGENT="$HOME/Library/LaunchAgents/$LABEL.plist"
LOG_DIR="$HOME/Library/Logs/Aurelia"
LOCAL_SOCKET_DEFAULT="$HOME/Library/Application Support/Aurelia/nas.sock"

usage() {
    echo "usage: $0 [--uninstall]" >&2
    exit 2
}

xml_escape() {
    printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g'
}

env_nas_get() {
    sh "$ENV_HELPER" --file "$ENV_FILE" --legacy-fallback --get "$1"
}

env_nas_get_tolerant() {
    sh "$ENV_HELPER" --file "$ENV_FILE" --legacy-fallback --get "$1" 2>/dev/null || true
}

remove_socket() {
    path="$1"
    [ -n "$path" ] || return 0
    if [ -L "$path" ]; then
        echo "refusing to remove symlink: $path" >&2
        return 0
    fi
    [ -e "$path" ] || return 0
    if [ ! -S "$path" ]; then
        echo "refusing to remove non-socket: $path" >&2
        return 0
    fi
    owner=$(/usr/bin/stat -f '%u' "$path" 2>/dev/null || true)
    if [ "$owner" != "$(id -u)" ]; then
        echo "refusing to remove socket not owned by current user: $path" >&2
        return 0
    fi
    rm -f "$path"
}

if [ "$(uname -s)" != "Darwin" ]; then
    echo "this installer is macOS-only" >&2
    exit 1
fi

case "${1:-}" in
    --uninstall)
        launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true
        rm -f "$AGENT" "$TARGET" "$HELPER_TARGET"
        local_socket="$(env_nas_get_tolerant AURELIA_NAS_LOCAL_SOCKET)"
        [ -n "$local_socket" ] && remove_socket "$local_socket"
        remove_socket "$LOCAL_SOCKET_DEFAULT"
        remove_socket "$HOME/Library/Caches/Aurelia/nas.sock"
        remove_socket "$HOME/.aurelia/nas.sock"
        echo "removed $LABEL"
        exit 0
        ;;
    "")
        ;;
    *)
        usage
        ;;
esac

# Validate/reuse existing settings without sourcing the file. When the new
# file is absent, the validated legacy tunnel config is used only for the
# transition; incomplete/invalid files fail closed before any writes.
sh "$ENV_HELPER" --file "$ENV_FILE" --legacy-fallback --check
file_host="$(env_nas_get AURELIA_NAS_HOST)"
file_user="$(env_nas_get AURELIA_NAS_USER)"
file_remote="$(env_nas_get AURELIA_NAS_REMOTE_SOCKET)"
file_local="$(env_nas_get AURELIA_NAS_LOCAL_SOCKET)"
NAS_HOST="${AURELIA_NAS_HOST:-${file_host:-aurelia-nas}}"
NAS_USER="${AURELIA_NAS_USER:-${file_user:-aurelia}}"
LOCAL_SOCKET="${AURELIA_NAS_LOCAL_SOCKET:-${file_local:-$LOCAL_SOCKET_DEFAULT}}"
REMOTE_SOCKET="${AURELIA_NAS_REMOTE_SOCKET:-${file_remote:-/home/$NAS_USER/.aurelia/aurelia.sock}}"

mkdir -p "$APP_SUPPORT" "$TARGET_DIR" "$LOG_DIR" "$HOME/Library/LaunchAgents" "$(dirname "$LOCAL_SOCKET")"
chmod 700 "$APP_SUPPORT" "$TARGET_DIR" "$LOG_DIR"
if [ "$LOCAL_SOCKET" = "$LOCAL_SOCKET_DEFAULT" ]; then
    chmod 700 "$(dirname "$LOCAL_SOCKET")"
fi
install -m 755 "$REPO_ROOT/scripts/macos/aurelia-nas-tunnel.sh" "$TARGET"
install -m 755 "$ENV_HELPER" "$HELPER_TARGET"

mkdir -p "$(dirname "$ENV_FILE")"
tmp_env="$(mktemp "$(dirname "$ENV_FILE")/.env.nas.XXXXXX")"
trap 'rm -f "$tmp_env"' EXIT HUP INT TERM
chmod 600 "$tmp_env"
cat >"$tmp_env" <<EOF
AURELIA_NAS_HOST=$NAS_HOST
AURELIA_NAS_USER=$NAS_USER
AURELIA_NAS_REMOTE_SOCKET=$REMOTE_SOCKET
AURELIA_NAS_LOCAL_SOCKET=$LOCAL_SOCKET
EOF
sh "$ENV_HELPER" --file "$tmp_env" --check
mv "$tmp_env" "$ENV_FILE"

cat >"$AGENT" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>$LABEL</string>
    <key>ProgramArguments</key>
    <array>
        <string>$(xml_escape "$TARGET")</string>
    </array>
    <key>EnvironmentVariables</key>
    <dict>
        <key>HOME</key>
        <string>$(xml_escape "$HOME")</string>
        <key>PATH</key>
        <string>/usr/bin:/bin:/usr/sbin:/sbin</string>
        <key>AURELIA_ENV_FILE</key>
        <string>$(xml_escape "$ENV_FILE")</string>
    </dict>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>ThrottleInterval</key>
    <integer>15</integer>
    <key>ProcessType</key>
    <string>Background</string>
    <key>LimitLoadToSessionType</key>
    <string>Aqua</string>
    <key>StandardOutPath</key>
    <string>$(xml_escape "$LOG_DIR")/nas-tunnel.launchd.log</string>
    <key>StandardErrorPath</key>
    <string>$(xml_escape "$LOG_DIR")/nas-tunnel.launchd.log</string>
</dict>
</plist>
PLIST
chmod 644 "$AGENT"
plutil -lint "$AGENT"

if ! /usr/bin/ssh -o BatchMode=yes -o UseKeychain=yes -o ConnectTimeout=10 \
    "$NAS_HOST" true >/dev/null 2>&1; then
    echo "warning: SSH to $NAS_HOST failed; the launch agent will keep retrying" >&2
fi

launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true
# Retire only a legacy socket residue (type-checked); legacy config files are
# preserved.
remove_socket "$HOME/.aurelia/nas.sock"
launchctl bootstrap "gui/$(id -u)" "$AGENT"
launchctl kickstart -k "gui/$(id -u)/$LABEL"

echo "installed $LABEL"
echo "socket: $LOCAL_SOCKET"
echo "logs:   $LOG_DIR/nas-tunnel.log"
echo "remove: $0 --uninstall"
