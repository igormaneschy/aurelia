# Tasks

## 1. Cancelamento atômico (AUR-110)

- [x] 1.1 Tornar `requestCancel` decision+flag atômicos sob uma única hold de `run.mu` — Files: `internal/localrun/run.go` (edit) — Done: `cancelRequested` é escrito somente dentro do lock; `terminal` e `cancel` lidos na mesma seção crítica; `cancel()` invocado fora do lock quando capturado não-nil — Verify: `go build ./... && go vet ./internal/localrun/` — Reqs: Requirement "Cancel requests are never lost"; design D1
- [x] 1.2 Testes determinísticos de cancelamento através da fronteira de registro — Files: `internal/localrun/manager_test.go` (edit) ou `internal/localrun/run_test.go` (create) — Done: cobrem (a) `requestCancel` antes de `setCancel` ⇒ cancel aplicado no registro, (b) depois ⇒ imediato, (c) run terminal ⇒ no-op sem invocar cancel — Verify: `go test ./internal/localrun/ -run 'Cancel' -v` — Reqs: cenários "Cancel before/after cancel function registration" e "Cancel on terminal run has no effect"
- [x] 1.3 Teste de stress concorrente `requestCancel` × `setCancel` sob `-race` — Files: `internal/localrun/manager_test.go` (edit) — Done: goroutines martelam ambas as operações com sincronização por channel; asserção de nenhum cancel perdido e nenhuma corrida reportada — Verify: `go test ./internal/localrun/ -race -count=5` — Reqs: cenário "Concurrent requests preserve the invariant under the race detector"

## 2. Bookkeeping antes do sinal terminal (AUR-111)

- [x] 2.1 Reordenar `finalize`: `m.complete(run)` antes de `run.finish(...)` — Files: `internal/localrun/manager.go` (edit) — Done: quando `done` fecha, o run já saiu de `active` e está em `recent` (ou descartado se `closed`); os `run.append` de `run_state`/`stream_end` permanecem antes de ambos — Verify: `go build ./... && go test ./internal/localrun/ -run 'TestManager' -v` verde, incluindo `TestManagerRetention` — Reqs: Requirement "Terminal visibility follows session bookkeeping"; design D2
- [x] 2.2 Regressão: start na mesma sessão imediatamente após terminal não devolve `ErrBusy` — Files: `internal/localrun/manager_test.go` (edit) — Done: run controlado atinge terminal via `waitRun`; `Start` imediato no mesmo chat é aceito; `List` mostra o run terminal exatamente uma vez com `CompletedAt` — Verify: `go test ./internal/localrun/ -run 'Terminal|Busy|Retention' -v` — Reqs: cenários "New run on the same session right after terminal" e "Terminal run appears in listing exactly once"

## 3. Shutdown vs contabilização de workers (AUR-111)

- [x] 3.1 Mover `wg.Add(1)` para dentro da seção trancada de `Start` — Files: `internal/localrun/manager.go` (edit) — Done: o `Add` ocorre sob a mesma hold de `m.mu` que checa `closed` e insere em `active`; nenhum I/O adicionado à seção — Verify: `go build ./... && go vet ./internal/localrun/` — Reqs: Requirement "Shutdown awaits every started worker"; design D3
- [x] 3.2 Teste de stress: nenhuma atividade de worker após `Close` retornar — Files: `internal/localrun/manager_test.go` (edit) — Done: `Start` concorrente com `Close` sob `-race`; após o retorno de `Close`, nenhum `Execute` executa (espera limitada com sinalização por channel; `Start` posterior devolve `ErrClosed`) — Verify: `go test ./internal/localrun/ -race -count=5` — Reqs: cenários "No worker activity after shutdown returns" e "Starts after shutdown are rejected"

## 4. Validação do pacote

- [x] 4.1 Suíte completa do pacote sob race detector e repetição — Files: — — Done: 20 execuções consecutivas sem falha — Verify: `go test ./internal/localrun/ -race -count=20` — Reqs: todos os requirements
- [x] 4.2 Build e vet do projeto inteiro — Files: — — Done: exit 0 sem warnings novos — Verify: `go build ./... && go vet ./...` — Reqs: impacto da proposal

## Workflow follow-up

- Bump de versão + entrada em `CHANGELOG.md` apenas com aprovação de Igor (TBD; aguardar OK) — política do repo para mudanças em `main`.
- No apply, confirmar se `make deploy` se aplica (localrun é consumido pelo app TUI/daemon conforme `cmd/aurelia`) e validar ao vivo antes da promoção a `stable/*`.
