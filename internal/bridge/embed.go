package bridge

import _ "embed"

// EmbeddedBundleJS contains the pre-built bridge bundle for the legacy
// embedded path: callers may pass it to EnsureBridge, which writes it
// directly as bundle.js. When empty, EnsureBridge falls back to
// EmbeddedBridgeTS.
var EmbeddedBundleJS []byte

// EmbeddedBridgeTS is the standalone bridge fallback: the GENERATED bundle —
// `make bridge` copies bridge/bundle.js into internal/bridge/bundle.ts — not
// the TypeScript source. It is a single esbuild artifact containing every
// bridge module (index.ts plus the query-*.ts decomposition) with the PI SDK
// external and the createRequire banner baked in. EnsureBridge materializes
// it as bundle.js instead of re-running esbuild, which would duplicate the
// banner. TestEmbeddedBridgeSourceMatchesEditableSource enforces the sync
// against bridge/bundle.js; TestEmbeddedBridgeFallbackContainsQueryModules
// proves the decomposition modules are inside.
//
//go:embed bundle.ts
var EmbeddedBridgeTS []byte
