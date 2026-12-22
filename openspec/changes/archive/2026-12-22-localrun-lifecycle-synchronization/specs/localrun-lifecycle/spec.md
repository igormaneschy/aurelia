# Spec Delta: localrun-lifecycle

## Purpose

Contrato de ciclo de vida dos runs locais gerenciados por `localrun.Manager`: cancelamento que nunca se perde através das fronteiras de registro do cancel function, visibilidade do estado terminal coerente com a bookkeeping da sessão, e shutdown limitado que não deixa workers em execução.

## ADDED Requirements

### Requirement: Cancel requests are never lost

Um pedido de cancelamento SHALL surtir efeito exatamente uma vez por run, independentemente de chegar antes ou depois do registro do cancel function do run, e SHALL NOT ter efeito quando o run já estiver em estado terminal.

#### Scenario: Cancel before cancel function registration

- **WHEN** um cancelamento é pedido para um run cujo cancel function ainda não foi registrado
- **THEN** o cancel function é invocado no momento do registro e o run atinge o estado cancelado

#### Scenario: Cancel after cancel function registration

- **WHEN** um cancelamento é pedido para um run ativo com cancel function já registrado
- **THEN** o cancel function é invocado imediatamente e o run atinge o estado cancelado

#### Scenario: Cancel on terminal run has no effect

- **WHEN** um cancelamento é pedido para um run já em estado terminal
- **THEN** nenhum cancel function é invocado e o estado do run não é alterado

#### Scenario: Concurrent requests preserve the invariant under the race detector

- **WHEN** pedidos de cancelamento concorrentes e registros de cancel function ocorrem no mesmo run sob o detector de corridas (`-race`)
- **THEN** nenhuma corrida de dados é reportada e nenhum pedido de cancelamento se perde

### Requirement: Terminal visibility follows session bookkeeping

Quando um run se torna observável como terminal, a slot da sessão SHALL já estar liberada e o run SHALL já constar da lista retida; um observador despertado pelo sinal de conclusão NÃO SHALL observar estado intermediário inconsistente entre terminal e bookkeeping.

#### Scenario: New run on the same session right after terminal

- **WHEN** um run atinge estado terminal e imediatamente um novo run é iniciado na mesma sessão
- **THEN** o início é aceito sem erro de sessão ocupada

#### Scenario: Terminal run appears in listing exactly once

- **WHEN** os runs da sessão são listados após um run atingir estado terminal
- **THEN** o run aparece na listagem exatamente uma vez, em estado terminal e com tempo de conclusão

### Requirement: Shutdown awaits every started worker

O encerramento SHALL cancelar os runs ativos e aguardar todos os workers cujos inícios foram aceitos, dentro do prazo dado; após o encerramento retornar, nenhum worker novo SHALL executar e inícios subsequentes SHALL ser rejeitados.

#### Scenario: Close awaits controlled workers

- **WHEN** o encerramento é chamado com um run cuja execução está bloqueada
- **THEN** o encerramento retorna somente depois de o worker ter terminado (dentro do prazo)

#### Scenario: No worker activity after shutdown returns

- **WHEN** o encerramento retornou e inícios foram submetidos concorrentemente ao shutdown
- **THEN** todo worker de um início aceito foi contabilizado pela espera e nenhum worker executa após o retorno

#### Scenario: Starts after shutdown are rejected

- **WHEN** um início é submetido após o encerramento ter retornado
- **THEN** o início é rejeitado com o erro de manager fechado
