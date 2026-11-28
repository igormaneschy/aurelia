# Project

## Vision

Aurelia OS is a personality, context, and product layer accessible via Telegram and the local Aurelia desktop app (`aurelia-desktop`). The legacy `aurelia-tui` client is disabled; its session namespace and data are preserved for the desktop. The goal is not to reimplement what PI or future SDK harnesses already do — it's to **wrap them with product context**, adding identity, Prompt Profiles, persistence, scheduling, multi-project support, and natural conversational interfaces on top. Agentic execution (planning, tools, multi-step work) belongs to the PI SDK — not Aurelia (v0.38.0).

One persistent Go daemon, many projects, many prompt profiles.

## Architectural Thesis

Aurelia is a product/operating layer over the PI SDK engine:

```text
Telegram / aurelia-desktop / CLI / Cron / future interfaces
        ↓
Aurelia Product Layer
- identity and persona
- Prompt Profile selection/injection (`/mode`, `/agents`, `@profile`)
- Telegram and desktop UX
- scheduling and cron delivery
- operational memory and continuity context
- user/project/topic scoping
- policy, audit, continuity and scheduling
- tool monitoring and loop defenses
        ↓
PI SDK
- reasoning and tool execution
- sessions and compaction
- model/provider abstraction
- agent runtime, skills and extensions
        ↓
Tools / filesystem / web / APIs / projects
```

The architectural rule is: **delegate engine capabilities to PI; keep product continuity in Aurelia**. Aurelia must not become a thin PI wrapper, but it also must not rebuild model routing, session compaction, context loading, tool execution or MCP-backed memory when PI already provides them.

The strategic differentiator is the persistent Telegram/desktop product layer: identity, UX, continuity, scheduling, guard-rails and operational context over PI. Transversal Wiki memory is delegated to PI via the existing `ai-memory` MCP instead of being reimplemented inside Aurelia.

## Goals

- **Natural interface** — Talk to an AI assistant via Telegram with text, photos, voice, documents, or locally via the Aurelia desktop app when working on the machine. No raw CLI required for daily use. The legacy TUI client is disabled; its namespace/data remain for the desktop.
- **Prompt Profile selection** — Package each request with the right personality/context profile; PI SDK executes; Aurelia delivers results to Telegram/desktop.
- **Local-first** — Single binary, SQLite, no cloud dependencies beyond LLM providers. Runs on your machine, owns your data.
- **Stay light** — Don't rebuild what the PI SDK already provides. Adapt to it; extend only the product layer.
- **Multi-provider** — Not locked to Anthropic. Support Kimi, OpenRouter, Zai, Alibaba, and whatever comes next.

## Constraints

- **Single user** — Personal assistant, not a multi-tenant platform
- **Primary Telegram UX + local desktop** — Telegram remains the main personal assistant surface; `aurelia-desktop` is the local surface for project work. The legacy `aurelia-tui` client is disabled, but its session namespace and data are preserved for the desktop. No web UI or external chat platforms yet.
- **Bridge dependency** — LLM reasoning requires Node.js runtime for the PI SDK bridge
- **Cross-platform** — CI and development target macOS, Windows, and Linux
- **No Docker** — Single binary deployment, no container orchestration

## Current State (2026-11-28 — v0.56.0)

### Core operational
- **Pipeline:** message → prompt assembly → bridge (PI SDK) → reply (Telegram/desktop). No planning mode, no `aurelia-plan`, no Aurelia-side orchestrator.
- Persona: IDENTITY + SOUL + USER; Prompt Profiles via `/mode`, `@profile`, `/agents` (Phase 2: user-private profiles, TUI parity — v0.39.0)
- Cron with human approval before execution (v0.56.0), multi-modal input (text/photo/voice/docs), session resume via PI `session_file`
- TUI Sprint J complete: IPC, multi-session, vision, attachments, tool activity (`v0.35.0+`)
- Tool monitoring, observability (`run_id`, run_events), security guard-rails, project binding

### Foundation closed (P0–P2)
- Delegate to PI SDK, User Isolation, Operational Observability, Context-Scoped Memory, Memory Boundary Realignment, Session/Profile Operability, Learning Nudge, TUI

### Removed (v0.38.0)
- `internal/orchestrator/`, `aurelia-plan` interception, pending plans, `/execute` — PI SDK owns agentic execution

### Prioridade atual (2026-11-28, v0.56.0) — remediação antes de Multi-SDK

A prioridade é continuar a remediação de `.specs/project/REVIEW_2026_11.md`.
`session-continuity-integrity` (AUR-001/002/003, v0.55.6),
`session-recovery-consistency` (AUR-004/007/008/009/010, v0.55.7) e
`cron-execution-approval` (AUR-028, v0.56.0) estão concluídas. A próxima
workstream é `runtime-cron-hardening` (first slice AUR-025/029/030/031/032);
depois context/observability, desktop parity e cross-surface fase 1. O track
Multi-SDK só é reavaliado depois destas workstreams.

**Multi-SDK — histórico/deferido.** Plano unificado:
`.specs/features/multi-sdk/`. A Phase A (`ProjectWorkState`) foi implementada em
Julho de 2026 e removida na consolidação de memória de 2026-11-08; **não é
trabalho pendente e não deve ser reimplementada**. Phases B–D ficam deferidas
até à reavaliação.

| Phase | Entrega | Status |
|---|---|---|
| A | Project Work State — continuidade Telegram↔TUI (`projectSlug`) | 🗄️ Histórica (implementada e removida) |
| B | `engine.Engine` + `PIAdapter` | Deferida |
| C | `HarnessRegistry` + `profile.Harness` routing | Deferida |
| D | Segundo harness (TBD) | Deferida |

**Já fechado no track:** project-scoped `cwd_overlay` (v0.37–v0.38.1); Prompt Profiles Phase 0–2.

**Paralelo (P2):** long-flow UX v2, efficiency audit.

Ver `.specs/project/ROADMAP.md` §13 e §8c; relatório em
`.specs/project/REVIEW_2026_11.md`.

## Roadmap

Ver `.specs/project/ROADMAP.md`. Resumo:

```
Foundation + TUI + cwd_overlay por slug  →  ✅
Remediação REVIEW_2026_11:
  integrity ✅ → recovery ✅ → cron runtime 🚧 próximo
Reavaliar Multi-SDK                        →  depois da remediação
Phase B–D (engine/harness/2º harness)      →  deferidas
```

Phase A (`ProjectWorkState`) é histórica: implementada em Julho de 2026 e
removida em 2026-11-08. Não reimplementar; ver `REVIEW_2026_11.md`.
