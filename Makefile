# Aurelia — build & NAS deploy targets.
# The only daemon runtime is the NAS systemd user unit; see docs/NAS_OPERATIONS.md.
# No local daemon is installed or managed from this Makefile.

BINARY        := $(HOME)/.aurelia/bin/aurelia
TMP_BINARY    := $(BINARY).new
PKG           := ./cmd/aurelia

TUI_BINARY    := $(HOME)/.aurelia/bin/aurelia-tui
TUI_PKG       := ./cmd/aurelia-tui
TUI_TMP       := $(TUI_BINARY).new

.PHONY: help build test race vet lint sec cover check bridge sync-pi-sdk check-pi-sdk install tui tui-all install-tui desktop-dev desktop-build desktop-sign desktop-notarize desktop-build-debug desktop-check desktop-clean install-desktop install-path install-macos-nas-tunnel uninstall-macos-nas-tunnel deploy sign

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
	@echo "  make bridge           Rebuild the TS bridge bundle"
	@echo "  make sync-pi-sdk      Move the pinned PI SDK to the installed PI CLI version"
	@echo "  make check-pi-sdk     Report PI SDK pin vs PI CLI drift (exit 1 if stale)"
	@echo "  make tui              Compile the TUI binary to $(TUI_BINARY)"
	@echo "  make tui-all          Cross-compile TUI for linux/darwin amd64+arm64"
	@echo "  make desktop-dev      Run the Tauri desktop client in dev mode"
	@echo "  make desktop-build    Build the macOS desktop app bundle"
	@echo "  make desktop-check    Type-check the desktop client (svelte-check)"
	@echo "  make desktop-clean    Remove the desktop build artifacts (~9GB)"
	@echo ""
	@echo "Deploy target (NAS only):"
	@echo "  make deploy              Build Linux binary, deploy to NAS over SSH, restart aurelia.service"
	@echo "  make install-macos-nas-tunnel   Keep the Mac desktop client connected to the NAS"

# --- Build ---

build:
	mkdir -p $(dir $(BINARY))
	go build -o $(BINARY) $(PKG)

# Atomic build: write to .new then rename so a running daemon never sees a
# half-written file. On macOS the running process keeps its mmap of the old
# inode, so this is safe even with the service active.
#
# On macOS, the binary is ad-hoc signed (or self-signed if the Aurelia Dev
# certificate exists) so that TCC permissions survive rebuilds. Without a
# stable code identity, each new binary triggers macOS permission prompts.
install:
	mkdir -p $(dir $(BINARY))
	go build -o $(TMP_BINARY) $(PKG)
	mv $(TMP_BINARY) $(BINARY)
	$(MAKE) sign
	$(MAKE) install-path

# --- TUI Build ---

tui:
	mkdir -p $(dir $(TUI_BINARY))
	go build -o $(TUI_BINARY) $(TUI_PKG)

TUI_DIST := dist/aurelia-tui

tui-all:
	mkdir -p dist
	GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o $(TUI_DIST)-linux-amd64 $(TUI_PKG)
	GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o $(TUI_DIST)-linux-arm64 $(TUI_PKG)
	GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o $(TUI_DIST)-darwin-amd64 $(TUI_PKG)
	GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o $(TUI_DIST)-darwin-arm64 $(TUI_PKG)

# Atomic build: same .new → mv pattern as install to avoid half-written files.
install-tui: install-path
	mkdir -p $(dir $(TUI_BINARY))
	go build -o $(TUI_TMP) $(TUI_PKG)
	mv $(TUI_TMP) $(TUI_BINARY)

# --- Desktop (Tauri) ---

desktop-dev:
	cd desktop && npm run tauri dev

desktop-build:
	cd desktop && npm run tauri build

desktop-sign:
	@chmod +x scripts/desktop-sign.sh
	@./scripts/desktop-sign.sh

# Notarization requires an Apple Developer ID certificate plus
# APPLE_TEAM_ID, APPLE_ID and APPLE_APP_PASSWORD (app-specific password).
desktop-notarize:
	@if [ -z "$${APPLE_TEAM_ID:-}" ] || [ -z "$${APPLE_ID:-}" ] || [ -z "$${APPLE_APP_PASSWORD:-}" ]; then \
		echo "notarização indisponível: defina APPLE_TEAM_ID, APPLE_ID e APPLE_APP_PASSWORD"; \
		exit 1; \
	fi
	@chmod +x scripts/desktop-sign.sh
	@./scripts/desktop-sign.sh
	@tmp=$$(mktemp -d); \
		ditto -c -k --keepParent desktop/target/release/bundle/macos/Aurelia.app "$$tmp/Aurelia.zip"; \
		xcrun notarytool submit "$$tmp/Aurelia.zip" --apple-id "$$APPLE_ID" --team-id "$$APPLE_TEAM_ID" --password "$$APPLE_APP_PASSWORD" --wait; \
		status=$$?; \
		rm -rf "$$tmp"; \
		if [ $$status -ne 0 ]; then echo "notarização falhou"; exit $$status; fi
	@xcrun stapler staple desktop/target/release/bundle/macos/Aurelia.app
	@xcrun stapler validate desktop/target/release/bundle/macos/Aurelia.app

# Standalone debug build (assets embedded, no .app bundle): fast enough for
# the daily loop and usable as a standalone app.
desktop-build-debug:
	cd desktop && npm run tauri build -- --debug --no-bundle

desktop-check:
	cd desktop && npm run check

# Remove the desktop build artifacts (the dev profile alone reaches ~9GB with
# debug symbols). The next build is a full rebuild.
desktop-clean:
	cd desktop && cargo clean --profile dev --manifest-path Cargo.toml

# Install the desktop client: the terminal shortcut
# (~/.aurelia/bin/aurelia-desktop) and, when a release bundle exists, the
# macOS app in ~/Applications (Dock, Launchpad, Cmd+Tab).
install-desktop:
	@mkdir -p "$(HOME)/.aurelia/bin"
	@if [ ! -x desktop/target/debug/aurelia-desktop ]; then \
		echo "Aurelia Desktop: a construir (primeira vez pode demorar ~1 min)..."; \
		$(MAKE) desktop-build-debug; \
	fi
	install -m 755 desktop/target/debug/aurelia-desktop "$(HOME)/.aurelia/bin/aurelia-desktop"
	@if [ -d desktop/target/release/bundle/macos/Aurelia.app ]; then \
		rm -rf "$(HOME)/Applications/Aurelia.app"; \
		cp -R desktop/target/release/bundle/macos/Aurelia.app "$(HOME)/Applications/"; \
		echo "Aurelia.app instalado em ~/Applications"; \
	else \
		echo "(bundle release ausente: corra 'make desktop-build' para ter o .app em ~/Applications)"; \
	fi
	@echo "Atalho pronto: aurelia-desktop"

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
	go test -race ./internal/pipeline ./internal/telegram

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

bridge:
	cd bridge && npm run build
	cp bridge/index.ts internal/bridge/bundle.ts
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
LINUX_BINARY := $(HOME)/.aurelia/bin/aurelia-linux-amd64
-include $(HOME)/.aurelia/nas-tunnel.env
NASH ?= $(or $(AURELIA_NAS_HOST),aurelia-nas)
NAS_USER ?= $(or $(AURELIA_NAS_USER),aurelia)

deploy:
	@chmod +x scripts/deploy-nas.sh
	GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o $(LINUX_BINARY) $(PKG)
	@./scripts/deploy-nas.sh "$(LINUX_BINARY)" "$(NASH)" "$(NAS_USER)"

CERT_NAME := Aurelia Dev
KEYCHAIN_PATH := $(HOME)/Library/Keychains/aurelia-codesign.keychain-db
KEYCHAIN_PASS_FILE := $(HOME)/.aurelia/codesign-pass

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
