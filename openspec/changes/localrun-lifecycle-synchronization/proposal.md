# Proposal

## Why

O ciclo de vida de runs locais (`localrun.Manager`) tem três lacunas de sincronização estruturais: (1) `Run.requestCancel` escreve `cancelRequested` fora do lock enquanto `setCancel` o lê sob lock — corrida de dados e perda de cancelamento; (2) `Manager.finalize` fecha `run.done` (`run.finish`) antes de `m.complete` mover o run de `active` para `recent` — observadores despertados pelo sinal terminal podem encontrar a slot da sessão ainda ocupada (`ErrBusy`) e o run ausente de `recent`; (3) `Manager.Start` faz `wg.Add(1)` depois de soltar `m.mu` — `Close` pode retornar com um worker ainda por registrar. São causas plausíveis das falhas intermitentes de CI em `internal/localrun` (20 repetições locais passaram, o que não refuta corridas estruturais).

## What Changes

- `Run.requestCancel` passa a decidir e escrever a flag de cancelamento numa única seção crítica sob `run.mu` (AUR-110, P2).
- `Manager.finalize` reordena: `m.complete(run)` antes de `run.finish(...)`, de modo que o fechamento de `done` pressuponha bookkeeping feito (AUR-111, P2).
- `Manager.Start` move `wg.Add(1)` para dentro da seção trancada que checa `closed` e registra o run, garantindo que `Close` não retorne com worker não contabilizado (AUR-111, P2).
- Testes de regressão determinísticos e stress sob `-race` no pacote `internal/localrun`.

## Capabilities

### New Capabilities
- `localrun-lifecycle`: contrato de cancelamento, visibilidade de estado terminal e shutdown de runs locais sob `localrun.Manager` (superfícies Desktop/TUI), independente da conexão IPC que os iniciou.

### Modified Capabilities

(nenhuma — nenhuma spec principal cobre `localrun`; `openspec list --specs` confirmado.)

## Impact

- Código: `internal/localrun/run.go`, `internal/localrun/manager.go`, `internal/localrun/manager_test.go` (e/ou novo `run_test.go`).
- Chamadores (sem alteração): `cmd/aurelia/app.go:321` (`NewManager` com `RunLog`), `cmd/aurelia/tui_handler.go:313` (`Start`); `Cancel`/`Attach`/`List` consumidos via `Manager`.
- Sem mudança de protocolo IPC, de estado persistido (`runlog`), de API pública ou de dependências.
- Verificação: `go build ./...`, `go vet ./...`, `go test ./internal/localrun/ -race -count=20`.
