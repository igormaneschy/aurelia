#!/bin/sh
# Safe reader for ~/Workspaces/aurelia/.env.nas (or AURELIA_ENV_FILE).
#
# The file may live in a checkout, so it is untrusted content: this helper
# never sources or evals it. It must be a regular file owned by the current
# user with mode 400/600; only the four AURELIA_NAS_* keys are accepted and
# values are charset-checked before being printed.
#
# With --legacy-fallback, when the new file is absent the pre-migration
# ~/.aurelia/nas-tunnel.env is validated with the same rules and its
# host/user/remote values are preserved. Stored local socket defaults from
# v0.70.3 (~/Library/Caches/Aurelia/nas.sock) and the legacy layout
# (~/.aurelia/nas.sock) are migrated to the persistent default
# ~/Library/Application Support/Aurelia/nas.sock; custom paths are unchanged.
# The fallback is never used when the new file exists, and an existing
# incomplete/invalid file fails closed.
set -eu

usage() {
    echo "usage: $0 [--file PATH] [--legacy-fallback] (--check | --get KEY)" >&2
    exit 2
}
die() {
    echo "env-nas: $*" >&2
    exit 2
}

FILE="${AURELIA_ENV_FILE:-${HOME:?HOME is not set}/Workspaces/aurelia/.env.nas}"
ACTION=""
KEY=""
LEGACY_FALLBACK=0
while [ $# -gt 0 ]; do
    case "$1" in
        --file) [ $# -ge 2 ] || usage; FILE="$2"; shift 2 ;;
        --legacy-fallback) LEGACY_FALLBACK=1; shift ;;
        --check) ACTION=check; shift ;;
        --get) [ $# -ge 2 ] || usage; ACTION=get; KEY="$2"; shift 2 ;;
        *) usage ;;
    esac
done
[ -n "$ACTION" ] || usage
case "$ACTION:$KEY" in
    check:) ;;
    get:AURELIA_NAS_HOST | get:AURELIA_NAS_USER | get:AURELIA_NAS_REMOTE_SOCKET | get:AURELIA_NAS_LOCAL_SOCKET) ;;
    get:*) die "unsupported key: $KEY" ;;
esac

home_dir="${HOME:?HOME is not set}"
aurelia_socket_default="$home_dir/Library/Application Support/Aurelia/nas.sock"
aurelia_socket_old_caches="$home_dir/Library/Caches/Aurelia/nas.sock"
aurelia_socket_old_legacy="$home_dir/.aurelia/nas.sock"

if [ "$LEGACY_FALLBACK" = 1 ]; then
    if [ ! -e "$FILE" ] && [ ! -L "$FILE" ]; then
        legacy="${AURELIA_LEGACY_ENV_FILE:-$home_dir/.aurelia/nas-tunnel.env}"
        if [ -e "$legacy" ] || [ -L "$legacy" ]; then
            FILE="$legacy"
        fi
    fi
fi

if [ ! -e "$FILE" ] && [ ! -L "$FILE" ]; then
    exit 0
fi
[ ! -L "$FILE" ] || die "refusing symlink: $FILE"
[ -f "$FILE" ] || die "not a regular file: $FILE"

mode=$(/usr/bin/stat -f '%Lp' "$FILE" 2>/dev/null || true)
owner=$(/usr/bin/stat -f '%u' "$FILE" 2>/dev/null || true)
size=$(/usr/bin/stat -f '%z' "$FILE" 2>/dev/null || true)
case "$owner" in '' | *[!0-9]*) die "cannot read owner: $FILE" ;; esac
[ "$owner" = "$(id -u)" ] || die "file must be owned by the current user: $FILE"
case "$mode" in
    400 | 600) ;;
    *) die "unsafe permissions ${mode} on $FILE (want 400 or 600)" ;;
esac
case "$size" in '' | *[!0-9]*) die "cannot read size: $FILE" ;; esac
[ "$size" -le 4096 ] || die "file too large: $FILE"

found_host=""
found_user=""
found_remote=""
found_local=""
host=""
nas_user=""
remote=""
local=""
while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
        '' | '#'*) continue ;;
    esac
    case "$line" in
        AURELIA_NAS_*=*) ;;
        *) die "malformed or unsupported line in $FILE" ;;
    esac
    key=${line%%=*}
    value=${line#*=}
    case "$value" in
        '') die "empty value for $key in $FILE" ;;
    esac
    case "$key" in
        AURELIA_NAS_HOST | AURELIA_NAS_USER)
            case "$value" in
                *[!A-Za-z0-9._-]*) die "invalid value for $key in $FILE" ;;
            esac
            case "$value" in
                [A-Za-z0-9]*) ;;
                *) die "invalid value for $key in $FILE" ;;
            esac
            case "$key" in
                AURELIA_NAS_HOST)
                    [ -z "$found_host" ] || die "duplicate key: $key"
                    found_host=1
                    host="$value"
                    ;;
                AURELIA_NAS_USER)
                    [ -z "$found_user" ] || die "duplicate key: $key"
                    found_user=1
                    nas_user="$value"
                    ;;
            esac
            ;;
        AURELIA_NAS_REMOTE_SOCKET | AURELIA_NAS_LOCAL_SOCKET)
            case "$value" in
                /*) ;;
                *) die "$key must be an absolute path in $FILE" ;;
            esac
            case "$value" in
                *[!A-Za-z0-9_./-]*)
                    # The macOS persistent default has one space in
                    # "Application Support". Accept only that exact path; all
                    # other values keep the strict no-space path charset.
                    if [ "$key" = AURELIA_NAS_LOCAL_SOCKET ] && [ "$value" = "$aurelia_socket_default" ]; then
                        :
                    else
                        die "invalid path for $key in $FILE"
                    fi
                    ;;
            esac
            case "/$value/" in
                */../*) die "path traversal not allowed in $key" ;;
            esac
            case "$key" in
                AURELIA_NAS_REMOTE_SOCKET)
                    [ -z "$found_remote" ] || die "duplicate key: $key"
                    found_remote=1
                    remote="$value"
                    ;;
                AURELIA_NAS_LOCAL_SOCKET)
                    [ -z "$found_local" ] || die "duplicate key: $key"
                    found_local=1
                    local="$value"
                    ;;
            esac
            ;;
        *) die "unsupported key: $key" ;;
    esac
done < "$FILE"

missing=""
[ -n "$found_host" ] || missing="$missing AURELIA_NAS_HOST"
[ -n "$found_user" ] || missing="$missing AURELIA_NAS_USER"
[ -n "$found_remote" ] || missing="$missing AURELIA_NAS_REMOTE_SOCKET"
[ -n "$found_local" ] || missing="$missing AURELIA_NAS_LOCAL_SOCKET"
if [ -n "$missing" ]; then
    die "incomplete env file: $FILE (missing:$missing)"
fi

# Migrate only stored default socket locations (v0.70.3 Caches and the
# pre-migration ~/.aurelia default). Custom paths, Linux/NAS remote sockets
# and temporary Caches paths are never rewritten.
if [ "$local" = "$aurelia_socket_old_caches" ] || [ "$local" = "$aurelia_socket_old_legacy" ]; then
    local="$aurelia_socket_default"
fi

[ "$ACTION" = check ] && exit 0
case "$KEY" in
    AURELIA_NAS_HOST) printf '%s' "$host" ;;
    AURELIA_NAS_USER) printf '%s' "$nas_user" ;;
    AURELIA_NAS_REMOTE_SOCKET) printf '%s' "$remote" ;;
    AURELIA_NAS_LOCAL_SOCKET) printf '%s' "$local" ;;
esac
