# pi-sdk-bridge Specification

## Purpose
Contrato do bridge sobre o PI SDK: instalação reproduzível da versão pinada,
runtime unificado de modelos/autenticação via `ModelRuntime`, compatibilidade
de sessões e lifecycle entre versões, preservação de ferramentas/extensões e
segurança, e entrega operacional com bundle sincronizado à fonte.

## Requirements

### Requirement: A1 — Reproducible pinned PI SDK runtime

O sistema MUST instalar e executar `@earendil-works/pi-ai` e
`@earendil-works/pi-coding-agent` na mesma versão pinada (`piSDKVersion`),
declarada em dois lugares que MUST permanecer idênticos — `bridge/package.json`
(manifest do repo) e `internal/bridge/pi_sdk.go` (pin do daemon) —, com
lockfile coerente. O runtime Node efetivo MUST satisfazer o engine publicado
pelo pacote.

#### Scenario: clean dependency installation

- **GIVEN** um checkout da change sem `node_modules` do bridge
- **WHEN** as dependências são instaladas usando o `package.json` e o lockfile
- **THEN** ambos os pacotes PI resolvem para `piSDKVersion`
- **AND** `protobufjs` resolve para versão corrigida `>=7.6.6` (7.6.5 não corrige GHSA-vr58-973w-rrxh nem GHSA-85hq-9rm8-3w8q)
- **AND** o typecheck do bridge passa

#### Scenario: daemon installation uses the same contract

- **GIVEN** o daemon precisa preparar ou reparar o bridge
- **WHEN** `EnsureBridge` grava o package template e instala as dependências
- **THEN** o template declara as mesmas versões PI de `piSDKVersion`
- **AND** o bundle pode ser construído com o Node suportado

#### Scenario: the two declarations cannot drift

- **GIVEN** um bump que altera apenas uma das duas declarações de versão
- **WHEN** os testes Go de `internal/bridge` rodam
- **THEN** `TestPiSDKVersionMatchesSourceManifest` falha
- **AND** a mensagem aponta `make sync-pi-sdk` como correção

### Requirement: A2 — Unified model/auth runtime

O bridge MUST usar `ModelRuntime` para autenticação, resolução, catálogo e
criação de sessões. `AuthStorage` não pode ser importado pelo bridge, e a
factory `createAgentSession` não pode receber `authStorage` ou `modelRegistry`.

#### Scenario: qualified model resolution

- **GIVEN** provider e model ID válidos, incluindo alias Aurelia suportado
- **WHEN** uma query cria a sessão
- **THEN** o mesmo `ModelRuntime` resolve o modelo e é passado à
  `createAgentSession`
- **AND** a sessão informa o provider/model corretos no evento `system`

#### Scenario: unknown model fails closed

- **GIVEN** um provider/model ID que não existe no runtime
- **WHEN** uma query é recebida
- **THEN** o bridge emite `error` claro
- **AND** não chama `prompt()` nem emite `result` vazio de sucesso

#### Scenario: list and query use the same catalog

- **GIVEN** `list-models` retorna um modelo autenticado
- **WHEN** o mesmo provider/model ID é usado em uma query
- **THEN** a resolução da query encontra o modelo pelo runtime
- **AND** nenhum modelo é listado apenas por uma API que a query não consegue usar

### Requirement: A3 — Session and lifecycle compatibility

O bridge MUST preservar o contrato de sessões, compaction, retries, abort,
steer, follow-up, stats e histórico para arquivos criados na versão anterior.

#### Scenario: resume a 0.79.2 session

- **GIVEN** um fixture JSONL válido criado pelo PI `0.79.2`
- **WHEN** o bridge pinado abre a sessão pelo caminho salvo
- **THEN** o session ID e o arquivo original são preservados
- **AND** mensagens, timestamps, modelo e thinking level continuam disponíveis

#### Scenario: compaction remains observable

- **GIVEN** uma sessão que exige compaction manual ou automática
- **WHEN** a compaction é executada
- **THEN** `compaction_start` e `compaction_end` continuam sendo emitidos
- **AND** stats/tokens e o resumo persistido permanecem coerentes

#### Scenario: provider failure is not reported as success

- **GIVEN** o provider termina com `stopReason=error`, error message ou zero
  tokens após trabalho alegado
- **WHEN** o prompt termina
- **THEN** o bridge emite `error`
- **AND** não emite `result` como se a resposta fosse válida

### Requirement: A4 — Tool, security and extension compatibility

O upgrade MUST preservar as ferramentas built-in, as extensions compartilhadas
e o enforcement de segurança no hook `session.agent.beforeToolCall`.

#### Scenario: security hook blocks a destructive tool call

- **GIVEN** security está habilitada com perfil que bloqueia comando destrutivo
- **WHEN** o PI tenta executar a ferramenta Bash correspondente
- **THEN** a policy Aurelia retorna bloqueio antes da execução
- **AND** existe registro de auditoria redigido

#### Scenario: extension hook is chained

- **GIVEN** uma extension instalou o hook original do AgentSession
- **WHEN** a policy Aurelia permite a chamada
- **THEN** o hook original é chamado
- **AND** uma exceção do hook não remove o cleanup nem derruba o bridge

#### Scenario: MCP/web extension remains available

- **GIVEN** os symlinks de `pi-mcp-adapter` e `pi-web-access` estão presentes
- **WHEN** o bridge cria uma sessão com allowlist não vazia
- **THEN** as ferramentas utilitárias esperadas continuam disponíveis e
  sujeitas à policy
- **AND** o relatório de tools não depende de um snapshot prematuro de
  `getActiveToolNames()`

### Requirement: A5 — Operational delivery and live validation

O bundle instalado no daemon MUST ser derivado da fonte atual e funcionar no
caminho Telegram/TUI → Go → bridge → PI sem alteração do protocolo NDJSON.

#### Scenario: source and embedded bundle stay synchronized

- **GIVEN** `bridge/index.ts` foi alterado
- **WHEN** o build do bridge é concluído
- **THEN** `bridge/bundle.js`, `internal/bridge/bundle.ts` e
  `internal/bridge/bundle.js` refletem a mesma fonte/versão
- **AND** os testes de sincronização passam

#### Scenario: live Telegram smoke

- **GIVEN** o binário foi rebuilt e o daemon foi restarted por `make deploy`
- **WHEN** uma mensagem Telegram normal, uma consulta `/model`, uma chamada
  de ferramenta e um resume são executados
- **THEN** o usuário recebe resposta correta
- **AND** os logs não mostram import error, engine mismatch, modelo não
  resolvido ou sessão perdida

#### Scenario: explicit catalog refresh

- **GIVEN** o usuário solicita refresh de modelos
- **WHEN** `list-models` executa refresh explícito
- **THEN** o catálogo é atualizado de forma observável
- **AND** falha de rede não apaga silenciosamente um catálogo utilizável

### Requirement: A6 — PI SDK follows the PI CLI with automated drift detection

O projeto MUST ter um caminho único e automatizado para acompanhar a evolução
do PI CLI, e o daemon MUST convergir para o pin instalado em `node_modules`
sem passo manual por release.

#### Scenario: one command moves the pin and proves it

- **GIVEN** o PI CLI instalado está em uma versão diferente do pin do bridge
- **WHEN** `make sync-pi-sdk` (ou `scripts/sync-pi-sdk.sh --version X.Y.Z`) roda
- **THEN** `bridge/package.json` e `internal/bridge/pi_sdk.go` ficam na nova versão
- **AND** o lockfile, `node_modules`, o typecheck, os testes do bridge, o bundle
  sincronizado e os testes Go do bridge refletem essa versão
- **AND** o script não commita nem altera `CHANGELOG.md`/`internal/version`

#### Scenario: drift is observable without writing anything

- **GIVEN** o pin do bridge difere do PI CLI instalado
- **WHEN** `make check-pi-sdk` roda
- **THEN** o comando reporta a diferença e a versão do tree do daemon
- **AND** sai com código 1 sem modificar arquivos

#### Scenario: daemon converges to the pin at startup

- **GIVEN** `node_modules` do daemon está em uma versão diferente do pin
- **WHEN** `EnsureBridge` executa no start do daemon
- **THEN** ele detecta a divergência e reinstala as dependências na versão pinada
- **AND** registra log com versão instalada, versão pinada e pacote

#### Scenario: removed SDK API fails before deploy

- **GIVEN** uma versão nova do PI SDK remove ou move uma API usada pelo bridge
- **WHEN** `npm test` do bridge roda
- **THEN** `sdk-surface.test.ts` falha apontando o símbolo ausente
- **AND** a falha acontece antes do deploy, não no daemon em produção

### Requirement: Follow-up acknowledgement is typed and validated

O bridge MUST emitir `follow_up_status` tipado para `follow-up` (texto e/ou
documento): `queued` apenas após enfileirar e `no_active_session` quando não há
sessão; falhas MUST ser emitidas como evento `error`. O caller Go MUST confirmar
a fila apenas quando `follow_up_status == "queued"` **e** `content` for
compatível; texto sozinho não é confirmação. Outros resultados MUST produzir um
desfecho acionável sem confirmação.

#### Scenario: follow-up enqueued

- **WHEN** existe uma sessão activa e o PI aceita o follow-up
- **THEN** o bridge emite `result` com `follow_up_status == "queued"` e
  `content` compatível com `follow-up queued`
- **AND** o caller pode confirmar que a mensagem entrou na fila

#### Scenario: no active session is not a queue confirmation

- **GIVEN** não existe sessão activa para a chave do pedido
- **WHEN** o comando `follow-up` é recebido
- **THEN** o bridge emite `follow_up_status == "no_active_session"` (não
  `queued`)
- **AND** o caller não envia “Adicionado à fila” nem confirma a mensagem como
  enfileirada
- **AND** o caller apresenta um erro acionável ou reclassifica o pedido como
  novo turno apenas quando o slot de execução está livre

#### Scenario: targeted follow-up mismatch is an error

- **GIVEN** um follow-up direccionado a um `target_request_id`
- **WHEN** a sessão alvo mudou, terminou ou pertence a outro cwd
- **THEN** o bridge emite `error`
- **AND** nenhum resultado de fila nem `follow_up_status == "queued"` é emitido

#### Scenario: queue rejection is an error

- **GIVEN** uma sessão activa cujo `followUp` rejeita o pedido
- **WHEN** o bridge processa o comando
- **THEN** o bridge emite `error` com mensagem redigida
- **AND** nenhum `follow_up_status == "queued"` é emitido
- **AND** o caller não confirma a mensagem como enfileirada

### Requirement: Explicit resume-missing fails without adopting a session

Quando um pedido fornece explicitamente um `session_file`/`resume` que existe
como referência mas não pode ser aberto, o bridge MUST falhar com um erro
estruturado `session_resume_missing` e MUST NOT criar nem adoptar uma nova
sessão em substituição. Criar uma sessão nova continua permitido apenas quando
o pedido não tem resume explícito ou quando a criação é pedida por uma operação
explícita de sessão nova.

#### Scenario: resume file missing

- **GIVEN** um pedido com `resume` a apontar para um ficheiro inexistente
- **WHEN** o bridge resolve a sessão
- **THEN** emite `error` com código `session_resume_missing`
- **AND** não cria uma sessão nova
- **AND** não emite eventos de uma sessão substituta

#### Scenario: resume file corrupt

- **GIVEN** um `session_file` existente mas inválido/corrompido
- **WHEN** o bridge tenta abri-lo
- **THEN** emite `error` com código `session_resume_missing`
- **AND** não apaga nem substitui o ficheiro original

#### Scenario: no explicit resume still creates a session

- **GIVEN** um pedido sem `resume` e sem continuação implícita
- **WHEN** o bridge cria a sessão
- **THEN** uma sessão nova é criada normalmente

#### Scenario: explicit new session still creates

- **GIVEN** uma operação explícita de sessão nova (`/new` ou equivalente)
- **WHEN** a sessão é criada
- **THEN** uma sessão nova é criada e adoptada, independentemente do ponteiro
  anterior

### Requirement: Provider fallback preserves the primary session

Quando um erro de provider aciona o fallback, o sistema MUST preservar a
sessão do provider principal e o seu ponteiro guardado: nem limpo, nem
reescrito, nem sobrescrito; a sessão do fallback MUST NOT ser adoptada. A
mensagem no fallback inicia uma sessão nova só para esse turno (sessões não
são portáveis entre providers); a próxima mensagem volta ao principal com
checkpoint.

#### Scenario: fallback turn then return to primary

- **GIVEN** uma sessão activa no provider principal e um erro de provider
  recuperável
- **WHEN** a próxima mensagem corre no provider de fallback
- **THEN** o ponteiro de sessão principal guardado não é sobrescrito pela
  sessão do fallback
- **AND** a mensagem seguinte volta ao provider principal com checkpoint

#### Scenario: fallback session is not adopted

- **GIVEN** um run em provider de fallback que emite `session_file` próprio
- **WHEN** o run termina
- **THEN** o ponteiro guardado do provider principal permanece intacto

### Requirement: Process-death retry preserves partial output and restarts loop safety

Quando o retry por process death retoma um run, o sistema MUST preservar o
texto `partialAssistant` já emitido antes do process death (nenhum output já
mostrado se perde) e MUST reiniciar/resetar o loop detector para o novo run —
nenhum estado de detecção do run anterior vaza para o retry, e loops no retry
são detectados independentemente.

#### Scenario: process death mid-stream preserves partial assistant text

- **GIVEN** um run com texto parcial já emitido
- **WHEN** o bridge morre a meio do stream e o retry retoma
- **THEN** o texto parcial já mostrado não se perde
- **AND** o output final não duplica nem trunca o que já foi emitido

#### Scenario: retry run starts a fresh loop detector

- **GIVEN** um run anterior com estado de loop detector
- **WHEN** o retry inicia um novo run
- **THEN** o loop detector é reiniciado para o novo run
- **AND** repetições dentro do retry são detectadas sem contaminação do run
  morto

### Requirement: Liveness probes survive ordinary stream saturation

Um `Ping` SHALL usar um slot de probe reservado, separado dos pedidos normais
e do slot de cancelamento. Com todos os slots de pedidos normais ocupados, o
`Ping` SHALL continuar a responder. Pedidos normais SHALL continuar a ser
rejeitados no limite, e o `CancelRequest` SHALL continuar disponível.

#### Scenario: Ping at the ordinary stream cap

- **WHEN** os 32 slots de pedidos normais estão ocupados e o chamador faz
  `Ping`
- **THEN** o bridge responde `pong` sem consumir um slot normal

#### Scenario: Ordinary request at the cap

- **WHEN** os 32 slots de pedidos normais estão ocupados e chega um novo pedido
  normal
- **THEN** o pedido é rejeitado com "too many active request streams"

#### Scenario: Cancellation at the cap

- **WHEN** os 32 slots de pedidos normais estão ocupados e o chamador pede
  cancelamento
- **THEN** o cancelamento continua a ser aceite no slot de controlo

### Requirement: Lower-priority dispatch has a reserved slot

O slot tracker SHALL permitir que um pedido cron ou background adquira um slot
de dispatch enquanto existe trabalho interactive ativo, desde que nenhum outro
pedido cron/background esteja ativo. Um segundo pedido de prioridade inferior
SHALL esperar. Background SHALL continuar a ceder a cron.

#### Scenario: Cron while interactive is active

- **WHEN** existe um pedido interactive ativo e chega um pedido cron
- **THEN** o cron adquire o slot reservado e é despachado

#### Scenario: Background while interactive is active

- **WHEN** existe um pedido interactive ativo, nenhum cron/background ativo e
  chega um pedido background
- **THEN** o background adquire o slot reservado e é despachado

#### Scenario: Second lower-priority request waits

- **WHEN** o slot reservado está ocupado por cron ou background
- **THEN** outro pedido de prioridade inferior espera até o slot libertar

#### Scenario: Background yields to cron

- **WHEN** existe um pedido cron ativo e chega um pedido background
- **THEN** o background espera até o cron terminar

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

### Requirement: Get-session-stats cancellation is asynchronous

O timeout de 15 segundos ou cancelamento Go de get-session-stats SHALL retornar erro de contexto ao chamador sem aguardar acknowledgement do bridge, sinalizar cancelamento assíncrono ao pedido TS correspondente e descartar resultados tardios sem emitir terminal ao pedido cancelado.

#### Scenario: Stats timeout
- **WHEN** get-session-stats excede o timeout de 15 segundos do chamador Go mesmo que o bridge não reconheça o cancelamento
- **THEN** o chamador recebe erro de contexto sem aguardar ack, o cancelamento é sinalizado ao pedido TS e um resultado posterior é descartado sem novo terminal

#### Scenario: Explicit cancellation
- **WHEN** o contexto do chamador é cancelado antes de get-session-stats terminar
- **THEN** o chamador retorna sem aguardar ack e eventos tardios do pedido cancelado não são entregues

### Requirement: Cancelled stats request prevents new work and disposes resources

Após receber cancelamento, get-session-stats SHALL impedir novo trabalho (bind de extensões, leitura de stats ou emissão de resultado) e SHALL descartar a sessão temporária já criada quando a etapa PI não abortável terminar; não se promete interromper sincronamente uma criação PI em curso.

#### Scenario: Cancel before creation starts
- **WHEN** o pedido de stats é cancelado antes de iniciar a criação da sessão PI
- **THEN** nenhuma sessão temporária é criada ou publicada

#### Scenario: Cancel during non-abortable creation
- **WHEN** o pedido de stats é cancelado durante uma etapa PI que não pode ser abortada
- **THEN** o handler não inicia bind/leitura/resultado novo, descarta a sessão quando a criação retorna e liberta o lock de criação

#### Scenario: Late result after cancellation
- **WHEN** uma leitura de stats termina depois do cancelamento do pedido
- **THEN** nenhum resultado ou erro terminal tardio é emitido para o pedido cancelado

### Requirement: PI session creation lock is always released

O bridge SHALL serializar criações de sessão PI com um lock e libertá-lo em sucesso, erro ou cancelamento; uma criação seguinte SHALL progredir e não haverá duas criações concorrentes sobrepostas.

#### Scenario: Creation failure releases lock
- **WHEN** a criação de sessão PI falha
- **THEN** o lock é libertado e uma criação seguinte prossegue sem esperar indefinidamente

#### Scenario: Creation cancellation releases lock
- **WHEN** uma criação de sessão é cancelada durante a espera ou durante uma etapa PI não abortável
- **THEN** o lock é libertado quando a criação corrente termina e a próxima criação começa após o término da anterior sem sobreposição

#### Scenario: Concurrent query and stats creation
- **WHEN** uma query e uma coleta de stats precisam criar sessão ao mesmo tempo
- **THEN** as criações são serializadas e ambas progridem sem deadlock

### Requirement: Session stats remain on-demand without cache

get-session-stats SHALL abrir ou resolver a sessão e devolver estatísticas atuais por pedido; o bridge SHALL NOT cachear resultados de stats nem reter sessão temporária entre pedidos.

#### Scenario: Sequential stats reflect current session
- **WHEN** dois pedidos de stats leem a mesma sessão em momentos diferentes em que os dados mudaram
- **THEN** cada resposta reflete a leitura do seu pedido

#### Scenario: Temporary session is disposed
- **WHEN** get-session-stats termina com sucesso ou erro
- **THEN** a sessão temporária não permanece registrada para reutilização

### Requirement: Concurrent cancellations coalesce per target and bridge instance
Cancelamentos concorrentes para o mesmo request ID alvo na mesma instância/geração de processo do bridge SHALL ser agrupados numa única operação de cancelamento. Chamadores distintos do mesmo alvo SHALL observar o mesmo desfecho confirmado, sem consumir um segundo slot de controle. Alvos distintos e o comando `abort` de sessão SHALL NOT ser agrupados.

#### Scenario: Watcher and proxy cancel the same target
- **WHEN** o watcher do pipeline e o cancelamento automático do proxy disparam para o mesmo request ID alvo na mesma instância do bridge
- **THEN** apenas um comando de cancelamento é enviado ao processo
- **AND** o slot de controle único não recusa o segundo pedido por duplicidade do mesmo alvo

#### Scenario: Concurrent callers share one confirmed outcome
- **WHEN** dois chamadores concorrentes do mesmo alvo aguardam a confirmação
- **THEN** ambos só recebem sucesso após o acknowledgement real do bridge

#### Scenario: Distinct targets and abort are not coalesced
- **WHEN** cancelamentos concorrentes visam request IDs alvo distintos
- **THEN** cada alvo recebe sua própria operação de cancelamento
- **AND** `abort` permanece um comando de sessão separado, fora do agrupamento

#### Scenario: Teardown and reuse invalidate old flights
- **WHEN** a instância do bridge é encerrada ou substituída, ou o request ID é reutilizado
- **THEN** voos antigos são invalidados e não satisfazem nem bloqueiam a nova instância/alvo
- **AND** chamadores antigos são liberados com erro, sem sucesso falso

### Requirement: Cancellation respects individual deadlines and never fabricates success
Chamadores concorrentes agrupados SHALL respeitar o deadline e o cancelamento de contexto de cada um individualmente. A operação só SHALL reportar sucesso quando o bridge confirmar o cancelamento; erro, timeout, contexto expirado ou alvo encerrado sem confirmação SHALL NOT virar sucesso, e sucesso concluído SHALL NOT ser reutilizado como cache para chamadas futuras.

#### Scenario: Short deadline does not block or fake success
- **WHEN** dois chamadores compartilham o voo de cancelamento e o deadline do primeiro expira antes do acknowledgement
- **THEN** o primeiro retorna seu erro de contexto dentro do próprio deadline, sem sucesso
- **AND** o segundo aguarda e recebe o resultado real do único cancelamento enviado

#### Scenario: Rejected or unacknowledged cancellation remains an error
- **WHEN** o bridge rejeita o cancelamento ou encerra sem acknowledgement de resultado
- **THEN** os chamadores recebem erro
- **AND** nenhum retorna sucesso por otimismo

#### Scenario: Completed success is not cached
- **WHEN** um voo de cancelamento já terminou com sucesso e uma nova chamada para o mesmo alvo ocorre depois
- **THEN** a nova chamada não herda o sucesso anterior e exige novo desfecho real do bridge

### Requirement: Intentional correlated abort is distinct from PI failure
Quando um pedido PI termina com `stopReason=aborted` após intenção explícita de aborto/cancelamento correlacionada ao mesmo pedido e sessão, o bridge SHALL tratá-lo como encerramento intencional, sem emitir erro derivado de zero tokens ou ausência de trabalho. Evidência real de erro SHALL continuar sendo reportada como erro; a única exceção, sem outra evidência de falha, é a assinatura exata `OpenAI Responses stream ended before a terminal response event` em `errorMessage`.

#### Scenario: Correlated abort during streaming
- **WHEN** um aborto intencional correlacionado ao pedido ativo faz o PI terminar com `stopReason=aborted`, sem terminal do provedor e sem trabalho contabilizado
- **THEN** o bridge não classifica o término como falha por zero tokens ou ausência de trabalho
- **AND** a query encerra com um único terminal e sem mascarar erro real inexistente

#### Scenario: Real PI error is preserved
- **WHEN** o término contém `errorMessage` fora da exceção de aborto intencional, `stopReason=error` ou outra evidência de falha real, mesmo após um aborto correlacionado
- **THEN** o bridge continua reportando erro
- **AND** não converte a falha em resultado de cancelamento intencional

#### Scenario: Uncorrelated abort keeps failure checks
- **WHEN** o PI termina com `stopReason=aborted` sem intenção de aborto/cancelamento correlacionada ao mesmo pedido e sessão
- **THEN** o término não recebe a isenção de aborto intencional
- **AND** a classificação de falha existente permanece aplicável

### Requirement: Abort and cancel converge to one terminal and one cleanup
Independentemente da ordem entre `abort` e `cancel` para o mesmo pedido/sessão, o bridge SHALL emitir no máximo um evento terminal para a query, executar o cleanup/dispose da sessão uma única vez e liberar a posse do chat e o registro ativo. Após qualquer uma das ordens, o chat SHALL aceitar uma nova query com sessão nova.

#### Scenario: Abort followed by cancel
- **WHEN** o aborto correlacionado é processado e depois um cancelamento chega para o mesmo pedido
- **THEN** a query emite um único terminal
- **AND** a sessão é descartada uma única vez e o chat aceita nova query

#### Scenario: Cancel followed by abort
- **WHEN** um cancelamento é processado e depois um aborto chega para o mesmo pedido
- **THEN** não há segundo terminal nem segundo cleanup
- **AND** a sessão substituta não é descartada e o chat aceita nova query

### Requirement: Existing stream, timeout and stats cancellation contracts remain
A coalescência SHALL NOT aumentar os limites existentes (32 slots normais, 1 slot de controle, timeouts e buffers) nem alterar o contrato assíncrono de `get-session-stats` da AUR-103: cancelamento sem aguardar ack, reserva do ID até terminal/cancelamento, descarte de resultado tardio, descarte da sessão temporária, serialização/liberação da criação PI e ausência de cache, com timeout de 15 s e fail-open do pipeline preservados.

#### Scenario: Stats timeout remains asynchronous
- **WHEN** o chamador de `get-session-stats` expira e o bridge não envia acknowledgement de cancelamento
- **THEN** o chamador retorna o erro de contexto sem aguardar o ack
- **AND** a sessão temporária é descartada, resultado tardio não é entregue e stats continuam sem cache

#### Scenario: Stream limits remain unchanged
- **WHEN** os 32 slots de pedidos normais estão ocupados e chega um novo pedido normal ou um cancelamento
- **THEN** o pedido normal é rejeitado com "too many active request streams"
- **AND** o cancelamento continua aceite no slot de controle único, sem ampliar os limites

#### Scenario: Concurrent stats cancellation preserves the reservation
- **WHEN** watcher e proxy cancelam o mesmo pedido de stats simultaneamente
- **THEN** apenas um cancelamento é enviado, a reserva do ID e o terminal único permanecem
- **AND** nenhum cache ou trabalho novo é iniciado após o cancelamento

### Requirement: Bridge query decomposition preserves protocol and extension runtime

A separação de responsabilidades da query do bridge SHALL preservar o protocolo NDJSON de comandos e eventos, a validação de requests, o estado por chat e o carregamento de tools de extensão; o build SHALL manter o PI SDK externo e o banner que garantem a resolução de módulos do SDK.

#### Scenario: Query protocol remains unchanged
- **WHEN** o bridge recebe query, cancelamento, follow-up ou steer válidos
- **THEN** os eventos e resultados emitidos mantêm os mesmos campos, correlação e terminal único

#### Scenario: Invalid request remains rejected
- **WHEN** o bridge recebe request inválido ou comando desconhecido
- **THEN** responde com o mesmo erro sanitizado sem executar o SDK

#### Scenario: Extension loading after build
- **WHEN** o bundle é reconstruído com o script do projeto e o PI SDK permanece externo com o banner de createRequire
- **THEN** as extensões do PI SDK continuam a carregar e a fonte/bundle sincronizados passam nos testes do bridge

### Requirement: Session stats failures are typed and classified
Falhas de `get-session-stats` SHALL ser erro tipado (`missing`, `unsupported`, `transient` ou `protocol`) que preserva a causa. `missing` SHALL vir somente do código `session_resume_missing` ou de conteúdo vazio, nunca de texto. Somente `transient` SHALL ser repetido, no máximo duas vezes, dentro do mesmo contexto. Conteúdo vazio SHALL NOT ser sucesso. Cache e descarte de sessão temporária permanecem.

#### Scenario: Empty stats content is not success
- **WHEN** o bridge responde `get-session-stats` sem conteúdo
- **THEN** o chamador recebe erro com kind `missing`, não `nil` sem erro

#### Scenario: Structured resume code yields missing
- **WHEN** o bridge responde `get-session-stats` com erro de código `session_resume_missing`
- **THEN** o chamador recebe erro com kind `missing`

#### Scenario: Uncoded error is not missing
- **WHEN** o bridge responde `get-session-stats` com erro sem código, cuja mensagem menciona sessão ausente
- **THEN** o chamador recebe erro com kind `protocol`, sem casar o texto da mensagem

#### Scenario: Only transient failures retry
- **WHEN** a chamada falha com timeout de transporte
- **THEN** a chamada é repetida no máximo duas vezes; uma resposta `unsupported`, `missing` ou `protocol` não é repetida

#### Scenario: Rejection without a code is protocol
- **WHEN** o bridge rejeita `get-session-stats` com erro sem código
- **THEN** o chamador recebe kind `protocol`; nenhum caminho produz `unsupported` hoje, porque o bundle é embutido e versionado com o binário Go e nenhum código novo foi adicionado

#### Scenario: Open I/O failure is not reported as missing
- **WHEN** a abertura de uma sessão explícita falha com erro de E/S (errno como `EACCES`, `EIO` ou `EMFILE`)
- **THEN** stats recebe erro `protocol` sem código `session_resume_missing`, porque a sessão pode abrir depois; a consulta mantém o código

#### Scenario: Not found or invalid session content is missing
- **WHEN** a sessão explícita não é encontrada, falha com `ENOENT` ou `ENOTDIR`, ou o conteúdo do arquivo não é uma sessão válida (não-vazio sem entradas de sessão, como cabeçalho inválido)
- **THEN** stats recebe `missing` com código `session_resume_missing`; conteúdo que não é sessão válida conta como não retomável

#### Scenario: Expired context is not retried
- **WHEN** a chamada falha com contexto expirado ou cancelado
- **THEN** a função retorna sem nova tentativa

#### Scenario: Cause remains inspectable
- **WHEN** o chamador inspeciona o erro retornado
- **THEN** `errors.As` obtém `SessionStatsError` e `errors.Is` alcança a causa original
