# Tech Stack

**Analyzed:** 2026-05-24

## Core

- Language: Go 1.27
- Module: `github.com/igormaneschy/aurelia`
- Package manager: Go modules
- Build: `go build -trimpath -ldflags "-s -w" -o ./build/aurelia ./cmd/aurelia`
- Hot reload: Air (`.air.toml` configured)

## Backend

- API Style: Telegram Bot API via `gopkg.in/telebot.v3` v3.3.8
- LLM Bridge: TypeScript process using `@earendil-works/pi-coding-agent` (NDJSON IPC)
- Database: SQLite via `modernc.org/sqlite` v1.46.1 (pure Go, WAL mode)
- Cron: `github.com/robfig/cron/v3` v3.0.1 (expression parsing)
- Markdown: `github.com/yuin/goldmark` v1.7.8 (Telegram HTML rendering)
- UUID: `github.com/google/uuid` v1.6.0
- Terminal UI: `golang.org/x/term` v0.41.0 (onboarding CLI)
- YAML: `gopkg.in/yaml.v3` v3.0.1 (agent frontmatter parsing)

## Bridge (TypeScript)

- Runtime: Node.js `>=22.19.0` with `tsx` or `--experimental-strip-types`
- SDK: `@earendil-works/pi-ai` and `@earendil-works/pi-coding-agent` v0.86.0 (`ModelRuntime`, Node >=22.19.0)
  - Pin bumped from the installed PI CLI with `make sync-pi-sdk`; drift report with `make check-pi-sdk`
- TypeScript: ^5.7.0
- Target: Node 22, ESNext modules

## Testing

- Unit/Integration: Standard `testing` package (no testify assertions)
- Mocking: Hand-written fakes (e.g., `fakeCronStore`)
- E2E: `e2e/` directory with bridge integration tests
- CI: GitHub Actions on `ubuntu-latest` and `macos-latest` (Go 1.27.0 for lint, Go 1.27.5 for other Go jobs; Rust 1.100.1 for `desktop-rune`); workflows `ci.yml` and `gitleaks.yml`

## External Services

- LLM: Anthropic, Kimi, OpenRouter, Zai, Alibaba (multi-provider)
- Telegram: Bot API (long polling)
- STT: Groq Whisper API (`whisper-large-v3`)
- PI resources: auth, models, skills, extensions, and sessions under `~/.pi/agent`

## Development Tools

- Linting: golangci-lint v2.13.2 (single `lint` gate in `.github/workflows/ci.yml`, Go 1.27.0; no local config)
- Security: gitleaks (single always-on `scan` in `.github/workflows/gitleaks.yml`), gosec v2.30.0 and govulncheck v1.11.0 (single `security` gate in `.github/workflows/ci.yml`)
- CI: GitHub Actions (`ubuntu-latest`; `macos-latest` for `desktop-rune`), four explicit TUI jobs (`tui-linux-amd64`, `tui-linux-arm64`, `tui-darwin-amd64`, `tui-darwin-arm64`) built with `.github/scripts/build_tui.sh`, uploads only on release/tag/manual
- Formatting: `gofmt` (implicit standard)
