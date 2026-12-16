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
- **AND** `protobufjs` resolve para versão corrigida `>=7.6.5`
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
