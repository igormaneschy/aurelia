# Design

## Context

Ver proposal.md — Why. Estado atual verificado no código (base `f299113`):

- `Run` (`internal/localrun/run.go`) protege `cancel`, `cancelRequested` e `terminal` com `mu`. `setCancel` (run.go:80-88) lê `cancelRequested` sob lock e chama `cancel()` fora dele se pedido. `requestCancel` (run.go:96-109) lê `cancel` e `terminal` sob lock, mas escreve `r.cancelRequested = true` **depois do unlock** (run.go:108).
- `Manager.finalize` (manager.go:160-217) anexa os eventos terminal (`run_state`, `stream_end`) e chama `run.finish(...)` (fecha `done` via `doneOnce`, run.go:167-180) **antes** de `m.complete(run)` (manager.go:219-233, remove de `active`, adiciona a `recent`).
- `Manager.Start` (manager.go:88-112) checagem `closed`/`active` e registro sob `m.mu`, unlock, e só então `m.wg.Add(1)` + `go`. `Manager.Close` (manager.go:396-422) define `closed` sob lock, cancela os runs ativos e espera `m.wg.Wait()` com prazo via `ctx`.
- Chamadores: `cmd/aurelia/app.go:321` (`NewManager` com `RunLog`), `cmd/aurelia/tui_handler.go:313` (`Start`). `Manager.Cancel` (manager.go:269-278) devolve `bool` e delega a `run.requestCancel()`.
- Testes existentes: `waitRun` (manager_test.go:48-55), `TestManagerPerSession`, `TestManagerCancelScoped` (manager_test.go:81-105), `TestManagerRetention` (manager_test.go:238-262), padrão `startControlled` para `Execute` bloqueado.

## Goals / Non-Goals

**Goals:**
- Eliminar as três lacunas de sincronização sem alterar protocolo IPC, API pública, `runlog` ou semântica de retenção.
- Cada invariante novo coberto por teste determinístico e/ou stress sob `-race`.

**Non-Goals:**
- Redesenhar a máquina de estados de `Run`/`Manager`, o buffer de eventos ou a retenção.
- Alterar a semântica de `Manager.Cancel` (retorno `bool`) ou o contrato de `Output`.
- Dívida legada não relacionada no pacote.

## Decisions

- **D1 — `requestCancel` decide e escreve atomicamente numa única seção crítica de `run.mu`** (dono: `Run`). Ler `terminal` e `cancel` e escrever `cancelRequested` na mesma seção; invocar `cancel()` fora do lock apenas quando capturado não-nil. Alternativa rejeitada: `atomic.Bool` para a flag — não dá snapshot coerente da tripla (`terminal`, `cancel`, `cancelRequested`) e reproduz o interleaving de perda de cancelamento (leitura de `cancel=nil` antes do registro + escrita da flag após a leitura de `requested=false` em `setCancel`).
- **D2 — `finalize` chama `m.complete(run)` antes de `run.finish(...)`** (dono: `Manager.finalize`). Os `run.append` dos eventos terminal permanecem antes de ambos. `complete` não toca `run.mu` e `finish` não toca `m.mu`; nenhuma nova ordem de lock é introduzida (as duas chamadas permanecem sequenciais). Invariante: quando `done` fecha, o run já saiu de `active` e está em `recent` (ou foi descartado se `closed`). Alternativa rejeitada: segurar `m.mu` através de `finish` — alarga a seção crítica e cria ordem potencial `m.mu → run.mu` com outros caminhos.
- **D3 — `wg.Add(1)` dentro da seção trancada de `Start`** (dono: `Manager.Start)), antes da inserção em `active`. Invariante: ou `Close` observa o run em `active` (cancela e espera), ou `Start` vê `closed` e devolve `ErrClosed` — não há terceiro estado (worker registrado após o `Wait` de `Close` ter retornado). Alternativa rejeitada: mutex dedicado de start — duplica a propriedade de estado que `m.mu` já detém.
- **Fronteira de teste:** apenas o pacote `internal/localrun`. Testes determinísticos usam `Execute` controlado (padrão `startControlled`) e `waitRun`; stress sob `-race` com esperas limitadas e sincronização por channel/Once — `time.Sleep` nunca é a única sincronização.

## Risks / Trade-offs

- [D2 altera a ordem temporal entre o fechamento de `done` e a bookkeeping] → o contrato observável pretendido (terminal ⇒ bookkeeping feita) é exatamente o invariante novo; os testes de listagem e de start pós-terminal o fixam. Janela inversa (run não-terminal visível em `recent` entre `complete` e `finish`) já existia em `active` antes da mudança e não é regressão.
- [D3 alonga levemente a seção crítica de `Start`] → sem I/O na seção; `newRun` é alocação pura.
- [Stress tests não reproduzem todos os interleavings] → as correções estruturais (D1-D3) são a garantia; os testes são defesa de regressão, não prova de ausência de corrida.
- [Flakes de CI podem persistir se a causa real for outra] → validar com `go test ./internal/localrun/ -race -count=20` antes de merge, no mesmo padrão de evidência das 20 repetições locais já observadas.

## Open Questions

(Nenhuma — todas as decisões são resolvíveis com o código atual; nada muda specs, abordagem ou quebra de tarefas.)
