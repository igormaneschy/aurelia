# Spec Delta

## ADDED Requirements

### Requirement: Forced compaction cleanup permits recovery

Quando o cancelamento da compactação expira ou falha e a limpeza forçada encerra o processo, o Bridge SHALL concluir a limpeza e permitir que o mesmo Bridge inicie um processo novo; um Ping ou query seguinte SHALL funcionar sem reiniciar o daemon.

#### Scenario: Cancel ignored by the bridge
- **WHEN** a compactação é cancelada e o mock ignora o protocolo de cancelamento até a limpeza forçada encerrar o processo
- **THEN** a compactação retorna o erro de contexto e o mesmo Bridge consegue responder a um novo Ping e executar uma query sem reiniciar o daemon

#### Scenario: Concurrent stop during cleanup
- **WHEN** Stop é chamado concurrentemente enquanto a limpeza forçada da compactação encerra o mesmo processo
- **THEN** ambas as limpezas terminam sem deadlock nem dupla espera e um pedido seguinte inicia um processo novo

### Requirement: Process retirement is idempotent and child-scoped

O encerramento de um processo do bridge SHALL ter um único dono de reap; onDeath SHALL ocorrer no máximo uma vez apenas em morte inesperada; o leitor de um processo antigo SHALL NOT limpar, encerrar ou notificar morte do processo substituto.

#### Scenario: Unexpected crash notifies once
- **WHEN** o processo do bridge termina inesperadamente e o leitor conclui o reap
- **THEN** onDeath é chamado uma única vez

#### Scenario: Intentional cleanup does not notify
- **WHEN** a limpeza forçada da compactação ou Stop encerra intencionalmente o processo
- **THEN** onDeath não é chamado

#### Scenario: Old reader exits after replacement started
- **WHEN** um processo substituto já está ativo quando o leitor do processo antigo termina
- **THEN** o processo substituto continua ativo e seus streams e callbacks não são alterados pelo leitor antigo