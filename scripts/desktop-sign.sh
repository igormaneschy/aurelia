#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BUNDLE="${ROOT_DIR}/desktop/target/release/bundle/macos/Aurelia.app"
CHECK=0
if [[ "${1:-}" == "--check" ]]; then
  CHECK=1
  shift || true
fi
if [[ $# -gt 0 ]]; then
  BUNDLE="$1"
fi

identity="${AURELIA_SIGN_IDENTITY:-}"
if [[ -z "$identity" ]]; then
  identity="$(security find-identity -v -p codesigning 2>/dev/null | grep 'Developer ID Application' | head -1 | sed -E 's/.*"(.*)"/\1/' || true)"
fi

if [[ -n "$identity" ]]; then
  mode="developer-id"
else
  mode="ad-hoc"
  identity="-"
fi

if [[ "$CHECK" == "1" ]]; then
  echo "desktop-sign: $mode (${identity})"
  exit 0
fi

if [[ ! -d "$BUNDLE" ]]; then
  echo "desktop-sign: bundle não encontrado em $BUNDLE" >&2
  exit 1
fi

codesign --force --deep --options runtime --timestamp --sign "$identity" "$BUNDLE"
codesign --verify --deep --strict "$BUNDLE"
echo "desktop-sign: assinado com $mode ($BUNDLE)"
