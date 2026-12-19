#!/usr/bin/env bash
# install-path.sh — put the Aurelia client binaries on PATH for interactive shells.
#
# Idempotent: safe to re-run. Writes the shell env file and a single sourced
# block in the user's shell rc file(s). macOS uses Application Support for
# binaries/env and Library/Logs for desktop logs; other systems keep ~/.aurelia.

set -euo pipefail

if [[ "$(uname -s)" == "Darwin" ]]; then
	AURELIA_HOME="${HOME}/Library/Application Support/Aurelia"
	LOG_DIR="${HOME}/Library/Logs/Aurelia"
else
	AURELIA_HOME="${HOME}/.aurelia"
	LOG_DIR="${AURELIA_HOME}/logs"
fi
BIN_DIR="${AURELIA_HOME}/bin"
ENV_FILE="${AURELIA_HOME}/env"

MARKER_BEGIN='# >>> aurelia path >>>'
MARKER_END='# <<< aurelia path <<<'
SOURCE_LINE="[ -f \"${ENV_FILE}\" ] && . \"${ENV_FILE}\""

mkdir -p "${BIN_DIR}"
chmod 700 "${AURELIA_HOME}"
WRAPPER_SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/aurelia-tui"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
USER_BIN="${HOME}/bin"
if [[ -f "${WRAPPER_SRC}" ]]; then
	mkdir -p "${USER_BIN}"
	install -m 755 "${WRAPPER_SRC}" "${USER_BIN}/aurelia-tui"
fi

case "$(basename "${SHELL:-}")" in
	zsh | bash)
		cat >"${ENV_FILE}" <<EOF
# Aurelia CLI — added by scripts/install-path.sh (make install-path)
export PATH="${BIN_DIR}:\$PATH"

# Fixed TUI shortcuts (shadow the binary when this file is sourced).
_aurelia_tui_bin="${BIN_DIR}/aurelia-tui"
aurelia-tui() {
	case "\${1:-}" in
		configure)
			shift
			command "\${_aurelia_tui_bin}" --session configure "\$@"
			;;
		aurelia)
			shift
			command "\${_aurelia_tui_bin}" "\$@"
			;;
		*)
			command "\${_aurelia_tui_bin}" "\$@"
			;;
	esac
}

# Desktop client shortcut: builds it on first use, then launches it.
_aurelia_desktop_bin="${BIN_DIR}/aurelia-desktop"
aurelia-desktop() {
	if [ ! -x "\${_aurelia_desktop_bin}" ]; then
		echo "Aurelia Desktop: primeira execucao, a construir (pode demorar ~1 min)..." >&2
		(cd "${REPO_ROOT}" && make install-desktop) || return 1
	fi
	mkdir -p "${LOG_DIR}"
	# Detach from the terminal: this is a GUI client, its output goes to the
	# log file and the shell prompt comes back immediately.
	"\${_aurelia_desktop_bin}" "\$@" >>"${LOG_DIR}/aurelia-desktop.log" 2>&1 &
}
EOF
		;;
	fish)
		cat >"${ENV_FILE}" <<EOF
# Aurelia CLI — added by scripts/install-path.sh (make install-path)
# Fish users: shortcuts live in ~/.config/fish/conf.d/aurelia.fish
export PATH="${BIN_DIR}:\$PATH"
EOF
		;;
	*)
		cat >"${ENV_FILE}" <<EOF
# Aurelia CLI — added by scripts/install-path.sh (make install-path)
export PATH="${BIN_DIR}:\$PATH"
EOF
		;;
esac
chmod 644 "${ENV_FILE}"

TMP_FILE=""
cleanup_tmp() {
	if [[ -n "${TMP_FILE:-}" && -e "${TMP_FILE}" ]]; then
		rm -f "${TMP_FILE}"
	fi
}
trap cleanup_tmp EXIT
trap 'exit 1' HUP INT TERM

resolve_rc_target() {
	local path="$1" link dir hops=0
	while [[ -L "${path}" ]]; do
		hops=$((hops + 1))
		if (( hops > 40 )); then
			return 1
		fi
		link="$(readlink "${path}")" || return 1
		[[ -n "${link}" ]] || return 1
		case "${link}" in
			/*) path="${link}" ;;
			*)
				dir="$(cd -P -- "$(dirname "${path}")" && pwd)" || return 1
				path="${dir}/${link}"
				;;
		esac
	done
	printf '%s' "${path}"
}

stat_field() {
	local bsd_fmt="$1" gnu_fmt="$2" path="$3" kind="$4" value
	if value="$(stat -f "${bsd_fmt}" "${path}" 2>/dev/null)"; then
		case "${kind}:${value}" in
			digits:*[!0-9]* | digits: | octal:*[!0-7]* | octal:) ;;
			digits:* | octal:*)
				printf '%s' "${value}"
				return 0
				;;
		esac
	fi
	if value="$(stat -c "${gnu_fmt}" "${path}" 2>/dev/null)"; then
		case "${kind}:${value}" in
			digits:*[!0-9]* | digits: | octal:*[!0-7]* | octal:) ;;
			digits:* | octal:*)
				printf '%s' "${value}"
				return 0
				;;
		esac
	fi
	return 1
}

stat_owner() { stat_field '%u' '%u' "$1" digits; }
stat_mode() { stat_field '%Lp' '%a' "$1" octal; }
stat_group() { stat_field '%g' '%g' "$1" digits; }

upsert_block() {
	local rc="$1" target mode owner group tmp_dir temp_group
	if [[ -L "${rc}" ]]; then
		target="$(resolve_rc_target "${rc}")" || {
			echo "install-path: refusing rc symlink loop: ${rc} (left unchanged)" >&2
			return 1
		}
		if [[ ! -e "${target}" ]]; then
			echo "install-path: refusing dangling rc symlink: ${rc} (left unchanged)" >&2
			return 1
		fi
	elif [[ ! -e "${rc}" ]]; then
		return 0
	else
		target="${rc}"
	fi
	if [[ ! -f "${target}" ]]; then
		echo "install-path: refusing non-regular rc file: ${rc} (left unchanged)" >&2
		return 1
	fi
	if ! owner="$(stat_owner "${target}")"; then
		echo "install-path: cannot read rc owner: ${rc} (left unchanged)" >&2
		return 1
	fi
	if [[ "${owner}" != "$(id -u)" ]]; then
		echo "install-path: refusing rc file not owned by current user: ${rc} (left unchanged)" >&2
		return 1
	fi
	if ! mode="$(stat_mode "${target}")"; then
		echo "install-path: cannot read rc mode: ${rc} (left unchanged)" >&2
		return 1
	fi
	case "${mode}" in
		'' | *[!0-7]*)
			echo "install-path: cannot read rc mode: ${rc} (left unchanged)" >&2
			return 1
			;;
	esac
	if ! group="$(stat_group "${target}")"; then
		echo "install-path: cannot read rc group: ${rc} (left unchanged)" >&2
		return 1
	fi
	tmp_dir="$(dirname "${target}")"
	TMP_FILE="$(mktemp "${tmp_dir}/.aurelia-rc.XXXXXX")" || {
		echo "install-path: cannot create temp file for ${rc} (left unchanged)" >&2
		TMP_FILE=""
		return 1
	}
	if ! awk -v begin="${MARKER_BEGIN}" -v end="${MARKER_END}" -v source_line="${SOURCE_LINE}" '
		BEGIN { blocks = 0; inside = 0; failed = 0 }
		$0 == begin {
			if (inside) {
				print "nested BEGIN marker at line " NR > "/dev/stderr"
				failed = 1
				exit 2
			}
			inside = 1
			next
		}
		$0 == end {
			if (!inside) {
				print "orphan END marker at line " NR > "/dev/stderr"
				failed = 1
				exit 2
			}
			inside = 0
			blocks++
			if (blocks == 1) {
				print begin
				print source_line
				print end
			}
			next
		}
		!inside { print }
		END {
			if (failed) exit 2
			if (inside) {
				print "unterminated BEGIN marker (missing END)" > "/dev/stderr"
				exit 2
			}
			if (blocks == 0) {
				print ""
				print begin
				print source_line
				print end
			}
		}
	' "${target}" >"${TMP_FILE}"; then
		echo "install-path: malformed aurelia marker block in ${rc} (left unchanged)" >&2
		rm -f "${TMP_FILE}"
		TMP_FILE=""
		return 1
	fi
	if cmp -s "${TMP_FILE}" "${target}"; then
		rm -f "${TMP_FILE}"
		TMP_FILE=""
		echo "updated ${rc}"
		return 0
	fi
	if ! chmod "${mode}" "${TMP_FILE}"; then
		echo "install-path: failed to set rc mode on temp for ${rc} (left unchanged)" >&2
		rm -f "${TMP_FILE}"
		TMP_FILE=""
		return 1
	fi
	if ! temp_group="$(stat_group "${TMP_FILE}")"; then
		echo "install-path: cannot read temp group for ${rc} (left unchanged)" >&2
		rm -f "${TMP_FILE}"
		TMP_FILE=""
		return 1
	fi
	if [[ "${temp_group}" != "${group}" ]]; then
		if ! chgrp "${group}" "${TMP_FILE}"; then
			echo "install-path: failed to preserve rc group for ${rc} (left unchanged)" >&2
			rm -f "${TMP_FILE}"
			TMP_FILE=""
			return 1
		fi
	fi
	if ! mv "${TMP_FILE}" "${target}"; then
		echo "install-path: failed to replace ${rc} (left unchanged)" >&2
		rm -f "${TMP_FILE}"
		TMP_FILE=""
		return 1
	fi
	TMP_FILE=""
	echo "updated ${rc}"
}

case "$(basename "${SHELL:-}")" in
	zsh)
		if [[ ! -e "${HOME}/.zshrc" && ! -L "${HOME}/.zshrc" ]]; then touch "${HOME}/.zshrc"; fi
		upsert_block "${HOME}/.zshrc"
		upsert_block "${HOME}/.zprofile"
		;;
	bash)
		if [[ ! -e "${HOME}/.bash_profile" && ! -L "${HOME}/.bash_profile" ]]; then touch "${HOME}/.bash_profile"; fi
		upsert_block "${HOME}/.bash_profile"
		upsert_block "${HOME}/.bashrc"
		;;
	fish)
		mkdir -p "${HOME}/.config/fish/conf.d"
		fish_conf="${HOME}/.config/fish/conf.d/aurelia.fish"
		cat >"${fish_conf}" <<EOF
# Aurelia CLI — added by scripts/install-path.sh (make install-path)
fish_add_path --prepend "${BIN_DIR}"

function aurelia-tui --wraps aurelia-tui
	set -l bin "${BIN_DIR}/aurelia-tui"
	switch \$argv[1]
		case configure
			command \$bin --session configure \$argv[2..-1]
		case aurelia
			command \$bin \$argv[2..-1]
		case '*'
			command \$bin \$argv
	end
end

# Desktop client shortcut: builds it on first use, then launches it.
function aurelia-desktop
	set -l bin "${BIN_DIR}/aurelia-desktop"
	if not test -x \$bin
		echo "Aurelia Desktop: primeira execucao, a construir (pode demorar ~1 min)..." >&2
		cd "${REPO_ROOT}"; and make install-desktop
		or return 1
	end
	mkdir -p "${LOG_DIR}"
	# Detach from the terminal: this is a GUI client, its output goes to the
	# log file and the shell prompt comes back immediately.
	\$bin \$argv >>"${LOG_DIR}/aurelia-desktop.log" 2>&1 &
end
EOF
		echo "updated ${fish_conf}"
		;;
	*)
		if [[ ! -e "${HOME}/.zshrc" && ! -L "${HOME}/.zshrc" ]]; then touch "${HOME}/.zshrc"; fi
		upsert_block "${HOME}/.zshrc"
		;;
esac

echo "Aurelia bin directory: ${BIN_DIR}"
echo "Run: source ${ENV_FILE}"
echo "Or open a new terminal, then: aurelia-tui"
