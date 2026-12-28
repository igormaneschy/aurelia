#!/bin/sh
# Shared helpers for scripts/deploy-nas.sh and scripts/rollback-nas.sh. Sourced only.
# Each remote session is rendered locally from scripts/nas-remote/*.sh.in and sent as one
# base64 argument. The binary is streamed on the same connection only after the remote side
# answers READY. Every remote path is an absolute literal checked here; nothing remote removes
# files, and no shell variable composes a remote write path.

NAS_PATH_PATTERN='^/[A-Za-z0-9._+/-]+$'
NAS_ID_PATTERN='^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$'
NAS_VERSION_PATTERN='^[0-9]+\.[0-9]+\.[0-9]+$'
NAS_LIB_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" 2>/dev/null && pwd)"

nas_refuse() { # exit_code message
	printf 'nas-deploy: %s\n' "$2" >&2
	exit "$1"
}

nas_expected_version() { # repo_root
	sed -n 's/^const Version = "\(.*\)"/\1/p' "$1/internal/version/version.go"
}

nas_require_version() { # value; checked before it reaches any sed or remote script
	case "$1" in *'
'*) nas_refuse 2 "newline in input" ;; esac
	printf '%s\n' "$1" | grep -Eq "$NAS_VERSION_PATTERN" || nas_refuse 1 "release version is not MAJOR.MINOR.PATCH: $1"
}

nas_validate_user() { # value; lowercase POSIX-style account names only
	case "$1" in
	'' | *[!a-z0-9_-]* | -*) return 1 ;;
	esac
	[ "${#1}" -le 32 ]
}

nas_validate_host() { # value; no option-like names, spaces or shell metacharacters
	case "$1" in
	'' | -* | *[!A-Za-z0-9._-]*) return 1 ;;
	esac
}

nas_require_literal() { # value label; absolute, literal, no traversal, safe charset
	case "$1" in *'
'*) nas_refuse 2 "newline in input" ;; esac
	case "$1" in
	/*) ;;
	*) nas_refuse 2 "$2 must be an absolute path: $1" ;;
	esac
	printf '%s\n' "$1" | grep -Eq "$NAS_PATH_PATTERN" ||
		nas_refuse 2 "$2 contains characters outside the literal path charset"
	case "$1" in
	*..*) nas_refuse 2 "$2 must not contain '..'" ;;
	esac
}

# nas_require_under <path> <root> <label>: a strict child of root, never under ~/.aurelia.
nas_require_under() {
	case "$1" in
	"$2"/?*) ;;
	*) nas_refuse 2 "$3 must be inside $2" ;;
	esac
	case "$1" in
	*/.aurelia | */.aurelia/*) nas_refuse 2 "$3 must stay outside ~/.aurelia" ;;
	esac
}

nas_new_id() {
	printf '%s-%s\n' "$(date -u +%Y%m%dT%H%M%SZ)" "$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"
}

nas_require_id() { # value
	case "$1" in *'
'*) nas_refuse 2 "newline in input" ;; esac
	printf '%s\n' "$1" | grep -Eq "$NAS_ID_PATTERN" || nas_refuse 2 "invalid deploy id: $1"
}

nas_require_tools() {
	for tool in jq shasum file base64 mkfifo timeout; do
		command -v "$tool" >/dev/null 2>&1 || nas_refuse 71 "$tool is required locally; refusing before any remote command"
	done
}

# nas_set_paths <nas-user> <deploy-id> <source-backup-dir-or-empty>
# Sets every remote path used by the rendered scripts and validates each one.
nas_set_paths() {
	nas_require_id "$2"
	NAS_ROOT="${AURELIA_DEPLOY_SANDBOX_ROOT:-}"
	if [ -n "$NAS_ROOT" ]; then nas_require_literal "$NAS_ROOT" "sandbox root"; fi
	NAS_HOME="$NAS_ROOT/home/$1"
	TMP_DIR="$NAS_ROOT/tmp"
	BIN="$NAS_HOME/.aurelia/bin/aurelia"
	BK="$NAS_HOME/backups/aurelia-deploy"
	ID="$2"
	ID_DIR="$BK/$2"
	STATE_DIR="$BK/state"
	SLOT_DIR="$BK/slot"
	SLOT="$SLOT_DIR/aurelia.slot-$2"
	SWAP_TOOL="$BK/bin/aurelia-swap"
	DATA="$NAS_HOME/.aurelia/data"
	CRON_DB="$DATA/cron.db"
	RUNLOG_DB="$DATA/runlog.db"
	BINDINGS_DB="$DATA/project_bindings.db"
	CONT_DB="$DATA/continuity.db"
	PROBE_DIR="$BK/probe"
	LOCK="$TMP_DIR/aurelia-deploy.lock"
	STAGE_DIR="$TMP_DIR/aurelia-deploy-$2"
	STAGING="$STAGE_DIR/aurelia.staged"
	SRC="${3:-$ID_DIR}"
	nas_validate_paths
}

# nas_validate_paths: every remote path is literal and under its root; ~/.aurelia is refused.
nas_validate_paths() {
	for p in "$NAS_HOME" "$BIN" "$BK" "$ID_DIR" "$STATE_DIR" "$SLOT_DIR" "$SLOT" "$SWAP_TOOL" "$DATA" "$CRON_DB" "$RUNLOG_DB" "$BINDINGS_DB" "$CONT_DB" "$PROBE_DIR" "$LOCK" "$STAGE_DIR" "$STAGING" "$SRC"; do
		nas_require_literal "$p" "remote path"
	done
	nas_require_under "$BK" "$NAS_HOME/backups" "backup root"
	nas_require_under "$ID_DIR" "$BK" "backup directory"
	nas_require_under "$STATE_DIR" "$BK" "manifest directory"
	nas_require_under "$SLOT_DIR" "$BK" "slot directory"
	nas_require_under "$SLOT" "$SLOT_DIR" "slot path"
	nas_require_under "$PROBE_DIR" "$BK" "probe directory"
	nas_require_under "$STAGING" "$TMP_DIR" "staging path"
	case "$NAS_HOME" in
	*/.aurelia | */.aurelia/*) nas_refuse 2 "backups and slot must stay outside ~/.aurelia" ;;
	esac
}

# nas_render <template-name> <output>: shared helpers + one flow template, with the literal
# values set by nas_set_paths substituted in.
nas_render() {
	{ cat "$NAS_LIB_DIR/nas-remote/common.sh.in"; printf '\n'; cat "$NAS_LIB_DIR/nas-remote/$1"; } | sed \
		-e "s|@ROOT@|$NAS_ROOT|g" -e "s|@ID@|$ID|g" \
		-e "s|@BIN@|$BIN|g" \
		-e "s|@SWAP@|$SWAP_TOOL|g" \
		-e "s|@LOCK@|$LOCK|g" \
		-e "s|@TMP@|$TMP_DIR|g" \
		-e "s|@STATE@|$STATE_DIR|g" \
		-e "s|@BKID@|$ID_DIR|g" \
		-e "s|@BK@|$BK|g" \
		-e "s|@SLOT@|$SLOT|g" \
		-e "s|@SLOT_DIR@|$SLOT_DIR|g" \
		-e "s|@STAGE_DIR@|$STAGE_DIR|g" \
		-e "s|@STAGING@|$STAGING|g" \
		-e "s|@CRON_DB@|$CRON_DB|g" \
		-e "s|@RUNLOG_DB@|$RUNLOG_DB|g" \
		-e "s|@BINDINGS_DB@|$BINDINGS_DB|g" \
		-e "s|@CONT_DB@|$CONT_DB|g" \
		-e "s|@PROBE_DIR@|$PROBE_DIR|g" \
		-e "s|@VERSION@|$VERSION|g" \
		-e "s|@NEW_SHA@|$LOCAL_SHA|g" \
		-e "s|@SIZE@|$LOCAL_SIZE|g" \
		-e "s|@SRC@|$SRC|g" \
		-e "s|@SRCID@|${SRC##*/}|g" >"$2"
}

# nas_remote_command <session-file>: one line for ssh that carries the whole session
# as an argument, so the connection's stdin stays free for the binary payload.
nas_remote_command() {
	b64=$(base64 <"$1" | tr -d '\n')
	printf '%s' "timeout -k 5 300 sh -c \"\$(printf '%s' '$b64' | base64 -d)\""
}

nas_sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }

# Bound both the transport and the remote lock lifetime, including a stalled READY.
nas_ssh() {
	timeout -k 5 330 ssh -o BatchMode=yes -o ConnectTimeout=15 \
		-o ServerAliveInterval=15 -o ServerAliveCountMax=3 -T "$1" "$2"
}
