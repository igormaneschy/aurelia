#!/usr/bin/env bash
set -euo pipefail

: "${GOOS:?GOOS is required}"
: "${GOARCH:?GOARCH is required}"
export GOOS GOARCH
export CGO_ENABLED="${CGO_ENABLED:-0}"

case "${GOOS}/${GOARCH}" in
  linux/amd64|linux/arm64|darwin/amd64|darwin/arm64) ;;
  *)
    echo "unsupported TUI target: ${GOOS}/${GOARCH}" >&2
    exit 1
    ;;
esac

mkdir -p dist
output="dist/aurelia-tui-${GOOS}-${GOARCH}"
go build -trimpath -ldflags "-s -w" -o "${output}" ./cmd/aurelia-tui
echo "built ${output}"