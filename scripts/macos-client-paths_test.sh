#!/bin/sh
# Isolated-HOME tests for the macOS client path migration.
set -eu

if [ "$(uname -s)" != "Darwin" ]; then
    echo "SKIP: macOS-only path tests"
    exit 0
fi

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
TMP=$(mktemp -d "${TMPDIR:-/tmp}/au-paths-test.XXXXXX")
SHORT_TMP=""
SHORT_TUNNEL=""
trap 'rm -rf "$TMP" "$SHORT_TMP" "$SHORT_TUNNEL"' EXIT HUP INT TERM

fail() { printf 'FAIL: %s\n' "$1" >&2; exit 1; }
pass() { printf 'PASS: %s\n' "$1"; }
mode_of() { /usr/bin/stat -f '%Lp' "$1"; }

HELPER="$ROOT/scripts/macos/env-nas.sh"
[ -f "$HELPER" ] || fail "missing $HELPER"

# --- env-nas helper: valid file, missing file, permissions, symlink, injection ---
mkdir -p "$TMP/home/Workspaces/aurelia"
ENV="$TMP/home/Workspaces/aurelia/.env.nas"
NEW_DEFAULT_LOCAL="$TMP/home/Library/Application Support/Aurelia/nas.sock"
cat >"$ENV" <<EOF
AURELIA_NAS_HOST=nas.example
AURELIA_NAS_USER=aurelia
AURELIA_NAS_REMOTE_SOCKET=/home/aurelia/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$NEW_DEFAULT_LOCAL
EOF
chmod 600 "$ENV"

[ "$(HOME="$TMP/home" sh "$HELPER" --file "$ENV" --get AURELIA_NAS_HOST)" = "nas.example" ] || fail "helper get host"
[ "$(HOME="$TMP/home" sh "$HELPER" --get AURELIA_NAS_HOST)" = "nas.example" ] || fail "helper default home path"
[ "$(HOME="$TMP/home" sh "$HELPER" --get AURELIA_NAS_USER)" = "aurelia" ] || fail "helper default path user"
[ "$(HOME="$TMP/home" sh "$HELPER" --file "$ENV" --get AURELIA_NAS_LOCAL_SOCKET)" = "$NEW_DEFAULT_LOCAL" ] || fail "helper get local socket"
HOME="$TMP/home" sh "$HELPER" --file "$ENV" --check >/dev/null || fail "helper check valid"
[ -z "$(HOME="$TMP/home" sh "$HELPER" --file "$TMP/missing.env" --get AURELIA_NAS_HOST)" ] || fail "missing env should be empty"
pass "env-nas valid and missing files"

# Stored v0.70.3 Caches defaults and the legacy ~/.aurelia default migrate to
# the persistent Application Support path; custom values are preserved.
cat >"$TMP/home-aurelia-caches.env" <<EOF
AURELIA_NAS_HOST=nas.example
AURELIA_NAS_USER=aurelia
AURELIA_NAS_REMOTE_SOCKET=/home/aurelia/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$TMP/home/Library/Caches/Aurelia/nas.sock
EOF
chmod 600 "$TMP/home-aurelia-caches.env"
[ "$(HOME="$TMP/home" sh "$HELPER" --file "$TMP/home-aurelia-caches.env" --get AURELIA_NAS_LOCAL_SOCKET)" = "$NEW_DEFAULT_LOCAL" ] || fail "v0.70.3 Caches default not migrated"

cat >"$TMP/home-aurelia-legacy.env" <<EOF
AURELIA_NAS_HOST=nas.example
AURELIA_NAS_USER=aurelia
AURELIA_NAS_REMOTE_SOCKET=/home/aurelia/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$TMP/home/.aurelia/nas.sock
EOF
chmod 600 "$TMP/home-aurelia-legacy.env"
[ "$(HOME="$TMP/home" sh "$HELPER" --file "$TMP/home-aurelia-legacy.env" --get AURELIA_NAS_LOCAL_SOCKET)" = "$NEW_DEFAULT_LOCAL" ] || fail "legacy ~/.aurelia default not migrated"

CUSTOM_LOCAL="$TMP/home/custom/nas.sock"
cat >"$TMP/home-aurelia-custom.env" <<EOF
AURELIA_NAS_HOST=nas.example
AURELIA_NAS_USER=aurelia
AURELIA_NAS_REMOTE_SOCKET=/home/aurelia/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$CUSTOM_LOCAL
EOF
chmod 600 "$TMP/home-aurelia-custom.env"
[ "$(HOME="$TMP/home" sh "$HELPER" --file "$TMP/home-aurelia-custom.env" --get AURELIA_NAS_LOCAL_SOCKET)" = "$CUSTOM_LOCAL" ] || fail "custom local socket was changed"
pass "env-nas migrates stored defaults and preserves custom local socket"

cp "$ENV" "$TMP/wide.env"
chmod 644 "$TMP/wide.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/wide.env" --check >/dev/null 2>&1; then
    fail "world-readable env accepted"
fi
ln -s "$ENV" "$TMP/link.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/link.env" --check >/dev/null 2>&1; then
    fail "symlink env accepted"
fi
pass "env-nas rejects unsafe permissions and symlinks"

printf 'AURELIA_NAS_HOST=$(touch %s/pwned-helper)\n' "$TMP" >"$TMP/inject-key.env"
chmod 600 "$TMP/inject-key.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/inject-key.env" --check >/dev/null 2>&1; then
    fail "command substitution value accepted"
fi
printf 'AURELIA_NAS_HOST=ok\nBOGUS=$(touch %s/pwned-unknown)\n' "$TMP" >"$TMP/unknown.env"
chmod 600 "$TMP/unknown.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/unknown.env" --check >/dev/null 2>&1; then
    fail "unknown key accepted"
fi
printf 'AURELIA_NAS_HOST=ok\nAURELIA_NAS_HOST=again\n' >"$TMP/dup.env"
chmod 600 "$TMP/dup.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/dup.env" --check >/dev/null 2>&1; then
    fail "duplicate key accepted"
fi
printf 'AURELIA_NAS_LOCAL_SOCKET=/tmp/../etc/socket\n' >"$TMP/traversal.env"
chmod 600 "$TMP/traversal.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/traversal.env" --check >/dev/null 2>&1; then
    fail "path traversal accepted"
fi
# Spaced values are only accepted for the exact persistent default path;
# near-misses and injection attempts stay rejected without execution.
printf 'AURELIA_NAS_LOCAL_SOCKET=/Users/example/Library/Application Support/Aurelia/nas.sock\n' >"$TMP/other-home-default.env"
chmod 600 "$TMP/other-home-default.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/other-home-default.env" --check >/dev/null 2>&1; then
    fail "spaced default accepted for another HOME"
fi
printf 'AURELIA_NAS_LOCAL_SOCKET=%s/Library/Application  Support/Aurelia/nas.sock\n' "$TMP/home" >"$TMP/double-space.env"
chmod 600 "$TMP/double-space.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/double-space.env" --check >/dev/null 2>&1; then
    fail "double-spaced path accepted"
fi
printf 'AURELIA_NAS_LOCAL_SOCKET=%s/Library/Application Support/../Aurelia/nas.sock\n' "$TMP/home" >"$TMP/space-traversal.env"
chmod 600 "$TMP/space-traversal.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/space-traversal.env" --check >/dev/null 2>&1; then
    fail "spaced traversal accepted"
fi
printf 'AURELIA_NAS_LOCAL_SOCKET=%s/Library/Application Support/Aurelia/nas.sock; touch %s/pwned-space\n' "$TMP/home" "$TMP" >"$TMP/space-inject.env"
chmod 600 "$TMP/space-inject.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/space-inject.env" --check >/dev/null 2>&1; then
    fail "spaced command payload accepted"
fi
[ ! -e "$TMP/pwned-space" ] || fail "helper executed spaced payload"
printf 'AURELIA_NAS_HOST=nas.example\nAURELIA_NAS_USER=aurelia\nAURELIA_NAS_REMOTE_SOCKET=/home/aurelia/Library/Application Support/Aurelia/aurelia.sock\nAURELIA_NAS_LOCAL_SOCKET=%s\n' "$NEW_DEFAULT_LOCAL" >"$TMP/remote-space.env"
chmod 600 "$TMP/remote-space.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/remote-space.env" --check >/dev/null 2>&1; then
    fail "spaced remote path accepted"
fi
printf 'AURELIA_NAS_HOST=nas.example\nAURELIA_NAS_USER=aurelia\n' >"$TMP/incomplete.env"
chmod 600 "$TMP/incomplete.env"
if HOME="$TMP/home" sh "$HELPER" --file "$TMP/incomplete.env" --check >/dev/null 2>&1; then
    fail "incomplete env accepted"
fi
[ ! -e "$TMP/pwned-helper" ] || fail "helper executed env payload"
[ ! -e "$TMP/pwned-unknown" ] || fail "helper executed unknown key payload"
pass "env-nas rejects untrusted data without executing it"

# --- legacy fixture: fallback only when new file is absent, socket remapped ---
mkdir -p "$TMP/legacy/.aurelia" "$TMP/legacy/Workspaces/aurelia"
LEGACY="$TMP/legacy/.aurelia/nas-tunnel.env"
cat >"$LEGACY" <<EOF
AURELIA_NAS_HOST=legacy.example
AURELIA_NAS_USER=legacyuser
AURELIA_NAS_REMOTE_SOCKET=/home/legacyuser/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$TMP/legacy/.aurelia/nas.sock
EOF
chmod 600 "$LEGACY"

[ "$(HOME="$TMP/legacy" sh "$HELPER" --legacy-fallback --get AURELIA_NAS_HOST)" = "legacy.example" ] || fail "legacy host not preserved"
[ "$(HOME="$TMP/legacy" sh "$HELPER" --legacy-fallback --get AURELIA_NAS_USER)" = "legacyuser" ] || fail "legacy user not preserved"
[ "$(HOME="$TMP/legacy" sh "$HELPER" --legacy-fallback --get AURELIA_NAS_REMOTE_SOCKET)" = "/home/legacyuser/.aurelia/aurelia.sock" ] || fail "legacy remote not preserved"
[ "$(HOME="$TMP/legacy" sh "$HELPER" --legacy-fallback --get AURELIA_NAS_LOCAL_SOCKET)" = "$TMP/legacy/Library/Application Support/Aurelia/nas.sock" ] || fail "legacy local socket not migrated"
[ -z "$(HOME="$TMP/legacy" sh "$HELPER" --get AURELIA_NAS_HOST)" ] || fail "legacy used without transition flag"
HOME="$TMP/legacy" make -s -C "$ROOT" -n deploy >"$TMP/make-legacy.out" 2>&1 || fail "make legacy deploy"
grep -q 'legacy.example' "$TMP/make-legacy.out" || fail "make legacy host not used"
grep -q 'legacyuser' "$TMP/make-legacy.out" || fail "make legacy user not used"

# deploy-nas.sh itself reads the same validated legacy fallback.
DEPLOY_FAKE="$TMP/deploy-fakebin"
mkdir -p "$DEPLOY_FAKE"
printf '#!/bin/sh\necho "ELF 64-bit LSB executable"\n' >"$DEPLOY_FAKE/file"
cat >"$DEPLOY_FAKE/ssh" <<'EOF'
#!/bin/sh
case "$*" in
    *"wc -c <"*) printf '3\n' ;;
    *"cat >"* | *"sh -s --"*) cat >/dev/null ;;
esac
exit 0
EOF
chmod +x "$DEPLOY_FAKE/file" "$DEPLOY_FAKE/ssh"
printf 'ELF' >"$TMP/legacy/deploy.bin"
HOME="$TMP/legacy" PATH="$DEPLOY_FAKE:$PATH" AURELIA_NAS_HOST= AURELIA_NAS_USER= AURELIA_NAS_REMOTE_SOCKET= AURELIA_NAS_LOCAL_SOCKET= sh "$ROOT/scripts/deploy-nas.sh" "$TMP/legacy/deploy.bin" >"$TMP/deploy.out" 2>&1 || fail "deploy legacy fixture"
grep -q 'legacyuser@legacy.example:/home/legacyuser/.aurelia/bin/aurelia' "$TMP/deploy.out" || fail "deploy legacy host/user or remote path wrong"
grep -q 'aurelia.service restarted on legacy.example' "$TMP/deploy.out" || fail "deploy legacy restart line missing"

# New file takes precedence over legacy.
mkdir -p "$TMP/legacy-new/.aurelia" "$TMP/legacy-new/Workspaces/aurelia"
cp "$LEGACY" "$TMP/legacy-new/.aurelia/nas-tunnel.env"
cat >"$TMP/legacy-new/Workspaces/aurelia/.env.nas" <<EOF
AURELIA_NAS_HOST=new.example
AURELIA_NAS_USER=newuser
AURELIA_NAS_REMOTE_SOCKET=/home/newuser/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$TMP/legacy-new/Library/Application Support/Aurelia/nas.sock
EOF
chmod 600 "$TMP/legacy-new/Workspaces/aurelia/.env.nas" "$TMP/legacy-new/.aurelia/nas-tunnel.env"
[ "$(HOME="$TMP/legacy-new" sh "$HELPER" --legacy-fallback --get AURELIA_NAS_HOST)" = "new.example" ] || fail "new file did not take precedence"

# Incomplete or unsafe legacy files fail closed; no default fallback.
mkdir -p "$TMP/legacy-bad/.aurelia" "$TMP/legacy-bad/Workspaces/aurelia"
printf 'AURELIA_NAS_HOST=only.example\nAURELIA_NAS_USER=only\n' >"$TMP/legacy-bad/.aurelia/nas-tunnel.env"
chmod 600 "$TMP/legacy-bad/.aurelia/nas-tunnel.env"
if HOME="$TMP/legacy-bad" sh "$HELPER" --legacy-fallback --check >/dev/null 2>&1; then
    fail "incomplete legacy env accepted"
fi
if HOME="$TMP/legacy-bad" make -s -C "$ROOT" -n build >/dev/null 2>&1; then
    fail "make accepted incomplete legacy env"
fi
if HOME="$TMP/legacy-bad" PATH="$DEPLOY_FAKE:$PATH" AURELIA_NAS_HOST= AURELIA_NAS_USER= AURELIA_NAS_REMOTE_SOCKET= AURELIA_NAS_LOCAL_SOCKET= sh "$ROOT/scripts/deploy-nas.sh" "$TMP/legacy/deploy.bin" >/dev/null 2>&1; then
    fail "deploy accepted incomplete legacy env"
fi
mkdir -p "$TMP/legacy-bad-perms/.aurelia" "$TMP/legacy-bad-perms/Workspaces/aurelia"
cp "$LEGACY" "$TMP/legacy-bad-perms/.aurelia/nas-tunnel.env"
chmod 644 "$TMP/legacy-bad-perms/.aurelia/nas-tunnel.env"
if HOME="$TMP/legacy-bad-perms" sh "$HELPER" --legacy-fallback --check >/dev/null 2>&1; then
    fail "world-readable legacy env accepted"
fi
mkdir -p "$TMP/legacy-inj/.aurelia" "$TMP/legacy-inj/Workspaces/aurelia"
printf 'AURELIA_NAS_HOST=ok\nBOGUS=$(touch %s/legacy-pwned)\n' "$TMP" >"$TMP/legacy-inj/.aurelia/nas-tunnel.env"
chmod 600 "$TMP/legacy-inj/.aurelia/nas-tunnel.env"
if HOME="$TMP/legacy-inj" sh "$HELPER" --legacy-fallback --check >/dev/null 2>&1; then
    fail "legacy injection accepted"
fi
[ ! -e "$TMP/legacy-pwned" ] || fail "legacy helper executed payload"
# A custom legacy local socket is preserved rather than treated as the default.
mkdir -p "$TMP/legacy-custom/.aurelia" "$TMP/legacy-custom/Workspaces/aurelia"
cat >"$TMP/legacy-custom/.aurelia/nas-tunnel.env" <<EOF
AURELIA_NAS_HOST=legacy.example
AURELIA_NAS_USER=legacyuser
AURELIA_NAS_REMOTE_SOCKET=/home/legacyuser/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$TMP/legacy-custom/custom/nas.sock
EOF
chmod 600 "$TMP/legacy-custom/.aurelia/nas-tunnel.env"
[ "$(HOME="$TMP/legacy-custom" sh "$HELPER" --legacy-fallback --get AURELIA_NAS_LOCAL_SOCKET)" = "$TMP/legacy-custom/custom/nas.sock" ] || fail "legacy custom local socket changed"
pass "legacy fixture fallback preserves host/user/remote/custom, migrates default socket, fails closed"

# --- Makefile: no include/source, Mac paths, env file values, overrides ---
mkdir -p "$TMP/home2"
HOME="$TMP/home2" make -s -C "$ROOT" -n build >"$TMP/make-build.out" 2>&1 || fail "make -n build"
grep -q 'Library/Application Support/Aurelia/bin' "$TMP/make-build.out" || fail "make build missing Application Support bin"
if grep -q '\.aurelia' "$TMP/make-build.out"; then
    fail "make build still references .aurelia"
fi

HOME="$TMP/home" make -s -C "$ROOT" -n deploy >"$TMP/make-deploy.out" 2>&1 || fail "make -n deploy"
grep -q 'Library/Caches/Aurelia/aurelia-linux-amd64' "$TMP/make-deploy.out" || fail "make deploy missing Caches path"
grep -q 'nas.example' "$TMP/make-deploy.out" || fail "make deploy did not load env host"
HOME="$TMP/home" make -s -C "$ROOT" -n deploy NASH=override.example NAS_USER=overrideuser >"$TMP/make-override.out" 2>&1 || fail "make override deploy"
grep -q 'override.example' "$TMP/make-override.out" || fail "make NASH override lost"

# The non-Darwin branch must stay on the daemon/NAS ~/.aurelia layout.
HOME="$TMP/home2" make -s -C "$ROOT" -n build UNAME_S=Linux >"$TMP/make-linux.out" 2>&1 || fail "make -n build Linux"
grep -q '\.aurelia/bin/aurelia' "$TMP/make-linux.out" || fail "Linux make branch changed"
pass "Makefile uses Mac paths and preserves overrides"

mkdir -p "$TMP/home6/Workspaces/aurelia"
printf 'AURELIA_NAS_HOST=nas$(shell touch %s/make-pwned)\n' "$TMP" >"$TMP/home6/Workspaces/aurelia/.env.nas"
chmod 600 "$TMP/home6/Workspaces/aurelia/.env.nas"
if HOME="$TMP/home6" make -s -C "$ROOT" -n build >/dev/null 2>&1; then
    fail "make accepted malicious env content"
fi
[ ! -e "$TMP/make-pwned" ] || fail "Makefile executed env payload via include"
pass "Makefile refuses malicious .env.nas without executing it"

# --- Makefile real builds: fresh isolated HOME with spaces ---
# $(dir ...) splits paths on whitespace; these targets must create the exact
# Application Support bin tree and never stray sibling directories.
GO_CACHE=$(go env GOCACHE)
GO_MODCACHE=$(go env GOMODCACHE)
GO_PATH=$(go env GOPATH)
# Keep Go telemetry out of the isolated HOME (default Go mode is "local").
GO_TELEMETRY_DIR="$TMP/go-telemetry-off"
mkdir -p "$GO_TELEMETRY_DIR"
printf 'off 2026-12-19\n' >"$GO_TELEMETRY_DIR/mode"

SPACE_TUI_ROOT="$TMP/space-tui-root"
mkdir -p "$SPACE_TUI_ROOT"
SPACE_TUI_HOME="$SPACE_TUI_ROOT/home with spaces"
[ ! -e "$SPACE_TUI_HOME" ] || fail "test HOME already exists"
HOME="$SPACE_TUI_HOME" GOCACHE="$GO_CACHE" GOMODCACHE="$GO_MODCACHE" GOPATH="$GO_PATH" \
    TEST_TELEMETRY_DIR="$GO_TELEMETRY_DIR" GOENV=off GOTOOLCHAIN=local \
    make -s -C "$ROOT" tui >"$TMP/make-tui-space.out" 2>&1 || fail "make tui with spaced HOME"
SPACE_TUI_BIN="$SPACE_TUI_HOME/Library/Application Support/Aurelia/bin/aurelia-tui"
[ -x "$SPACE_TUI_BIN" ] || fail "make tui missing binary in spaced HOME"
[ ! -e "${SPACE_TUI_BIN}.new" ] || fail "make tui left a .new file"
[ "$(find "$SPACE_TUI_ROOT" -mindepth 1 -maxdepth 1 -print)" = "$SPACE_TUI_HOME" ] || fail "make tui created spurious sibling paths"
[ "$(find "$SPACE_TUI_HOME" -mindepth 1 -print | LC_ALL=C sort)" = "$(printf '%s\n' \
    "$SPACE_TUI_HOME/Library" \
    "$SPACE_TUI_HOME/Library/Application Support" \
    "$SPACE_TUI_HOME/Library/Application Support/Aurelia" \
    "$SPACE_TUI_HOME/Library/Application Support/Aurelia/bin" \
    "$SPACE_TUI_BIN" | LC_ALL=C sort)" ] || fail "make tui created unexpected paths"

SPACE_INSTALL_ROOT="$TMP/space-install-root"
mkdir -p "$SPACE_INSTALL_ROOT"
SPACE_INSTALL_HOME="$SPACE_INSTALL_ROOT/home with spaces"
[ ! -e "$SPACE_INSTALL_HOME" ] || fail "install test HOME already exists"
SPACE_INSTALL_BIN="$SPACE_INSTALL_HOME/Library/Application Support/Aurelia/bin/aurelia-tui"
HOME="$SPACE_INSTALL_HOME" TEST_TELEMETRY_DIR="$GO_TELEMETRY_DIR" GOENV=off GOTOOLCHAIN=local \
    make -s -C "$ROOT" -n install-tui >"$TMP/make-install-tui-space-plan.out" 2>&1 || fail "make -n install-tui with spaced HOME"
grep -qF "go build -o \"${SPACE_INSTALL_BIN}.new\"" "$TMP/make-install-tui-space-plan.out" || fail "install-tui not building atomically to .new"
grep -qF "mv \"${SPACE_INSTALL_BIN}.new\" \"${SPACE_INSTALL_BIN}\"" "$TMP/make-install-tui-space-plan.out" || fail "install-tui not atomically moving .new"
HOME="$SPACE_INSTALL_HOME" SHELL=/bin/zsh GOCACHE="$GO_CACHE" GOMODCACHE="$GO_MODCACHE" GOPATH="$GO_PATH" \
    TEST_TELEMETRY_DIR="$GO_TELEMETRY_DIR" GOENV=off GOTOOLCHAIN=local \
    make -s -C "$ROOT" install-tui >"$TMP/make-install-tui-space.out" 2>&1 || fail "make install-tui with spaced HOME"
[ -x "$SPACE_INSTALL_BIN" ] || fail "make install-tui missing binary in spaced HOME"
[ ! -e "${SPACE_INSTALL_BIN}.new" ] || fail "make install-tui left a .new file"
[ "$(find "$SPACE_INSTALL_ROOT" -mindepth 1 -maxdepth 1 -print)" = "$SPACE_INSTALL_HOME" ] || fail "make install-tui created spurious sibling paths"
[ "$(find "$SPACE_INSTALL_HOME" -mindepth 1 -maxdepth 1 -print | LC_ALL=C sort)" = "$(printf '%s\n' \
    "$SPACE_INSTALL_HOME/.zshrc" \
    "$SPACE_INSTALL_HOME/bin" \
    "$SPACE_INSTALL_HOME/Library" | LC_ALL=C sort)" ] || fail "make install-tui created unexpected top-level paths"
pass "Makefile tui targets work with a fresh spaced HOME without stray paths"

# Dry-run plans with a fresh spaced HOME: never execute deploy or a daemon.
SPACE_PLAN_ROOT="$TMP/space-plan-root"
mkdir -p "$SPACE_PLAN_ROOT"
SPACE_PLAN_HOME="$SPACE_PLAN_ROOT/home with spaces"
[ ! -e "$SPACE_PLAN_HOME" ] || fail "plan test HOME already exists"
SPACE_PLAN_BIN="$SPACE_PLAN_HOME/Library/Application Support/Aurelia/bin"
SPACE_PLAN_CACHES="$SPACE_PLAN_HOME/Library/Caches/Aurelia"
SPACE_PLAN_ENV="$SPACE_PLAN_HOME/Workspaces/aurelia/.env.nas"

HOME="$SPACE_PLAN_HOME" AURELIA_ENV_FILE="$SPACE_PLAN_ENV" \
    make -s -C "$ROOT" -n build >"$TMP/make-build-space-plan.out" 2>&1 || fail "make -n build with spaced HOME"
grep -qxF "mkdir -p \"$SPACE_PLAN_BIN\"" "$TMP/make-build-space-plan.out" || fail "make -n build mkdir wrong"
grep -qxF "go build -o \"$SPACE_PLAN_BIN/aurelia\" ./cmd/aurelia" "$TMP/make-build-space-plan.out" || fail "make -n build output wrong"

HOME="$SPACE_PLAN_HOME" AURELIA_ENV_FILE="$SPACE_PLAN_ENV" \
    make -s -C "$ROOT" -n install >"$TMP/make-install-space-plan.out" 2>&1 || fail "make -n install with spaced HOME"
grep -qxF "mkdir -p \"$SPACE_PLAN_BIN\"" "$TMP/make-install-space-plan.out" || fail "make -n install mkdir wrong"
grep -qxF "go build -o \"$SPACE_PLAN_BIN/aurelia.new\" ./cmd/aurelia" "$TMP/make-install-space-plan.out" || fail "make -n install output wrong"
grep -qxF "mv \"$SPACE_PLAN_BIN/aurelia.new\" \"$SPACE_PLAN_BIN/aurelia\"" "$TMP/make-install-space-plan.out" || fail "make -n install mv wrong"

HOME="$SPACE_PLAN_HOME" AURELIA_ENV_FILE="$SPACE_PLAN_ENV" \
    make -s -C "$ROOT" -n deploy >"$TMP/make-deploy-space-plan.out" 2>&1 || fail "make -n deploy with spaced HOME"
grep -qxF "mkdir -p \"$SPACE_PLAN_CACHES\"" "$TMP/make-deploy-space-plan.out" || fail "make -n deploy mkdir wrong"
grep -qxF "GOOS=linux GOARCH=amd64 go build -trimpath -ldflags \"-s -w\" -o \"$SPACE_PLAN_CACHES/aurelia-linux-amd64\" ./cmd/aurelia" "$TMP/make-deploy-space-plan.out" || fail "make -n deploy output wrong"
grep -qF "./scripts/deploy-nas.sh \"$SPACE_PLAN_CACHES/aurelia-linux-amd64\"" "$TMP/make-deploy-space-plan.out" || fail "make -n deploy script path wrong"
[ ! -e "$SPACE_PLAN_HOME" ] || fail "make -n wrote into spaced HOME"
[ -z "$(find "$SPACE_PLAN_ROOT" -mindepth 1 -print)" ] || fail "make -n created spurious paths"
pass "Makefile dry-run plans keep spaced HOME paths and atomic outputs"

# --- aurelia-tui wrapper ---
mkdir -p "$TMP/home3/Library/Application Support/Aurelia/bin"
cat >"$TMP/home3/Library/Application Support/Aurelia/bin/aurelia-tui" <<'EOF'
#!/bin/sh
printf '%s\n' "$@"
EOF
chmod +x "$TMP/home3/Library/Application Support/Aurelia/bin/aurelia-tui"
HOME="$TMP/home3" bash "$ROOT/scripts/aurelia-tui" configure >"$TMP/wrapper.out"
grep -qx -- '--session' "$TMP/wrapper.out" || fail "wrapper configure flag"
grep -qx -- 'configure' "$TMP/wrapper.out" || fail "wrapper configure value"
if HOME="$TMP/home4" bash "$ROOT/scripts/aurelia-tui" >"$TMP/wrapper-missing.out" 2>&1; then
    fail "wrapper missing binary succeeded"
fi
grep -q 'Library/Application Support/Aurelia/bin/aurelia-tui' "$TMP/wrapper-missing.out" || fail "wrapper error path not Mac path"
pass "aurelia-tui wrapper uses Application Support bin"

# --- install-path.sh isolated HOME ---
mkdir -p "$TMP/home5"
cat >"$TMP/home5/.zshrc" <<'EOF'
# existing line
# >>> aurelia path >>>
[ -f "$HOME/.aurelia/env" ] && . "$HOME/.aurelia/env"
# <<< aurelia path <<<
# tail line
EOF
HOME="$TMP/home5" SHELL=/bin/zsh bash "$ROOT/scripts/install-path.sh" >"$TMP/install-path.out" 2>&1 || fail "install-path"
[ -f "$TMP/home5/Library/Application Support/Aurelia/env" ] || fail "install-path env missing"
[ -x "$TMP/home5/bin/aurelia-tui" ] || fail "install-path wrapper missing"
[ ! -e "$TMP/home5/.aurelia" ] || fail "install-path created ~/.aurelia"
grep -q 'Library/Application Support/Aurelia/bin' "$TMP/home5/Library/Application Support/Aurelia/env" || fail "env PATH not migrated"
grep -q 'Library/Logs/Aurelia' "$TMP/home5/Library/Application Support/Aurelia/env" || fail "desktop log not migrated"
grep -q 'Library/Application Support/Aurelia/env' "$TMP/home5/.zshrc" || fail "rc block not updated to new env path"
if grep -q '\.aurelia/env' "$TMP/home5/.zshrc"; then fail "rc block kept old ~/.aurelia env"; fi
grep -qx '# existing line' "$TMP/home5/.zshrc" || fail "rc block lost existing content"
grep -qx '# tail line' "$TMP/home5/.zshrc" || fail "rc block lost trailing content"
HOME="$TMP/home5" SHELL=/bin/zsh bash "$ROOT/scripts/install-path.sh" >>"$TMP/install-path.out" 2>&1 || fail "install-path rerun"
[ "$(grep -cF '# >>> aurelia path >>>' "$TMP/home5/.zshrc")" -eq 1 ] || fail "rc marker duplicated on rerun"
HOME="$TMP/home5" /bin/zsh -c '. "$HOME/Library/Application Support/Aurelia/env"; case ":$PATH:" in *"/Library/Application Support/Aurelia/bin:"*) ;; *) exit 1 ;; esac' || fail "sourced env PATH broken"
mkdir -p "$TMP/home8"
HOME="$TMP/home8" SHELL=/usr/bin/fish bash "$ROOT/scripts/install-path.sh" >/dev/null 2>&1 || fail "install-path fish"
[ -f "$TMP/home8/.config/fish/conf.d/aurelia.fish" ] || fail "fish conf missing"
grep -q 'Library/Application Support/Aurelia/bin' "$TMP/home8/.config/fish/conf.d/aurelia.fish" || fail "fish path not migrated"
[ ! -e "$TMP/home8/.aurelia" ] || fail "install-path fish created .aurelia"
pass "install-path migrates Mac paths without ~/.aurelia"

# --- install-path.sh marker safety: malformed rc files are rejected untouched ---
expect_rejected_rc() {
    name="$1"
    home="$TMP/install-path-bad-$name"
    mkdir -p "$home"
    cat >"$home/.zshrc"
    chmod 640 "$home/.zshrc"
    cp -p "$home/.zshrc" "$TMP/bad-$name.orig"
    if HOME="$home" SHELL=/bin/zsh bash "$ROOT/scripts/install-path.sh" >"$TMP/bad-$name.out" 2>&1; then
        fail "install-path accepted malformed markers ($name)"
    fi
    cmp -s "$TMP/bad-$name.orig" "$home/.zshrc" || fail "malformed rc ($name) was not byte-identical"
    [ -s "$TMP/bad-$name.out" ] || fail "malformed rc ($name) gave no diagnostic"
    grep -Eqi 'marker|malformed|unterminated|orphan|nested' "$TMP/bad-$name.out" || fail "malformed rc ($name) diagnostic unclear"
    if [ -n "$(find "$home" \( -name '.aurelia-rc.*' -o -name '*.tmp.*' -o -name '*.block.*' \) -print)" ]; then
        fail "malformed rc ($name) left temp files"
    fi
}

expect_rejected_rc begin-without-end <<'EOF'
# head
# >>> aurelia path >>>
old body
# tail
EOF

expect_rejected_rc orphan-end <<'EOF'
# head
# <<< aurelia path <<<
# tail
EOF

expect_rejected_rc inverted <<'EOF'
# head
# <<< aurelia path <<<
middle
# >>> aurelia path >>>
# tail
EOF

expect_rejected_rc nested-begin <<'EOF'
# head
# >>> aurelia path >>>
# >>> aurelia path >>>
# <<< aurelia path <<<
# tail
EOF

expect_rejected_rc extra-end <<'EOF'
# head
# >>> aurelia path >>>
old
# <<< aurelia path <<<
# <<< aurelia path <<<
# tail
EOF
pass "install-path rejects unterminated, orphan, inverted and nested markers untouched"

# --- install-path.sh consolidates duplicate complete blocks, keeps tail/perms, reruns ---
DUP_HOME="$TMP/install-path-dup"
mkdir -p "$DUP_HOME"
cat >"$DUP_HOME/.zshrc" <<'EOF'
# head line
# >>> aurelia path >>>
# old first block content
# <<< aurelia path <<<
# middle line
not exact # >>> aurelia path >>> marker text
# >>> aurelia path >>>
# old second block content
# <<< aurelia path <<<
# tail line
EOF
chmod 640 "$DUP_HOME/.zshrc"
HOME="$DUP_HOME" SHELL=/bin/zsh bash "$ROOT/scripts/install-path.sh" >"$TMP/dup-install.out" 2>&1 || fail "install-path duplicate blocks"
[ "$(grep -cxF '# >>> aurelia path >>>' "$DUP_HOME/.zshrc")" -eq 1 ] || fail "duplicate BEGIN not consolidated"
[ "$(grep -cxF '# <<< aurelia path <<<' "$DUP_HOME/.zshrc")" -eq 1 ] || fail "duplicate END not consolidated"
grep -q 'Library/Application Support/Aurelia/env' "$DUP_HOME/.zshrc" || fail "duplicate consolidation did not write new block"
grep -qx '# head line' "$DUP_HOME/.zshrc" || fail "duplicate consolidation lost head"
grep -qx '# middle line' "$DUP_HOME/.zshrc" || fail "duplicate consolidation lost middle external line"
grep -qx '# tail line' "$DUP_HOME/.zshrc" || fail "duplicate consolidation lost tail"
grep -qx 'not exact # >>> aurelia path >>> marker text' "$DUP_HOME/.zshrc" || fail "non-exact marker line was not preserved"
if grep -q 'old first block\|old second block' "$DUP_HOME/.zshrc"; then fail "duplicate consolidation kept old block contents"; fi
begin_line=$(grep -nxF '# >>> aurelia path >>>' "$DUP_HOME/.zshrc" | cut -d: -f1)
end_line=$(grep -nxF '# <<< aurelia path <<<' "$DUP_HOME/.zshrc" | cut -d: -f1)
head_line=$(grep -nxF '# head line' "$DUP_HOME/.zshrc" | cut -d: -f1)
middle_line=$(grep -nxF '# middle line' "$DUP_HOME/.zshrc" | cut -d: -f1)
tail_line=$(grep -nxF '# tail line' "$DUP_HOME/.zshrc" | cut -d: -f1)
[ "$head_line" -lt "$begin_line" ] && [ "$begin_line" -lt "$end_line" ] && [ "$end_line" -lt "$middle_line" ] && [ "$middle_line" -lt "$tail_line" ] || fail "consolidated block order/tail wrong"
[ "$(mode_of "$DUP_HOME/.zshrc")" = "640" ] || fail "consolidation changed rc permissions"
cp -p "$DUP_HOME/.zshrc" "$TMP/dup-first.zshrc"
HOME="$DUP_HOME" SHELL=/bin/zsh bash "$ROOT/scripts/install-path.sh" >>"$TMP/dup-install.out" 2>&1 || fail "install-path duplicate rerun"
cmp -s "$TMP/dup-first.zshrc" "$DUP_HOME/.zshrc" || fail "duplicate rerun not byte-idempotent"
[ "$(grep -cxF '# >>> aurelia path >>>' "$DUP_HOME/.zshrc")" -eq 1 ] || fail "rerun duplicated block"
[ "$(mode_of "$DUP_HOME/.zshrc")" = "640" ] || fail "rerun changed rc permissions"
if [ -n "$(find "$DUP_HOME" \( -name '.aurelia-rc.*' -o -name '*.tmp.*' -o -name '*.block.*' \) -print)" ]; then
    fail "duplicate consolidation left temp files"
fi
pass "install-path consolidates duplicate blocks, preserves tail/perms and is idempotent"

# --- install-path.sh preserves symlinks and rejects dangling symlink rc ---
SYM_HOME="$TMP/install-path-symlink"
mkdir -p "$SYM_HOME/dotfiles"
cat >"$SYM_HOME/dotfiles/zshrc" <<'EOF'
# sym head
# >>> aurelia path >>>
old body
# <<< aurelia path <<<
# sym tail
EOF
chmod 600 "$SYM_HOME/dotfiles/zshrc"
ln -s dotfiles/zshrc "$SYM_HOME/.zshrc"
sym_target_before=$(readlink "$SYM_HOME/.zshrc")
HOME="$SYM_HOME" SHELL=/bin/zsh bash "$ROOT/scripts/install-path.sh" >"$TMP/sym-install.out" 2>&1 || fail "install-path symlink rc"
[ -L "$SYM_HOME/.zshrc" ] || fail "install-path replaced rc symlink"
[ "$(readlink "$SYM_HOME/.zshrc")" = "$sym_target_before" ] || fail "install-path changed rc symlink target"
grep -q 'Library/Application Support/Aurelia/env' "$SYM_HOME/dotfiles/zshrc" || fail "install-path did not update symlink target"
grep -qx '# sym tail' "$SYM_HOME/dotfiles/zshrc" || fail "symlink target tail lost"
[ "$(mode_of "$SYM_HOME/dotfiles/zshrc")" = "600" ] || fail "symlink target permissions changed"
if [ -n "$(find "$SYM_HOME" \( -name '.aurelia-rc.*' -o -name '*.tmp.*' -o -name '*.block.*' \) -print)" ]; then
    fail "symlink update left temp files"
fi

DANGLING_HOME="$TMP/install-path-dangling"
mkdir -p "$DANGLING_HOME"
ln -s missing-zshrc "$DANGLING_HOME/.zshrc"
dangling_target=$(readlink "$DANGLING_HOME/.zshrc")
if HOME="$DANGLING_HOME" SHELL=/bin/zsh bash "$ROOT/scripts/install-path.sh" >"$TMP/dangling.out" 2>&1; then
    fail "install-path accepted dangling rc symlink"
fi
[ -L "$DANGLING_HOME/.zshrc" ] || fail "dangling rc symlink changed"
[ "$(readlink "$DANGLING_HOME/.zshrc")" = "$dangling_target" ] || fail "dangling rc symlink target changed"
[ ! -e "$DANGLING_HOME/missing-zshrc" ] || fail "dangling rc target was created"
[ -s "$TMP/dangling.out" ] || fail "dangling rc gave no diagnostic"
if [ -n "$(find "$DANGLING_HOME" \( -name '.aurelia-rc.*' -o -name '*.tmp.*' -o -name '*.block.*' \) -print)" ]; then
    fail "dangling symlink left temp files"
fi
pass "install-path preserves symlinks/mode and rejects dangling rc symlink"


# --- install-macos-nas-tunnel.sh: legacy migration, install, uninstall safety ---
FAKEBIN="$TMP/fakebin"
mkdir -p "$FAKEBIN"
printf '#!/bin/sh\nexit 0\n' >"$FAKEBIN/launchctl"
chmod +x "$FAKEBIN/launchctl"

# Keep the unittest socket under the macOS ~104-byte sun_path limit.
SHORT_TMP=$(mktemp -d /private/tmp/au-h7.XXXXXX)
HOME7="$SHORT_TMP"
mkdir -p "$HOME7/Library/Application Support/Aurelia/bin" "$HOME7/Library/Caches/Aurelia" "$HOME7/Library/LaunchAgents" "$HOME7/Workspaces/aurelia" "$HOME7/.aurelia"
touch "$HOME7/Library/Application Support/Aurelia/bin/aurelia-nas-tunnel" "$HOME7/Library/Application Support/Aurelia/bin/aurelia-env-nas" "$HOME7/Library/LaunchAgents/com.aurelia.nas-tunnel.plist"
UNIX_SOCKET_FIXTURE=0
if command -v python3 >/dev/null 2>&1; then
    python3 -c 'import socket,sys; s=socket.socket(socket.AF_UNIX); s.bind(sys.argv[1]); s.close()' "$HOME7/Library/Application Support/Aurelia/nas.sock" || fail "create test socket"
    python3 -c 'import socket,sys; s=socket.socket(socket.AF_UNIX); s.bind(sys.argv[1]); s.close()' "$HOME7/Library/Caches/Aurelia/nas.sock" || fail "create old test socket"
    UNIX_SOCKET_FIXTURE=1
else
    echo "SKIP: unix socket uninstall fixture (python3 unavailable)" >&2
fi
printf 'AURELIA_NAS_HOST=nas.example\nBOGUS=$(touch %s/pwned-uninstall)\n' "$TMP" >"$HOME7/Workspaces/aurelia/.env.nas"
chmod 600 "$HOME7/Workspaces/aurelia/.env.nas"
printf 'legacy-config\n' >"$HOME7/.aurelia/nas-tunnel.env"
chmod 600 "$HOME7/.aurelia/nas-tunnel.env"
PATH="$FAKEBIN:$PATH" HOME="$HOME7" sh "$ROOT/scripts/install-macos-nas-tunnel.sh" --uninstall >"$TMP/uninstall.out" 2>&1 || fail "uninstall"
[ ! -e "$TMP/pwned-uninstall" ] || fail "uninstall sourced env payload"
[ ! -e "$HOME7/Library/Application Support/Aurelia/bin/aurelia-nas-tunnel" ] || fail "uninstall kept tunnel target"
[ ! -e "$HOME7/Library/LaunchAgents/com.aurelia.nas-tunnel.plist" ] || fail "uninstall kept launch agent"
if [ "$UNIX_SOCKET_FIXTURE" = 1 ]; then
    [ ! -e "$HOME7/Library/Application Support/Aurelia/nas.sock" ] || fail "uninstall kept socket"
    [ ! -e "$HOME7/Library/Caches/Aurelia/nas.sock" ] || fail "uninstall kept old Caches socket"
fi
[ -f "$HOME7/Workspaces/aurelia/.env.nas" ] || fail "uninstall deleted .env.nas"
[ -f "$HOME7/.aurelia/nas-tunnel.env" ] || fail "uninstall deleted legacy config"

# Uninstall must never remove a configured arbitrary regular file as a socket.
HOME9="$TMP/home9"
mkdir -p "$HOME9/Library/Application Support/Aurelia/bin" "$HOME9/Library/LaunchAgents" "$HOME9/Library/Caches/Aurelia" "$HOME9/Workspaces/aurelia" "$HOME9/.aurelia"
touch "$HOME9/Library/Application Support/Aurelia/bin/aurelia-nas-tunnel" "$HOME9/Library/Application Support/Aurelia/bin/aurelia-env-nas" "$HOME9/Library/LaunchAgents/com.aurelia.nas-tunnel.plist"
printf 'preserve-me\n' >"$HOME9/important.txt"
printf 'preserve-old\n' >"$HOME9/.aurelia/nas.sock"
printf 'preserve-old-caches\n' >"$HOME9/Library/Caches/Aurelia/nas.sock"
printf 'AURELIA_NAS_HOST=nas.example\nAURELIA_NAS_USER=aurelia\nAURELIA_NAS_REMOTE_SOCKET=/home/aurelia/.aurelia/aurelia.sock\nAURELIA_NAS_LOCAL_SOCKET=%s\n' "$HOME9/important.txt" >"$HOME9/Workspaces/aurelia/.env.nas"
chmod 600 "$HOME9/Workspaces/aurelia/.env.nas"
PATH="$FAKEBIN:$PATH" HOME="$HOME9" sh "$ROOT/scripts/install-macos-nas-tunnel.sh" --uninstall >"$TMP/uninstall-safe.out" 2>&1 || fail "uninstall safe socket"
[ "$(cat "$HOME9/important.txt")" = "preserve-me" ] || fail "uninstall deleted configured non-socket"
[ "$(cat "$HOME9/.aurelia/nas.sock")" = "preserve-old" ] || fail "uninstall deleted legacy non-socket"
[ "$(cat "$HOME9/Library/Caches/Aurelia/nas.sock")" = "preserve-old-caches" ] || fail "uninstall deleted old Caches non-socket"
[ -f "$HOME9/Workspaces/aurelia/.env.nas" ] || fail "uninstall deleted config in safety case"
pass "tunnel uninstall removes new paths, preserves config, only removes sockets"

# Installer migrates legacy fixture, preserves host/user/remote, remaps socket.
HOME_INST="$TMP/install-legacy"
mkdir -p "$HOME_INST/.aurelia" "$HOME_INST/Workspaces/aurelia"
cat >"$HOME_INST/.aurelia/nas-tunnel.env" <<EOF
AURELIA_NAS_HOST=127.0.0.1
AURELIA_NAS_USER=legacyuser
AURELIA_NAS_REMOTE_SOCKET=/home/legacyuser/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$HOME_INST/.aurelia/nas.sock
EOF
chmod 600 "$HOME_INST/.aurelia/nas-tunnel.env"
printf 'keep-old-socket\n' >"$HOME_INST/.aurelia/nas.sock"
PATH="$FAKEBIN:$PATH" HOME="$HOME_INST" AURELIA_NAS_HOST= AURELIA_NAS_USER= AURELIA_NAS_REMOTE_SOCKET= AURELIA_NAS_LOCAL_SOCKET= sh "$ROOT/scripts/install-macos-nas-tunnel.sh" >"$TMP/install-legacy.out" 2>&1 || fail "install legacy fixture"
[ -f "$HOME_INST/Workspaces/aurelia/.env.nas" ] || fail "installer did not write new env file"
[ "$(mode_of "$HOME_INST/Workspaces/aurelia/.env.nas")" = "600" ] || fail "installer env mode not 600"
grep -qx 'AURELIA_NAS_HOST=127.0.0.1' "$HOME_INST/Workspaces/aurelia/.env.nas" || fail "legacy host not preserved"
grep -qx 'AURELIA_NAS_USER=legacyuser' "$HOME_INST/Workspaces/aurelia/.env.nas" || fail "legacy user not preserved"
grep -qx 'AURELIA_NAS_REMOTE_SOCKET=/home/legacyuser/.aurelia/aurelia.sock' "$HOME_INST/Workspaces/aurelia/.env.nas" || fail "legacy remote not preserved"
grep -qx "AURELIA_NAS_LOCAL_SOCKET=$HOME_INST/Library/Application Support/Aurelia/nas.sock" "$HOME_INST/Workspaces/aurelia/.env.nas" || fail "legacy local socket not migrated in new config"
[ -f "$HOME_INST/.aurelia/nas-tunnel.env" ] || fail "installer deleted legacy config"
[ "$(cat "$HOME_INST/.aurelia/nas.sock")" = "keep-old-socket" ] || fail "installer deleted non-socket legacy path"
plutil -lint "$HOME_INST/Library/LaunchAgents/com.aurelia.nas-tunnel.plist" >/dev/null || fail "installer plist invalid"
[ -d "$HOME_INST/Library/Application Support/Aurelia" ] && [ "$(mode_of "$HOME_INST/Library/Application Support/Aurelia")" = "700" ] || fail "installer socket dir not 700"
[ ! -e "$HOME_INST/.aurelia/nas-tunnel.enabled" ] || fail "installer created legacy marker"

# Incomplete legacy fixture fails closed before writes.
HOME_BAD="$TMP/install-bad"
mkdir -p "$HOME_BAD/.aurelia" "$HOME_BAD/Workspaces/aurelia"
printf 'AURELIA_NAS_HOST=only.example\nAURELIA_NAS_USER=only\n' >"$HOME_BAD/.aurelia/nas-tunnel.env"
chmod 600 "$HOME_BAD/.aurelia/nas-tunnel.env"
if PATH="$FAKEBIN:$PATH" HOME="$HOME_BAD" AURELIA_NAS_HOST= AURELIA_NAS_USER= AURELIA_NAS_REMOTE_SOCKET= AURELIA_NAS_LOCAL_SOCKET= sh "$ROOT/scripts/install-macos-nas-tunnel.sh" >/dev/null 2>&1; then
    fail "installer accepted incomplete legacy fixture"
fi
[ ! -e "$HOME_BAD/Workspaces/aurelia/.env.nas" ] || fail "installer wrote config despite incomplete legacy"
[ ! -e "$HOME_BAD/Library/LaunchAgents/com.aurelia.nas-tunnel.plist" ] || fail "installer wrote plist despite incomplete legacy"
pass "installer migrates legacy fixture safely and fails closed when incomplete"

# Existing v0.70.3 .env.nas with the Caches default is rewritten to the
# persistent default while preserving host/user/remote and not deleting files.
HOME_MIG="$TMP/install-migrate"
mkdir -p "$HOME_MIG/Library/Caches/Aurelia" "$HOME_MIG/Workspaces/aurelia"
printf 'keep-caches-file\n' >"$HOME_MIG/Library/Caches/Aurelia/nas.sock"
cat >"$HOME_MIG/Workspaces/aurelia/.env.nas" <<EOF
AURELIA_NAS_HOST=mig.example
AURELIA_NAS_USER=miguser
AURELIA_NAS_REMOTE_SOCKET=/home/miguser/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$HOME_MIG/Library/Caches/Aurelia/nas.sock
EOF
chmod 600 "$HOME_MIG/Workspaces/aurelia/.env.nas"
PATH="$FAKEBIN:$PATH" HOME="$HOME_MIG" AURELIA_ENV_FILE= AURELIA_NAS_HOST= AURELIA_NAS_USER= \
    AURELIA_NAS_REMOTE_SOCKET= AURELIA_NAS_LOCAL_SOCKET= \
    sh "$ROOT/scripts/install-macos-nas-tunnel.sh" >"$TMP/install-migrate.out" 2>&1 || fail "install migrate fixture"
grep -qx 'AURELIA_NAS_HOST=mig.example' "$HOME_MIG/Workspaces/aurelia/.env.nas" || fail "migration changed host"
grep -qx 'AURELIA_NAS_USER=miguser' "$HOME_MIG/Workspaces/aurelia/.env.nas" || fail "migration changed user"
grep -qx 'AURELIA_NAS_REMOTE_SOCKET=/home/miguser/.aurelia/aurelia.sock' "$HOME_MIG/Workspaces/aurelia/.env.nas" || fail "migration changed remote"
grep -qx "AURELIA_NAS_LOCAL_SOCKET=$HOME_MIG/Library/Application Support/Aurelia/nas.sock" "$HOME_MIG/Workspaces/aurelia/.env.nas" || fail "stored Caches default not migrated in config"
[ "$(mode_of "$HOME_MIG/Workspaces/aurelia/.env.nas")" = "600" ] || fail "migrated config mode not 600"
[ "$(cat "$HOME_MIG/Library/Caches/Aurelia/nas.sock")" = "keep-caches-file" ] || fail "migration removed old Caches file"
[ "$(mode_of "$HOME_MIG/Library/Application Support/Aurelia")" = "700" ] || fail "migration socket dir not 700"

# Existing custom local socket is preserved byte-for-byte.
HOME_CUST="$TMP/install-custom"
mkdir -p "$HOME_CUST/Workspaces/aurelia"
cat >"$HOME_CUST/Workspaces/aurelia/.env.nas" <<EOF
AURELIA_NAS_HOST=cust.example
AURELIA_NAS_USER=custuser
AURELIA_NAS_REMOTE_SOCKET=/home/custuser/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$HOME_CUST/custom/nas.sock
EOF
chmod 600 "$HOME_CUST/Workspaces/aurelia/.env.nas"
PATH="$FAKEBIN:$PATH" HOME="$HOME_CUST" AURELIA_ENV_FILE= AURELIA_NAS_HOST= AURELIA_NAS_USER= \
    AURELIA_NAS_REMOTE_SOCKET= AURELIA_NAS_LOCAL_SOCKET= \
    sh "$ROOT/scripts/install-macos-nas-tunnel.sh" >"$TMP/install-custom.out" 2>&1 || fail "install custom fixture"
grep -qx "AURELIA_NAS_LOCAL_SOCKET=$HOME_CUST/custom/nas.sock" "$HOME_CUST/Workspaces/aurelia/.env.nas" || fail "installer changed custom local socket"
pass "installer migrates stored Caches default, preserves custom path and old files"

# --- aurelia-nas-tunnel.sh: persistent socket, single -L argv, no file removal ---
SHORT_TUNNEL=$(mktemp -d /private/tmp/au-th.XXXXXX)
TUNNEL_HOME="$SHORT_TUNNEL/home"
mkdir -p "$TUNNEL_HOME/Workspaces/aurelia"
cat >"$TUNNEL_HOME/Workspaces/aurelia/.env.nas" <<EOF
AURELIA_NAS_HOST=nas.example
AURELIA_NAS_USER=aurelia
AURELIA_NAS_REMOTE_SOCKET=/home/aurelia/.aurelia/aurelia.sock
AURELIA_NAS_LOCAL_SOCKET=$TUNNEL_HOME/Library/Caches/Aurelia/nas.sock
EOF
chmod 600 "$TUNNEL_HOME/Workspaces/aurelia/.env.nas"
TUNNEL_BIN="$SHORT_TUNNEL/bin"
mkdir -p "$TUNNEL_BIN"
cp "$ROOT/scripts/macos/env-nas.sh" "$TUNNEL_BIN/env-nas.sh"
sed -e "s#/usr/bin/ssh#$TUNNEL_BIN/ssh#g" -e "s#/usr/bin/pgrep#$TUNNEL_BIN/pgrep#g" \
    "$ROOT/scripts/macos/aurelia-nas-tunnel.sh" >"$TUNNEL_BIN/aurelia-nas-tunnel.sh"
printf '#!/bin/sh\nexit 1\n' >"$TUNNEL_BIN/pgrep"
cat >"$TUNNEL_BIN/ssh" <<'EOF'
#!/bin/sh
printf '%s\n' "$@" >"$SSH_ARGS_OUT"
exit 0
EOF
chmod +x "$TUNNEL_BIN/pgrep" "$TUNNEL_BIN/ssh"

SSH_ARGS1="$SHORT_TUNNEL/ssh-args-1"
HOME="$TUNNEL_HOME" AURELIA_ENV_FILE= AURELIA_NAS_HOST= AURELIA_NAS_USER= \
    AURELIA_NAS_REMOTE_SOCKET= AURELIA_NAS_LOCAL_SOCKET= SSH_ARGS_OUT="$SSH_ARGS1" \
    sh "$TUNNEL_BIN/aurelia-nas-tunnel.sh" >"$TMP/tunnel1.out" 2>&1 || fail "tunnel run failed"
TUNNEL_LOCAL_DEFAULT="$TUNNEL_HOME/Library/Application Support/Aurelia/nas.sock"
grep -qxF -e "-L$TUNNEL_LOCAL_DEFAULT:/home/aurelia/.aurelia/aurelia.sock" "$SSH_ARGS1" || fail "tunnel -L not a single argv with persistent socket"
grep -qF "connecting nas.example -> /home/aurelia/.aurelia/aurelia.sock (local $TUNNEL_LOCAL_DEFAULT)" "$TUNNEL_HOME/Library/Logs/Aurelia/nas-tunnel.log" || fail "tunnel log missing persistent socket"
[ "$(mode_of "$TUNNEL_HOME/Library/Application Support/Aurelia")" = "700" ] || fail "tunnel socket dir not 700"
[ "$(mode_of "$TUNNEL_HOME/Library/Logs/Aurelia")" = "700" ] || fail "tunnel log dir not 700"
[ "$(mode_of "$TUNNEL_HOME/Library/Logs/Aurelia/nas-tunnel.log")" = "600" ] || fail "tunnel log not 600"

# A regular file at the socket path is never removed.
printf 'keep-file\n' >"$TUNNEL_LOCAL_DEFAULT"
SSH_ARGS2="$SHORT_TUNNEL/ssh-args-2"
HOME="$TUNNEL_HOME" AURELIA_ENV_FILE= AURELIA_NAS_HOST= AURELIA_NAS_USER= \
    AURELIA_NAS_REMOTE_SOCKET= AURELIA_NAS_LOCAL_SOCKET= SSH_ARGS_OUT="$SSH_ARGS2" \
    sh "$TUNNEL_BIN/aurelia-nas-tunnel.sh" >"$TMP/tunnel2.out" 2>&1 || fail "tunnel run with regular file failed"
[ "$(cat "$TUNNEL_LOCAL_DEFAULT")" = "keep-file" ] || fail "tunnel removed regular file at socket path"
pass "tunnel uses persistent socket, single -L argv and removes no files"

echo "PASS: macos client path tests"
