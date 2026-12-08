## ADDED Requirements

### Requirement: Cron runs survive daemon restarts

O scheduler SHALL registar uma execução como `running` antes de despachar o job.
Se o processo terminar antes de gravar o estado terminal, o arranque seguinte
SHALL marcar a execução como `interrupted` e SHALL NOT reexecutar
automaticamente um job `once` já despachado. Jobs recorrentes SHALL manter o
próximo agendamento. Se o registo inicial falhar, o job SHALL NOT ser despachado.

#### Scenario: Daemon restarts during a once run

- **WHEN** o daemon termina durante a execução de um job `once` e a linha
  `running` permanece no store
- **THEN** o arranque seguinte marca a execução como `interrupted`, desativa o
  job e não o reexecuta automaticamente

#### Scenario: Daemon restarts during a recurring run

- **WHEN** o daemon termina durante a execução de um job recorrente e a linha
  `running` permanece no store
- **THEN** o arranque seguinte marca a execução como `interrupted`, mantém o job
  ativo com o próximo agendamento e regista `last_status=interrupted`

#### Scenario: Execution start cannot be persisted

- **WHEN** o store falha ao gravar a linha `running` antes do despacho
- **THEN** o job não é despachado, o erro é registado com o `job_id` e o lote
  continua a processar os restantes jobs

#### Scenario: Approval is revoked after the running row is created

- **WHEN** a verificação de aprovação falha depois de a linha `running` ter sido
  criada
- **THEN** a linha provisória é removida e não fica uma execução órfã
