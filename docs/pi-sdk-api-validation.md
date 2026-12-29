# PI SDK API Validation

**Date:** 2026-12-29
**PI SDK Version:** `@earendil-works/pi-ai` and `@earendil-works/pi-coding-agent` v1.12.0
**Validated by:** installed `dist/*.d.ts` + `tsc --noEmit`, `bridge/sdk-surface.test.ts`
(entry-points, offline `ModelRuntime.create()`, HTTP dispatcher), the bridge test
suite, and the Go boundary tests.

## Keeping the pin current

The pin lives in exactly two files that must agree, and one command moves both:

| File | Role |
|---|---|
| `bridge/package.json` | repo manifest — what npm typechecks, tests and bundles against |
| `internal/bridge/pi_sdk.go` (`piSDKVersion`) | runtime pin — what the daemon installs |

```bash
make sync-pi-sdk        # pin both to the installed PI CLI, then verify
make check-pi-sdk       # report drift only (exit 1 when stale, no writes)
```

`make sync-pi-sdk` reinstalls, typechecks, runs the bridge tests, rebuilds the
bundle and runs the Go bridge tests. It never commits and never touches
`CHANGELOG.md` or `internal/version` — the release bump stays a reviewed step.

Before promoting a bump that changes the package template, also exercise the
*daemon's* install path against the real registry (fresh install, drift repair,
stale-hash rebuild):

```bash
AURELIA_BRIDGE_INSTALL_PROBE=1 go test ./internal/bridge/ \
  -run TestEnsureBridgeInstallProbe -v -timeout 15m
```

Two independent guards keep the pin honest:

1. `TestPiSDKVersionMatchesSourceManifest` (Go) fails if the two declarations
   above disagree. This is the drift that put the daemon on 0.82.1 while the
   repo pinned 0.84.4.
2. `bridge/sdk-surface.test.ts` fails when a bump removes or moves an SDK
   entry point the bridge imports. `skipLibCheck` plus lazy imports would
   otherwise turn that into an import-time crash on the daemon.

The daemon converges on its own: `bridgePackageJSON` embeds `piSDKVersion`, so
a bump changes the template hash and `EnsureBridge` reinstalls `node_modules`
and rebuilds the bundle on the next start. `sdkVersionDrift` additionally
catches any tree whose installed version differs for another reason.

## Required runtime

- Node.js `>=22.19.0` is required by the published coding-agent package.
- The bridge package declares that engine and pins `protobufjs` to `7.6.6` through an npm override.
- The build remains ESM and preserves the `createRequire` banner for PI dependencies with dynamic `require()`.

## Model runtime boundary

`ModelRuntime` is the sole bridge source for credentials and model catalog state.

```typescript
const modelRuntime = await ModelRuntime.create({
  authPath: join(agentDir, "auth.json"),
  modelsPath: join(agentDir, "models.json"),
  modelsStorePath: join(agentDir, "models-store.json"),
  allowModelNetwork: false,
});
```

The installed v1.11.0 declarations confirm:

- `ModelRuntime.create()` is asynchronous;
- `getModel(providerId, modelId)` is the qualified lookup;
- `getModels()` is used only for exact-ID fallback;
- `getAvailable()` and `refresh()` are asynchronous;
- `createAgentSession()` accepts `modelRuntime`, not `authStorage` or `modelRegistry`;
- `ModelRuntime.dispose()` is additive and is not called by the bridge.

Catalog refresh is network-enabled only for an explicit `list-models` request with `refresh=true`. `models-store.json` is a local file in Aurelia's isolated PI-agent directory; `auth.json` and `models.json` remain daemon-managed symlinks to the PI CLI files.

## Session and event boundary

`SessionManager.open()` continues to own JSONL resume. The bridge preserves
`session_id`, `session_file`, message timestamps, selected model and thinking
level across sessions written by earlier SDK versions (the 0.79.2 fixture still
opens). NDJSON event names and fields remain a Go ↔ bridge protocol contract;
session files are forward-compatible, and the 1.5.0 → 1.11.0 changelogs list no
session format break.

Provider failures remain terminal `error` events, never a successful empty
`result`: the bridge checks `state.errorMessage`, the final assistant
`stopReason`/`errorMessage`, and zero-token/no-work states.

## Tool security boundary

`beforeToolCall` is still not a `createAgentSession` option. After session creation, the bridge wraps `session.agent.beforeToolCall`, evaluates Aurelia policy first, forwards allowed or rewritten calls to PI's original extension hook, and restores that original hook on cleanup. `session.on("tool_call")` is not a PI SDK API and must not be used.

## Upgrade notes: 1.9.1 → 1.11.0

1.10.0 and 1.11.0 carried no breaking changes that cross the bridge boundary.

1.10.0 (2026-12-11):

- the only Breaking Change is the `codemode` extension API: `reachesTools`
  returns no tools and extensions declare pending namespaces with
  `pi.registerPendingNamespace()` / `pi.getPendingNamespaces()`. The bridge
  registers no custom tools or extensions; it uses only the SDK entry points
  listed above and the HTTP dispatcher;
- GPT-6.3 Astra on `openai`/`openai-codex`, llama.cpp thinking levels from the
  chat template, faster long-transcript rendering, the system-prompt
  `before_agent_start` model-section fix, duplicate `AGENTS.md` / symlinked
  extension discovery, Qwen thinking-toggle fixes and cache-miss notices are
  PI CLI/TUI/pi-ai internal changes. The bridge installs no
  `before_agent_start` handler and consumes models through `ModelRuntime`.

1.11.0 (2026-12-21):

- `ModelRuntime.dispose()` is added for `AgentSessionRuntime` session
  replacement; the bridge does not use `AgentSessionRuntime` and creates its
  own `ModelRuntime` per session, so no call is required. The
  `ModelRuntime.create/getModel/getModels/getAvailable/refresh` surface the
  bridge uses is unchanged;
- `createAgentSession` options (including the `tools` allowlist and
  `modelRuntime`), `DefaultResourceLoader`, `getAgentDir`, `SessionManager`,
  `SettingsManager`, `beforeToolCall` types and
  `dist/core/http-dispatcher.js` are unchanged; `SettingsManager` only gains
  `getShowLinkUrls`/`setShowLinkUrls`, and extension types only gain
  `PendingNamespace`, `registerPendingNamespace`, `getPendingNamespaces`,
  `ToolDefinition.directCallError` and provider `getDefaultModelId`; the
  agent loop adds the optional `missingToolError` hook next to the unchanged
  `beforeToolCall`/`afterToolCall` signatures;
- decision/image models and overrides in `models.json` extend the schema
  additively (`type: "chat" | "image" | "classifier"`, `compat.thinkingConfig`,
  `compat.requiresToolCallId`); existing chat model entries remain valid and
  the bridge does not parse `models.json` itself;
- new models (Claude Opus 5.6/Sonnet 5.6, Gemini Helium default on Google AI
  Ultra), Radius defaults/billing, `@` path completion, Unicode path handling,
  file links, Markdown/transcript/editor rendering, Windows shell fixes,
  Gemini/Claude/provider request fixes and auth/catalog refresh fixes are
  PI CLI/TUI/pi-ai behavior changes. Session JSONL format is unchanged (the
  `schemas/` diff touches only `models.schema.json` and `settings.schema.json`;
  `session-manager.d.ts` only adds a private cache);
- `pi-ai` ships no CHANGELOG. Its only bridge import is the `ImageContent`
  type; its `dist/index.d.ts` only adds the `AnthropicMessagesSettings` type.
  Both packages keep `engines.node >=22.19.0`.

The bridge entry-point, model-runtime, session-resume and tool-hook surfaces
are unchanged, and `sdk-surface.test.ts` passed against the 1.11.0
declarations.

## Upgrade notes: 1.11.0 → 1.12.0

1.12.0's CHANGELOG lists user-facing text (Radius MCP install description, Google AI Ultra sign-in messages), a `bash` timeout fix and a `semver` bump to 7.8.6 (ReDoS fix). It lists no API change. Comparing the published packages (`npm pack` and the dist files, no code executed) shows three changes beyond the CHANGELOG:

- `@earendil-works/pi-coding-agent`: `dist/core/preferred-providers.d.ts` was removed. Its three exports (`PREFERRED_PROVIDER_IDS`, `isPreferredProvider`, `compareProviders`) now live in `@earendil-works/pi-ai` at `dist/providers/preferred.d.ts`. No reference to them was found in the bridge, the Go daemon or the installed extensions (`pi-mcp-adapter`, `pi-web-access`).
- `@earendil-works/pi-ai`: `dist/auth/types.d.ts` gained an optional field `verificationUriComplete?: string`, an additive change. `lazy-oauth.d.ts`, `lazy-bedrock-provider.d.ts` and the coding agent's `dist/core/client-identity.d.ts` changed only in comments; `utils/version.d.ts` carries the new version string. The provider catalog JSON under `dist/providers/data` changed; it was not compared entry by entry.
- `dist/core/tools/bash.js` (coding agent): the timeout now starts from when `spawn()` returns, so by reading the diff a timeout can fire earlier by the setup time that follows `spawn()`. The bridge and the Go code contain neither the old nor the new message text.

Unchanged in the dist files: `session-manager.js`, `agent-session.js`, `settings-manager.js` and `compaction/compaction.js`.

The bridge's imports still typecheck against 1.12.0 (`tsc --noEmit`, exit 0). The bridge imports only types from `pi-ai` (`ImageContent`, `TextContent`, `AssistantMessage`). The installed extensions import only type names from `pi-ai` and `pi-coding-agent`, and all of them are still declared in 1.12.0.

## Static validation: 1.12.0 (2026-12-29)

Both SDK pins and the bridge dev dependency `@earendil-works/pi-agent-core` are 1.12.0 in `bridge/package.json`; `piSDKVersion` in `internal/bridge/pi_sdk.go` is 1.12.0. The dev pin of `pi-agent-core` had stayed at 1.11.0 since commit `260ae66`; it was moved with npm in `d854045`. `scripts/sync-pi-sdk.sh` does not handle that pin, so it can drift again: a follow-up.

**Gate status.** The full validation (`make validate`, Node 26.14.0, verdict PASS) was run on the original branch `feature/pi-sdk-1.12.0` (`fb9a85f`), before the merge into `stable/0.73.4`. It has not been repeated on the release branch; it must be repeated on `stable/0.73.4` before release.

**protobufjs override: 7.6.5 → 7.6.6.** The override is set to 7.6.6 in `bridge/package.json` and in the daemon template (`internal/bridge/setup.go`), and the lockfile was regenerated with npm. `TestProtobufOverrideMatchesSourceManifest` fails if the two differ. The lockfile contains a single `protobufjs`, at 7.6.6.

| Advisory | protobufjs affected range | Patched in | 7.6.5 | 7.6.6 |
|---|---|---|---|---|
| GHSA-j3f2-48v5-ccww (DoS, infinite loop in `.proto` option parsing) | `>=7.5.0 <=7.6.4` (and `>=8.0.0 <=8.6.5`) | 7.6.5 | not affected | not affected |
| GHSA-vr58-973w-rrxh (unbounded recursion in `Any.fromObject`) | `<=7.6.5` (and `>=8.0.0 <=8.7.2`) | 7.6.6 | affected | not affected |
| GHSA-85hq-9rm8-3w8q (malformed input decoded across field and message boundaries) | `<=7.6.5` (and `>=8.0.0 <=8.7.2`) | 7.6.6 | affected | not affected |

The reason for the original 7.6.5 pin (GHSA-j3f2-48v5-ccww) still holds at 7.6.6. Ranges are from the GitHub advisory API. The 7.6.5 → 7.6.6 package diff touches `src/decoder.js`, `src/reader.js`, `src/wrappers.js` (bounds checks and a depth limit in `fromObject`), the `dist/` bundles and `package.json`'s version field; the dependency list and install scripts are unchanged. Reachability in our code is not verified.

**Upgrade convergence.** The daemon reaches `EnsureBridge` with `EmbeddedBundleJS` empty, so it takes the stale-hash branch. The variable has no `go:embed`, nothing in the repository assigns it, and `cmd/aurelia/app.go:366` passes it, so `EnsureBridge` receives nil. `computeSourceHash` covers the installed manifest, so a changed PI SDK version or protobufjs override makes the bundle stale. That runs `npm install` with the new manifest over the existing tree, hidden lockfile included.

`TestEnsureBridgeInstallProbe` (opt-in) checks this in place. Each upgrade stage starts from the state an install of the previous manifest leaves on disk (`node_modules`, `package-lock.json`, the hidden lockfile, `bundle.js`, `.source-hash`), deletes nothing, asserts the previous versions, and then runs `EnsureBridge`:

- From the v0.73.3 state (PI 1.11.0, protobufjs 7.6.5 override) to the current one: every PI SDK package and every protobufjs copy in the tree is at 1.12.0 and 7.6.6, nested copies included.
- Override only (PI 1.12.0 unchanged, protobufjs 7.6.5 to 7.6.6): converges through the same stale-hash rebuild. The production code was not changed.
- Fresh install, drift repair and rebuild after a lost source hash: unchanged from before.

The upgrade stages also assert that every `@earendil-works/*` copy in the tree is at the target version (nested copies included; the packages are lockstep in 1.11.0 and 1.12.0, so no exception is needed), that `bundle.js` no longer holds the previous placeholder, and that `.source-hash` changed. Result on the working tree this commit records: PASS, 23.07 s, with `HOME` isolated, load 9.7 at the end. An earlier run of the same stages at a load of about 130 took 149.87 s and also passed. The probe calls `EnsureBridge` directly; it does not run the daemon.

**Failed npm install on the daemon (follow-up, not changed in this release).** From the code, not run: `setupBridge` (`cmd/aurelia/app.go:366`) logs `bridge auto-setup failed` and continues, so the daemon still starts. `EnsureBridge` writes the new `package.json` before `npm install`, and returns `npm install failed` before it writes `bundle.js` or `.source-hash`. So after a failed upgrade the old `bundle.js` stays in `~/.aurelia/bridge`, the tree may be partly updated, and the stored hash is still the old one. The next start sees the stale hash and retries `npm install`. Nothing restores the previous daemon binary automatically: `make deploy` keeps a timestamped backup, and restoring it is manual. Whether npm rolls back a partial install, and whether the bridge runs against a half-updated tree, were not tested. The EnsureBridge side is covered by `TestEnsureBridge_OfflineInstallFailureKeepsHashStale` (`internal/bridge/setup_test.go:590`), which uses a failing fake npm: EnsureBridge returns an error, the source hash stays stale, the old `bundle.js` stays, and no `.tmp` residue is left. It does not cover the daemon process.

**Checks on `stable/0.73.4`, final tree** (this release branch with the test commit on top of `8316c46`; no production change in that commit). Exit codes:

| Check | Exit | Result |
|---|---|---|
| `npm ci` (bridge) | 0 | — |
| `npm ls protobufjs` | 0 | `protobufjs@7.6.6 overridden` under `@google/genai@3.6.1` |
| `npm run typecheck` | 0 | — |
| `npm test`, `env -i HOME PATH` | 0 | 899 tests, 899 pass, 0 fail, 0 skipped. Wall 35 s; 1-minute load 8.7 at start and 35 at end, because another process ran `npm test` in a parallel worktree. An earlier run on an idle host at load 6 also passed 899/899 (22 s). Two runs under a load of about 255 failed on timing bounds, not on protobuf. |
| `npm audit` (lockfile at 7.6.6) | 0 | 0 findings (before: 5 moderate) |
| `make bridge` | 0 | no change to the bundle files |
| `go build ./...` | 0 | — |
| `go vet ./...` | 0 | — |
| `go test ./internal/bridge/ -short -count=1` | 0 | ok, 75.2 s, load about 40 |
| `golangci-lint run ./internal/bridge/...` | 1 | only `internal/bridge/compaction.go:128:8` errcheck, which is pre-existing |
| `openspec validate --specs --strict` | 0 | 22 passed, 0 failed |
| `git diff --check` | 0 | — |
| Install probe, three scenarios (opt-in, `HOME` isolated) | 0 | PASS, 23.07 s, load 9.7 at the end; every `@earendil-works/*` copy and protobufjs checked |

**Dependency tree (recorded on `feature/pi-sdk-1.12.0`, `fb9a85f`; not re-run on this branch).** An isolated install from the daemon template and the bridge's `npm ls` resolve the same versions of `pi-agent-core`, `pi-ai`, `pi-telemetry` and `pi-coding-agent` (all 1.12.0). `pi-agent-core` is nested under `pi-coding-agent` in the daemon tree; the bridge tree deduplicates it.

**Model catalog** (recorded on `feature/pi-sdk-1.12.0`; not re-run on this branch) (`pi-ai` `dist/providers/data`, IDs only, read as JSON). 13 files changed; `deepseek.json` is unchanged. Removed IDs: amazon-bedrock (12), huggingface (2), opencode and opencode-go (`subq-savant-1.4-free`), openrouter (5), vercel-ai-gateway (2). Every catalog-backed constant in the repository is present in both versions. The default `kimi-k2-thinking` (`defaultLLMModel`, `config.go`) is absent from the `kimi-coding` catalog in both versions, so this bump did not cause it. Removed IDs appear in this repository only in test fixtures. `pi --list-models` parity was not run.

No live validation on the NAS was performed. `internal/version` and `CHANGELOG.md` were left untouched for the reviewed release step.

## Static validation: 1.11.0 (2026-12-22)

`scripts/sync-pi-sdk.sh --version 1.11.0` moved both pins from 1.9.1 to
1.11.0 (the npm registry's `latest` for both packages; the local PI CLI also
reported 1.11.0, and the daemon tree is absent on this Mac) and ran the full
gate:

| Check | Evidence |
|---|---|
| Dependency install | `bridge/node_modules` 1.9.1 → 1.11.0 (`pi-ai`, `pi-coding-agent`, `pi-agent-core`, `pi-codemode`, `pi-mcp`, `pi-schema`, `pi-telemetry`, `pi-tui`); lockfile also moves `minimatch` 11.0.9 → 11.0.13 and `@isaacs/nonrecursive-glob-match` 1.1.0 → 1.1.10 |
| Typecheck | `tsc --noEmit` clean against the 1.11.0 declarations (exit 0) |
| Bridge suite | 256/256 passed, 43 suites, 0 failed (`sdk-surface`, policy, session incl. 0.79.2 fixture, telemetry, query, cancellation) |
| Bundle | `make bridge` rebuilt 121 225 bytes (118.4kb); `bridge/bundle.js`, `internal/bridge/bundle.ts` and `internal/bridge/bundle.js` byte-identical (`83dd787b…`); unchanged from HEAD because the SDK stays external |
| Go boundary | `go build ./...`, `go vet ./...`, `go test ./... -short -count=1` clean; `go test ./internal/bridge/... -short` 112.2s |
| Daemon install probe | `AURELIA_BRIDGE_INSTALL_PROBE=1` → PASS (fresh install, drift repair, stale-hash rebuild) |

The package template did not change: `bridge/package.json` only moves the two
PI SDK pins, and the engines, overrides and build script are untouched.
`internal/version` and `CHANGELOG.md` were intentionally left untouched for
the reviewed release step.

## Live validation: 1.11.0 (2026-12-22)

`feature/pi-sdk-1.11.0` (`5898511`, built before the release bump as
`Aurelia v0.71.0`) was deployed to the NAS with `make deploy` before release
approval. The daemon reported `active` with `NRestarts=0` for 2m31s, the
deployed binary SHA-256 (`b3e1ecd4…`) matched the local build, and
`bridge/node_modules` resolved both `@earendil-works/pi-ai` and
`@earendil-works/pi-coding-agent` at `1.11.0`. `auth.json` and `models.json`
remained symlinks, the journal showed no new bridge errors, and read-only IPC
through the existing socket (`models` and `/status`) returned the model catalog
(40 models across 5 providers) and `Bridge: online` without starting a model
turn or session. The user approved the release after live validation.

## Upgrade notes: 1.8.0 → 1.9.1

1.9.0 and 1.9.1 carried no breaking changes that cross the bridge boundary:

- Radius memberships, Google AI Ultra sign-in, model labels/ranks, the codemode
  `api()` lookup and the system-prompt `model` section are PI CLI/TUI/codemode
  features — the bridge imports none of them;
- `pi.getAllTools()` now reports each tool's `outputSchema` (additive) — the
  bridge does not consume it;
- the 1.8.0 `getShellConfig()` / Windows changes do not apply to the Linux
  daemon, and this bump changes no package template fields (deps, engines or
  build script).

The bridge entry-point, model-runtime, session-resume and tool-hook surfaces
are unchanged, and `sdk-surface.test.ts` passed against the 1.9.1 declarations.

## Static validation: 1.9.1 (2026-12-11)

`scripts/sync-pi-sdk.sh --version 1.9.1` moved both pins from 1.8.0 to 1.9.1
(the npm registry's latest, not the local PI CLI) and ran the full gate:

| Check | Evidence |
|---|---|
| Dependency install | `bridge/node_modules` 1.8.0 → 1.9.1 (`pi-ai`, `pi-coding-agent`, `pi-agent-core`, `pi-codemode`, `pi-mcp`, `pi-schema`, `pi-telemetry`, `pi-tui`) |
| Typecheck | `tsc --noEmit` clean against the 1.9.1 declarations |
| Bridge suite | 211/211 passed (`sdk-surface`, policy, session, telemetry) |
| Bundle | rebuilt from source (102.9kb); no source diff because the SDK stays external |
| Go boundary | `go build ./...`, `go vet ./...`, `go test ./... -short -count=1` clean |
| Daemon install probe | `AURELIA_BRIDGE_INSTALL_PROBE=1` → PASS (fresh install, drift repair, stale-hash rebuild) |

## Upgrade notes: 1.5.0 → 1.6.1

1.5.2 carried no breaking changes. The four published for 1.5.1, 1.6.0 and
1.6.1 do not cross the bridge boundary:

- `GrepOperations.readFile` is no longer called for context lines (1.5.1) —
  the bridge overrides no grep operations;
- OpenAI-compatible models omit `"tools": []` when all tools are disabled
  (1.5.1) — wire behavior inside pi-ai, with no bridge option to set;
- extension `render()` returns `readonly string[]` and `Container` reuses the
  cached array (1.6.0) — the bridge ships no TUI extension component;
- `showCacheMissNotices` became `notices.*` and
  `SettingsManager.getShowCacheMissNotices()`/`setShowCacheMissNotices()` were
  removed (1.6.1) — the bridge does not read or write notice settings.

## Upgrade notes: 1.0.4 → 1.5.0

1.1.0, 1.3.0 and 1.4.0 carried no breaking changes. The three published for
1.2.0 and the one for 1.5.0 do not cross the bridge boundary:

- theme schema moved to `https://pi.dev/schemas/theme.schema.json` and is
  validated at startup — the bridge manages no themes;
- `before_agent_start` became a union on `messageType`, and a session now
  counts as busy while a run starts — the bridge installs no
  `before_agent_start` handler and serializes runs with its own guard;
- the experimental server/client/plugin stack and the `@earendil-works/chord`
  dependency were removed — the bridge imports neither;
- tool argument validation moved to `@earendil-works/pi-schema` (TypeBox
  features outside JSON Schema no longer apply) — the bridge defines no custom
  tools, and MCP tools provide plain JSON Schema;
- provider attribution headers moved to pi-ai's client identity (1.4.0) — the
  bridge installs no `before_provider_headers` handler;
- the native OS `sandbox/` extension example was removed (1.5.0) — unused.

The HTTP dispatcher path (`dist/core/http-dispatcher.js`,
`configureHttpDispatcher`) still resolves; `sdk-surface.test.ts` asserts it.

## Static validation: 1.8.0 (2026-12-09)

`scripts/sync-pi-sdk.sh --version 1.8.0` moved both pins from 1.6.1 to 1.8.0
(the npm registry's latest, not the local PI CLI) and ran the full gate:

| Check | Evidence |
|---|---|
| Dependency install | `bridge/node_modules` 1.6.1 → 1.8.0 (`pi-ai`, `pi-coding-agent`, `pi-agent-core`, `pi-codemode`, `pi-mcp`, `pi-schema`, `pi-telemetry`, `pi-tui`) |
| Typecheck | `tsc --noEmit` clean against the 1.8.0 declarations |
| Bridge suite | `npm test` passed |
| Bundle | `make bridge` rebuilt the embedded bundle; no source diff because the SDK stays external |
| Go boundary | `go test ./internal/bridge/... -short` passed (the priority timing assertion was made deterministic) |
| OpenSpec | `openspec validate pi-sdk-1-8-0 --strict` valid |

## Static validation: 1.6.1 (2026-11-27)

`make sync-pi-sdk` moved both pins from 1.5.0 to 1.6.1 and ran the full gate:

| Check | Evidence |
|---|---|
| Dependency install | `bridge/node_modules` 1.5.0 → 1.6.1 (`pi-ai`, `pi-coding-agent`, `pi-agent-core`, `pi-codemode`, `pi-mcp`, `pi-schema`, `pi-telemetry`, `pi-tui`) |
| Typecheck | `tsc --noEmit` clean against the 1.6.1 declarations |
| Bridge suite | 179/179 (`sdk-surface`, policy, session, telemetry) |
| Bundle | rebuilt from source (100 038 bytes); `bridge/bundle.js` and `internal/bridge/bundle.js` identical (`cedf9e38…`), unchanged because the SDK stays external |
| Go boundary | `go build ./...`, `go vet ./...`, `go test ./... -short -count=1` clean (27 packages) |
| Pin check | `make check-pi-sdk` → `pinned=1.6.1 pi-cli=1.6.1`, in sync |

## Static validation: 1.5.0 (2026-11-06)

`make sync-pi-sdk` moved both pins from 1.0.4 to 1.5.0 and ran the full gate:

| Check | Evidence |
|---|---|
| Dependency install | `bridge/node_modules` on 1.0.4 → 1.5.0 (`pi-ai`, `pi-coding-agent`, `pi-agent-core`, `pi-schema`) |
| Typecheck | `tsc --noEmit` clean against the 1.5.0 declarations |
| Bridge suite | 170/170 (`sdk-surface`, policy, session, telemetry) |
| Bundle | rebuilt from source (95.4kb); `bridge/bundle.js` and `internal/bridge/bundle.js` identical |
| Go boundary | `go build ./...`, `go vet ./...`, `go test ./... -short` clean |
| Daemon install probe | `AURELIA_BRIDGE_INSTALL_PROBE=1` → `PASS` (fresh install, drift repair, stale-hash rebuild) |

## Live validation: 1.6.1 (2026-11-27)

Daemon `v0.55.3` + `feature/pi-sdk-1.6.1`, deployed manually on the NAS
(binary SHA-256 `20d40bbd…`). On the first start `EnsureBridge` logged the drift
for both packages (`installed=1.5.0 pinned=1.6.1`), dropped the hidden lockfile,
reinstalled `node_modules` (7s), rebuilt the bundle from source and logged
`Bridge setup complete` with no import error. `pi-web-access` was updated to
0.48.0 in both PI agent dirs.

| Check | Evidence |
|---|---|
| Telegram turn | run `run-1795781687122752024`, provider `opencode-go`, model `glm-5.3`, completed with 13 turns |
| Session resume | resumed the existing JSONL session; lifecycle `cold_resume` then healthy, ai-memory working set loaded (`degraded=false`) |
| Tool calls | `mcp` (OutSystems MCP), `mcp__outsystems__*` and `bash` executed; `session tools` listed ai-memory plus the extension tools |
| Usage | 2 797 212 input / 102 755 output tokens, cost `$10.1312` |
| SDK on disk | `~/.aurelia/bridge/node_modules` = `pi-ai` 1.6.1 / `pi-coding-agent` 1.6.1; `package.json`, `bundle.js` and `index.ts` match the repo |
| Errors | no import failure, panic or bridge error; only the documented `bridge: result content diverges` telemetry warning (`authoritative=result`) |

## Live validation: 1.5.0 (2026-11-06)

Daemon `v0.50.0` + `feature/pi-sdk-1.5.0`, deployed by the post-commit hook.
On the first start `EnsureBridge` reinstalled the bridge tree (`added 5
packages, removed 3 packages, changed 7 packages`), rebuilt the bundle from
source (95.4kb) and logged `Bridge setup complete` with no import error.

| Check | Evidence |
|---|---|
| TUI/IPC pipeline | two turns in a fresh TUI session: `ok` in 4s and `4` in 1s |
| Session reuse | the second turn ran in the same session, no cold start or reinstall |
| Model catalog | `/model` returned `deepseek-v4.1-flash` (opencode-go) plus the available catalog |
| Tool call | `mcp` tool executed (progress `tool_name=mcp`); bash was correctly unavailable without `/cwd` |
| Cleanup | the probe session was created and deleted via IPC; no row remains in `tui_sessions.db` |
| Errors | no import failure, panic or bridge error during the run |

## Live validation: 0.86.0 (2026-09-20, historical)

Daemon `v0.47.0` + `feature/pi-sdk-0-86-sync`, deployed by the post-commit hook.
On the first start `EnsureBridge` logged the drift for both packages
(`installed=0.82.1 pinned=0.86.0`), dropped npm's hidden lockfile, reinstalled
and rebuilt the bundle from source in ~6s. The next restart changed nothing, so
the repair converges and is idempotent.

| Check | Evidence |
|---|---|
| Telegram query → reply | run `18829387`, `status=completed`, `entrypoint=telegram` |
| Session resume | run `a7e81ceb` resumed `01a0be7a-…jsonl`, `session_lifecycle state=healthy action=continue`, 64 365 input tokens (history restored) |
| Tool calls + security audit | `mcp` and `memory_status` executed; `[security] decision=allow` logged for both |
| Extensions/MCP + ai-memory | ai-memory answered 221 latest pages / 1717 versions / 422 sessions / 186 804 observations |
| Model catalog | bridge `list-models` = 247 models, `pi --list-models` = 247 (parity) |
| Telegram `/model` (network refresh) | `models-store.json` rewritten at 12:08:41 local (the moment of the command) — 645 models across 11 providers, per-provider `checkedAt`/`etag`, `muse-spark` present on `opencode-go`. Proves `ModelRuntime.refresh({allowNetwork: true, force: true})` completed under Node 26 with the HTTP dispatcher aligned |
| Errors | `aurelia debug errors` → none; no import failure, panic, "model not found in PI registry", `list-models` refresh error or empty-catalog warning after the deploy |
| Prefill telemetry | `provider wait … after 30s` then `provider first chunk after 40s` — no false stall/steer on the local model |
| Daemon SDK version | `~/.aurelia/bridge/node_modules/@earendil-works/pi-coding-agent/package.json` = `0.86.0` |

All checklist items were exercised on the deployed daemon. The catalog refresh
row is the strongest single signal: it requires the SDK import, auth resolution,
network fetch with compressed responses, the model store overlay, and the
extension/MCP surface to all work together.
