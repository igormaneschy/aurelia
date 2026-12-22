# Tasks

## 1. Semântica das flags no código (AUR-114)

- [ ] 1.1 Mapear `outcome`, `truncated` e `errors` linha a linha em `internal/memorycontext/continuity.go` — Files: — (somente leitura) — Done: tabela de semântica registrada (constantes linhas 21–23; métricas linhas 45–47; atribuições linhas 96–130): quando cada desfecho é produzido, quando `Errors` incrementa e quando `Truncated` reflete `window.truncated`; divergências com `docs/OBSERVABILITY.md` registradas como achado da investigação — Verify: inspeção somente leitura; `git diff --stat` sem entrada em `internal/` — Reqs: Requirement ADDED "Scan evidence flags are verified before informing decisions"; design D1
- [ ] 1.2 Confirmar o sítio de emissão e os campos — Files: — (somente leitura) — Done: `internal/telegram/continuity_notice.go:68` emite exatamente `duration_ms`, `bytes_read`, `entries_read`, `truncated`, `outcome`, `errors`, somente com escopo de vínculo; nenhum campo extra — Verify: inspeção somente leitura — Reqs: design D1
- [ ] 1.3 Confirmar que `scripts/scan_window.py` interpreta os mesmos campos — Files: — (somente leitura) — Done: `ALLOWED_OUTCOMES`, `MIN_SAMPLES = 100` e percentis nearest-rank condicionados a `count >= MIN_SAMPLES` conferem com a semântica do código; ruído malformado é descartado sem expor conteúdo — Verify: inspeção do script — Reqs: Requirement ADDED "Scan evidence flags are verified before informing decisions"; design D2/D3

## 2. Correlação segura agregada (AUR-114)

- [ ] 2.1 Fixar a metodologia de correlação em `docs/OBSERVABILITY.md` — Files: `docs/OBSERVABILITY.md` (edit) — Done: seção datada descreve: somente agregados numéricos e de estado; proibido log cru, IDs de sessão/chat, caminhos e conteúdo; janela UTC half-open; `p50`/`p95` somente com `N >= 100`, senão `amostra insuficiente` — Verify: diff restrito a docs; leitura do registro sem logs crus ou IDs — Reqs: Requirements ADDED e MODIFIED; design D2/D3
- [ ] 2.2 Registrar a janela 22/12/2026 com os agregados já coletados — Files: `docs/OBSERVABILITY.md` (edit) — Done: janela `[2026-12-20T12:00Z, 2026-12-22T12:00Z)`, `N=27`, `unknown=17`, `confirmed=10`, `none=0`, `truncated=17`, `errors=17`, `bytes_read=6818329`, `entries_read=1391`, `p50`/`p95` = `null` (amostra insuficiente), sem correlação por evento; nota de que a janela atravessa releases (sem inferência de regressão); seções históricas preservadas — Verify: diff só adiciona seção datada; seções anteriores idênticas — Reqs: Requirement MODIFIED (cenário "Insufficient sample for percentiles"); design D3/D4
- [ ] 2.3 Registrar a conclusão da investigação — Files: `docs/OBSERVABILITY.md` (edit) — Done: status explícito `sem evidência para otimizar` (`N < 100`) e pendência de janela futura válida; nenhuma mudança de comportamento, cache ou coleta proposta — Verify: leitura do registro — Reqs: cenário "No relevant cost evidence" (requirement vigente)

## 3. Validação

- [ ] 3.1 Diff do apply restrito à documentação — Files: — — Done: `git status`/`git diff` mostram apenas `docs/OBSERVABILITY.md` (e artefatos desta change); nenhum diff em `internal/`, `desktop-rune/`, `bridge/`, `scripts/`, specs principais ou IPC — Verify: `git diff --stat` — Reqs: Non-Goals
- [ ] 3.2 Validação OpenSpec — Files: — — Done: `openspec validate continuity-scan-investigation --strict` verde — Verify: comando com exit 0 — Reqs: todos

## Workflow follow-up

- Consulta ao NAS (se necessária no apply) somente com autorização específica e somente leitura; sem consulta nova nesta lane de planejamento.
- Bump de versão + entrada em `CHANGELOG.md` apenas com aprovação de Igor (TBD; aguardar OK) — política do repo para mudanças em `main`.
