# Proposal

## Why

AUR-101 (P1, prioridade máxima do ciclo) · achado estático da auditoria aprovada sobre `internal/bridge/compaction.go`: quando o cancelamento da compactação expira ou falha, `forceTransportCleanup` marca `stopping` e encerra o processo, mas `finishReader` não repõe o estado do transporte. Um `Ping` ou `query` seguinte pode falhar até reiniciar o daemon, e a limpeza concorrente com `Stop` ainda precisa de garantias explícitas. Este item é tratado como achado estático reproduzível em teste, não como incidente de produção atribuído sem evidência.

## What Changes

- Repor o estado do transporte após a limpeza forçada da compactação, permitindo que o mesmo `Bridge` crie um processo novo.
- Tornar `Stop` concorrente e limpeza forçada idempotentes, com um único dono do `Wait`/reap e sem corrida no estado.
- Garantir que `onDeath` seja chamado uma única vez em morte inesperada e nunca em encerramento intencional.
- Impedir que o leitor de um processo antigo encerre, limpe streams ou notifique morte de um processo substituto.
- Cobrir o caminho com mock de compactação que ignora `cancel`, cancelamento da compactação, corrida com `Stop` e novo `Ping`/`query` sem reiniciar o daemon.

## Capabilities

### New Capabilities

### Modified Capabilities

- `pi-sdk-bridge`: ciclo de vida do processo do bridge após limpeza forçada da compactação.

## Impact

`internal/bridge/compaction.go`, `internal/bridge/bridge.go`, testes e mocks em `internal/bridge/testdata`. Nenhum protocolo, comando ou contrato do PI SDK muda; o escopo fica no transporte Go.