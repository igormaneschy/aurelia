# Proposal

## Why

AUR-108 (arquivada em 20/12/2026) entregou a instrumentação do scan pré-turno (`msg="continuity pre-turn scan"`, ativa desde `2026-12-19T17:44:43.988Z`), a consulta canônica `scripts/scan_window.py` e a regra de decisão em `docs/OBSERVABILITY.md` (janela UTC half-open, `sample_status="ok"` somente com `N >= 100`). A auditoria de 22/12/2026 coletou na janela `[2026-12-20T12:00Z, 2026-12-22T12:00Z)` — que atravessa releases — apenas `N=27` scans (`outcome`: `unknown=17`, `confirmed=10`, `none=0`; `truncated=17`; `errors=17`; `bytes_read=6818329`; `entries_read=1391`): amostra insuficiente para percentis e sem correlação por evento verificada. Antes de qualquer decisão futura de otimização é preciso confirmar no código o que cada flag realmente significa e fixar uma metodologia de correlação segura (somente agregados, sem logs crus nem identificadores).

## What Changes

- Verificar a semântica das flags agregadas no código-fonte (`outcome` confirmed/none/unknown, `truncated`, `errors` em `internal/memorycontext/continuity.go`; sítio de emissão `internal/telegram/continuity_notice.go`) e registrar o resultado da investigação — somente leitura.
- Fixar a metodologia de correlação segura: apenas agregados numéricos e de estado (sem logs crus, sem IDs de sessão/chat, sem caminhos, sem prompts), janela UTC half-open, `p50`/`p95` somente com `N >= 100` (`scripts/scan_window.py`, `docs/OBSERVABILITY.md`).
- Registrar a evidência da investigação em `docs/OBSERVABILITY.md` como seção datada, preservando as seções históricas; sem consulta nova ao NAS.
- **Sem** otimização, cache, coleta nova, mudança de código de produção ou nova consulta ao NAS; qualquer otimização futura exige nova proposal com evidência suficiente.

## Capabilities

### New Capabilities

(nenhuma)

### Modified Capabilities
- `ai-memory-context`: o requirement "Pre-turn continuity scan is measured before optimization" ganha a regra de percentis (`p50`/`p95` somente com no mínimo 100 registros de scan em janela UTC half-open, com declaração de amostra insuficiente abaixo disso e sem inferência de regressão entre janelas que atravessam releases); o capability ganha ainda o requirement ADDED "Scan evidence flags are verified before informing decisions", fixando a verificação da semântica das flags no código e a correlação segura somente agregada (sem logs crus nem identificadores).

## Impact

- Somente leitura de `internal/memorycontext/continuity.go`, `internal/telegram/continuity_notice.go`, `scripts/scan_window.py` e registro datado em `docs/OBSERVABILITY.md`; nenhum código de produção, protocolo, schema, configuração ou dado persistido é alterado.
- Verificação: `openspec validate continuity-scan-investigation --strict`; diff do apply restrito a documentação.
