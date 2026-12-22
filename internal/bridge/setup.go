package bridge

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// piSDKVersionPlaceholder marks where piSDKVersion is substituted into the
// bridge package template. A distinct token (rather than a fmt verb) keeps the
// template safe to edit: esbuild flags and banner snippets may contain `%`.
const piSDKVersionPlaceholder = "__PI_SDK_VERSION__"

// bridgePackageJSONTemplate is the package.json written into the bridge target
// dir, with piSDKVersionPlaceholder standing in for the PI SDK version.
//
// The build script must keep `--external:@earendil-works/*`: the PI SDK's
// extension loader computes import aliases relative to its own
// import.meta.url (see getAliases in the SDK). When the SDK is BUNDLED into
// bundle.js, that URL is the bundle file, so aliases resolve to a non-existent
// index.js and every extension (pi-mcp-adapter → `mcp`, pi-web-access →
// web_search) fails to load with "Cannot find module". Externalizing keeps
// the SDK in node_modules, so the loader runs from
// node_modules/@earendil-works/pi-coding-agent/dist/core/extensions/ and its
// aliases resolve correctly. Without this, the model never sees any
// extension-registered tool (`mcp`, the ai-memory wiki tools, `mcpScript`).
const bridgePackageJSONTemplate = `{
  "name": "aurelia-bridge",
  "version": "1.0.0",
  "private": true,
  "type": "module",
  "scripts": {
    "build": "esbuild index.ts --bundle --platform=node --target=node22 --supported:template-literal=false --external:@earendil-works/* --outfile=bundle.js --format=esm --banner:js=\"import { createRequire as __piCreateRequire } from 'module';const require = __piCreateRequire(import.meta.url);\""
  },
  "engines": {
    "node": ">=22.19.0"
  },
  "overrides": {
    "protobufjs": "7.6.5",
    "esbuild": "0.28.1"
  },
  "dependencies": {
    "@earendil-works/pi-ai": "__PI_SDK_VERSION__",
    "@earendil-works/pi-coding-agent": "__PI_SDK_VERSION__",
    "esbuild": "0.28.1"
  }
}
`

// bridgePackageJSON is the installed manifest: the template with the pinned PI
// SDK version substituted. It is a package-level value so the version is
// resolved once, and so computeSourceHash tracks version bumps together with
// source and build-script changes.
var bridgePackageJSON = strings.ReplaceAll(bridgePackageJSONTemplate, piSDKVersionPlaceholder, piSDKVersion)

// EnsureBridge checks if the bridge is set up at targetDir. If not,
// creates it with package.json, runs npm install, and writes bundle.js:
// from the bundleJS argument when provided (legacy embedded path),
// otherwise from the embedded generated bundle (EmbeddedBridgeTS — a copy
// of bridge/bundle.js produced by `make bridge`). The fallback never
// re-runs esbuild: the artifact already carries the createRequire banner
// and external PI SDK imports, so re-bundling would duplicate the banner.
// npm install still runs so the externalized PI SDK resolves from
// node_modules at runtime. Returns the directory path.
func EnsureBridge(targetDir string, bundleJS []byte) (string, error) {
	bundlePath := filepath.Join(targetDir, "bundle.js")
	nodeModules := filepath.Join(targetDir, "node_modules")

	nodeModulesMissing := false
	if _, err := os.Stat(nodeModules); os.IsNotExist(err) {
		nodeModulesMissing = true
	}
	needsNpmInstall := nodeModulesMissing
	driftDetected := false

	// Version drift: a pinned PI SDK bump must reach the daemon's installed
	// tree, not just the repo manifest. Without this check a tree installed at
	// an older pin keeps running that older SDK — exactly how the daemon ended
	// up on 0.82.1 while the repo pinned 0.84.4. The hash check below also
	// catches this (the template embeds the version), but only for trees whose
	// hash was written by an older template; this catches any divergence.
	if !nodeModulesMissing {
		for _, d := range sdkVersionDrift(targetDir) {
			installed := d.Installed
			if installed == "" {
				installed = "(absent)"
			}
			slog.Info("bridge: PI SDK version drift — reinstalling",
				"package", d.Package, "installed", installed, "pinned", piSDKVersion)
			driftDetected = true
		}
	}
	if driftDetected {
		needsNpmInstall = true
		// npm trusts node_modules/.package-lock.json (the "hidden lockfile") and
		// will report a tree as already correct without re-reading it. That
		// trust is exactly what drift disproves — a half-finished install
		// leaves the real files older than the lockfile says. Dropping it makes
		// npm re-verify the tree against package.json instead of the cache.
		hiddenLock := filepath.Join(nodeModules, ".package-lock.json")
		if err := os.Remove(hiddenLock); err != nil && !os.IsNotExist(err) {
			slog.Warn("bridge: could not drop hidden npm lockfile", "path", hiddenLock, "error", err)
		}
	}

	// Check if bundle.js exists and matches embedded (if provided).
	bundleExists := currentBundleOnDisk(bundlePath, bundleJS)

	// Ensure isolated PI agent directory exists and symlink auth.json
	// from PI CLI so credentials are always in sync. The isolated directory
	// prevents session/settings collisions between the daemon and interactive
	// PI usage, but auth.json must be shared — stale credentials cause silent
	// failures (the daemon uses a valid-looking old key while PI CLI uses a
	// different, working key).
	home, err := os.UserHomeDir()
	if err != nil {
		slog.Warn("cannot determine home directory for PI agent dir", "error", err)
	} else if home != "" {
		aureliaPiAgentDir := filepath.Join(home, ".aurelia", "pi-agent")
		if err := os.MkdirAll(aureliaPiAgentDir, 0700); err != nil {
			slog.Warn("failed to create isolated PI agent dir", "error", err)
		} else {
			piCliAuthPath := filepath.Join(home, ".pi", "agent", "auth.json")
			aureliaAuthPath := filepath.Join(aureliaPiAgentDir, "auth.json")
			if _, statErr := os.Stat(piCliAuthPath); statErr == nil {
				// Check if existing auth is already a valid symlink.
				linkTarget, linkErr := os.Readlink(aureliaAuthPath)
				if linkErr != nil || linkTarget != piCliAuthPath {
					// Remove stale regular file or broken symlink.
					if err := os.Remove(aureliaAuthPath); err != nil && !os.IsNotExist(err) {
						slog.Warn("failed to remove stale auth.json", "error", err)
					}
					if err := os.Symlink(piCliAuthPath, aureliaAuthPath); err != nil {
						slog.Warn("failed to symlink auth.json from PI CLI", "error", err)
					} else {
						slog.Info("Linked auth.json from PI CLI")
					}
				} else {
					// Symlink target path matches — verify target file actually exists.
					if _, err := os.Stat(piCliAuthPath); err != nil {
						slog.Error("bridge: auth symlink target does not exist", "target", piCliAuthPath, "error", err)
						_ = os.Remove(aureliaAuthPath)
						if linkErr := os.Symlink(piCliAuthPath, aureliaAuthPath); linkErr != nil {
							slog.Warn("failed to recreate auth symlink after broken target", "error", linkErr)
						} else {
							slog.Info("Recreated auth.json symlink after broken target")
						}
					}
				}
			} else {
				// PI CLI auth is absent — remove any stale isolated auth file
				// so the PI SDK does not consume stale credentials.
				if err := os.Remove(aureliaAuthPath); err != nil && !os.IsNotExist(err) {
					slog.Warn("failed to remove stale isolated auth.json (PI CLI auth absent)", "error", err)
				} else if err == nil {
					slog.Info("Removed stale isolated auth.json — PI CLI auth is absent")
				}
			}

			// Share PI CLI models.json so Telegram /model reflects the same
			// catalog as the interactive PI CLI. A stale isolated copy silently
			// hides newly added providers/models even when the bridge refreshes.
			piCliModelsPath := filepath.Join(home, ".pi", "agent", "models.json")
			aureliaModelsPath := filepath.Join(aureliaPiAgentDir, "models.json")
			if _, statErr := os.Stat(piCliModelsPath); statErr == nil {
				linkTarget, linkErr := os.Readlink(aureliaModelsPath)
				if linkErr != nil || linkTarget != piCliModelsPath {
					if err := os.Remove(aureliaModelsPath); err != nil && !os.IsNotExist(err) {
						slog.Warn("failed to remove stale models.json", "error", err)
					}
					if err := os.Symlink(piCliModelsPath, aureliaModelsPath); err != nil {
						slog.Warn("failed to symlink models.json from PI CLI", "error", err)
					} else {
						slog.Info("Linked models.json from PI CLI")
					}
				}
			} else {
				if err := os.Remove(aureliaModelsPath); err != nil && !os.IsNotExist(err) {
					slog.Warn("failed to remove stale isolated models.json (PI CLI models absent)", "error", err)
				} else if err == nil {
					slog.Info("Removed stale isolated models.json — PI CLI models are absent")
				}
			}

			// Share only the PI CLI extensions that Aurelia needs
			// (pi-mcp-adapter and pi-web-access) via individual
			// package symlinks. We intentionally exclude
			// pi-hermes-memory because its SQLite database can
			// cause startup hangs when locked by another process.
			aureliaNpmModules := filepath.Join(aureliaPiAgentDir, "npm", "node_modules")
			piCliNpmModules := filepath.Join(home, ".pi", "agent", "npm", "node_modules")
			for _, pkg := range []string{"pi-mcp-adapter", "pi-web-access"} {
				piPkg := filepath.Join(piCliNpmModules, pkg)
				aureliaPkg := filepath.Join(aureliaNpmModules, pkg)
				if _, statErr := os.Stat(piPkg); statErr == nil {
					if err := os.MkdirAll(aureliaNpmModules, 0700); err != nil {
						slog.Warn("failed to create npm/node_modules dir", "error", err)
						continue
					}
					// A real package installation carries its transitive
					// dependencies; replacing it with a package-only symlink
					// makes extension imports such as p-limit fail. Keep it.
					if info, localErr := os.Lstat(aureliaPkg); localErr == nil && info.IsDir() {
						slog.Info("Keeping local PI extension install", "package", pkg)
						continue
					}
					linkTarget, linkErr := os.Readlink(aureliaPkg)
					if linkErr != nil || linkTarget != piPkg {
						_ = os.Remove(aureliaPkg)
						if err := os.Symlink(piPkg, aureliaPkg); err != nil {
							slog.Warn("failed to symlink "+pkg+" from PI CLI", "error", err)
						} else {
							slog.Info("Linked " + pkg + " from PI CLI")
						}
					}
				}
			}

			// Share MCP configuration files so Aurelia can discover and
			// connect to the same MCP servers as PI CLI. The adapter needs
			// mcp.json (server list), mcp-cache.json (cached manifests),
			// and mcp-npx-cache.json (npx resolution cache).
			for _, name := range []string{"mcp.json", "mcp-cache.json", "mcp-npx-cache.json"} {
				piCliPath := filepath.Join(home, ".pi", "agent", name)
				aureliaLink := filepath.Join(aureliaPiAgentDir, name)
				if _, statErr := os.Stat(piCliPath); statErr == nil {
					linkTarget, linkErr := os.Readlink(aureliaLink)
					if linkErr != nil || linkTarget != piCliPath {
						_ = os.Remove(aureliaLink)
						if err := os.Symlink(piCliPath, aureliaLink); err != nil {
							slog.Warn("failed to symlink "+name+" from PI CLI", "error", err)
						} else {
							slog.Info("Linked " + name + " from PI CLI")
						}
					}
				}
			}

			// Share AGENTS.md so ai-memory routing rules (memory_query,
			// memory_write_page, etc.) are available to the model.
			piAgentsPath := filepath.Join(home, ".pi", "agent", "AGENTS.md")
			aureliaAgentsLink := filepath.Join(aureliaPiAgentDir, "AGENTS.md")
			if _, statErr := os.Stat(piAgentsPath); statErr == nil {
				linkTarget, linkErr := os.Readlink(aureliaAgentsLink)
				if linkErr != nil || linkTarget != piAgentsPath {
					_ = os.Remove(aureliaAgentsLink)
					if err := os.Symlink(piAgentsPath, aureliaAgentsLink); err != nil {
						slog.Warn("failed to symlink AGENTS.md from PI CLI", "error", err)
					} else {
						slog.Info("Linked AGENTS.md from PI CLI")
					}
				}
			}

			// Share settings.json so PI SDK uses same provider, model,
			// thinking level, compaction, and skill configuration.
			piSettingsPath := filepath.Join(home, ".pi", "agent", "settings.json")
			aureliaSettingsPath := filepath.Join(aureliaPiAgentDir, "settings.json")
			if _, statErr := os.Stat(piSettingsPath); statErr == nil {
				linkTarget, linkErr := os.Readlink(aureliaSettingsPath)
				if linkErr != nil || linkTarget != piSettingsPath {
					_ = os.Remove(aureliaSettingsPath)
					if err := os.Symlink(piSettingsPath, aureliaSettingsPath); err != nil {
						slog.Warn("failed to symlink settings.json from PI CLI", "error", err)
					} else {
						slog.Info("Linked settings.json from PI CLI")
					}
				}
			}

			// Share context/ directory so model has access to anti-rationalization
			// patterns and essential context files.
			piContextDir := filepath.Join(home, ".pi", "agent", "context")
			aureliaContextDir := filepath.Join(aureliaPiAgentDir, "context")
			if _, statErr := os.Stat(piContextDir); statErr == nil {
				linkTarget, linkErr := os.Readlink(aureliaContextDir)
				if linkErr != nil || linkTarget != piContextDir {
					_ = os.RemoveAll(aureliaContextDir)
					if err := os.Symlink(piContextDir, aureliaContextDir); err != nil {
						slog.Warn("failed to symlink context/ from PI CLI", "error", err)
					} else {
						slog.Info("Linked context/ from PI CLI")
					}
				}
			}

			// Share prompts/ directory so model has access to commit, review,
			// and test prompt templates.
			piPromptsDir := filepath.Join(home, ".pi", "agent", "prompts")
			aureliaPromptsDir := filepath.Join(aureliaPiAgentDir, "prompts")
			if _, statErr := os.Stat(piPromptsDir); statErr == nil {
				linkTarget, linkErr := os.Readlink(aureliaPromptsDir)
				if linkErr != nil || linkTarget != piPromptsDir {
					_ = os.RemoveAll(aureliaPromptsDir)
					if err := os.Symlink(piPromptsDir, aureliaPromptsDir); err != nil {
						slog.Warn("failed to symlink prompts/ from PI CLI", "error", err)
					} else {
						slog.Info("Linked prompts/ from PI CLI")
					}
				}
			}

			// Share skills/ directory so model has access to all available skills
			// (architect-planning, lessons-learned, self-review, etc.).
			piSkillsDir := filepath.Join(home, ".pi", "agent", "skills")
			aureliaSkillsDir := filepath.Join(aureliaPiAgentDir, "skills")
			if _, statErr := os.Stat(piSkillsDir); statErr == nil {
				linkTarget, linkErr := os.Readlink(aureliaSkillsDir)
				if linkErr != nil || linkTarget != piSkillsDir {
					_ = os.RemoveAll(aureliaSkillsDir)
					if err := os.Symlink(piSkillsDir, aureliaSkillsDir); err != nil {
						slog.Warn("failed to symlink skills/ from PI CLI", "error", err)
					} else {
						slog.Info("Linked skills/ from PI CLI")
					}
				}
			}

			// Share extensions/ so PI extensions register their tools and
			// lifecycle hooks inside the daemon too. Without this the daemon runs
			// a PI with no ai-memory integration: the wiki tools the protocol
			// files reference (memory_query, memory_write_page, …) are never
			// registered, adjacent guidance points at tools that do not exist,
			// and agent sessions are not captured for the project wiki. The
			// per-profile allowlist in internal/security gates which of those
			// tools a chat may actually call.
			//
			// Policy: the daemon loads every extension the interactive PI CLI
			// loads (same source, no drift). A regular directory installed here
			// on purpose (for example by `ai-memory install-hooks --agent pi
			// --apply` with PI_CODING_AGENT_DIR pointing at the daemon dir) is
			// left untouched.
			piExtensionsDir := filepath.Join(home, ".pi", "agent", "extensions")
			aureliaExtensionsDir := filepath.Join(aureliaPiAgentDir, "extensions")
			if _, statErr := os.Stat(piExtensionsDir); statErr == nil {
				existing, lstatErr := os.Lstat(aureliaExtensionsDir)
				switch {
				case os.IsNotExist(lstatErr):
					if err := os.Symlink(piExtensionsDir, aureliaExtensionsDir); err != nil {
						slog.Warn("failed to symlink extensions/ from PI CLI", "error", err)
					} else {
						slog.Info("Linked extensions/ from PI CLI")
					}
				case lstatErr != nil:
					slog.Warn("failed to inspect extensions/ in PI agent dir", "error", lstatErr)
				case existing.Mode()&os.ModeSymlink == 0:
					slog.Info("extensions/ is a local directory; keeping daemon-specific extensions", "path", aureliaExtensionsDir)
				default:
					linkTarget, linkErr := os.Readlink(aureliaExtensionsDir)
					if linkErr != nil || linkTarget != piExtensionsDir {
						_ = os.Remove(aureliaExtensionsDir)
						if err := os.Symlink(piExtensionsDir, aureliaExtensionsDir); err != nil {
							slog.Warn("failed to symlink extensions/ from PI CLI", "error", err)
						} else {
							slog.Info("Linked extensions/ from PI CLI")
						}
					}
				}
			}
		}
	}

	// Detect stale bundle: if bundle exists but the embedded generated bundle
	// (or the package template) changed, force a rewrite. This handles the case
	// where EmbeddedBundleJS is empty (no pre-built JS to compare) but the
	// embedded artifact was updated by a new daemon build.
	if bundleExists && len(bundleJS) == 0 && len(EmbeddedBridgeTS) > 0 {
		if !isSourceHashCurrent(targetDir) {
			slog.Info("Bridge bundle is stale (embedded generated bundle changed), rewriting...")
			bundleExists = false
		}
	}

	if bundleExists && !needsNpmInstall {
		return targetDir, nil
	}

	if needsNpmInstall {
		if nodeModulesMissing {
			slog.Info("Setting up Bridge for first time...")
		} else {
			slog.Info("Updating Bridge PI SDK dependencies...", "version", piSDKVersion)
		}
	} else if !bundleExists {
		slog.Info("Building Bridge bundle...")
	}

	if err := os.MkdirAll(targetDir, 0700); err != nil {
		return "", fmt.Errorf("create bridge dir: %w", err)
	}

	buildingFromSource := !bundleExists && len(bundleJS) == 0
	if buildingFromSource {
		// Fail before the network when the fallback artifact is missing, instead
		// of discovering it after a successful npm install.
		if len(EmbeddedBridgeTS) == 0 {
			return "", fmt.Errorf("bridge source is not embedded")
		}
		needsNpmInstall = true
	}

	// Write package.json and npm install first (needed for both the embedded
	// bundle path and the generated-bundle fallback: the bundle externalizes
	// the PI SDK, so node_modules must exist at runtime).
	if needsNpmInstall {
		pkgPath := filepath.Join(targetDir, "package.json")
		if err := os.WriteFile(pkgPath, []byte(bridgePackageJSON), 0600); err != nil {
			return "", fmt.Errorf("write package.json: %w", err)
		}

		slog.Info("Installing PI SDK bridge dependencies (npm install)...")
		installCtx, installCancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer installCancel()
		cmd := exec.CommandContext(installCtx, "npm", "install", "--production", "--no-optional")
		// SysProcAttr.Setpgid is Unix-only (Linux/macOS). This project targets
		// Unix daemons exclusively; Windows support would require a different
		// strategy for process group cleanup.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Dir = targetDir
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		// Kill the entire process group on context cancellation so npm's children
		// (e.g. esbuild) are also terminated rather than becoming orphans.
		// cmd.Process may be nil if the context is canceled before the process starts.
		cmd.Cancel = func() error {
			if cmd.Process != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			return nil
		}
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("npm install failed: %w", err)
		}
	}

	// Write or build bundle.js
	if !bundleExists {
		if len(bundleJS) > 0 {
			// Embedded bundle provided — write it directly.
			tmpPath := bundlePath + ".tmp"
			if err := os.WriteFile(tmpPath, bundleJS, 0600); err != nil {
				_ = os.Remove(tmpPath)
				return "", fmt.Errorf("write bundle.js.tmp: %w", err)
			}
			if err := os.Rename(tmpPath, bundlePath); err != nil {
				_ = os.Remove(tmpPath)
				return "", fmt.Errorf("rename bundle.js.tmp → bundle.js: %w", err)
			}
			if err := writeSourceHash(targetDir); err != nil {
				slog.Warn("failed to write bridge source hash", "error", err)
			}
		} else if buildingFromSource {
			// Generated-bundle fallback: EmbeddedBridgeTS is `make bridge`'s copy
			// of bridge/bundle.js — a complete esbuild artifact with every bridge
			// module, the PI SDK external and the createRequire banner baked in.
			// Write it straight to bundle.js; re-running esbuild on it would
			// duplicate the banner. External deps were installed above.
			slog.Info("Writing embedded generated bundle fallback...")
			if err := writeBridgeSource(targetDir); err != nil {
				return "", err
			}
			if err := writeSourceHash(targetDir); err != nil {
				slog.Warn("failed to write bridge source hash", "error", err)
			}
		}
	}

	slog.Info("Bridge setup complete.")
	return targetDir, nil
}

// currentBundleOnDisk reports whether bundlePath already holds a usable
// bundle.js: it must exist and be non-empty, and when an embedded bundleJS
// was provided it must also match byte-for-byte. A non-empty bundle without
// an embedded comparison is accepted as-is; staleness of the embedded
// generated fallback is handled separately by the source-hash check.
func currentBundleOnDisk(bundlePath string, bundleJS []byte) bool {
	info, err := os.Stat(bundlePath)
	if err != nil || info.Size() == 0 {
		return false
	}
	if len(bundleJS) == 0 || info.Size() != int64(len(bundleJS)) {
		return true
	}
	existing, readErr := os.ReadFile(bundlePath)
	return readErr == nil && string(existing) == string(bundleJS)
}

// writeBridgeSource materializes the embedded bridge fallback: the generated
// bundle (EmbeddedBridgeTS is `make bridge`'s copy of bridge/bundle.js, not
// TypeScript source). It is written atomically as bundle.js — temp file plus
// rename — so a reader never observes a half-written bundle. The artifact
// already contains every bridge module with the PI SDK external and the
// createRequire banner baked in, so no esbuild run follows.
func writeBridgeSource(targetDir string) error {
	if len(EmbeddedBridgeTS) == 0 {
		return fmt.Errorf("bridge source is not embedded")
	}
	bundlePath := filepath.Join(targetDir, "bundle.js")
	tmpPath := bundlePath + ".tmp"
	if err := os.WriteFile(tmpPath, EmbeddedBridgeTS, 0600); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write bundle.js.tmp: %w", err)
	}
	if err := os.Rename(tmpPath, bundlePath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename bundle.js.tmp → bundle.js: %w", err)
	}
	return nil
}

// sourceHashPath returns the path to the bridge source hash file.
func sourceHashPath(targetDir string) string {
	return filepath.Join(targetDir, ".source-hash")
}

// computeSourceHash returns the SHA-256 hash of the embedded generated
// bundle. The bridge package.json is included so a build-script change
// (e.g. --external flags or a PI SDK pin bump) also forces a bundle
// rewrite — otherwise an existing target keeps its stale bundle because the
// embedded artifact is unchanged.
func computeSourceHash() string {
	h := sha256.New()
	_, _ = h.Write(EmbeddedBridgeTS)
	_, _ = h.Write([]byte(bridgePackageJSON))
	return fmt.Sprintf("%x", h.Sum(nil))
}

// isSourceHashCurrent returns true if the stored hash matches the current source hash.
func isSourceHashCurrent(targetDir string) bool {
	data, err := os.ReadFile(sourceHashPath(targetDir))
	if err != nil {
		return false
	}
	return string(data) == computeSourceHash()
}

// writeSourceHash atomically writes the current source hash to the target
// directory (temp file plus rename), so a crash mid-write can never leave a
// truncated hash that reads as current.
func writeSourceHash(targetDir string) error {
	if err := os.MkdirAll(targetDir, 0700); err != nil {
		return err
	}
	finalPath := sourceHashPath(targetDir)
	tmpPath := finalPath + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(computeSourceHash()), 0600); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
