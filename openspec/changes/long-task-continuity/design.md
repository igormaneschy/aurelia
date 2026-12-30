# Design

## Context

Ver `proposal.md`. Os limiares de contagem (`toolCallWarningThreshold = 20`, `toolCallCriticalThreshold = 50`) e o `steer` a cada limiar estão em `internal/pipeline/pipeline.go` e `internal/pipeline/tool_monitoring.go`. O watchdog de liveness (`liveness_timeout.go`) e o teto `bridgeExecutionTimeout = 30 min` estão em `pipeline.go`. O PI SDK executa o turno; Aurelia observa eventos e pode enviar `steer`, `follow-up` ou `abort` pelos caminhos existentes.

## Goals / Non-Goals

**Goals:**
- Remover a penalidade por contagem sem remover detecção de loop, watchdog ou cancelamento.
- Tornar o teto de segurança configurável com padrão de 120 minutos.
- Reduzir ruído de feedback sem perder sinal de travamento.

**Non-Goals:**
- Sem plano, orquestrador ou despacho de planos no Aurelia.
- Sem novo protocolo com o Bridge e sem mudança de `bridge/`.
- Sem mudança de política de probe de liveness.

## Decisions

**D1 — Contagem vira progresso, não gatilho.** O `toolCallTracker` continua contando; deixa de chamar `steer` e `sendWarning` por limiar. A contagem alimenta apenas o snapshot de `/status`. Alternativa rejeitada: manter o aviso e aumentar limiares, que apenas adia o mesmo ruído para execuções mais longas.

**D2 — Loop por padrão continua separado.** `loopDetector` mantém o `steer` por padrão de repetição e o evento `loop_detected`. Não é reclassificado como contagem.

**D3 — Teto configurável em `internal/config`.** Nova chave `pipeline.safety_cap_minutes`, padrão 120, limites explícitos (15 a 480), validada na carga. `bridgeExecutionTimeout` vira o padrão de fallback quando a chave está ausente. Alternativa rejeitada: remover o teto, pois ele é a última rede contra travamento invisível.

**D4 — Watchdog não muda.** O teto e o watchdog são independentes: o watchdog continua cancelando por silêncio com probe de liveness; o teto só age se a execução exceder o valor configurado mesmo com atividade.

**D5 — Refinamento de loop por evidência.** A fase 3 reduz falsos positivos (leitura de arquivos distintos) ajustando `detectToolSpiral`/`detectPingPong` com testes de regressão para cada padrão, sem novo heurístico genérico.

**D6 — Deadline ocioso do IPC só vale sem requisição ativa (LT2.5).** O `readTimeout` de 30 min de `internal/ipc/server.go` continua limitando conexões ociosas, mas não corta uma requisição em andamento por silêncio do cliente. Enquanto há `StreamHandler` ativo, o leitor não arma o deadline ocioso; o fim da execução é limitado pelo teto (D3) e por EOF ou erro de leitura, que continuam cancelando `connCtx` imediatamente. Assim a cadeia de `ipc-read-timeout-long-sessions` (deadline → `connCancel` → cancelamento do run) não dispara em trabalho ativo, e a fila de mensagens e a ordem de `ipc-disconnect-queued-data` permanecem. Alternativa rejeitada: elevar o `readTimeout` ou removê-lo, que deixaria sockets abandonados sem limite.

**D7 — `SaveEditable` faz merge, não substituição (LT2.6).** O arquivo atual é lido como `fileConfig` e apenas os campos editáveis são sobrepostos; `pipeline`, `security`, `session_lifecycle`, `observability` e os demais campos não editados são preservados. O resultado é validado (inclusive `pipeline.Validate`) antes de qualquer escrita; um arquivo existente ilegível ou inválido faz a operação falhar sem sobrescrevê-lo. A escrita é atômica (arquivo temporário no mesmo diretório e `rename`), confirmada no apply contra `writeConfigFile`.
O merge casa chaves modeladas sem diferenciar caixa e colapsa variantes (ex.: `Security`/`security`, nomes de provedor) na chave canônica, preservando chaves desconhecidas em qualquer profundidade e números exatos. Quando o editor limpa a API key de um provedor cujo único dado restante é desconhecido, a entrada crua desconhecida é mantida (campos modelados zerados, sem o segredo antigo). Aliases legacy conhecidos (chaves de `legacyFileConfig` que o modelo moderno não possui) são removidos do documento normalizado sem diferenciar caixa, para que um arquivo misto com provedores modernos + `llm_provider`/`llm_model` não reative a migração legacy quando o último provedor moderno é limpo. Alternativa rejeitada: adicionar `Pipeline` ao `EditableConfig`, que ampliaria a superfície editável e ainda deixaria os outros campos sujeitos à mesma perda.
Trade-off de tamanho: esse merge defensivo (inclusive preservar provedor só com campos desconhecidos e remover aliases legacy) adiciona ~20 linhas em `config_save.go`; a produção adicionada efetiva fica em 500 linhas (teto de 508 respeitado; alvo de 430 excedido em 70), justificado pelas regressões reais de perda de dados desconhecidos e reativação de segredo/legado encontradas em revisão.

**D8 — Relógio controlado para o teto (LT2.7).** Os timers de `executeAsync` passam a receber um ponto de injeção de relógio (um timer fake acionado por teste). O teste avança o relógio até `cap - 1` (sem cancelamento) e até `cap` (cancelamento), e verifica a mensagem de limite configurado e a origem `max_execution_timeout`. Alternativa rejeitada: esperas reais de 15 minutos ou assertivas só sobre o valor do teto, que não provam o disparo.

## Owners and dependency direction

- `tool_monitoring.go` (`toolCallTracker`, `loopDetector`): owner da contagem e da detecção de loop. Depende apenas de `Output` e do `steer` injetado.
- `pipeline.go`: owner das constantes de limiar e do teto. Lê a configuração injetada; não lê arquivos diretamente.
- `liveness_timeout.go`: owner do watchdog; não é alterado.
- `internal/config`: owner da nova chave e de sua validação.
- Dependência: pipeline → config (apenas leitura de valor validado). Nenhuma dependência nova.
- `internal/ipc/server.go`: owner da política de deadline ocioso (D6); não conhece pipeline nem cancelamento de run além do `connCancel` existente.
- `internal/config/config_save.go`: owner do merge persistido (D7); lê e valida `config` sem assumir campos fora do subconjunto editável.
- Ponto de injeção de relógio em `internal/pipeline` (D8): owner dos timers de execução; produção usa o relógio real.

## Risks / Trade-offs

- [Teto de 120 min deixa execuções presas por mais tempo] → mitigação: watchdog de idle continua cancelando por silêncio; teto configurável para reverter.
- [Remover `steer` por contagem reduz a pressão para o modelo consolidar] → mitigação: contagem continua visível em `/status`; loop por padrão continua ativo.
- [Refinamento de loop pode perder um loop real] → mitigação: teste de regressão para repetição idêntica e ping-pong, mantidos.
- [Deadline ocioso sem requisição ativa deixa socket abandonado aberto] → mitigação: o leitor ainda observa EOF e cancela; o `readTimeout` continua limitando conexões ociosas (D6).
- [SaveEditable com merge preserva valor antigo indevido] → mitigação: só campos editáveis são sobrepostos; testes de preservação e de erro sem escrita (D7).

## Migration Plan

Cada fase é um entregável separado: fase 1 e fase 3 sem mudança de configuração; fase 2 com padrão 120 e chave nova opcional. Rollback: restaurar o limiar anterior ou definir `pipeline.safety_cap_minutes: 30`. Para LT2.5, restaurar o deadline ocioso único do leitor IPC; LT2.6 não tem migração de dados, apenas volta do merge; LT2.7 é só teste e ponto de injeção. Deploy no NAS somente após apply, validação e aprovação explícita.

## Open Questions

Nenhuma bloqueante. Os nomes de chave e limites da fase 2 são decisões desta change (D3) e podem ser revistos antes do apply.
