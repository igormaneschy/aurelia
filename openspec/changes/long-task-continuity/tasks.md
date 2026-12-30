## 1. Fase 1 — progresso passivo (LT1)

- [x] 1.1 Editar `internal/pipeline/tool_monitoring.go` (contador passivo), `internal/pipeline/process_death_retry.go` e `internal/pipeline/pipeline.go` (remover limiares e o wiring de `tool_budget`), e `internal/profiles` e `internal/agents` (chave `tool_budget` aceita e ignorada): `toolCallTracker.increment` deixa de chamar `steer` e `sendWarning` nos limiares; a contagem é mantida. Verificação: `TestToolCallTracker_NoCountSteerAtThresholds` em `internal/pipeline/tool_monitoring_integration_test.go` cobre 20, 50 e 100 via `ProcessBridgeEvents`, e `TestProcess_CustomToolBudgetProfileDoesNotIntervene` no mesmo arquivo cobre o limiar configurado por perfil via `Process`, sem `steer` nem texto ao usuário.
- [x] 1.2 Editar `internal/pipeline/tool_monitoring.go` e `pipeline.go`: manter o snapshot de `/status` com a contagem atual. Verificação: teste `TestToolCallTracker_SnapshotKeepsCount` lê a contagem após 60 chamadas.
- [x] 1.3 Preservar `loopDetector` e `loop_detected`. Verificação: `go test ./internal/pipeline/... -short -run 'Loop|ToolCall' -count=1` passa sem alterar os testes de repetição e ping-pong existentes.
- [x] 1.4 Regressão de execução produtiva: teste com eventos recentes e mais de 50 ferramentas confirma que o watchdog de liveness e o cancelamento permanecem como antes. Verificação: `go test ./internal/pipeline/... -short -run 'Liveness|Productive' -count=1`.

## 2. Fase 2 — teto de segurança configurável (LT2)

- [x] 2.1 Criar chave `pipeline.safety_cap_minutes` em `internal/config` com padrão 120 e limites 15 a 480. Verificação: teste de carga aceita valor válido e rejeita 14 e 481 com erro que nomeia a chave.
- [x] 2.2 Editar `internal/pipeline/pipeline.go`: `bridgeExecutionTimeout` vira fallback e o teto usa o valor configurado. Verificação: teste `TestSafetyCap_UsesConfiguredValue` com valor diferente do padrão.
- [x] 2.3 Garantir que o watchdog de idle e a probe permanecem ativos dentro do teto. Verificação: `go test ./internal/pipeline/... -short -run 'Liveness' -count=1` sem alteração de expectativa.
- [x] 2.4 Mensagem ao usuário ao atingir o teto informa o limite configurado sem dados sensíveis. Verificação: teste de texto com redação, sem caminho nem segredo.
- [x] 2.5 Ajustar o deadline ocioso do IPC (`internal/ipc/server.go`) para não cortar requisição ativa por silêncio do cliente, mantendo o limite para conexões ociosas e EOF, fila e cancelamento como estão (D6). Verificação: `go test ./internal/ipc/... -short -count=1` com os testes de disconnect existentes (`TestStreamHandlerContextCancelledOnDisconnect`, `TestStreamHandlerContextCancelledWithQueuedData`, `TestStreamHandlerContextCancelledWhenMessageQueueFull`, `TestStreamHandlerQueuedMessagePreserved`) e um teste novo de requisição ativa sem tráfego além do deadline, com relógio controlado, que termina com evento terminal.
- [x] 2.6 Fazer `SaveEditable` (`internal/config/config_editable.go`) preservar campos não editados (`pipeline`, `security`, `session_lifecycle`, `observability` e demais) e não corromper o arquivo em erro (D7). Verificação: `go test ./internal/config/... -short -count=1` com teste de preservação de `pipeline.safety_cap_minutes` = 240 após salvar campos editáveis, teste de arquivo existente ilegível (erro e bytes idênticos) e teste de teto inválido (nada gravado).
- [x] 2.7 Provar o disparo do teto com relógio controlado (D8): não cancela antes de `cap`, cancela em `cap` com origem `max_execution_timeout` e mensagem com o limite configurado. Verificação: `go test ./internal/pipeline/... -short -run 'SafetyCap' -count=1` com timer fake, sem espera real; `go test ./internal/pipeline/... -short -run 'Liveness' -count=1` sem alteração.

## 3. Fase 3 — refinamento de loops e feedback (LT3, LT4)

- [x] 3.1 Editar `tool_monitoring.go` (`detectToolSpiral`/`detectPingPong`): leitura de arquivos distintos não dispara `steer`. Verificação: teste `TestLoopDetector_DistinctReadsAreNotLoop`; os testes de repetição idêntica continuam passando.
- [x] 3.2 Feedback temporizado com no máximo uma mensagem por intervalo e supressão de repetição idêntica. Verificação: teste `TestProgressFeedback_SuppressesRepeatedState` com relógio injetado, sem `sleep`.

## 4. Validação e documentação

- [x] 4.1 Rodar `go vet ./internal/pipeline/... ./internal/config/...` e `go test ./... -short`. Verificação: saída sem falhas registrada no relatório de apply.
- [x] 4.2 Atualizar `CHANGELOG.md` e versão somente após aprovação explícita de Igor (AGENTS.md). Verificação: entrada aprovada presente antes do commit.
- [x] 4.3 Self-review do diff final conforme a skill `self-review`, com medição de tamanho antes e depois. Verificação: relatório com limites respeitados ou exceções justificadas.

## Workflow follow-up

- Deploy no NAS com `make deploy` e validação de `aurelia.service`, somente após aprovação de Igor.
- Promover `feature/long-task-continuity` para `stable/long-task-continuity` e depois para `main`, com aprovação.
- Arquivar a change somente após validação viva das três fases.
