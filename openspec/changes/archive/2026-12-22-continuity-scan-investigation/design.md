# Design

## Context

Ver proposal.md — Why. Estado verificado no código e docs (base `f299113`):

- Flags de resultado do scan: `internal/memorycontext/continuity.go` define `continuityScanOutcomeConfirmed/None/Unknown` (linhas 21–23) e o struct de métricas com `Truncated bool`, `Outcome string`, `Errors int` (linhas 45–47). Atribuições verificadas: `unknown` inicial (linha 96), `none` quando não há evidência (linha 101), `Errors = 1` em caminhos de erro de leitura/janela (linhas 106, 115, 125), `Truncated = window.truncated` (linha 113) e os desfechos finais `none`/`unknown`/`confirmed` (linhas 119–130).
- Sítio de emissão: `internal/telegram/continuity_notice.go:68` — `slog.Info("continuity pre-turn scan", "duration_ms", ..., "bytes_read", ..., "entries_read", ..., "truncated", ..., "outcome", ..., "errors", ...)`, somente quando há escopo de vínculo (`continuityNoticeScope` ok).
- Consulta canônica: `scripts/scan_window.py` — `ALLOWED_OUTCOMES = ("confirmed", "none", "unknown")`, `MIN_SAMPLES = 100`, percentis nearest-rank (`nearest_rank_percentile`, linha 279) calculados somente com `count >= MIN_SAMPLES` (linhas 306–314); `sample_status` = `"ok"` ou `"amostra insuficiente"`.
- Regra de decisão em `docs/OBSERVABILITY.md` (seção "Janela, agregação e regra de decisão"): janela 24–48 h UTC half-open, mínimo 100 registros de scan, agregados permitidos (p50/p95 nearest-rank, totais de bytes/entradas, contagem de `truncated`, contagem de `outcome`, total de `errors`) e otimização somente com custo mensurável; caso contrário `sem evidência para otimizar`.
- Requirement principal vigente (sync pós-AUR-108): `openspec/specs/ai-memory-context/spec.md` — "Pre-turn continuity scan is measured before optimization" e "Continuity scan remains bounded and read-only".
- Evidência da auditoria 22/12/2026 (janela `[2026-12-20T12:00Z, 2026-12-22T12:00Z)`, atravessa releases): `N=27`; `unknown=17`, `confirmed=10`, `none=0`; `truncated=17`; `errors=17`; `bytes_read=6818329`; `entries_read=1391`; sem correlação por evento verificada.

## Goals / Non-Goals

**Goals:**
- Semântica de cada flag traçada até o código que a produz, registrada como investigação somente leitura.
- Metodologia de correlação segura fixada: somente agregados, sem logs crus nem identificadores, janela válida e regra `N >= 100` para percentis.
- Registro datado da investigação em `docs/OBSERVABILITY.md`, preservando o histórico.

**Non-Goals:**
- Otimização, cache, redução de leitura, coleta nova ou qualquer mudança de código de produção.
- Consulta nova ao NAS (planejamento e apply seguem sem consulta sem autorização específica).
- Inferência de regressão entre janelas que atravessam releases.
- Alterar a instrumentação existente, `scripts/scan_window.py` ou os limites de 64 entradas/1 MiB.

## Decisions

- **D1 — a verificação de semântica é inspeção de código registrada, não mudança de código** (dono: `internal/memorycontext/continuity.go`). Cada valor de `outcome`, o gatilho de `truncated` e o incremento de `errors` são mapeados linha a linha; divergências entre docs e código são registradas como achado da investigação. Alternativa rejeitada: alterar o código para "clarificar" flags — fora do escopo de investigação e mudaria comportamento de produção.
- **D2 — correlação somente agregada** (dono: metodologia de consulta). Saídas limitadas a contagens, totais e percentis quando `N >= 100`; proibido exportar linhas de log cruas, identificadores de chat/sessão ou caminhos no registro. O caminho existente (`scripts/scan_window.py` sobre a saída de `journalctl --user -u aurelia.service -o cat`) já descarta ruído sem expor conteúdo. Alternativa rejeitada: análise linha a linha de logs no registro — viola a fronteira de privacidade e não é necessária para a decisão.
- **D3 — janela válida: UTC half-open com `N >= 100` para percentis** (dono: regra de `docs/OBSERVABILITY.md` + `MIN_SAMPLES` do `scan_window.py`). Abaixo de 100: declarar `amostra insuficiente`, `p50`/`p95` = `null`, sem decisão de otimização. Janelas que atravessam releases não são comparadas para inferir regressão (a janela 22/12 atravessa a release v0.70.9). Alternativa rejeitada: comparar percentis entre janelas de versões diferentes — misturaria populações sem controle.
- **D4 — resultado da investigação registrado em `docs/OBSERVABILITY.md` como seção datada** (dono: doc operacional que já guarda a evidência AUR-005/AUR-108). Seções históricas permanecem sem alteração (convenção do próprio doc). Alternativa rejeitada: criar novo doc — fragmentaria a evidência de observabilidade que já tem um registro canônico.
- **Fronteira:** nenhuma escrita em `internal/`, `desktop-rune/`, `bridge/`, `scripts/` ou specs principais; o diff do apply limita-se a `docs/OBSERVABILITY.md` (mais os artefatos de planejamento desta change).

## Risks / Trade-offs

- [Amostra atual insuficiente pode levar a conclusões apressadas] → a regra `N >= 100` e a declaração de amostra insuficiente são o controle; a investigação registra o que o código diz e não inventa tendência.
- [`errors=17` e `truncated=17` podem indicar problema real ou apenas volume] → são achados a investigar (semântica confirmada no código + correlação agregada segura); nada é "corrigido" nesta change — se a evidência futura justificar, nova proposal.
- [Sem consulta ao NAS, a investigação depende de dados já coletados] → suficiente para semântica de flags e metodologia; amostra maior fica para janela futura válida com autorização.

## Open Questions

(Nenhuma — a investigação é resolvível com o código atual e dados já coletados.)
