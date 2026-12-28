# Aurelia — build & NAS deploy targets.
# The only daemon runtime is the NAS systemd user unit; see docs/NAS_OPERATIONS.md.
# No local daemon is installed or managed from this Makefile.

UNAME_S := $(shell uname -s)

# Directories are explicit variables rather than $(dir ...): make's dir
# function splits its argument on whitespace, breaking HOME paths that contain
# spaces (including "Application Support").
ifeq ($(UNAME_S),Darwin)
MAC_APP_SUPPORT    := $(HOME)/Library/Application Support/Aurelia
MAC_CACHES         := $(HOME)/Library/Caches/Aurelia
BIN_DIR            := $(MAC_APP_SUPPORT)/bin
BINARY             := $(BIN_DIR)/aurelia
TUI_BINARY         := $(BIN_DIR)/aurelia-tui
LINUX_BINARY_DIR   := $(MAC_CACHES)
LINUX_BINARY       := $(LINUX_BINARY_DIR)/aurelia-linux-amd64
KEYCHAIN_PASS_FILE := $(MAC_APP_SUPPORT)/codesign-pass
else
BIN_DIR            := $(HOME)/.aurelia/bin
BINARY             := $(BIN_DIR)/aurelia
TUI_BINARY         := $(BIN_DIR)/aurelia-tui
LINUX_BINARY_DIR   := $(BIN_DIR)
LINUX_BINARY       := $(LINUX_BINARY_DIR)/aurelia-linux-amd64
KEYCHAIN_PASS_FILE := $(HOME)/.aurelia/codesign-pass
endif

TMP_BINARY    := $(BINARY).new
PKG           := ./cmd/aurelia

TUI_PKG       := ./cmd/aurelia-tui
TUI_TMP       := $(TUI_BINARY).new

# NAS connection settings. On macOS values are parsed from ~/Workspaces/aurelia/.env.nas
# (or AURELIA_ENV_FILE) by a validated helper, never included/executed by make;
# when the new file is absent, a validated legacy ~/.aurelia/nas-tunnel.env
# is used only for the transition. Explicit environment/command-line values
# take precedence.
ifeq ($(UNAME_S),Darwin)
ENV_NAS_FILE ?= $(if $(AURELIA_ENV_FILE),$(AURELIA_ENV_FILE),$(HOME)/Workspaces/aurelia/.env.nas)
ENV_NAS_HELPER := $(CURDIR)/scripts/macos/env-nas.sh
ENV_NAS_ERROR := $(shell sh "$(ENV_NAS_HELPER)" --file "$(ENV_NAS_FILE)" --legacy-fallback --check 2>&1)
ifneq ($(strip $(ENV_NAS_ERROR)),)
$(error $(ENV_NAS_ERROR))
endif
AURELIA_NAS_HOST ?= $(shell sh "$(ENV_NAS_HELPER)" --file "$(ENV_NAS_FILE)" --legacy-fallback --get AURELIA_NAS_HOST)
AURELIA_NAS_USER ?= $(shell sh "$(ENV_NAS_HELPER)" --file "$(ENV_NAS_FILE)" --legacy-fallback --get AURELIA_NAS_USER)
else
-include $(HOME)/.aurelia/nas-tunnel.env
endif

.PHONY: help build test race vet lint sec cover check bridge sync-pi-sdk check-pi-sdk install tui tui-all install-tui install-desktop-rune desktop-clean install-path install-macos-nas-tunnel uninstall-macos-nas-tunnel deploy rollback-nas swap-linux sign validate validate-full validate-tests

help:
	@echo "Common targets:"
	@echo "  make build            Compile the binary to $(BINARY)"
	@echo "  make test             Run go test ./... -short"
	@echo "  make race             Run race tests for async hot paths"
	@echo "  make cover            Run go test with coverage profile"
	@echo "  make vet              Run go vet ./..."
	@echo "  make lint             Run golangci-lint"
	@echo "  make sec              Run gosec and govulncheck"
	@echo "  make check            Run lint, security, tests, and vet"
	@echo "  make validate         Run the CI-selected checks locally (mirrors ci.yml)"
	@echo "  make validate-full    Run every CI check locally (gitleaks scan stays remote)"
	@echo "  make validate-tests   Run the local-validate selector/runner unit tests"
	@echo "  make bridge           Rebuild the TS bridge bundle"
	@echo "  make sync-pi-sdk      Move the pinned PI SDK to the installed PI CLI version"
	@echo "  make check-pi-sdk     Report PI SDK pin vs PI CLI drift (exit 1 if stale)"
	@echo "  make tui              Compile the TUI binary to $(TUI_BINARY)"
	@echo "  make tui-all          Cross-compile TUI for linux/darwin amd64+arm64"
	@echo "  make install-desktop-rune  Build+install the Rune desktop app (~/Applications)"
	@echo "  make desktop-clean         Remove the Rune desktop build artifacts"
	@echo ""
	@echo "Deploy target (NAS only):"
	@echo "  make deploy              Build Linux binary, deploy to NAS over SSH, restart aurelia.service"
	@echo "  make install-macos-nas-tunnel   Keep the Mac desktop client connected to the NAS"

# --- Build ---

build:
	mkdir -p "$(BIN_DIR)"
	go build -o "$(BINARY)" $(PKG)

# Atomic build: write to .new then rename so a running daemon never sees a
# half-written file. On macOS the running process keeps its mmap of the old
# inode, so this is safe even with the service active.
#
# On macOS, the binary is ad-hoc signed (or self-signed if the Aurelia Dev
# certificate exists) so that TCC permissions survive rebuilds. Without a
# stable code identity, each new binary triggers macOS permission prompts.
install:
	mkdir -p "$(BIN_DIR)"
	go build -o "$(TMP_BINARY)" $(PKG)
	mv "$(TMP_BINARY)" "$(BINARY)"
	$(MAKE) sign
	$(MAKE) install-path

# --- TUI Build ---

tui:
	mkdir -p "$(BIN_DIR)"
	go build -o "$(TUI_BINARY)" $(TUI_PKG)

TUI_DIST := dist/aurelia-tui

tui-all:
	mkdir -p dist
	GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o $(TUI_DIST)-linux-amd64 $(TUI_PKG)
	GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o $(TUI_DIST)-linux-arm64 $(TUI_PKG)
	GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o $(TUI_DIST)-darwin-amd64 $(TUI_PKG)
	GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o $(TUI_DIST)-darwin-arm64 $(TUI_PKG)

# Atomic build: same .new → mv pattern as install to avoid half-written files.
install-tui: install-path
	mkdir -p "$(BIN_DIR)"
	go build -o "$(TUI_TMP)" $(TUI_PKG)
	mv "$(TUI_TMP)" "$(TUI_BINARY)"

# --- Desktop (Rune) ---

# Build release + install ~/Applications/Aurelia.app (ad-hoc signed, live by default).
install-desktop-rune:
	@chmod +x desktop-rune/scripts/install-app.sh
	@./desktop-rune/scripts/install-app.sh

# Remove the Rune desktop build artifacts. The next build is a full rebuild.
desktop-clean:
	cd desktop-rune && cargo clean --profile dev --manifest-path Cargo.toml

# macOS: keep an SSH streamlocal tunnel to the NAS daemon alive via launchd.
install-macos-nas-tunnel:
	@chmod +x scripts/install-macos-nas-tunnel.sh scripts/macos/aurelia-nas-tunnel.sh
	@./scripts/install-macos-nas-tunnel.sh

uninstall-macos-nas-tunnel:
	@chmod +x scripts/install-macos-nas-tunnel.sh
	@./scripts/install-macos-nas-tunnel.sh --uninstall

install-path:
	@chmod +x scripts/install-path.sh
	@./scripts/install-path.sh

test:
	go test ./... -short -count=1

race:
	go test -race ./internal/pipeline ./internal/telegram ./internal/bridge

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

vet:
	go vet ./...

lint:
	@command -v golangci-lint >/dev/null 2>&1 || { echo "golangci-lint not found. Install: brew install golangci-lint" >&2; exit 1; }
	golangci-lint run --timeout=3m ./...

sec:
	@command -v gosec >/dev/null 2>&1 || { echo "gosec not found. Install: go install github.com/securego/gosec/v2/cmd/gosec@latest" >&2; exit 1; }
	gosec -include=G401,G402,G404,G501,G502,G503,G504,G505,G506,G507,G601,G602 ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

check: lint sec test race vet
	@echo "✅ All checks passed"

# --- Local CI validation (mirrors .github/workflows/ci.yml; see scripts/local-validate/) ---
# `validate` runs only the jobs the CI selector (.github/scripts/ci_scope.py)
# picks for the current change set (branch vs merge-base main, staged,
# unstaged, untracked); `validate-full` runs every CI job. The gitleaks secret
# scan stays remote (gitleaks.yml) and is never run here. Pinned tool binaries
# install into tmp/local-validate/bin (git-ignored); no global installs.
# python3 -B keeps the runner from writing __pycache__ under scripts/, which
# ci_scope.py treats as own-ci (any scripts/ change forces a full selection).

validate:
	@python3 -B scripts/local-validate/local_checks.py

validate-full:
	@python3 -B scripts/local-validate/local_checks.py --full

validate-tests:
	@cd scripts/local-validate && python3 -B -m unittest discover -p '*_test.py' -v

bridge:
	cd bridge && npm run build
	# internal/bridge/bundle.ts is the standalone fallback artifact: the GENERATED
	# bundle (esbuild output), not the TypeScript source. EnsureBridge materializes
	# it straight to bundle.js; re-running esbuild on it would duplicate the
	# createRequire banner. Both internal copies stay byte-identical to
	# bridge/bundle.js (CI and local-validate cmp them).
	cp bridge/bundle.js internal/bridge/bundle.ts
	cp bridge/bundle.js internal/bridge/bundle.js

# --- PI SDK ---

# Move both PI SDK pins (bridge/package.json + internal/bridge/pi_sdk.go) to
# the installed PI CLI version, then reinstall, typecheck, test and rebuild.
# Never commits: review the diff and validate live before promoting.
sync-pi-sdk:
	./scripts/sync-pi-sdk.sh

# Drift report only. Safe for cron/pre-deploy checks: no writes, no npm.
check-pi-sdk:
	./scripts/sync-pi-sdk.sh --check

# --- Deploy (NAS only) ---
# The daemon runs only on the NAS as the systemd user unit aurelia.service.
# `make deploy` cross-compiles the Linux daemon, uploads it over SSH with an
# atomic .new -> mv swap and restarts the user unit. Host/user come from the
# desktop tunnel config; override with `NASH=... NAS_USER=... make deploy`.
NASH ?= $(or $(AURELIA_NAS_HOST),aurelia-nas)
NAS_USER ?= $(or $(AURELIA_NAS_USER),aurelia)

deploy:
	@chmod +x scripts/deploy-nas.sh
	mkdir -p "$(LINUX_BINARY_DIR)"
	GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$(LINUX_BINARY)" $(PKG)
	@./scripts/deploy-nas.sh "$(LINUX_BINARY)" "$(NASH)" "$(NAS_USER)"

# rollback-nas — manual binary rollback on the NAS. Never run by make deploy.
# ROLLBACK_DIR must be the absolute backup dir <nas-home>/backups/aurelia-deploy/<deploy-id>.
rollback-nas:
	@test -n "$(ROLLBACK_DIR)" || { echo "usage: make rollback-nas ROLLBACK_DIR=/home/<nas-user>/backups/aurelia-deploy/<deploy-id>" >&2; exit 2; }
	@chmod +x scripts/rollback-nas.sh
	@./scripts/rollback-nas.sh "$(ROLLBACK_DIR)" "$(NASH)" "$(NAS_USER)"

# swap-linux — builds the NAS atomic-swap utility (design D13). No target installs it on the NAS.
swap-linux:
	mkdir -p "$(LINUX_BINARY_DIR)"
	GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$(LINUX_BINARY_DIR)/aurelia-swap-linux-amd64" ./cmd/aurelia-swap

CERT_NAME := Aurelia Dev
KEYCHAIN_PATH := $(HOME)/Library/Keychains/aurelia-codesign.keychain-db

# sign — codesign the binary so macOS TCC permissions persist across rebuilds.
# Uses a self-signed "Aurelia Dev" certificate if available, otherwise
# falls back to ad-hoc signing (better than unsigned, but still prompts
# on rebuild since ad-hoc identity changes with content).
# Run scripts/setup-codesign.sh once to create the persistent certificate.
sign:
	@if security find-identity -p codesigning "$(KEYCHAIN_PATH)" 2>/dev/null | grep -q "$(CERT_NAME)"; then \
		pass=$$(cat "$(KEYCHAIN_PASS_FILE)" 2>/dev/null || echo ""); \
		security unlock-keychain -p "$$pass" "$(KEYCHAIN_PATH)" 2>/dev/null || true; \
		echo "signing with self-signed certificate: $(CERT_NAME)"; \
		codesign --force --sign "$(CERT_NAME)" -i com.aurelia.agent --options runtime "$(BINARY)"; \
	elif command -v codesign >/dev/null 2>&1; then \
		echo "signing with ad-hoc (run scripts/setup-codesign.sh for persistent cert)"; \
		codesign --force --sign - -i com.aurelia.agent --options runtime "$(BINARY)"; \
	fi

# Local daemon management targets were removed: there is no local daemon to
# start, stop or inspect. Restart the NAS daemon with:
#   ssh <nas-host> 'systemctl --user restart aurelia.service'
