# cron-runtime-resilience Specification

## Purpose
Manter o scheduler e o runtime de cron confiáveis sob falhas parciais: isolar erros de persistência por job, separar execução de entrega, cancelar execuções sem deixar pedidos órfãos e falhar fechado quando o diretório aprovado deixa de existir.

## Requirements

### Requirement: Persistence failures are isolated per job
A falha ao persistir o resultado de um job SHALL NOT impedir o processamento dos demais jobs devidos. O scheduler SHALL registrar o erro, continuar o lote e devolver um resumo agregado ao final.

#### Scenario: One job fails to persist
- **WHEN** dois jobs estão devidos e a persistência do primeiro falha
- **THEN** o segundo job SHALL ser processado normalmente e o erro do primeiro SHALL ser registrado sem abortar o lote

#### Scenario: Execution failure is not a persistence failure
- **WHEN** a execução de um job falha mas o estado é persistido com sucesso
- **THEN** o erro SHALL ser classificado como falha de execução e não como falha de persistência do lote

### Requirement: Per-execution token units

O histórico SHALL separar turnos e tokens de entrada e saída por execução, identificando contagens desconhecidas.

#### Scenario: Consumo conhecido
- **WHEN** uma execução usa dois turnos, 900 tokens de entrada e 100 de saída sem cache
- **THEN** o histórico mostra 1000 tokens e dois turnos

#### Scenario: Sessão retomada
- **WHEN** os contadores incluem consumo anterior
- **THEN** somente o incremento verificável é atribuído à execução e valores históricos ambíguos ficam sem estimativa

### Requirement: Delivery outcome is separate from execution outcome
O status da execução SHALL refletir apenas o run do agente. O resultado da entrega SHALL ser registrado separadamente como sucesso, falha, sem destino ou ignorada por ausência de conteúdo, e uma falha de entrega SHALL NOT reescrever uma execução bem-sucedida como falha.

#### Scenario: Delivery fails after a successful run
- **WHEN** a execução termina com sucesso e o envio ao Telegram falha
- **THEN** a execução SHALL permanecer com status de sucesso e a falha de entrega SHALL ficar visível separadamente

#### Scenario: Job has no delivery target
- **WHEN** o job não tem chat de destino
- **THEN** a execução SHALL ser registrada com entrega “sem destino”, não como falha de execução

#### Scenario: Empty successful output
- **WHEN** o destino está configurado e a execução bem-sucedida produz saída vazia
- **THEN** nenhum envio ocorre e a entrega aparece como ignorada por ausência de conteúdo, mantendo o sucesso da execução

### Requirement: Cancellation leaves no orphaned execution
Ao cancelar uma execução de cron, o runtime SHALL tentar cancelar ou limpar o pedido pendente no bridge. O estado final SHALL indicar interrupção/falha e SHALL NOT ser marcado como sucesso.

#### Scenario: Cancel during a cron run
- **WHEN** o contexto de uma execução de cron é cancelado antes da conclusão
- **THEN** o runtime SHALL fazer limpeza best-effort do pedido no bridge e registrar a execução como interrompida, sem deixar pedido órfão

### Requirement: Invalid approved cwd fails closed
Se o diretório efetivo aprovado deixar de existir ou ficar inválido no momento do dispatch, o runtime SHALL bloquear a execução e manter o job pendente, em vez de executar silenciosamente com menos permissões. Isso vale para indisponibilidade transitória e para invalidação definitiva.

#### Scenario: Approved directory is removed
- **WHEN** o cwd aprovado é removido entre a aprovação e o dispatch
- **THEN** o job SHALL NOT executar em read-only silencioso; o dispatch SHALL falhar fechado, o grant SHALL ser revogado e o job SHALL ficar pendente de nova revisão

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

### Requirement: Bounded concurrent job execution

O scheduler SHALL processar até dois jobs devidos em paralelo, mantendo o lock
por `jobID` e a agregação de erros do lote. O scheduler SHALL NOT iniciar um
terceiro job enquanto os dois slots estiverem ocupados.

#### Scenario: Two jobs overlap

- **WHEN** dois jobs estão devidos e o primeiro demora
- **THEN** o segundo começa antes de o primeiro terminar

#### Scenario: Third job waits for a slot

- **WHEN** três jobs estão devidos e dois slots estão ocupados
- **THEN** o terceiro só começa depois de um dos dois terminar

#### Scenario: One job fails to persist

- **WHEN** um job em execução falha a persistência enquanto outro está no seu slot
- **THEN** o outro continua, o erro é agregado no fim e o lote não aborta

#### Scenario: Same job is not duplicated

- **WHEN** o mesmo `jobID` aparece duas vezes no lote
- **THEN** apenas uma execução corre e a segunda é ignorada pelo lock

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

### Requirement: Cron request matches the chat capability envelope
The cron runtime SHALL build the effective tool and security context through the same capability-profile resolution used by interactive requests, granting the extension tools permitted by the profile. Memory-admin tools SHALL require an explicit job opt-in in addition to the `privileged` profile. MCP script tools SHALL NOT be granted to cron jobs.

#### Scenario: Execute-safe job receives profile extension tools
- **WHEN** a cron job resolves to the `execute_safe` profile without memory-admin opt-in
- **THEN** it SHALL receive the profile's memory read/write tools and SHALL NOT receive memory-admin tools

#### Scenario: Read-only job receives only memory reads
- **WHEN** a cron job resolves to the `read_only` profile
- **THEN** it SHALL receive the memory read tools and SHALL NOT receive memory write or admin tools

#### Scenario: Privileged job opts into memory admin
- **WHEN** a cron job resolves to the `privileged` profile and `allow_memory_admin` is true
- **THEN** it SHALL receive the memory-admin tools

#### Scenario: Privileged job without opt-in
- **WHEN** a cron job resolves to the `privileged` profile and `allow_memory_admin` is false
- **THEN** memory-admin tools SHALL NOT be granted

### Requirement: MCP access is constrained to approved servers
When a cron job has an MCP server allowlist, every `mcp` gateway call SHALL name a server within that allowlist. The bridge SHALL block calls to servers outside the allowlist, tool calls without a server name, mutating gateway actions, task cancellation, and direct `mcp__*` or script tools. The runtime SHALL fail closed when an allowed server is missing from `mcp.json` or the configuration cannot be read.

#### Scenario: Allowed server call succeeds
- **WHEN** a cron job approved for server `notebooklm` calls `mcp` with `server: "notebooklm"`
- **THEN** the bridge SHALL allow the call

#### Scenario: Server outside the allowlist is blocked
- **WHEN** the same job calls `mcp` with `server: "vault"`
- **THEN** the bridge SHALL block the call and record the reason in the audit log

#### Scenario: Tool call without a server name is blocked
- **WHEN** a cron job with a specific server allowlist calls `mcp` with a `tool` and no `server`
- **THEN** the bridge SHALL block the call and require the server name

#### Scenario: Mutating gateway action is blocked
- **WHEN** a cron job calls `mcp` with an `action` such as install, auth-start, auth-complete or save-script
- **THEN** the bridge SHALL block the call regardless of the server allowlist

#### Scenario: Direct or script MCP tool is blocked
- **WHEN** a cron job attempts to call `mcp__script__*` or another direct `mcp__*` tool
- **THEN** the bridge SHALL block the call and the job SHALL use the `mcp` gateway with an approved server instead

#### Scenario: Allowed server is missing from the configuration
- **WHEN** a job lists a server that is not present in `mcp.json`, or the configuration cannot be read
- **THEN** preparation and review SHALL fail closed and the job SHALL NOT dispatch

### Requirement: Resuming a job restores a runnable schedule
When resuming a recurring cron job that has no next run, the system SHALL compute a future next run from its cron expression and timezone before activating it. It SHALL NOT activate a completed one-shot job; that request SHALL fail with a clear error.

#### Scenario: Resume recurring without next run
- **WHEN** a paused recurring job has no \`next_run_at\` and the owner resumes it
- **THEN** the system SHALL compute a future run, persist it and activate the job

#### Scenario: Resume completed one-shot
- **WHEN** the owner resumes an inactive one-shot job that already completed
- **THEN** the system SHALL reject the operation and leave the job inactive

#### Scenario: Invalid cron expression on resume
- **WHEN** a paused recurring job has an invalid cron expression after a manual edit
- **THEN** the system SHALL fail the resume with an actionable error and leave the job inactive

### Requirement: Transient cwd unavailability is retried without losing the grant
Somente quando a falha do cwd aprovado for classificada como transitória por erro de sistema comprovado, o runtime SHALL NOT montar requisição ao bridge com cwd vazio, SHALL NOT executar com permissões reduzidas, SHALL NOT consumir a ocorrência e SHALL preservar o grant. Em cada tentativa posterior, o runtime SHALL revalidar `definition_hash`, `policy_hash` e o claim com o cwd real antes de executar, e SHALL NOT repetir a tentativa dentro da mesma chamada de dispatch.

#### Scenario: Transient error keeps the grant
- **WHEN** o diretório aprovado falha com erro transitório comprovado no dispatch
- **THEN** nenhuma requisição ao bridge é emitida, a ocorrência não é consumida e o grant permanece armazenado

#### Scenario: Recovery revalidates both hashes before executing
- **WHEN** o diretório volta a existir antes de um tick posterior
- **THEN** o runtime recalcula `definition_hash`, `policy_hash` e o claim e só executa a ocorrência uma única vez se todos coincidirem

#### Scenario: Definitive or unknown failure revokes
- **WHEN** a falha do cwd é definitiva ou não está classificada como transitória
- **THEN** o grant é revogado, o job permanece pendente e nenhuma execução ocorre

### Requirement: Deferred due jobs do not starve the queue
O runtime SHALL examinar no máximo 50 jobs vencidos por tick, em ordem determinística `(next_run_at, id)`, usando paginação por cursor sem `OFFSET`. Um job vencido e saudável SHALL ser despachado em no máximo `ceil(N/50)+1` ticks, sendo N o número de ocorrências adiadas à sua frente. Cada ocorrência SHALL ser examinada no máximo uma vez por tick. Adiamento SHALL NOT consumir, reagendar ou repetir ocorrências.

#### Scenario: Healthy job behind deferred occurrences
- **WHEN** 120 ocorrências adiadas por cwd transitório estão à frente de um job saudável
- **THEN** o job saudável é despachado no terceiro tick, e nenhuma ocorrência adiada é consumida

#### Scenario: Recovery does not duplicate
- **WHEN** o cwd volta a ficar disponível para uma fila de ocorrências adiadas
- **THEN** cada ocorrência executa exatamente uma vez, e ticks seguintes não executam nada de novo

### Requirement: The cron liveness check MUST wait for a probe slot held by another health check

When another health check holds the bridge probe slot, the cron liveness check MUST wait for the slot until its own deadline ends, instead of failing the occurrence on the first busy response. A job whose liveness check obtains the slot before that deadline MUST run.

#### Scenario: Slot freed before the deadline

- **WHEN** a due once job starts while another health check holds the probe slot, and that holder ends before the liveness deadline
- **THEN** the liveness check obtains the slot, the job is queried, and the execution completes with status success

#### Scenario: Slot still busy at the deadline

- **WHEN** the probe slot stays busy until the liveness deadline ends
- **THEN** the liveness check fails with an error that wraps the context error and the busy-slot cause, and the job fails as it did before this change (a once job is still deactivated; the deactivation policy is an open follow-up)

#### Scenario: Completed once job

- **WHEN** a once job completes with status success
- **THEN** the job is inactive with its next run cleared

### Requirement: The bridge ping MUST be bounded by its caller and MUST release the probe slot when the caller's context ends

The bridge ping MUST return when its context ends. When the caller sets no deadline, the ping MUST apply a 30-second bound. When a probe holder's context ends, the holder MUST release the probe slot even if the bridge never answers, so that a waiting ping can obtain it.

#### Scenario: Holder deadline frees the slot

- **WHEN** a probe holder's context ends while its ping is unanswered
- **THEN** the probe slot is released and a waiting ping obtains it once the slot is free

#### Scenario: Caller without a deadline

- **WHEN** the ping is called without a deadline and the probe slot stays busy
- **THEN** the ping returns after 30 seconds with an error that wraps the deadline and the busy-slot cause
