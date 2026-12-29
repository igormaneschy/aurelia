# bridge-test-discovery Specification

## Purpose

Garantir que todo arquivo `*.test.ts` de primeiro nível do pacote bridge seja executado pelo script `test` npm, com uma verificação que não depende de contagens fixas de testes ou de arquivos.

## Requirements

### Requirement: Registered test files MUST match discovered test files

O script `test` de `bridge/package.json` MUST executar todo arquivo `*.test.ts` de primeiro nível em `bridge/`, e a guarda MUST falhar quando um arquivo descoberto não estiver listado nesse script.

#### Scenario: Unregistered test file is reported

- **WHEN** existe um `*.test.ts` de primeiro nível em `bridge/` que não aparece no script `test` de `bridge/package.json`
- **THEN** a guarda falha e o nome desse arquivo aparece na mensagem

#### Scenario: Fully registered suite passes

- **WHEN** todo `*.test.ts` de primeiro nível aparece no script `test`
- **THEN** a guarda passa sem comparar com nenhum número fixo de testes ou de arquivos

### Requirement: The guard MUST be proven by a negative test

A guarda MUST ter um teste negativo que execute a comparação sobre uma fixture sintética com um arquivo omitido, para que a aprovação da guarda real não possa resultar de uma comparação que nunca roda.

#### Scenario: Synthetic incomplete suite fails

- **WHEN** a comparação roda sobre um diretório temporário com um `*.test.ts` ausente de uma lista sintética
- **THEN** a comparação reporta exatamente esse arquivo como ausente

#### Scenario: Writer test of A3 is covered

- **WHEN** um arquivo `audit-summary-contract.test.ts` existe em `bridge/` e não está registrado
- **THEN** a guarda falha com esse nome de arquivo

### Requirement: Dependency directories MUST be excluded from discovery

A descoberta MUST ignorar arquivos `*.test.ts` dentro de `node_modules` e de outros subdiretórios, porque eles não fazem parte da suíte do pacote.

#### Scenario: Test file inside node_modules is ignored

- **WHEN** existe um `*.test.ts` em `bridge/node_modules/`
- **THEN** a guarda não exige que ele esteja registrado

### Requirement: The change MUST keep the runner and CI unchanged

Esta mudança MUST manter o runner `tsx --test --test-force-exit` e MUST NOT alterar arquivos em `.github/workflows/` sem aprovação extra.

#### Scenario: CI workflow is untouched

- **WHEN** a mudança é aplicada
- **THEN** nenhum arquivo em `.github/workflows/` aparece no diff

### Requirement: Timing-sensitive tests MUST wait on observed events with bounded timeouts

Go tests that depend on watchdog or timer stages MUST NOT rely on fixed sleeps that are shorter than the stage windows. They MUST wait on an observed event with a bounded timeout, and the waited-for stage MUST be long enough that a missing reset cannot be mistaken for success.

#### Scenario: Missing stage reset fails the test

- **WHEN** the event does not reset the watchdog stage
- **THEN** the bounded wait for the restarted warning expires and the test fails with the observed warnings
