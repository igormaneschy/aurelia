## ADDED Requirements

### Requirement: Cron runs have a liveness preflight and no post-dispatch retry

Antes de preparar, aprovar ou executar um job, o runtime SHALL fazer um ping de
liveness ao bridge com um timeout limitado. Se o ping falhar, o job SHALL NOT
executar nem consumir a aprovação. Após o dispatch, o cron SHALL NOT fazer retry
automático: falhas são registadas e jobs recorrentes tentam no próximo
agendamento; jobs `once` exigem nova aprovação.

#### Scenario: Liveness ping fails

- **WHEN** o ping ao bridge falha antes do dispatch de um job
- **THEN** o job não é executado, a aprovação não é consumida e o erro fica
  registado

#### Scenario: Dispatch failure is not retried

- **WHEN** a execução do cron falha depois do dispatch
- **THEN** o runtime não repete automaticamente a execução e regista o estado
  failed/interrupted

#### Scenario: Recurring job waits for the next schedule

- **WHEN** um job recorrente falha depois do dispatch
- **THEN** o próximo agendamento continua ativo e tentará novamente
