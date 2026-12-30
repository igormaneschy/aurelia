# long-session-ux Specification

## Purpose
Garantir experiência fluida e observável em sessões longas: progresso contínuo
em Telegram/TUI durante stalls, timeout liveness-aware com origem preservada,
contexto controlado com continuidade, restart seguro sem perda silenciosa e
timeline explicável por run sem armazenar segredos.

## Requirements

### Requirement: A1 — Continuous long-run progress on both surfaces

O core MUST produzir estado de progresso contínuo e cada adapter MUST
apresentá-lo de forma adequada durante uma execução longa, inclusive quando não
houver evento produtivo do Bridge por vários minutos. O estado de progresso
MUST distinguir **ferramenta em execução** de **modelo silencioso**, e o
`detail` associado a um estado (incluindo compactação) MUST ser renderizado pelo
adapter, não descartado.

#### Scenario: Telegram progress during a stall

- **GIVEN** uma execução Telegram ativa com mais de 15s sem evento produtivo
- **WHEN** os marcos de stall são atingidos
- **THEN** o recibo existente é atualizado em até 90s
- **AND** o sistema não cria uma mensagem nova para cada heartbeat

#### Scenario: TUI progress during a stall

- **GIVEN** uma execução TUI ativa com mais de 15s sem evento produtivo
- **WHEN** os marcos de stall são atingidos
- **THEN** o indicador visual da sessão é atualizado em até 90s
- **AND** o heartbeat não é adicionado como mensagem normal no transcript

#### Scenario: progress during a long-running tool

- **GIVEN** uma execução ativa com uma ferramenta em execução
- **WHEN** a ferramenta permanece em execução por mais de 15s
- **THEN** o estado de progresso passa a `tool_running` com o label seguro da
  ferramenta e o tempo decorrido
- **AND** o recibo Telegram e o indicador TUI são atualizados em até 30s
- **AND** nenhum texto de stall ("demorando mais que o normal") é apresentado
  enquanto a ferramenta estiver em execução

#### Scenario: compaction detail is visible

- **GIVEN** uma execução ativa em que a compactação terminou
- **WHEN** o evento de compactação é processado
- **THEN** o `detail` com tokens antes/depois é renderizado no recibo Telegram
  e no indicador TUI uma única vez por run
- **AND** uma compactação regressiva é apresentada como aviso, não como sucesso
  silencioso

### Requirement: A2 — Liveness-aware timeout and recovery

O pipeline MUST distinguir ausência de atividade produtiva, ferramenta em
execução, Bridge vivo, process death, cancelamento do usuário e timeout de
segurança, preservando a origem do encerramento e um checkpoint retomável.
Atividade de ferramenta em execução MUST contar como atividade para a janela de
silêncio.

#### Scenario: silent but alive Bridge

- **GIVEN** o Bridge responde à sonda de liveness, mas não produz evento por
  um intervalo prolongado
- **WHEN** o watchdog avalia a execução
- **THEN** a execução não é cancelada imediatamente apenas por silêncio
- **AND** antes de um cancelamento de segurança o usuário recebe aviso
  escalonado
- **AND** qualquer encerramento persiste `timeout_origin`, duração e checkpoint

#### Scenario: long-running tool does not trigger idle escalation

- **GIVEN** uma ferramenta em execução com eventos `tool_running` periódicos
- **WHEN** o silêncio de eventos produtivos excede o idle configurado
- **THEN** o watchdog NÃO emite warning, urgent ou cancelamento por idle
- **AND** o cap duro de execução continua sendo o teto, com
  `timeout_origin=max_execution`

#### Scenario: dead bridge during a long-running tool

- **GIVEN** uma ferramenta em execução e o Bridge deixa de responder à sonda
- **WHEN** o watchdog avalia a execução
- **THEN** a execução é cancelada com `timeout_origin=process_death`
- **AND** o checkpoint preservado permite retomada

### Requirement: A3 — Bounded context with preserved continuity

O lifecycle de sessão MUST conter crescimento de contexto sem perder a
continuidade da tarefa nem substituir uma sessão válida por um resumo
incompatível. A decisão de contexto MUST usar o **tamanho do contexto atual
relativo à janela do modelo** — não o total cumulativo de tokens de input da
sessão — e MUST respeitar a gestão de contexto model-aware do PI SDK como
caminho primário. O uso de contexto/custo da sessão MUST ser observável e a
compactação MUST ser comunicada ao usuário.

#### Scenario: compaction or safe rotation

- **GIVEN** uma sessão próxima dos limites de contexto ou com compactação
  solicitada
- **WHEN** compactação ou rotação termina
- **THEN** tokens antes/depois, duração e resultado são observáveis
- **AND** o `session_file`/contexto válido é preservado ou a recuperação é
  explicitamente marcada como fria
- **AND** compactação sem redução não é tratada como sucesso operacional sem
  diagnóstico

#### Scenario: session usage is observable

- **GIVEN** uma sessão com `session_file` existente
- **WHEN** o usuário consulta o uso da sessão (comando ou indicador)
- **THEN** contexto atual, janela do modelo e percentual de uso são
  apresentados
- **AND** o uso acumulado de billing (input/output/custo) é apresentado
  separadamente
- **AND** o custo/tokens do último run ficam persistidos no runlog

#### Scenario: cumulative billing tokens do not drive context decisions

- **GIVEN** uma sessão cujo total cumulativo de input tokens ultrapassa um
  limiar absoluto histórico, mas cujo contexto atual é pequeno em relação à
  janela do modelo
- **WHEN** o lifecycle avalia a sessão
- **THEN** nenhuma compactação ou rotação é forçada por causa do cumulativo
- **AND** a decisão de contexto usa o percentual da janela do modelo

### Requirement: A4 — No silent loss during restart

Uma execução ativa MUST ser drenada ou recuperável de forma explícita quando o
daemon for reiniciado por deploy/shutdown.

#### Scenario: deploy with active run

- **GIVEN** existe um run ativo quando `make deploy` inicia o restart
- **WHEN** o daemon é encerrado
- **THEN** o run é concluído antes do restart ou é persistido como interrompido
  com notificação de retomada
- **AND** nenhum retry depende de um Bridge já morrendo
- **AND** a retomada usa o `session_file` correto em modo frio

### Requirement: A5 — Explainable long-run trace

Cada run MUST possuir uma timeline correlacionada por `run_id`/`request_id`
capaz de explicar stalls, duração de ferramentas, first feedback,
compactação/rotação, timeout, restart/process death e divergência entre stream
e resultado final, sem armazenar segredos. O terminal do run MUST persistir
tokens de entrada/saída, custo e contagem de ferramentas.

#### Scenario: diagnose a completed or failed long run

- **GIVEN** um run longo terminou com sucesso, falha, cancelamento ou timeout
- **WHEN** `aurelia debug run`/`debug metrics --json` consulta o runlog
- **THEN** a timeline contém as fases e durações necessárias para distinguir
  ferramenta lenta, provider silencioso, Bridge morto, timeout e restart
- **AND** divergência stream/result é registrada com metadados redigidos
- **AND** prompts, argumentos e resultados sensíveis permanecem truncados ou
  redigidos conforme o contrato atual

#### Scenario: usage is persisted atomically with the terminal state

- **GIVEN** um run terminou com um evento `result` contendo tokens e custo
- **WHEN** o terminal do run é persistido
- **THEN** `input_tokens`, `output_tokens`, `cost_usd` e `tool_count` são
  gravados na mesma transação da conclusão
- **AND** `debug metrics` deixa de reportar custo zero para runs que tiveram uso

### Requirement: A6 — Tool-in-flight feedback without false stall

O Bridge MUST detectar ferramenta em execução e MUST NOT classificar esse
período como stall do modelo. Enquanto houver ferramenta em voo, o Bridge MUST
emitir `tool_running` periódico e MUST NOT emitir `stall` nem `steer`. Uma
ferramenta que exceda o limite de aviso lento MUST gerar um aviso honesto de
ferramenta lenta, uma vez por ferramenta.

#### Scenario: long tool emits tool_running heartbeats

- **GIVEN** uma ferramenta em execução há mais de 15s
- **WHEN** o health monitor avalia o silêncio
- **THEN** um evento `tool_running` é emitido com label seguro e `elapsed_ms`
- **AND** nenhum evento `stall` é emitido

#### Scenario: no steer while a tool is in flight

- **GIVEN** uma ferramenta em execução há mais de 60s
- **WHEN** o health monitor avalia o silêncio
- **THEN** nenhum `steer` é enviado ao modelo
- **AND** a mensagem "pare o que está fazendo" nunca é injetada durante a
  execução de uma ferramenta

#### Scenario: slow tool warning is honest

- **GIVEN** uma ferramenta em execução além do limite de aviso lento
- **WHEN** o limite é atingido
- **THEN** um aviso de ferramenta lenta é emitido uma única vez para aquela
  ferramenta, com o label seguro e o tempo decorrido
- **AND** o aviso não usa o texto de "modelo com dificuldade de responder"

#### Scenario: tool label is bounded and redacted

- **GIVEN** um nome de ferramenta arbitrário vindo do SDK
- **WHEN** `tool_running` é emitido ou persistido
- **THEN** o nome é reduzido ao allowlist de labels
- **AND** comando, argumentos e resultado nunca são incluídos

### Requirement: A7 — Session usage visibility on both surfaces

O sistema MUST expor o uso da sessão (contexto, percentual do limite de
compactação e custo) no Telegram e na TUI, a partir de dados já fornecidos pelo
Bridge, sem exigir nova fonte de verdade.

#### Scenario: Telegram /usage reports real usage

- **GIVEN** uma sessão ativa com `session_file` existente
- **WHEN** o usuário envia `/usage`
- **THEN** a resposta apresenta tokens de contexto, percentual do limite de
  compactação, custo acumulado, turnos e mensagens
- **AND** falha na coleta de estatísticas degrada para uma mensagem explícita,
  não para silêncio ou erro cru

#### Scenario: TUI shows context and cost

- **GIVEN** a TUI conectada a uma sessão ativa
- **WHEN** o usuário abre o painel de estado ou o indicador de sessão
- **THEN** contexto (tokens/percentual) e custo são exibidos
- **AND** a coleta é on-demand, sem bloquear o envio de mensagens

### Requirement: A8 — Proactive long-session decision point

O sistema MUST avisar o usuário uma única vez quando a sessão ultrapassa o
limiar de atenção, oferecendo a decisão entre continuar e iniciar uma sessão
nova. O sistema MUST NOT iniciar uma sessão nova automaticamente nem repetir o
aviso a cada turno.

#### Scenario: nudge at the attention threshold

- **GIVEN** uma sessão ativa que cruza o limiar de atenção de contexto
- **WHEN** o próximo run é avaliado
- **THEN** um aviso com contexto/custo aproximados e a opção de `/new` é
  apresentado uma única vez
- **AND** nenhuma compactação ou rotação é forçada por causa do aviso

#### Scenario: nudge is not repeated

- **GIVEN** que o aviso de sessão longa já foi apresentado nesta sessão
- **WHEN** turnos seguintes continuam acima do limiar
- **THEN** o aviso não é repetido
- **AND** o `TokenGuard` permanece como único fallback de emergência

### Requirement: A9 — Model-aware context management

O sistema MUST decidir compactação/rotação com base no contexto atual relativo
à janela do modelo, deixando a compactação normal para o PI SDK (que compacta em
`contextWindow − reserveTokens`). Os limiares do Go MUST ser percentuais da
janela, e o Go MUST NOT impor um teto absoluto menor que a capacidade do modelo.

#### Scenario: large-window model is not rotated early

- **GIVEN** um modelo com janela de contexto grande e uma sessão cujo contexto
  atual está bem abaixo da janela
- **WHEN** o total cumulativo de tokens de input da sessão é alto
- **THEN** a sessão continua sem rotação
- **AND** a compactação normal é deixada ao PI SDK

#### Scenario: emergency rotation uses the window percentage

- **GIVEN** uma sessão cujo contexto atual atinge o percentual de emergência da
  janela
- **WHEN** o lifecycle avalia a sessão
- **THEN** a rotação é acionada como emergência
- **AND** o motivo registra o percentual do contexto, não um total cumulativo

#### Scenario: compaction reduction is detectable

- **GIVEN** que uma compactação reduziu o contexto atual
- **WHEN** o acompanhamento de contexto avalia a sessão seguinte
- **THEN** a redução é reconhecida e não dispara escalada por "turnos sem
  redução"
- **AND** uma compactação que não reduziu o contexto é sinalizada como
  regressiva

#### Scenario: unknown context size does not escalate

- **GIVEN** que o SDK não consegue estimar o contexto atual (percentual
  indisponível)
- **WHEN** o lifecycle avalia a sessão
- **THEN** nenhuma compactação/rotação é forçada por contexto
- **AND** o SDK e o provider permanecem responsáveis pelo limite da janela

#### Scenario: context size is exposed for the surfaces

- **GIVEN** uma sessão ativa com `session_file`
- **WHEN** as estatísticas da sessão são consultadas
- **THEN** tokens do contexto atual, janela do modelo e percentual são
  retornados
- **AND** Telegram e TUI apresentam esses valores

### Requirement: Last-run recovery context is user-scoped

O estado de recuperação do último run usado no prompt, em `/status` e no painel
Desktop MUST ser seleccionado pelo utilizador da conversa, não apenas por
`chat_id`/`thread_id`. Num chat ou thread partilhado, o checkpoint de um
utilizador MUST NOT ser injectado no prompt nem apresentado a outro utilizador.
Acesso chat-wide MUST ser explícito e limitado a usos realmente owner/chat-wide.

#### Scenario: two users in one chat/thread

- **GIVEN** dois utilizadores no mesmo `chat_id`/`thread_id`, cada um com um run
  com checkpoint próprio
- **WHEN** o utilizador A constrói o prompt ou consulta o estado
- **THEN** apenas o último run do utilizador A é considerado
- **AND** o checkpoint do utilizador B não aparece no prompt, no `/status` nem
  no painel Desktop

#### Scenario: legacy rows without user scope

- **GIVEN** uma linha antiga de `run_journal` com `user_id=0` ou em falta
- **WHEN** o sistema selecciona o último run de um utilizador
- **THEN** a linha antiga não é tratada como pertencente a esse utilizador
- **AND** só é usada por um caminho explicitamente chat-wide/owner

#### Scenario: duplicate runs in the same chat

- **GIVEN** vários runs no mesmo chat/thread para o mesmo utilizador
- **WHEN** o estado de recuperação é construído
- **THEN** é escolhido o run mais recente desse utilizador
- **AND** a ordenação por `started_at`/`rowid` mantém o desempate determinista

### Requirement: Resume-missing preserves the prior session pointer

Quando um resume explícito falha porque o `session_file` não existe ou está
corrompido, Aurelia MUST preservar o ponteiro anterior, MUST NOT adoptar
silenciosamente a sessão nova devolvida pelo harness e MUST expor um estado
estruturado `session_resume_missing`. `/new` explícito continua a criar e
adoptar uma sessão nova.

#### Scenario: resume of a deleted file

- **GIVEN** um `session_file` guardado que foi apagado do disco
- **WHEN** o próximo turno tenta retomar essa sessão
- **THEN** o turno termina com `session_resume_missing`
- **AND** o ponteiro guardado não é substituído por uma sessão nova
- **AND** o utilizador recebe uma mensagem acionável de sessão fria/em falta

#### Scenario: resume of a corrupt file

- **GIVEN** um `session_file` existente mas ilegível pelo harness
- **WHEN** o turno tenta retomá-lo
- **THEN** o resultado é `session_resume_missing`
- **AND** o ficheiro original não é apagado nem sobrescrito

#### Scenario: explicit new session

- **GIVEN** um utilizador que pede explicitamente uma sessão nova
- **WHEN** `/new` é processado
- **THEN** a sessão anterior é limpa e uma sessão nova é criada e adoptada

#### Scenario: subsequent turn after a failed resume

- **GIVEN** um turno falhou com `session_resume_missing`
- **WHEN** o utilizador envia um novo pedido sem pedir `/new`
- **THEN** o sistema não finge continuar a sessão perdida
- **AND** apresenta o estado de resume em falta em vez de adoptar a sessão
  criada pelo harness

### Requirement: Long-session nudge claimed only after delivery and evaluated at startup

O nudge único de longa sessão MUST ser marcado (claimed) apenas DEPOIS de
`SendText` bem-sucedido; se a entrega falha, o claim MUST ser libertado (o
aviso único não se perde). A elegibilidade do nudge MUST ser avaliada no
arranque (incl. cold restart), não apenas no próximo turno activo com stats.

#### Scenario: delivery failure does not lose the one-shot nudge

- **GIVEN** um nudge elegível
- **WHEN** `SendText` falha
- **THEN** o nudge não é consumido silenciosamente
- **AND** pode ser reentregue numa tentativa posterior

#### Scenario: cold restart evaluates nudge at startup

- **GIVEN** um daemon reiniciado frio com sessão elegível
- **WHEN** o arranque é concluído
- **THEN** a elegibilidade do nudge é avaliada no arranque
- **AND** não fica dependente de um turno activo posterior com stats

### Requirement: Session touch state persists across restart

Actualizações de `lastSeen`/`cwdSeen` (touch em leituras) MUST ser persistidas
com disciplina (recomendado: persistência limitada/throttled para conter volume
de escrita, reutilizando o snapshot serializado existente); um restart após
touch sem write explícito MUST NOT perder esse estado.

#### Scenario: restart after touch without write

- **GIVEN** `lastSeen`/`cwdSeen` actualizados numa leitura sem write explícito
- **WHEN** o daemon reinicia
- **THEN** o estado actualizado é preservado

#### Scenario: touch persistence does not corrupt the snapshot

- **GIVEN** persistência de touch activa
- **WHEN** reads e writes/GC concorrem
- **THEN** o snapshot permanece consistente
- **AND** nenhuma actualização de touch é silenciosamente descartada por corrupção

### Requirement: TokenGuard state is bounded and configurable

O estado de acompanhamento por sessão do TokenGuard SHALL permanecer limitado
durante todo o uptime do daemon, sem depender de `Reset`, e SHALL preservar as
sessões usadas mais recentemente. O número de leituras consecutivas sem redução
significativa que dispara a escalada para compactação SHALL vir da policy
configurada; quando a policy não define um valor, o default SHALL ser três.

#### Scenario: Many sessions without reset stay bounded

- **WHEN** mais sessões do que o limite configurado cruzam o limiar de atenção
  sem que as antigas chamem `Reset`
- **THEN** o estado mantém-se limitado e a sessão usada mais recentemente
  continua acompanhada

#### Scenario: Policy controls the compact threshold

- **WHEN** a policy define `large_turns_before_compact` com um valor diferente
  do default
- **THEN** a escalada para compactação acontece exactamente após esse número de
  leituras consecutivas sem redução

#### Scenario: Missing threshold uses the default

- **WHEN** a configuração não define `large_turns_before_compact`
- **THEN** a policy usa o default de três leituras sem redução

### Requirement: Lifecycle decisions and notices are auditable

O runlog activo SHALL registar cada decisão de lifecycle, incluindo os caminhos
`lifecycle disabled` e `lifecycle unavailable: missing config`. O texto
sanitizado de cada aviso de lifecycle/status entregue ao utilizador SHALL ser
registado no mesmo run, com um `kind` estável, para auditoria de UX. Uma execução
superseded durante a avaliação de lifecycle SHALL ser fechada como cancelamento,
não como falha de lifecycle.

#### Scenario: Decision is recorded for every run

- **WHEN** o lifecycle é avaliado para um run, mesmo com lifecycle desactivado
  ou sem configuração
- **THEN** o runlog contém um evento `session_lifecycle` com estado, acção e
  motivo

#### Scenario: Delivered lifecycle notice is recorded

- **WHEN** um aviso de compactação, rotação, nudge de sessão longa ou provider
  sem créditos é entregue ao utilizador
- **THEN** o runlog contém o texto sanitizado e o `kind` desse aviso no mesmo
  run da decisão

#### Scenario: Superseded run is not a lifecycle failure

- **WHEN** o run é superseded enquanto o lifecycle está a ser avaliado
- **THEN** o runlog fecha o run como cancelado com `owner_lost_after_lifecycle`
  e não como falha de lifecycle

### Requirement: A10 — Per-turn lifecycle stats are observable and fail-open

O lifecycle SHALL recolher as estatísticas da sessão antes de cada query
interactiva com sessão existente, com timeout de 15s, usando-as apenas para a
decisão. A falha SHALL ser fail-open: decisão pelos sinais do store e TokenGuard
sem escalada. O runlog SHALL registar metadata limitada de tentativa, sucesso,
duração e classe de erro, nunca texto cru. `/usage` e a TUI SHALL continuar
on-demand e independentes deste caminho.

#### Scenario: Successful stats record bounded metadata

- **WHEN** um turno interactivo com sessão existente recolhe stats com sucesso
- **THEN** o evento `session_lifecycle` contém `stats_attempted=true`,
  `stats_ok=true` e `stats_ms` limitado
- **AND** não contém `stats_err`

#### Scenario: Stats failure is fail-open and redacted

- **WHEN** a recolha de stats falha ou devolve `nil`
- **THEN** a decisão usa os sinais do store, o TokenGuard não escala e o evento
  contém `stats_ok=false` com uma classe da allowlist
- **AND** o texto cru do erro fica apenas no journal, nunca no runlog

#### Scenario: UI usage remains on-demand

- **WHEN** o utilizador pede `/usage` ou abre o painel TUI
- **THEN** a recolha continua on-demand e independente da recolha por turno do
  lifecycle

### Requirement: Lifecycle stats baseline uses aggregate bounded telemetry

A linha de base de 24 a 48 horas do lifecycle SHALL ser calculada apenas de agregados do runlog existente (tentativas, sucessos, falhas por classe, latência p50 e p95 e tamanho da amostra), sem prompts, memória, caminhos ou texto cru.

#### Scenario: Valid sample is aggregated
- **WHEN** existe uma janela de 24 a 48 horas com eventos de lifecycle tentados
- **THEN** o relatório apresenta janela, tentativas, sucessos, falhas por classe, latência p50 e p95 e tamanho da amostra sem conteúdo pessoal

#### Scenario: Insufficient sample
- **WHEN** a janela contém zero eventos ou amostra insuficiente para p50 e p95
- **THEN** o relatório declara amostra insuficiente e não inventa valores nem estimativas

### Requirement: Baseline measurement is reproducible and read-only

A coleta de linha de base SHALL ser somente leitura e registrar a janela exata, a consulta e o comando reproduzível; nenhum código, schema, configuração ou dado do runlog SHALL ser alterado pela medição.

#### Scenario: Re-run over the same window
- **WHEN** a mesma consulta é executada novamente com a mesma janela e base já parada
- **THEN** os agregados são os mesmos e o banco permanece sem escrita

#### Scenario: No optimization implied
- **WHEN** a linha de base é registrada
- **THEN** a change não altera timeout, cache ou código de produção com base apenas na medição

### Requirement: LT1 — Progresso de ferramentas passivo, sem steer por contagem

O runtime MUST expor a contagem de ferramentas da execução como progresso passivo (`/status` e relatório de progresso). O runtime MUST NOT enviar aviso ao usuário nem `steer` ao modelo com base apenas na contagem de chamadas de ferramenta, nos limiares de 20, 50, 100 ou em qualquer limiar configurado. A detecção de loop por padrão, o watchdog de liveness e o cancelamento MUST permanecer ativos.

#### Scenario: execução produtiva passa de 50 ferramentas sem steer

- **GIVEN** uma execução produtiva com eventos recentes e 60 chamadas de ferramenta distintas
- **WHEN** a contagem cruza 20, 50 e 60
- **THEN** nenhum `steer` ou aviso por contagem é emitido
- **AND** a contagem atual aparece no snapshot de progresso

#### Scenario: loop repetitivo continua sendo detectado

- **GIVEN** a mesma ferramenta com a mesma entrada repetida no limiar de repetição
- **WHEN** a detecção de loop avalia a janela
- **THEN** o `steer` de loop e o evento `loop_detected` são emitidos uma vez
- **AND** nenhum aviso por contagem é adicionado

### Requirement: LT2 — Teto de segurança configurável com padrão de 120 minutos

O teto de segurança de execução MUST ser configurável, com padrão de 120 minutos, e MUST substituir o limite fixo de 30 minutos. O valor MUST ser validado na carga de configuração, com limites inferiores e superiores explícitos. O watchdog de idle e a probe de liveness MUST continuar ativos dentro do teto.

#### Scenario: execução produtiva dentro do teto não é cancelada

- **GIVEN** uma execução produtiva com 45 minutos de duração e eventos recentes
- **WHEN** o teto configurado é 120 minutos
- **THEN** a execução não é cancelada pelo teto

#### Scenario: teto configurado é respeitado

- **GIVEN** o teto configurado com valor válido diferente do padrão
- **WHEN** a execução atinge esse valor
- **THEN** a execução é cancelada com origem de teto de segurança
- **AND** a mensagem ao usuário informa o limite configurado sem dados sensíveis

#### Scenario: valor inválido é rejeitado na carga

- **GIVEN** um valor de teto fora dos limites explícitos
- **WHEN** a configuração é carregada
- **THEN** a carga falha com erro acionável que nomeia a chave e os limites

### Requirement: LT3 — Refinamento de falsos loops

A detecção de loop MUST NOT emitir `steer` para padrões legítimos de leitura e edição de arquivos diferentes. A detecção MUST continuar emitindo `steer` para repetição idêntica de mesma ferramenta e mesma entrada e para ping-pong real.

#### Scenario: leitura de arquivos diferentes não é loop

- **GIVEN** uma sequência de leituras de arquivos distintos dentro da janela
- **WHEN** a detecção avalia a janela
- **THEN** nenhum `steer` de loop é emitido

#### Scenario: repetição idêntica continua sendo loop

- **GIVEN** a mesma ferramenta com a mesma entrada repetida no limiar
- **WHEN** a detecção avalia a janela
- **THEN** um `steer` de loop é emitido

### Requirement: LT4 — Feedback temporizado e de baixo ruído

O feedback de execução longa MUST ser temporizado, com no máximo uma mensagem de progresso por intervalo configurado, e MUST NOT repetir a mesma mensagem enquanto o estado não mudar. Mensagens de liveness existentes (LT2 do watchdog) MUST permanecer como estão.

#### Scenario: progresso repetido é suprimido

- **GIVEN** uma execução longa sem mudança de estado
- **WHEN** o intervalo de feedback passa várias vezes
- **THEN** no máximo uma mensagem de progresso é enviada por intervalo
- **AND** mensagens idênticas consecutivas não são reenviadas

### Requirement: LT2 — Requisição IPC ativa não é cortada por silêncio do cliente

O servidor IPC MUST NOT cancelar uma requisição em andamento só porque o cliente ficou sem enviar dados pelo deadline ocioso. Conexões ociosas, sem requisição ativa, MUST continuar fechadas após o deadline limitado. EOF, erro de leitura, ordem de mensagens enfileiradas e cancelamento MUST manter o comportamento atual, inclusive o evento terminal de handlers request/response.

#### Scenario: execução ativa sem tráfego do cliente não é cancelada

- **GIVEN** uma requisição IPC ativa e nenhum dado do cliente além do deadline ocioso
- **WHEN** o deadline ocioso expira
- **THEN** a requisição não é cancelada por esse deadline
- **AND** a requisição termina com evento terminal

#### Scenario: desconexão com requisição ativa cancela e preserva a fila

- **GIVEN** uma requisição ativa com uma mensagem enfileirada
- **WHEN** o cliente fecha a conexão (EOF)
- **THEN** o contexto da requisição é cancelado imediatamente
- **AND** a mensagem enfileirada é preservada, não descartada silenciosamente

#### Scenario: conexão ociosa é fechada após o deadline limitado

- **GIVEN** uma conexão sem requisição ativa
- **WHEN** o deadline ocioso expira
- **THEN** a conexão é fechada

### Requirement: LT2 — SaveEditable preserva campos não editados

Salvar a configuração editável MUST preservar todo campo que não edita, incluindo `pipeline`, `security`, `session_lifecycle` e `observability`. Um salvamento que falha na validação ou não consegue ler o arquivo existente MUST deixar o arquivo inalterado.

#### Scenario: salvar campos editáveis mantém o teto configurado

- **GIVEN** um arquivo com `pipeline.safety_cap_minutes` = 240
- **WHEN** campos editáveis são salvos
- **THEN** `pipeline.safety_cap_minutes` continua 240

#### Scenario: arquivo existente inválido não é sobrescrito

- **GIVEN** um arquivo de configuração ilegível
- **WHEN** o salvamento editável é tentado
- **THEN** a operação retorna erro
- **AND** os bytes do arquivo permanecem idênticos

#### Scenario: valor de teto inválido não é gravado

- **GIVEN** um valor de teto fora dos limites explícitos
- **WHEN** o salvamento editável é tentado
- **THEN** a operação falha antes de qualquer escrita

### Requirement: LT2 — Teto verificado com relógio controlado

O disparo do teto MUST ser provado com relógio controlado, sem espera real: a execução não é cancelada antes do valor configurado, é cancelada nele com origem `max_execution_timeout`, e a mensagem ao usuário informa o limite configurado.

#### Scenario: teto dispara exatamente no valor configurado

- **GIVEN** um teto configurado e relógio controlado
- **WHEN** o relógio avança até um instante antes do teto
- **THEN** nenhum cancelamento ocorre
- **WHEN** o relógio avança até o teto
- **THEN** a execução é cancelada com origem `max_execution_timeout`
- **AND** a mensagem informa o limite configurado
