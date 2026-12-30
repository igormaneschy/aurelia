# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [0.76.0] - 2026-12-30

### Changed
- **Long-running tasks:** Improved continuity for long-running tasks — Removed interruptions based solely on tool call counts. Added a configurable execution limit with a two-hour default. Kept connections open during long-running requests. Reduced false loop detections and redundant progress messages.

## [0.75.1] - 2026-12-30

### Changed
- **Telegram:** Rich messages show a blank line between paragraphs and keep a list close to the sentence that introduces it.
- **Telegram:** With rich messages on, chat answers are guided to use tables only for short values and to put explanations in a list below.

## [0.75.0] - 2026-12-29

### Added
- **Telegram:** Answers, `/usage` and successful scheduled job results can use Telegram's rich formatting: tables, headings, task lists, collapsible sections and code blocks. Off by default (`rich_messages`). Short plain answers do not change, and a message Telegram refuses is sent once in the current format.

### Fixed
- **Bridge:** A health check that times out while its channel is busy now reports the busy channel as the cause.

## [0.74.0] - 2026-12-29

### Added
- **Cron:** A job can be granted single MCP tools with `--mcp-server <server>/<tool>`. It then runs only those tools, and the approval card lists each one. Whole-server grants work as before.
- **Cron:** A Telegram message is sent to the job's chat when a due job does not run because its approval is no longer valid. If a group cannot be reached, it goes to the owner's private chat.

## [0.73.5] - 2026-12-29

### Fixed
- **Bridge:** Log lines, including the one written at the start of each reply, now show only the session file name, not its directory.
- **Cron:** A job left with no allowed tool is now refused before it reaches the bridge.
- **Pipeline and cron:** Building a request no longer writes into the tool deny-list shared by a profile or agent.

### Security
- **Observability:** Telegram bot tokens are now redacted from the whole log line, including nested values, field names and errors.
- **Cron:** Jobs that are not granted `WebFetch` no longer receive the `code_search`, `fetch_content` and `get_search_content` tools. Affected jobs need a new approval.
- **Chat:** Requests that are granted no tools, such as those using the `observe` profile, now get none, including MCP. Before, they received default tools.

## [0.73.4] - 2026-12-29

### Changed
- **Bridge:** Upgraded the PI SDK (`@earendil-works/pi-ai` and `@earendil-works/pi-coding-agent`) from 1.11.0 to 1.12.0, with no bridge logic changes.
- **Tests:** The bridge test suite now fails when a test file is not registered to run. Two timing-sensitive Go tests were made deterministic.

### Fixed
- **Cron:** Scheduled jobs no longer fail before starting when another bridge health check is in progress.

### Security
- **Bridge:** Updated the pinned `protobufjs` from 7.6.5 to 7.6.6 to address two moderate advisories.

## [0.73.3] - 2026-12-29

### Changed
- **Security:** The audit summary now reports which files were read, warns when a rotated copy is missing from a single-file run, and counts legacy, incompatible and truncated records separately. It adds a program by composition table and prints names outside the known lists as `other`.

### Fixed
- **Security:** The audit summary no longer prints totals when a file cannot be read completely.
- **Logging:** Session failure and rotation logs now show only the session file name, not its directory.
## [0.73.2] - 2026-12-29

### Fixed
- **Sessions:** `/usage` now distinguishes a lost session, a temporary failure and an unreadable response. It suggests `/new` only when the session cannot be resumed, without deleting the history.
- **Sessions:** Temporary failures while reading usage are retried up to two times within the existing 15-second limit.
- **Logging:** Failure logs from `/usage` and the usage panel no longer include the full session path.
- **Telemetry:** Record `session_missing` separately from `bridge_error`.

## [0.73.1] - 2026-12-28

### Fixed
- **Cron:** Approved working directories that are temporarily unavailable no longer lose the human approval grant or fall back to reduced permissions. Transient system errors defer the occurrence and keep the grant; definitive failures revoke the grant and require a new review. Due jobs are paged so deferred occurrences cannot starve healthy jobs.

## [0.73.0] - 2026-12-28

### Changed
- **Deployment:** Harden NAS deployments with atomic binary swaps,
  consistent backups, health checks, and guarded manual rollback.

## [0.72.1] - 2026-12-27

### Changed
- **Security:** Classify Bash command composition in audit logs
  and summaries without recording command arguments or changing
  enforcement behavior.

## [0.72.0] - 2026-12-27

### Added
- **Telegram:** Schedule reminders in private chats and topics. Direct requests with default permissions can start immediately. Agent-created jobs require owner approval on a persistent activation card.
- **Security:** Record blocked and would-block tool calls in a separate audit log with a summary script.

### Fixed
- **Bridge:** Apply tool policies to the names used by the PI SDK and check resolved file paths and shell commands.
- **Cron:** Preserve task text, reject expired one-shot approvals and update database triggers atomically.
- **Logging:** Redact Telegram bot tokens from logs and transport errors.

### Rollout
- Hard rules are enforced. Soft rules remain in observation pending a separate allowlist review.

## [0.71.2] - 2026-12-26

### Changed
- **macOS:** o caminho padrão das configurações do NAS passou de `~/aurelia/.env.nas` para `~/Workspaces/aurelia/.env.nas`; `AURELIA_ENV_FILE` continua tendo prioridade.

## [0.71.1] - 2026-12-22

### Changed
- **Bridge:** upgraded the PI SDK (`@earendil-works/pi-ai` and `@earendil-works/pi-coding-agent`) from 1.9.1 to 1.11.0 with no bridge logic changes; updated SDK API validation notes.
- **Bridge:** included the query modules in `tsconfig.json` so `tsc --noEmit` typechecks them.

## [0.71.0] - 2026-12-22

### Fixed
- **Runs locais (AUR-110/111):** sincroniza cancelamento e ciclo de vida — pedidos de cancelamento nunca se perdem, o estado terminal só fica visível após a bookkeeping da sessão e o shutdown aguarda todos os workers iniciados.
- **Rune (AUR-109):** eventos de conexão de epochs anteriores são ignorados e não sobrescrevem o estado online após reconexão.
- **Telegram (AUR-112/113):** o indicador de ação de chat para de iniciar notificações após a parada e mensagens de erro de comando são redigidas antes do envio.

### Changed
- **CI:** gatilhos `release.published` aposentados; macOS passa a rodar apenas em eventos de distribuição.

## [0.70.9] - 2026-12-22

### Changed
- Refactored Bridge query handling and Telegram command dispatch into focused modules, preserving existing behavior, permissions and session lifecycle. Improved embedded Bridge fallback reliability.

## [0.70.8] - 2026-12-21

### Changed
- Decomposed Rune bridge event handling into focused modules, preserving existing behavior. Added selective local validation and restricted macOS CI runners to distribution events.

## [0.70.7] - 2026-12-19

### Fixed
- Fix continuity scan return ordering to comply with static analysis without changing runtime behavior.

## [0.70.6] - 2026-12-19

### Fixed
- Fix TUI authentication over SSH tunnels when client and daemon UIDs differ.
- Prevent automated TUI tests from accessing live IPC sockets unless explicitly enabled.

## [0.70.5] - 2026-12-19

### Added
- Instrument pre-turn continuity scans with privacy-safe aggregate metrics (AUR-108).

### Fixed
- Support text and JSON logs in continuity telemetry collection, including mixed streams.
- Validate numeric bounds and calculate latency percentiles only with sufficient samples.

## [0.70.4] - 2026-12-19

### Fixed
- Move the macOS NAS tunnel socket from Caches to Application Support so cache cleanup cannot break the connection.
- Isolate TUI handler tests so they no longer recreate ~/.aurelia in the user's home directory.

## [0.70.3] - 2026-12-19

### Changed
- Migrate macOS client state, binaries, logs and socket to native Library directories.
- Move NAS tunnel configuration to .env.nas.

### Fixed
- Handle installation paths containing spaces.
- Preserve shell configuration during PATH updates.
- Support BSD and GNU stat implementations.

## [0.70.2] - 2026-12-18

### Added
- CI: workflow de staging `ci-next.yml` com seleção conservadora por impacto, agregador `ci-required` fail-closed (Rune não bloqueante), quatro jobs TUI explícitos e verificação de sincronia dos bundles JS/TS.

### Changed
- CI: `govulncheck` fixado em Go 1.27.5 e v1.11.0, `golang.org/x/net` atualizado para v0.64.0 e cache de compilação Go restaurado nos jobs novos; `gitleaks` endurecido mantendo o único job `scan`.

### Fixed
- Lint: 12 achados do golangci-lint v2.13.2 corrigidos (errcheck, staticcheck, unused), incluindo fechamento único e erro sanitizado no download de arquivos TUI e registro de falhas de persistência de sessão.

## [0.70.1] - 2026-12-17

### Fixed
- AUR-103: consultas de estatísticas canceladas deixam de esperar pela limpeza da sessão.
- Bridge: cancelamentos simultâneos do mesmo pedido compartilham um único comando. Abortos atrasados não interrompem a sessão seguinte, e o fim de stream esperado após aborto confirmado deixa de gerar falso erro do PI SDK.
- Telegram: reações são assíncronas e falhas de reação não bloqueiam respostas.

## [0.70.0] - 2026-12-16

### Fixed
- **Recuperação do bridge após compactação forçada (AUR-101).** Limpeza forçada
  aposenta o filho de forma idempotente e deixa o bridge reiniciável sem
  reiniciar o daemon; leitor antigo não afeta substituto e onDeath só dispara em
  morte inesperada.
- **Cron exclui memória durável legada (AUR-102).** System prompt de cron deixa
  de ler MEMORY.md e .md duráveis; persona e playbook intencionais preservados.
- **Continuidade e eventos confiáveis entre Telegram e Rune (AUR-104..107).**
  Evidência só no ramo ativo e janela truncada inconclusiva; snapshot de
  continuidade por turno no Telegram; /status usa DefaultCWD em DM como /memory;
  Rune invalida caches e descarta eventos antigos na reconexão, reata runs pela
  última sequência e não deixa item órfão bloquear a sessão.

## [0.69.0] - 2026-12-16

### Added
- **Continuidade de contexto entre Telegram e Rune.** Retomada confirmada por
  projeto, consumo único de handoffs e tratamento de indisponibilidade do
  ai-memory.

## [0.68.0] - 2026-12-16

### Added
- **Validação recuperável do token do Telegram no onboarding.** Validação
  assíncrona com prazo de 15 s por tentativa, cancelável sem perder o formulário,
  com mensagens sanitizadas para indisponibilidade temporária ou rejeição.

### Fixed
- **Métricas de cron por execução.** Execuções registam turnos, tokens de
  entrada/saída sem cache e versão da medição; sessões retomadas atribuem só o
  incremento verificável e registos antigos ficam com consumo desconhecido.
- **Entrega de cron separada da execução.** Saída vazia num run bem-sucedido
  fica como entrega ignorada (sem envio) mantendo o sucesso; erros de execução
  continuam a ser entregues e ausência de destino permanece `skipped`.

## [0.67.0] - 2026-12-16

### Added
- **Notificações e não lidos no Rune.** Ao concluir um run noutra sessão, o cliente
  notifica via helper macOS (`aurelia-rune-notify`) e o clique foca a conversa certa;
  não lidos persistem em `~/.aurelia/desktop-rune-state.json` e são restaurados ao
  reabrir (com reconciliação por `run_list`).
- **Uploads de imagem no Rune.** Imagens (PNG/JPEG/GIF/WebP) chegam ao daemon como
  `kind=image` e são guardadas em `<projeto>/uploads/` tal como os documentos, mantendo
  o anexo visual para o modelo.

### Fixed
- **Anexos múltiplos.** Documento + imagem no mesmo envio são ambos materializados e
  listados na nota de anexos; arquivos temporários de upload são consumidos corretamente.
- **Download de arquivo já existente.** Quando o pedido pede download de um arquivo
  citado na resposta final, o daemon regista/emite o `file_generated` nesse turno.
- **Cartões de arquivo no chat.** O cartão "Baixar" aparece só nos arquivos do turno
  atual; cartões antigos deixam o rodapé e continuam no Inspector.
- **Corrida em `localrun`.** `pruneLocked` lê `completedAt` sob lock e a extração de
  caminhos mencionados rejeita symlinks.

## [0.66.0] - 2026-12-16

### Added
- **Recuperação de entregas no Telegram.** `/status` mostra o estado da última entrega e
  oferece `/recuperar`; partes pendentes ficam em memória por até 15 min por
  usuário/chat/tópico e são reenviadas sem repetir o agente. Entrega incerta exige
  `/recuperar confirmar` por risco de duplicidade.
- **Sessões independentes no Rune.** Compositor, anexos e fila ficam por sessão; A e B
  progridem em paralelo, a fila avança item a item com destino/remover/retomar, e a
  reconexão usa `run_list`/`run_attach` pela última sequência sem novo envio. Testes do
  Rune e do cliente IPC rodam em CI macOS.

### Fixed
- **Confirmação de entrega no Telegram.** O 🎉 só aparece após todas as partes serem
  confirmadas; falha total, parcial ou incerta é registrada no runlog separada da geração,
  e o estado distingue erro de HTML (fallback legível), espera (`retry_after`) e resposta
  de rede incerta.
- **Parada e tela no Rune.** Cancelamento só é declarado após confirmação terminal da
  execução correspondente; eventos atrasados/duplicados de outra geração não sobrescrevem
  a conversa nem a edição atual.

## [0.65.3] - 2026-12-16

### Fixed
- **Downloads do Desktop preservam o destino.** O Rune grava num temporário exclusivo,
  valida sequência, tamanho e destino antes de publicar de forma atómica; falhas e
  cancelamentos deixam o arquivo anterior intacto. A confirmação com caminho e tamanho
  só aparece após o sucesso.
- **Cartão de arquivo com botão Baixar na conversa.** O Rune processa o evento `file`
  ao vivo, isola os arquivos por sessão e recarrega via `file_list` ao reabrir ou trocar
  de sessão, sem duplicar.
- **Formatação do Telegram isolada entre mensagens.** O renderer Markdown passa a usar
  um conversor por documento, eliminando a corrida de estado entre mensagens simultâneas.

## [0.65.2] - 2026-12-11

### Changed
- **PI SDK 1.9.1.** Bridge e daemon passam de `@earendil-works/pi-*` 1.8.0 para 1.9.1;
  validação estática (tsc, 211 testes do bridge, Go build/vet/test) e probe de
  instalação passaram. NAS já em 1.9.1.

## [0.65.1] - 2026-12-11

### Added
- **Desktop client in Rune (`desktop-rune/`).** New native Rust client (rune + rune-kit,
  OpenCode-style shell: sidebar, tabs, transcript, composer card, inspector) speaking the
  existing IPC protocol via `aurelia-ipc`. Live by default in windowed launches;
  `--demo` keeps the fake dataset and headless `--snap`/`--tree` stay deterministic.
  Includes per-session transcripts, attachments upload, downloads, model picker, real
  cron list/pause/resume/review/delete, ⌘K palette, slash autocomplete and prompt history.
- **`approval_recorded` in cron IPC payloads.** `/cron list` and `/cron review` now
  report whether a job is approved; approval itself remains Telegram-only by design.

### Fixed
- **Cron review in the desktop** renders a job card with the approval state and a
  copyable `/cron review <id>` command for the private Telegram chat.

## [0.65.0] - 2026-12-09

### Added
- **Group-scoped Telegram topics.** New forum topics are auto-provisioned under
  `groups/<group-slug>/topics/<slug>` with ai-memory project
  `aurelia-<group-slug>-<slug>` on `forum_topic_created`.
- **`/group init <slug>`** creates the group General project.
- **Automatic deleted-topic detection.** A silent `setMessageReaction` probe
  on the topic creation message; two failed probes clean the binding/session
  and preserve the directory.

### Changed
- **`/topic init` is idempotent** for an existing binding and refuses an
  occupied slug, so same-name topics cannot share a project.
- The NAS `aurelia-jail` forwards `AURELIA_TOPIC_RECONCILE_INTERVAL`.

### Fixed
- **Same-name topics** in one group no longer share a directory or ai-memory
  project.

## [0.64.1] - 2026-12-09

### Fixed
- **Cartões de ficheiros gerados persistentes.** Os metadados passam a ser
  gravados no runlog e o Desktop carrega `file_list` ao abrir/trocar de sessão;
  o cartão sobrevive a trocar de chat, fechar/reabrir e reattach. Ficheiros
  entretanto apagados deixam de aparecer.
- **Cartões apenas com intenção explícita.** Runs normais de código que criam
  ficheiros auxiliares já não mostram cartão; só aparece quando o pedido implica
  criar documento/ficheiro ou pedir download/envio.

## [0.64.0] - 2026-12-09

### Added
- **Downloads de ficheiros gerados no Desktop.** No fim de cada run local, o
  daemon deteta ficheiros novos/alterados no cwd do projeto e emite um evento
  `file`; o Desktop mostra um cartão com nome, tamanho e botão Descarregar.
  O download valida que o caminho pertence ao projeto/workspace, faz stream dos
  bytes em chunks e grava no destino escolhido pelo utilizador.
- **Workspace temporário para sessões sem projeto.** Sessões locais do Desktop
  sem projeto passam a usar `~/.aurelia/tmp/desktop/<chat_id>`, permitindo ao
  agente criar ficheiros que depois podem ser descarregados. O Telegram mantém
  o comportamento anterior (sem ferramentas de ficheiro sem projeto).
- **Limites de segurança do scan.** Máximo de 20 ficheiros por run, 100 MB por
  ficheiro, exclusão de `.git`, `node_modules`, `uploads` de entrada,
  symlinks e ficheiros sensíveis.

## [0.63.0] - 2026-12-09

### Added
- **Aurelia Desktop: execução por sessão, cancelamento e background.** O daemon
  gere runs por sessão (`localrun`), permite concorrência entre sessões,
  cancelamento explícito e runs que continuam após o fecho do app. O Desktop
  reata a runs activos/recentes e recebe os eventos em falta sem duplicar o
  output.
- **Upload de anexos no modo NAS.** O cliente envia imagens e documentos em
  chunks de 32 KB; o daemon materializa-os em ficheiros temporários seguros,
  copia documentos para `<cwd>/uploads/` e valida tamanho/tipo. O envio por
  caminho local mantém-se como compatibilidade.
- **Comandos e perfil no Desktop.** `/usage`, `/cron` (list/review/pause/
  resume/del), `/stop` e criação do perfil inicial sem onboarding do Telegram;
  resultados de comando podem vir em payload estruturado (`command_result`).
- **Painéis Cron e Modelos no Desktop.** Painel de cron com lista, pausar/
  retomar, apagar com confirmação e detalhes; painel de modelos com pesquisa,
  filtro por provider e seleção por botões.
- **Notificações e não lidos.** O Desktop notifica a conclusão de runs noutras
  sessões e mantém um badge de não lidos que sobrevive a reinícios; sem push
  com a app totalmente fechada.
- **Assinatura e notarização condicionadas.** `make desktop-sign` e
  `make desktop-notarize`, hardened runtime e entitlements. A notarização só
  corre quando existirem credenciais Apple Developer.

### Changed
- **Protocolo IPC extensível.** Novas mensagens para runs (`run_list`,
  `run_attach`, `run_cancel`), upload chunked, capacidades opt-in por cliente
  e campos de sequência para reattach. Clientes antigos mantêm o comportamento
  anterior.
- **Run IDs alinhados.** O pipeline aceita o run ID do chamador, pelo que o
  `run_list` e o runlog usam o mesmo identificador e não duplicam runs.

### Fixed
- **Cancelamento antes do arranque.** Um cancelamento pedido na janela entre o
  `Start` e a criação do contexto é agora respeitado.
- **Estado de não lidos no primeiro arranque.** Runs históricos não são todos
  marcados como não lidos; o baseline é registado na primeira abertura.

## [0.62.1] - 2026-12-09

### Fixed
- **Cron: retomar jobs e status de `once` encerrados.** Jobs de execução única
  já concluídos não aparecem mais como "pausados": o menu os marca como
  encerrados e explica que é preciso criar um novo `/cron once`. Retomar um
  job recorrente sem `next_run_at` recalcula o próximo run; retomar um `once`
  concluído falha com mensagem clara e não o ativa.

## [0.62.0] - 2026-12-09

### Added
- **Menu de gestão de cron no Telegram.** `/cron` e `/cron list` abrem um menu
  inline owner-scoped com paginação e detalhe por job. O detalhe mostra status,
  agenda, aprovação, MCP, memory admin, diretório e prompt, e oferece botões
  para pausar/retomar, revisar (privado), revogar (privado), excluir com
  confirmação, atualizar, voltar e fechar. Os callbacks usam um token curto
  escopado ao owner; criação e edição continuam via `/cron add`, `/cron once`
  e CLI.

## [0.61.0] - 2026-12-09

### Added
- **Paridade de ferramentas do cron com o chat.** Jobs podem receber um grant
  explícito de MCP por servidor (`--mcp-server`/`--mcp-servers` ou
  `mcp_servers` do agente agendado) e opt-in de memory admin. O runtime usa o
  mesmo `BuildSecurityContext` do chat; o bridge bloqueia servidor fora da
  allowlist, chamadas sem servidor, ações mutáveis, cancelamento de task e
  tools `mcp__*`/scripts. A revisão exibe servidores, hash da configuração e
  memory admin; o hash dos entries permitidos entra no fingerprint do request.

### Changed
- **BREAKING: aprovações de cron invalidadas na migração.** A primeira abertura
  do store apaga as aprovações gravadas sob a superfície antiga
  (`cron_schema_migrations` v1) e os jobs voltam a `review-pending`. Os
  fingerprints de definição e de request passam à versão 2; mudanças no
  `mcp.json` dos servidores permitidos exigem nova revisão.

## [0.60.0] - 2026-12-09

### Added
- **Paridade Desktop — identidade e sessões frias (AUR-014/015).** O Desktop
  passa a ler sessões com o `PersonaUserID` canónico. O aviso de retoma do
  Telegram deixa de notificar IDs locais (TUI/Desktop) e o Desktop mostra um
  banner informativo quando a sessão seleccionada está interrompida/fria, sem
  retoma automática.

## [0.59.3] - 2026-12-09

### Added
- **Telemetria da recolha de stats por turno (AUR-005).** O evento
  `session_lifecycle` regista `stats_attempted`, `stats_ok`, `stats_ms` e
  `stats_err` (allowlist), permitindo medir o custo do `get-session-stats`
  antes de otimizar. A recolha continua fail-open e separada do `/usage` e do
  painel TUI.

## [0.59.2] - 2026-12-09

### Fixed
- **Auditoria de lifecycle no runlog (AUR-045).** As decisões de lifecycle,
  incluindo `lifecycle disabled` e config ausente, ficam no runlog; o texto
  sanitizado dos avisos entregues ao utilizador (compactação, rotação, nudge de
  sessão longa, provider sem créditos) é gravado com `kind` estável. Um run
  superseded durante o lifecycle passa a fechar como `RunCanceled`/
  `owner_lost_after_lifecycle`, não como falha de lifecycle.

## [0.59.1] - 2026-12-09

### Fixed
- **Estado do TokenGuard limitado e limiar configurável (AUR-006).** O tracking
  por sessão deixa de crescer indefinidamente: o mapa é limitado a 256 entradas
  e despeja a sessão usada há mais tempo. O número de leituras consecutivas sem
  redução que dispara a compactação passa a vir de
  `session_lifecycle.large_turns_before_compact` (default 3).

## [0.59.0] - 2026-12-09

### Changed
- **PI SDK 1.6.1 → 1.8.0.** O bridge do daemon passa a usar a versão 1.8.0 do
  `@earendil-works/pi-ai` e `pi-coding-agent`, disponível no npm. O catálogo do
  `/model` passa a refletir o SDK 1.8.0 e o daemon reinstala `node_modules` no
  primeiro arranque. Typecheck, testes do bridge e testes Go do bridge passam.

## [0.58.1] - 2026-12-09

### Fixed
- **Refresh de modelos no Telegram.** O botão "Atualizar modelos" do `/model`
  passa a usar o mesmo orçamento de 30s do menu inicial, envia o resultado numa
  mensagem nova (em vez de editar a mensagem do callback) e regista falhas no
  journal. Isto evita o botão falhar em silêncio e dá tempo ao refresh do bridge.

## [0.58.0] - 2026-12-09

### Changed
- **Prioridade e liveness do cron (AUR-026/027).** O bridge reserva um slot de
  dispatch para uma única operação cron/background enquanto há trabalho
  interactive ativo; um segundo pedido de prioridade inferior espera e
  background continua a ceder a cron. O runtime de cron faz um ping de liveness
  (30s) antes de preparar/aprovar/executar e não repete automaticamente um run
  após o dispatch: falhas ficam registadas, jobs recorrentes tentam no próximo
  agendamento e jobs `once` exigem nova aprovação.

## [0.57.7] - 2026-12-09

### Fixed
- **Erros terminais do bridge sanitizados (AUR-039 residual).** O caminho de
  erro terminal deixa de enviar o texto cru do provider/JSON ao chat; passa a
  enviar uma mensagem segura por categoria (ou genérica) e mantém o detalhe
  redigido no journal/runlog para diagnóstico.

## [0.57.6] - 2026-12-09

### Changed
- **Concorrência limitada no scheduler de cron (AUR-024).** Até dois jobs
  devidos correm em paralelo; um terceiro espera por um slot. O lock por jobID
  continua a impedir execuções duplicadas e os erros de persistência são
  agregados no fim do lote. O timeout de 30 minutos por job não muda.

## [0.57.5] - 2026-12-08

### Fixed
- **Prune periódico do runlog (AUR-036).** O runlog passa a aplicar a retenção
  no arranque e depois diariamente enquanto o daemon corre. Runs `running` e
  runs dentro da janela são preservados; `observability.retention_days: 0`
  continua a desativar o prune automático.

## [0.57.4] - 2026-12-08

### Fixed
- **Liveness probes sob saturação de streams (AUR-040).** O `Ping` passa a usar
  um slot de probe reservado, separado dos 32 streams normais e do slot de
  cancelamento. Com todos os streams normais ocupados, o `Ping` continua a
  responder; pedidos normais continuam limitados e o cancelamento permanece
  disponível.

## [0.57.3] - 2026-12-08

### Fixed
- **Erros desconhecidos sem detalhe cru no chat (AUR-039).** O fallback do
  classificador deixa de interpolar o texto cru do provider na mensagem ao
  utilizador; o detalhe redigido é registado no servidor para diagnóstico. As
  categorias conhecidas mantêm as mensagens acionáveis.

## [0.57.2] - 2026-12-08

### Fixed
- **Hardening de runtime (AUR-033/037/038).** O proxy de eventos do bridge e o
  drain de erro passam a terminar com o contexto da query, sem goroutines
  bloqueadas quando a origem nunca fecha ou o consumidor deixa de ler. A config
  é gravada por ficheiro temporário + rename atómico (0600), e `Load` não
  reescreve um ficheiro já normalizado. O logger estruturado arranca logo após
  o carregamento da config e as linhas legacy de `log` passam pelo handler
  configurado com `component=legacy_log`.

## [0.57.1] - 2026-12-08

### Fixed
- **Recuperação de execuções de cron após restart (AUR-034).** O scheduler
  grava uma execução `running` antes do despacho e atualiza a mesma linha no
  fim. No arranque, execuções `running` de um processo anterior passam a
  `interrupted`: jobs `once` ficam desativados e não voltam a correr, jobs
  recorrentes mantêm o próximo agendamento. Se a aprovação for revogada depois
  do registo provisório, a linha é removida. O `KillMode=mixed` do systemd foi
  testado e rejeitado; o ai-jail continua a cortar o cgroup no restart, mas o
  estado é recuperado no boot seguinte.

## [0.57.0] - 2026-12-08

### Added
- **Resiliência do runtime de cron (AUR-025/029/030/031/032).** O scheduler
  passa a isolar falhas de persistência por job e a continuar o lote, com erro
  agregado no fim. A entrega fica separada da execução em
  `cron_executions.delivery_status`/`delivery_error` (`success`, `failed`,
  `skipped`), com migração aditiva. A resolução de IDs por prefixo fica
  escopada ao dono em `delete`/`pause`/`resume` e no CLI. O cancelamento de uma
  execução envia `CancelRequest` best-effort ao bridge, evitando execuções
  órfãs, e um `cwd` aprovado inválido falha fechado com `ErrApprovalRequired`.

### Fixed
- **Shutdown do scheduler de cron.** O daemon passa a aguardar o scheduler
  gravar o estado terminal (`interrupted`/`failed`) antes de fechar o store
  e o bridge, com timeout de dez segundos.

## [0.56.0] - 2026-11-28

### Added
- **Revisão e autorização de execuções do cron (AUR-028).** Jobs do cron
  passam a exigir aprovação humana em conversa privada do Telegram
  (`/cron review <id>`), vinculada ao dono, à definição, ao modelo/provider e
  às permissões efetivas, com token de uso único e expiração de cinco minutos;
  `/cron revoke` remove a autorização. Jobs não aprovados, legados e `once`
  vencidos permanecem `review-pending` sem execução nem entrega; MCP e
  ferramentas desconhecidas ficam bloqueadas. O CLI exige dono e não aprova;
  agentes agendados usam o dono padrão. `docs/CRON_APPROVAL.md` documenta o
  fluxo e os limites.

### Changed
- **Schema do cron com aprovação persistida.** Novas tabelas de aprovação,
  revisão de review e dispatch claim, mais `definition_revision` para separar
  edição de definição de re-aprovação. A migração preserva jobs existentes como
  não aprovados, sem apagar nem executar automaticamente.

## [0.55.7] - 2026-11-28

### Fixed
- **Consistência de estado da sessão (AUR-004/007/009/010).** O fallback de
  provider não substitui mais o ponteiro primário da sessão — inclui o retry de
  visão e a recuperação após morte do processo. O retry preserva o texto parcial
  já transmitido e instala um detector de loop novo. Toques em
  `lastSeen`/`cwdSeen` passam a ser persistidos de forma coalescida, com flush
  no shutdown. O nudge de sessão longa só é consumido após entrega bem-sucedida
  e é reavaliado uma vez no boot. Sem migração de schema nem mudança no NDJSON
  do bridge.

### Changed
- **Deploy passa a ser exclusivamente no NAS.** `make deploy` compila o binário
  Linux, envia por SSH e reinicia `aurelia.service` (systemd user); os alvos
  locais de launchd foram removidos. O upload usa pipe no stdin do SSH porque o
  SFTP do NAS enxerga outro namespace de arquivos. Documentação e instruções do
  agente (`AGENTS.md`, `CLAUDE.md`) alinhadas.

## [0.55.6] - 2026-11-27

### Changed
- **Integridade de continuidade de sessão (AUR-001/002/003).** Estado de
  recuperação do último run passa a ser por utilizador
  (`runlog.LatestForUser`): num chat/tópico partilhado, o checkpoint de um
  utilizador nunca entra no prompt, `/status` ou painel Desktop de outro, e
  linhas antigas sem `user_id` nunca são atribuídas a ninguém. Follow-up
  concorrente (texto e/ou documento) só é confirmado como enfileirado quando
  o bridge devolve o novo `follow_up_status=queued` com conteúdo compatível;
  `no_active_session` devolve `ErrNoActiveSession` com aviso acionável e sem
  falsa confirmação. Resume explícito em falta/corrompido falha com o erro
  estruturado `session_resume_missing`: nenhuma sessão nova é criada ou
  adoptada, o ponteiro anterior é preservado e a resposta distinta oferece
  `/new`. Campos tipados `follow_up_status` e `code` no NDJSON com allowlist
  em ambos os lados; bridge bundle reconstruído e sincronizado.

## [0.55.5] - 2026-11-27

### Changed
- **Revisão geral documentada e planejamento organizado.** Adiciona
  `.specs/project/REVIEW_2026_11.md` com 47 achados rastreáveis, alinha
  roadmap/arquitetura e specs antigas, e cria a change
  `session-continuity-integrity` para AUR-001/002/003. Sem mudança de código ou
  comportamento runtime.

## [0.55.4] - 2026-11-27

### Changed
- **Runbook do NAS atualizado para o estado de 2026-11-27.** A matriz de
  versões e a seção 9 passam a refletir Aurelia v0.55.3, PI SDK 1.6.1,
  pi-web-access 0.48.0, ai-memory 3.6.3, ai-jail 3.7.1 e bubblewrap 0.8.0. A
  nova seção 20 registra os upgrades, backups, migrações V102–V115 do
  ai-memory e a validação live do Telegram.

## [0.55.3] - 2026-11-27

### Changed
- **PI SDK 1.5.0 → 1.6.1** (`@earendil-works/pi-ai` e
  `@earendil-works/pi-coding-agent`), alinhando o bridge ao PI CLI oficial
  atual. Os demais pacotes `@earendil-works/*` acompanham em lockstep
  (`pi-agent-core`, `pi-codemode`, `pi-mcp`, `pi-schema`, `pi-telemetry`,
  `pi-tui`). O SDK continua externalizado, então o bundle não muda; no primeiro
  start após o deploy o `EnsureBridge` reinstala o `node_modules` em 1.6.1.
- **Validação da API registrada para 1.6.1**: typecheck, 179 testes do bridge,
  `go build`/`vet`/testes (27 pacotes) e `make check-pi-sdk` em sincronia. As
  mudanças incompatíveis do intervalo (grep callbacks, `render()` readonly,
  settings de notices) não cruzam a fronteira do bridge; detalhes em
  `docs/pi-sdk-api-validation.md`.

## [0.55.2] - 2026-11-27

### Fixed
- **Fotos grandes do Telegram voltam a ser aceitas.** Quando o pedido
  serializado ultrapassa o limite de 256 KB do transporte NDJSON do bridge, as
  imagens anexadas são reduzidas (qualidade JPEG e, se preciso, dimensões via
  box-average) antes do envio — no turno principal, em `steer` e em
  `follow-up`. Imagens que já cabem e formatos sem decoder na stdlib (WEBP)
  passam intactos.
- **Requisição acima do limite não tenta fallback inútil.** O pipeline agora
  classifica `ErrRequestTooLarge`, responde com orientação para reduzir a
  imagem/dividir a mensagem e não reenvia o mesmo payload a outro provider.
- **Comandos de metadados não transportam opções pesadas.**
  `get-session-stats` e `get-session-history` descartam imagens inline e system
  prompt, evitando estourar o limite de transporte em chamadas de lifecycle.

### Changed
- Lições do repositório migradas para o ai-memory; `.opencode/lessons/` foi
  removido. Codegraph MCP habilitado para o projeto.
- Runbook do NAS ganhou a seção 19, registrando a resolução do gap de chave STT
  (Groq) em 2026-11-17.

## [0.55.1] - 2026-11-11

### Removed
- **Higiene do repositório local.** O binário compilado `aurelia-tui` (20 MB,
  Jun 29) não é mais versionado — entrou no git por acidente; `/aurelia-tui`
  entrou no `.gitignore` e a linha duplicada de `.aurelia/` foi deduplicada.
  Artefatos gerados da árvore de trabalho (`dist/`, `bin/`, `build/`,
  `aurelia`/`*.test` na raiz, `desktop/target|dist`, `desktop/src-tauri/gen`,
  `.DS_Store`, backups `*.bak-*`, o diretório literal `~/` e o `.aurelia/`
  local com nota obsoleta da v0.18.0) foram movidos para a Lixeira — o único
  arquivo versionado afetado é o binário acima.

## [0.55.0] - 2026-11-08

### Added
- **NotebookLM / Gemini Notebook MCP on the NAS.** A lazy stdio MCP server
  (`notebooklm-py` 0.8.6) exposes read-only notebook/source listing and reading,
  cited chat, Studio status and prompt suggestions through the PI MCP adapter.
  Authentication uses a master-token profile; the adapter allowlist exposes
  only 11 read-only tools, and `~/.notebooklm` is treated as a sensitive path.
- Runbook `docs/NOTEBOOKLM_MCP.md` covering dedicated/personal account
  trade-offs, master-token setup, the adapter-level allowlist, security
  boundaries, migration to a dedicated account and troubleshooting.

## [0.54.1] - 2026-11-08

### Fixed
- **Desktop named sessions no longer inherit DM memory.** A session without
  `/cwd` no longer receives the profile DefaultCWD, the `personal/aurelia`
  working set or the DM handoff; chat mode uses the neutral
  `personal/aurelia-chat` scope with handoff/recovery delivery disabled.
- Typed `/new` in the desktop composer is routed as a reset command, and
  `/new` is also a TUI alias for `/reset`.
- `/reset` clears the latest run checkpoint and cancels pending handoffs, so a
  cold-start prompt cannot re-inject the discarded conversation.
- Creating or deleting a named desktop slot clears stale PI session, cwd and
  project-binding state before the slot is reused.

## [0.54.0] - 2026-11-08

### Changed
- **ai-memory is the only durable memory backend.** Aurelia injects a bounded
  project working set from `memory_briefing`/`memory_read_page`; the Pi
  extension owns handoff, session capture and the post-compaction anchor.
- `/reset` clears the PI session and cancels pending ai-memory handoffs; `/cwd`
  resets the PI session when the conversation moves to another project.
- `/memory` reports ai-memory project pages/observations/sessions/handoffs.
  `/reset` is listed in `/help` and the Telegram slash menu.

### Removed
- continuity store, prompt lifecycle and reset/cold patches.
- `cwd_overlay`/`topic`/`user_global` layers, memory directories and bootstrap.
- memoryux, Dream/Nudge memory extraction and `/memory checkpoint`.
- legacy multi-user/context-memory/cwd-overlay migration commands.
- `memory_provider`/`AURELIA_MEMORY_PROVIDER` selector; ai-memory is
  unconditional.

### Migration
- 23 legacy pages imported into the personal ai-memory with tag `legacy-import`;
  originals untouched. Pre-import and pre-removal backups are retained.

## [0.53.0] - 2026-11-07

### Added
- **Assistente pessoal no NAS** — execução nativa Linux como serviço systemd
  de usuário, com ai-jail, ai-memory pessoal separado do ambiente de coding e
  importação seletiva de 15 páginas. O Telegram passou a ser atendido
  exclusivamente pelo NAS; o Mac foi parado e desabilitado, sem retorno
  automático.
- **Tópicos isolados no Telegram** — `/topic init <slug>` normaliza o nome,
  cria `<default_cwd>/topics/<slug>`, grava o marker `.ai-memory.toml` e o
  binding do tópico, com validação contra path traversal e operação idempotente.
- **Desktop no modo NAS** — o cliente no Mac acessa o daemon pelo túnel SSH
  streamlocal sobre Tailscale em `~/.aurelia/nas.sock`, mantido por launchd.
  O app escolhe o socket pelo marcador, envia `user_id=0` (persona canónica) e
  preserva o namespace de sessões da TUI; o cliente TUI fica desativado.
- Runbook `docs/NAS_OPERATIONS.md` com operação, backup, tópicos, desktop e
  matriz de memória compartilhada; README/desktop docs e OpenSpec atualizados.

### Changed
- Daemon: flags `AURELIA_ENABLE_TELEGRAM`/`AURELIA_ENABLE_CRON` para staging e
  operação offline, sem polling nem `SetCommands` quando desativadas.
- Bridge: aguarda o registro das tools de extensão antes do primeiro turno e
  preserva a instalação real dos pacotes PI com dependências transitivas.
- Instalador systemd fail-closed, launcher ai-jail root-owned e env do jail
  encaminhado; lock de instância flock-first e resistente a symlink.
- Desktop: seleção de `nas.sock`/`aurelia.sock`, identidade remota via persona
  e documentação da memória compartilhada por cwd e das camadas não
  compartilhadas (transcript, continuity, `topic`, binding, lista, modelo).

### Fixed
- Deadlock do bot em modo offline; lock seguindo symlink; fallback inseguro do
  instalador; env não encaminhado; dependências ausentes do pi-web-access.
- Desktop: o usuário remoto era rejeitado por enviar o UID local do Mac; agora
  a identidade é resolvida no daemon sem afrouxar a checagem de peer UID.

### Security
- `sshd` do NAS com `AllowTcpForwarding local` e
  `AllowStreamLocalForwarding yes`; sockets 0600, sem porta TCP pública,
  `StrictHostKeyChecking=yes` e a chave existente via keychain.
- ai-jail com mapa de `$HOME`, rede permitida e negação de `.ssh`, `.config`,
  `.docker`, ai-memory db/wiki/raw e diretórios de serviço.

### Validation
- `go build ./...`, `go vet ./...` e `go test ./... -short -count=1` (todas as
  packages) passaram após o rebase em `main` v0.52.0.
- Bridge: typecheck e 177/177 testes. Desktop: 5+1 testes Rust,
  `svelte-check` 0 erros e build Tauri debug.
- Live: Telegram run 17 no NAS, sem 409; desktop online via `nas.sock`;
  reconexão do túnel e IPC `sessions`/`history`/`project_state` com
  `user_id=0` validados.

## [0.52.0] - 2026-11-07

### Added
- Telegram: documentos preservados no projeto e entregues ao agente por caminho,
  sem extração automática. Word, Excel, PowerPoint, PDF e outros formatos são
  guardados em `<projeto>/uploads/`; o agente recebe o caminho exato, nome
  original, tamanho e legenda e decide como ler o arquivo com suas ferramentas.
  Requer projeto ativo, respeita o limite de 25 MB e mantém o arquivo disponível
  nos próximos turnos. A entrega concorrente valida execução/projeto no bridge
  e só confirma sucesso quando o SDK realmente enfileira o documento.

## [0.51.0] - 2026-11-06

### Upgraded
- **PI SDK 1.0.4 → 1.5.0** (`@earendil-works/pi-ai` e
  `@earendil-works/pi-coding-agent`), alinhando o bridge ao PI CLI instalado
  (1.5.0) e ao `latest` do npm. O pin duplo (`bridge/package.json` +
  `internal/bridge/pi_sdk.go`) foi movido pelo `make sync-pi-sdk`; o daemon
  reinstalou a árvore e rebuildou o bundle no primeiro start.
- Nenhum breaking change cruza o bridge: ele não define tools próprias, não
  instala handlers `before_agent_start`/`before_provider_headers` e não gerencia
  themes. As mudanças de 1.2.0 (schema de themes, união de `before_agent_start`,
  remoção do stack experimental e da dependência `chord`) e de 1.5.0 (validação
  de tool args em `pi-schema`, remoção do exemplo sandbox) ficam fora do
  caminho usado pelo daemon.
- Validação: typecheck, 170 testes do bridge, probe de instalação do daemon,
  `go build`/`go vet`/`go test ./... -short` e validação live no daemon
  (dois turnos, `/model` e tool call `mcp`). Evidências em
  `docs/pi-sdk-api-validation.md`.

## [0.50.0] - 2026-11-06

### Added
- **Aurelia Desktop** (`desktop/`): cliente local em **Tauri 2 + Svelte 5**
  que fala com o daemon existente pelo socket Unix `~/.aurelia/aurelia.sock`.
  Compartilha as sessões da TUI (`tui_sessions.db`) — uma conversa começada no
  terminal continua no app e vice-versa — com histórico da sessão PI, streaming
  em tempo real, markdown/blocos de código, anexos (seletor e drag-and-drop),
  `/cwd` e painel de estado do projeto, catálogo e troca de modelo, `/status`,
  `/agents`, `/help`, `/reset`, cancelamento da resposta e
  criar/renomear/eliminar sessões. Não há segundo agente nem segunda base de
  sessões.
- `desktop/crates/aurelia-ipc`: cliente Rust independente do Tauri (tipos do
  protocolo, conexão Unix, leitura de eventos, cancelamento) com testes contra
  um socket falso e um `probe` contra o daemon real.
- `make desktop-dev|desktop-build|desktop-build-debug|desktop-check|desktop-clean`
  e `make install-desktop`; o atalho `aurelia-desktop` (escrito em
  `~/.aurelia/env`) constrói o cliente na primeira execução, lança-o destacado
  do terminal e grava a saída em `~/.aurelia/logs/aurelia-desktop.log`.

### Fixed
- Respostas longas apareciam cortadas na TUI e no desktop: o histórico do
  bridge limitava cada mensagem a 400 runes. O limite subiu para 6.000 runes
  por mensagem e 192K por payload, mantendo-se abaixo do cap de 256K do lado Go
  (e do teto de 10 MB da linha NDJSON), com o JSON sempre válido.
- Um erro de IPC não fechava o request: os handlers da TUI emitiam
  `event_error` sem `stream_end`, e o cliente desktop ficava preso em
  "A carregar histórico…" ao abrir uma sessão que já não existia. Agora todo
  erro é seguido do evento terminal.
- `/reset` (Telegram, TUI e desktop) limpava a sessão PI mas não o contexto de
  continuidade (último intent, último sumário, checkpoint, project work state);
  a primeira mensagem depois do reset herdava a conversa anterior. O reset
  agora zera esse estado e não injeta contexto até a conversa produzir estado
  novo.
- Desktop: loop infinito de microtasks no autoscroll que prendia o `WebContent`
  a 100% de CPU e impedia a UI de montar; troca de sessão travada no loading;
  expansão de markdown congelando a janela; bolha do assistant vazia em
  respostas curtas; Enter sem efeito por store usado sem `import`; sessão
  aberta no topo em vez da última mensagem.
- `make install-desktop` procurava o bundle release em
  `desktop/src-tauri/target/`, mas o workspace Cargo usa `desktop/target/`; a
  cópia do `.app` para `~/Applications` nunca acontecia.

### Changed
- Perfil `dev` do desktop com `debug = "line-tables-only"`: mantém stack traces
  com ficheiro/linha e reduz os artefactos de build a ~1/3 do tamanho.

## [0.49.0] - 2026-10-07

### Upgraded
- **PI SDK 0.86.0 → 1.0.4** (`@earendil-works/pi-ai` e
  `@earendil-works/pi-coding-agent`), alinhando o bridge com a versão mais
  recente do PI CLI. Novos recursos incluídos:
  - `pi-ai` 1.0.4: types `ImageContent`/`TextContent`, provider APIs atualizadas
  - `pi-coding-agent` 1.0.4: `createAgentSession`, `SessionManager`, `ModelRuntime`
- 169 testes do bridge passando, todos os testes Go passando
- Bundle.js rebuildado (95.4kb)
- `pi_sdk.go` pin sincronizado
- E2E test validado: run `bb51ef59` completed em 2m16s

## [0.48.1] - 2026-10-02

### Fixed
- Imagens do Telegram enviadas com sessão ocupada eram enfileiradas como
  texto puro (`follow-up`/`steer` sem anexos) e o modelo respondia "a imagem
  veio vazia". Anexos agora trafegam em todos os caminhos concorrentes até o
  PI SDK (`session.steer/followUp` com blocos de imagem).
- Retry transparente de visão: se o modelo principal recusar a imagem em
  runtime ("não consigo ver", "I can't see images", ...), o turno é
  reemitido uma vez com `vision_model`/`vision_provider`, sem mensagem
  visível; a recusa original só aparece se o fallback também falhar.
- Timeout do sumário progressivo de 10s para 60s: contra modelos locais
  lentos (first chunk em 6-9s) todo sumário falhava deterministicamente
  ("no result from bridge").

## [0.48.0] - 2026-09-20

### Added
- PI SDK pinado em **0.86.0** (`@earendil-works/pi-ai` e
  `@earendil-works/pi-coding-agent`), acompanhando o PI CLI instalado. O pin é um
  valor único (`piSDKVersion` em `internal/bridge/pi_sdk.go`) do qual o template
  do daemon é montado; `TestPiSDKVersionMatchesSourceManifest` falha se
  `bridge/package.json` e o Go divergirem.
- `make sync-pi-sdk` move os dois pins para a versão do PI CLI e roda
  `npm install`, typecheck, testes do bridge, rebuild do bundle e testes Go —
  pronto para revisão, sem commit e sem bump de release. `make check-pi-sdk`
  reporta drift sem escrever nada (exit 1).
- `bridge/sdk-surface.test.ts` afirma os entry points do SDK que o bridge
  importa, o `ModelRuntime.create()` offline e o caminho
  `dist/core/http-dispatcher.js`: um bump que remova ou mova API falha em
  `npm test`, não no import do daemon em produção.
- `TestEnsureBridgeInstallProbe` (opt-in) exercita o caminho real de instalação
  do daemon: instalação limpa, reparo de drift e rebuild por hash stale.

### Fixed
- O daemon rodava PI SDK **0.82.1** enquanto o repo pinava 0.84.4: o pin existia
  só em `bridge/package.json` e `EnsureBridge` rodava `npm install` apenas
  quando `node_modules` não existia, então nenhum bump de versão chegava ao
  daemon. Agora ele compara a versão instalada com o pin, loga o drift, remove
  `node_modules/.package-lock.json` (que faz o npm considerar uma árvore antiga
  como correta sem relê-la) e reinstala no start.
- Validação live: no primeiro start após o deploy o daemon logou
  `PI SDK version drift — reinstalling … installed=0.82.1 pinned=0.86.0`,
  reinstalou e rebuildou o bundle em ~6s; o restart seguinte não alterou nada
  (convergência idempotente). No Telegram passaram uma mensagem normal, um resume
  de sessão (64.365 tokens de input, histórico restaurado), chamadas de
  ferramenta (`mcp` e `memory_status`, com `decision=allow` na auditoria de
  security) e `/model` — cujo refresh de rede reescreveu `models-store.json` com
  645 modelos em 11 providers e ETag por provider. Paridade de catálogo
  247/247 contra `pi --list-models`. Sem import error, panic ou modelo não
  resolvido. Detalhes em `docs/pi-sdk-api-validation.md`.

## [0.47.0] - 2026-09-11

### Added
- Prefill do provider deixou de ser confundido com stall do modelo: o Bridge
  acompanha o turno (`turn_start` → primeiro chunk) e emite `provider_wait`
  (progresso live-only, a cada 15s) enquanto o provider não devolveu o primeiro
  chunk — nunca stall/steer. Evidência: num modelo local a ~500 tok/s, prefill de
  28k levava 52s, 92k levava 185s e uma sessão de 366k ~4min; cada janela dessas
  disparava stall + steer, e o steer urgente do run do Telegram de 11/09 19:49
  chegou depois da escrita da memória já concluída, comprando um turno duplicado
  (a mesma resposta duas vezes, cada uma pagando prefill completo).
- `provider first chunk after Xs` mede a latência do provider por request; os
  logs passam a distinguir "provider wait" de "streaming stall".

### Changed
- Telegram e TUI mostram "⏳ Aguardando o modelo há 2m10s" durante o prefill em vez
  de copy de dificuldade; o stall priority reporter segura essa linha contra os
  re-beats do heartbeat.
- `provider_wait` conta como atividade para o watchdog de idle (probe do Bridge,
  timeout HTTP idle de 5min do SDK e cap duro de 30min seguem como tetos).
- Depois do primeiro chunk a escada histórica 60s/120s permanece intacta.

### Fixed
- Validação live do caso que falhava: um prefill de **123s** (acima dos dois
  degraus antigos) produziu zero `stall`, zero `steer`, zero turnos sintéticos no
  histórico — antes gerava 2 stalls + 2 steers + "Continue please…" e "Stop your
  current activity…" injetados como mensagens de usuário.

## [0.46.0] - 2026-09-11

### Added
- O daemon carrega as **extensions do PI** (`~/.aurelia/pi-agent/extensions/`
  passa a ser symlink do agent dir do CLI, como `skills/` e `context/`). Sem
  isso o daemon rodava um PI sem a integração do ai-memory: as tools de wiki que
  os arquivos de protocolo citavam (`memory_query`, `memory_write_page`, …) não
  existiam, o modelo gastava turnos com "Tool memory_explore not found" até cair
  no proxy `mcp` com nomes errados, e nenhuma sessão do daemon era capturada para
  a wiki (0 de 724 arquivos de sessão; o CLI tinha 41 sessões capturadas).
- Tools de extension passam por **allowlist por perfil de capacidade**
  (`internal/security/extension_tools.go`): o PI SDK trata a lista de tools como
  conjunto fechado e filtra tudo que uma extension registra
  (`AgentSession._refreshToolRegistry`), então instalar a extension não bastava.
  Leitura do wiki segue perfis de leitura; escrita de página e handoffs seguem
  perfis com escrita; operações destrutivas/de bulk (`memory_delete_page`,
  `memory_forget_sweep`, `memory_lint`, `memory_consolidate`,
  `memory_auto_improve`, `memory_install_self_routing`) ficam só no perfil
  `privileged`. `mcpScript` acompanha o perfil que já concede Bash (permite
  orquestrar várias chamadas MCP em um único turno, reduzindo prefill).

### Changed
- O prompt de sistema deixa de ensinar o caminho do proxy `mcp` para o
  ai-memory (nomes errados: o correto seria `ai-memory_<tool>`, e o servidor
  lazy exigia connect antes). O bloco agora só entrega o mapeamento
  conversa→projeto, que é informação do daemon.
- Removida a injeção automática do argumento `project` nas chamadas ao
  ai-memory no Bridge (`injectMcpProjectScope`): com a extension carregada o
  servidor resolve o escopo por sessão de ator
  (`X-Memory-Actor-Session-Id`) — reescrever argumentos duplicava uma
  responsabilidade da extension.

### Fixed
- Nome da tool de extension era degradado para o rótulo genérico na timeline:
  uma consulta à wiki aparecia como `⚙️ tool` no recibo e `tool=tool` no runlog.
  `normalizeToolLabel` agora mapeia o vocabulário fixo das tools de extension
  (`memory_*`, `mcpScript`) preservando a caixa canônica.

### Removed
- Entrada `notebooklm` do `mcp.json` compartilhado: o binário `notebooklm-mcp`
  não existe em nenhum PATH (falhava com ENOENT no CLI e no daemon).

## [0.45.0] - 2026-09-09

### Changed
- Lifecycle de sessão decide compactação/rotação pelo **contexto atual relativo
  à janela do modelo** (`context_usage_pct`), não pelo total cumulativo de tokens
  de input (billing). Fim da rotação prematura: um modelo de 1M era rotacionado a
  `input_tokens=506751` cumulativos (~10% da janela), bloqueando o pedido por
  ~145s. O PI SDK segue dono da compactação normal; o Go só escala em emergência
  (95% da janela).
- `get-session-stats` passa a expor `context_tokens` e `context_window`;
  `TokenGuard` volta a detectar redução de contexto após compactação.
- Config: `warn_context_pct` (70) e `emergency_rotate_context_pct` (95);
  `compact_after_input_tokens`/`rotate_after_input_tokens` ficam deprecados para
  a decisão de contexto.

### Added
- `/usage` e painel da TUI mostram o contexto atual (tokens/janela/%) em
  destaque e o billing acumulado separado.

## [0.44.0] - 2026-09-09

### Added
- Long-session: o Bridge emite `tool_running` a cada 15s enquanto uma ferramenta
  executa e `tool_slow` uma vez por ferramenta após 10min; `stall`/`steer` deixam
  de ser emitidos com ferramenta em voo — fim dos avisos falsos de "estou com
  dificuldade" durante um `bash` longo (evidência: `run 79f69a1e`, Bash de 180s
  gerava 2 stalls + 2 steers).
- Watchdog de liveness trata ferramenta em execução como atividade: um comando
  legítimo não é mais cancelado por idle.
- Uso da sessão visível: `input_tokens`/`output_tokens`/`cost_usd`/`tool_count`
  persistidos na transação terminal do run; `/usage` real no Telegram; painel de
  projeto da TUI com contexto/custo; `aurelia debug metrics` deixa de reportar
  custo zero.
- Aviso único de sessão longa com opção `/new` (claim atômico por sessão).

### Fixed
- Quebras de linha do conteúdo do assistente eram removidas pela sanitização de
  caracteres de controle (regressão de `0a99422`), colapsando respostas longas do
  Telegram em um bloco corrido. `boundedEventText` (Go) e `removeBridgeControls`
  (TS) agora preservam `\t`/`\n`/`\r` e seguem removendo os demais C0/C1.
- `splitHTML` cortava entre tags de abertura/fechamento, fazendo o Telegram
  rejeitar o chunk e o sender cair silenciosamente para texto puro em respostas
  longas. Agora fecha/reabre tags preservando atributos.
- Listas aninhadas colavam o primeiro sub-item na linha do item pai.
- CI: `golangci-lint` pinado em v2.13.2 (compilado com Go >= 1.27); o pin anterior
  (v2.10.1, go1.26) quebrava o check desde o bump para Go 1.27.

## [0.43.3] - 2026-09-03

### Fixed
- Bridge alinha o HTTP dispatcher com o PI SDK no boot (`configureHttpDispatcher`, igual ao PI CLI). Importar o SDK envenenava o `fetch` global no Node 26 (respostas br/gzip sem headers → `response.json()` falhava), deixando o catálogo remoto stale: `muse-spark-1.3-contributor` (opencode-go) nunca aparecia (33 vs 34 no CLI). Bump `@earendil-works/pi-ai` + `pi-coding-agent` 0.82.1 → 0.84.4.

## [0.43.2] - 2026-09-02

### Fixed
- Bridge `list-models` agora força refresh com `force:true` (antes `allowNetwork` sem `force` deixava `opencode-go` em 25 modelos stale vs 33 no remoto). `atualiza modelos` volta a trazer `hy4-preview`, `mimo-v2-omni`, `grok-4.5`, `qwen3.5-plus` etc (239→290 total).

## [0.43.1] - 2026-09-02

### Changed
- Toolchain Go 1.26.6 → 1.27 (`go.mod` + CI `setup-go` 1.27, docs).

## [0.43.0] - 2026-08-21

### Added
- TUI: tokens de design semânticos no tema (borda de modais, badges,
  busca, spinner, ação primária da sidebar); cores hardcoded fora de
  theme.go migradas para o sistema de tema (dark/light consistentes).
- TUI: tema escuro como padrão — `--theme` e prefs ausentes/inválidas
  caem em dark; auto/light/dark continuam disponíveis.

### Changed
- TUI: régua do header com traço único silencioso (sem padrão animado
  ░▒▓); chips de saúde com dot monocromático colorido por estado.
- TUI: sessão ativa na sidebar sempre em accent; botão "+ New session"
  promovido a ação primária.
- TUI: status bar com hierarquia visual (hints muted, badge ⏳ e timer
  estilizados, separadores esmaecidos).

### Fixed
- Bridge: catálogo de modelos truncado em camadas deixava o seletor de
  modelos vazio na TUI e no Telegram (/model) — caps de payload
  estruturado elevados em coerência TS/Go (result content 256K, evento
  320/384K, orçamento agregado 16MB); texto de streaming segue em 12K.

## [0.42.1] - 2026-08-19

### Fixed
- Watchdog de liveness com correções de concorrência: sends de resultado
  de probe (normal e panic-recovery) selecionam em `ctx.Done()` para que
  nenhuma goroutine de probe fique bloqueada após a saída do watchdog;
  drain pós-probe limitado e ciente de cancelamento impede que atividade
  retomada seja mascarada em escalada/cancelamento falso; worker de
  notificação com lifetime amarrado ao wrapper (fila fechada em qualquer
  caminho de saída); notificações limitadas por timeout (10s) para que um
  transporte Telegram travado não prenda o worker; panic recovery em toda
  goroutine nova.
- Classificação de eventos produtivos endurecida: `tool_use`/`tool_result`
  vazios não resetam mais a janela de idle.
- Redação de segredos antes do encaminhamento do texto de progresso e
  sanitização do tipo de evento ignorado no log de debug.
- Deploy guard fail-closed: aborta em binário ausente, `WAIT` inválido,
  `jq` ausente, falha do comando de métricas, JSON malformado e falhas de
  `date`/`sleep`; `make restart` documentado como equivalente manual de
  `FORCE=1`.

## [0.42.0] - 2026-08-16

### Added
- Indicador de modelo na TUI sincroniza após /model: a sequência de
  status avança pelo Update loop com proteção contra snapshots obsoletos.

### Fixed
- Histórico de sessões longas na TUI falhava com "unexpected end of JSON
  input": payloads `result` estruturados (histórico, catálogo de modelos)
  são limitados por mensagem/orçamento antes do cap de 16K runes do
  sanitizer, mantendo o JSON sempre válido; Go degrada para vazio com log
  em payloads malformados em vez de erro fatal.

## [0.41.0] - 2026-08-15

### Added
- Progresso contínuo em execuções longas: primeiro feedback visível em
  até 15s e indicadores de stall (warning/urgent) que atualizam um único
  recibo no Telegram e um indicador não-transcript na TUI, sem duplicar
  mensagens.
- Telemetria de sessões longas no runlog e em `aurelia debug metrics
  --json`: first feedback, silêncio máximo, contagem de stall/steer,
  duração de ferramentas, delta de tokens de compactação, origem de
  timeout e retry de process death — tudo redigido e correlacionado por
  run/request.
- Retry de process death injeta contexto recuperado no prompt de retomada
  e eventos de steer são registrados somente quando efetivamente entregues.
- Timeout liveness-aware: o watchdog sonda o Bridge (ping) em vez de
  cancelar por silêncio; Bridge vivo mas mudo recebe avisos escalonados
  (warning → urgent) + steer e só encerra após janela de graça com
  checkpoint; Bridge morto/travado encerra com origem `process_death`.
- Avisos de stall não são mais apagados pelos heartbeats (prioridade de
  stall no indicador de progresso).
- Notificação de compactação no recibo de progresso (uma vez por run;
  compactação regressiva sobe como stall_warning).
- `make deploy` consulta runs ativos antes do kickstart: espera DRAIN_WAIT
  (5s) e aborta a menos que `FORCE=1`.
- Runs interrompidas por restart/deploy são marcadas `interrupted`
  (error=daemon_restart) na inicialização; `debug metrics` expõe o
  contador.

### Fixed
- Run superseded não é mais registrado como completed sem entregar a
  resposta; o status terminal é cancelado/superseded.
- Heartbeat de progresso não congela mais após o primeiro aviso durante
  silêncio prolongado.
- `aurelia debug metrics` não falha mais quando a janela não tem runs
  com duração (AVG NULL).
- Goroutine do watcher de cancelamento de compactação agora tem recovery
  obrigatório.
- `duration_ms` é persistido na finalização atômica do runlog (percentis
  de duração funcionam; encontrado na validação live do Telegram).
- Percentis de duração (`p50`/`p95`) resolvem corretamente para janelas
  com um único run (OFFSET de aproximação não pula a única linha).
- Runs iniciadas após o boot (ex.: cron) nunca são marcadas como
  interrompidas (cutoff no reconcile).
- Atividade que chega durante a sonda de liveness não é ignorada.

### Changed
- Go toolchain 1.26.6; golang.org/x/net v0.56.0 e x/text v0.39.0
  (govulncheck limpo).

## [0.40.2] - 2026-08-11

### Fixed
- Bridge session teardown now emits `session_shutdown` to extensions
  before disposal (mirroring the SDK's `AgentSessionRuntime.dispose()`
  order), preventing MCP owner/client/stdio leaks when a session ends
  (cancel, timeout, idle, abort, or replacement). Teardown is awaited,
  idempotent, and error-swallowing so it never replaces the user-visible
  result.
- Bridge explicitly binds extensions (`bindExtensions({ mode: "print" })`)
  before the first prompt so `pi-mcp-adapter` initializes from
  `session_start`; bind failures tear down the session while preserving
  the original error.
- Bridge chat sessions are now owner-tagged: a stale request can no
  longer dispose or remove a replacement session registered by a newer
  query for the same chat.
- Bridge bundle externalizes the PI SDK (`--external:@earendil-works/*`),
  fixing extension loading (`mcp`, `web_search`) that broke when the SDK
  was bundled.

### Changed
- ai-memory project scope is injected from the conversation cwd via the
  `pi-mcp-adapter` args envelope, keeping memory queries scoped to the
  active project.
- Pipeline instructs the model to pass an explicit ai-memory project
  scope for memory tools.

## [0.40.1] - 2026-07-31

### Security
- Pinned `esbuild` to `0.28.1` (override + direct dependency), fixing
  GHSA-g7r4-m6w7-qqqr (low, build-time only) and deduplicating the `tsx`
  nested copy. `npm audit` drops from 2 findings to 1.
- Documented gap: `brace-expansion` 5.0.7 remains in the `pi-coding-agent`
  tree (GHSA-mh99-v99m-4gvg, high). npm 10/11 overrides do not apply to
  this nested chain (bug reproduced with every override syntax); the
  attack vector is theoretical (no remote input reaches `minimatch`) and
  the fix requires an upstream SDK bump.

### Changed
- `post-commit` hook moved to the OpenCode global hooksPath
  (`~/.config/opencode/tools/git-hooks/post-commit`): `core.hooksPath`
  redirects all hooks there, so the repo-local hook was never executed
  and automatic deploys silently did not happen. The hook now runs via
  `nohup` with diagnostics in `~/.aurelia/logs/post-commit.log`.

## [0.40.0] - 2026-07-31

### Changed
- PI SDK upgraded `0.79.2` → `0.82.1`, migrating the bridge from
  `AuthStorage`/`ModelRegistry` to `ModelRuntime` (`bridge/index.ts`,
  `internal/bridge/bundle.ts`). Model resolution now uses `getModel` with an
  exact-ID fallback; `list-models` uses `getAvailable()` with an explicit
  network refresh. Node engine requirement raised to `>=22.19.0` and the
  daemon dependency gate aligned to it.
- `models-store.json` remains an isolated regular file in the PI agent
  directory (never symlinked or migrated).
- Legacy 0.79.2 session fixture (`bridge/testdata/pi-0.79.2-session.jsonl`)
  added for session compatibility regression tests.

### Security
- Pinned `protobufjs` to `7.6.5` via npm override, fixing
  GHSA-j3f2-48v5-ccww (CVE-2026-59877).

### Fixed
- Config-loading tests no longer depend on the developer's ambient shell
  environment: `TestMain` in `internal/config`, `internal/onboarding`, and
  `cmd/aurelia` clears provider API-key environment overrides before the
  suite runs (pre-existing failures when the shell exports `OPENAI_API_KEY`,
  `ZAI_API_KEY`, etc.).

## [0.39.3] - 2026-07-10

### Changed
- Long Flow UX v2 spec (`.specs/features/long-flow-ux-v2/spec.md`) updated to
  **Implemented**: goals and validation contract marked complete, rollout steps
  closed, and post-v0.19.6 `TokenGuard` escalation layer documented (cold
  resume for suspect sessions; rotate/compact fallback via `applyLifecycle`).

## [0.39.2] - 2026-07-10

### Security
- Bumped Go toolchain to `1.26.5` (fixes GO-2026-5856 `crypto/tls` ECH privacy
  leak reported by govulncheck).
- Bumped `github.com/yuin/goldmark` to v1.7.17 (fixes GO-2026-5320 XSS in
  `telegram.MarkdownToHTML`).

### Changed
- CI workflows (`ci.yml`, `govulncheck.yml`, `golangci-lint.yml`) aligned to Go
  `1.26.5`.

## [0.39.1] - 2026-07-01

### Added
- Project Work State storage foundation: per-project continuity state is now
  persisted, loaded, and reset independently via `continuity.Store` SQLite
  backend (`internal/continuity/store_sqlite.go`, `project_work_test.go`).
- Project Work State dual-write: pipeline mirrors chat continuity patches into
  per-project rows when `/cwd` is active (`mirrorProjectWork` in
  `internal/pipeline/turn_lifecycle.go`).
- Project Work State prompt injection: `buildProjectWorkSection` injects
  cross-surface continuity when `projectSlug` is active, including
  entrypoint-change detection (Telegram ↔ TUI).
- Surface-specific entrypoint handling: TUI (`cmd/aurelia/tui_handler.go`) and
  Telegram (`internal/telegram/pipeline.go`) pass distinct surface hints through
  the pipeline, enabling different default project resolutions per surface.
- Multi-SDK design and specification (`.specs/features/multi-sdk/`) — forward
  architecture for multiple PI SDK connector support.
- Optional `aurelia-tui` session shortcuts (`configure`, `aurelia`) via
  `scripts/install-path.sh` and `~/bin/aurelia-tui` wrapper.

### Changed
- Pipeline context plumbing extended with surface metadata for downstream
  dispatch (`internal/pipeline/pipeline.go`, `internal/pipeline/service.go`).
- `AGENTS.md` and `AGENT_RESPONSIBILITY_MODEL.md` document PI SDK isolation,
  symlink diagnostics, and the three multi-SDK context layers.
- Project Work State phases 0–4 marked complete in tasks; live validation passed.
- ROADMAP and PROJECT docs updated to reflect multi-sdk and project-work-state
  progress.

## [0.39.0] - 2026-06-30

### Added
- User-private prompt profiles at `~/.aurelia/users/<id>/profiles/*.md`
  (`GetForUser`, `ListForUser` on `profiles.Resolver`).
- Mode overlay merge: `mode_<name>.md` overlays builtin profile prompts.
- TUI `/mode` and `/agents` commands (parity with Telegram), including
  `explain` and `verbose` subcommands.
- `docs/prompt-profiles.md` — storage layout and usage guide.
- Shared `profiles.FormatCatalogLine` for metadata-safe catalog formatting.

### Changed
- Pipeline uses resolver-only profile path; legacy `routeAgent` fallback removed.
- `/agents` catalog polish: unified listing, `verbose` mode, `explain` subcommand.
- Prompt Profiles Phase 2 marked complete in spec and ROADMAP §8b/§13.

## [0.38.1] - 2026-06-30

### Added
- Regression test `TestLoadMemoryContents_CwdSwitchPreservesProjectFacts`:
  changing `/cwd` swaps the injected `cwd_overlay` layer per project slug;
  returning to a previous project reloads the same on-disk facts.

### Changed
- Project-scoped-memory spec, design, and tasks marked validated (implemented
  in v0.37.0; closure in v0.38.1).
- ROADMAP §13: project-scoped-memory moved to done.

## [0.38.0] - 2026-06-30

### Removed
- Planning mode and Aurelia-side orchestration: deleted `internal/orchestrator/`
  (plan→workers→validate→git/PR cycle), pipeline `aurelia-plan` interception,
  pending plans, and Telegram `/execute` + `/cancel` commands.
- `ExecuteApprovedPlan` on the pipeline `Output` interface and all orchestrator
  wiring in `cmd/aurelia/app.go`.

### Changed
- Pipeline result handling: bridge `result` text is delivered to the user as-is;
  no plan detection, sanitization, or handoff to a separate execution path.
- Agentic execution (reasoning, tools, multi-step work, human approvals) is
  owned entirely by the PI SDK.

### Documentation
- README, `AGENTS.md`, and `CLAUDE.md` state explicitly: no planning mode, no
  orchestrator — do not reintroduce.
- ai-memory pinned decision: `decisions/no-planning-mode-or-orchestrator.md`.

## [0.37.8] - 2026-06-30

### Added
- Bridge content divergence audit: when streamed assistant text diverges
  significantly (>500 chars) from authoritative `result` content, record a
  warn-level `bridge_content_diverges` runlog timeline event with structured
  metadata (`stream_len`, `result_len`, `diff`, `authoritative=result`) and
  `slog.Warn` output. Result content remains authoritative.

## [0.37.7] - 2026-06-30

### Changed
- Bridge overflow buffer: when the per-request event channel (128) fills, spill
  non-terminal events into a bounded overflow queue (512) instead of dropping
  immediately. FIFO order preserved; terminal events still evict into overflow
  when possible (~768 events buffered before drop on slow consumers).

## [0.37.6] - 2026-06-30

### Added
- Runlog retention pruning: delete terminal runs older than
  `observability.retention_days` (default 30; `0` disables); running runs are
  always preserved.
- Startup background prune on daemon launch and `aurelia debug prune [--days]
  [--dry-run]` for manual inspection.

### Changed
- Runlog batch writes: buffer pipeline timeline events until run completion and
  flush via `RecordEvents`; `Complete` persists `tool_summary` in a single
  UPDATE (removed mid-run tool-summary `Update` every 5 tools).

## [0.37.5] - 2026-06-30

### Added
- Memory cache observability: log `cache hit/miss` per directory; early-exit and
  cache empty dirs; compact-mode entries under a separate `:compact` key.
- TUI parity: `/cwd` bootstraps project memory and invalidates overlay cache;
  `/reset` flushes nudge, invalidates user/topic cache, and cancels in-flight runs
  (shared `ResetSession` with Telegram).

### Changed
- Memory cache invalidation is selective instead of wiping all layers every turn:
  invalidate on Write/Edit only; nudge/dream invalidate dirs they wrote; `/cwd`
  clears overlay only; session reset clears user + topic only.

## [0.37.4] - 2026-06-30

### Added
- Bridge priority queue: gate stdin writes so interactive Telegram/TUI queries run
  ahead of cron jobs and dream/nudge background work; cancel/ping bypass the queue.

### Fixed
- Dream/nudge circuit breaker: pause background API calls for 30 minutes after
  401/402/429 (auth, billing, rate-limit) to avoid burning tokens when the
  provider is unavailable.

## [0.37.3] - 2026-06-30

### Fixed
- TUI token guard: share `TokenGuard` singleton with Telegram so stall-turn
  compact/rotate escalation persists across per-send TUI pipelines (parity with
  Telegram validation).

### Changed
- Orchestrator tests: isolate ephemeral git repos from global OpenCode git hooks
  (`core.hooksPath` + protected-branch env) so `go test ./internal/orchestrator`
  passes under developer git config.

## [0.37.2] - 2026-06-30

### Fixed
- Session token guard: automatic compact/rotate escalation when PI SDK does not
  reduce input tokens on its own — rotate at 500k input tokens, compact after
  three consecutive large turns without ≥5% reduction, WARN log at high token
  counts; guard resets on cold resume and successful compact/rotate.

## [0.37.1] - 2026-06-29

### Added
- TUI compact tool activity panel during streaming: short redacted summaries
  aligned with the chat column, with completed steps collapsed into `+N done`.
- TUI theme shortcuts: **Ctrl+T** cycles dark/light/auto, **F3** toggles
  transparent glass mode; preferences persist in `~/.aurelia/tui_prefs.json`.
- TUI layout polish: composer spacer, `↵ send` hint while typing, yellow
  chips for `Alerta:` / `Alert:` lines in assistant messages.
- `scripts/install-path.sh` — `make install-tui` / `make install` add
  `~/.aurelia/bin` to PATH via `~/.aurelia/env` (no manual `export`).

### Changed
- TUI user messages wrap at a readable width (80 cols) in the transcript.
- TUI composer wraps to the chat column width with dynamic height (2–6 lines).
- TUI sidebar: dedicated unread badge column, fixed framed panel height,
  compact `6` / `99+` badges.

### Fixed
- TUI tool activity shows for actual execution duration (no fixed post-done timer).
- TUI `/model` wizard now receives the full provider catalog from the daemon
  (async `tuiModelsMsg` was swallowed while the huh form was open).
- Pipeline `SummarizeToolInput` for bash commands uses `summarizeCommand`
  (whitespace normalization + redaction).

## [0.37.0] - 2026-06-29

### Added
- Project-scoped CWD overlay memory: `cwd_overlay` agora é armazenado em
  `~/.aurelia/projects/<slug>/cwd_overlay/` em vez de ser scoped por
  chat/thread. Isto permite que TUI, Telegram DM e grupos que partilham
  o mesmo `/cwd` vejam a mesma memória de overlay.
- Comando `migrate-cwd-overlay` para migrar dados existentes de
  `topics/*/cwd_overlay/` para o novo esquema project-scoped.
- `resolveRealPath()` no PathResolver: normaliza capitalização de paths
  em sistemas de ficheiros case-insensitive (macOS APFS) para que
  `/path/AutoTraders` e `/path/autotraders` resolvam para o mesmo slug.

### Changed
- `ProjectCwdOverlayDir(cwd)` substitui `TopicCwdOverlayDir(chatID, threadID)`
  como método canónico para path de overlay de projeto.
- `ResolveProjectCwd()` agora resolve o casing real no disco, garantindo
  que bindings com capitalização inconsistente produzem o mesmo slug.

### Removed
- `TopicCwdOverlayDir` removido da interface interna (substituído por
  `ProjectCwdOverlayDir` que é independente de chat/thread).

## [0.36.4] - 2026-06-28

### Fixed
- TUI mouse now enabled by default (reverts `--no-mouse` to disable); shows
  educational hint on toggle-off and status label when disabled.
- TUI new session form now submits on Enter (huh internal messages were being
  dropped by the key event filter).
- TUI sidebar delete with `d` no longer targets the wrong session (bubbles v2
  table default mapped `d` to `HalfPageDown`, moving the cursor before the
  delete handler read it).
- TUI new session names are monotonically increasing (`max(N)+1`) so a deleted
  session name is never reused in the sidebar.
- TUI race condition on delete: session is removed from the local list
  immediately, before the async server fetch completes.

## [0.36.3] - 2026-06-28

### Fixed
- TUI preserves auto-scroll intent during streaming, including viewport height
  changes from the progress footer, history page boundaries, and manual
  viewport navigation via PgUp/PgDn/Ctrl+B/Ctrl+F.

## [0.36.2] - 2026-06-28

### Fixed
- TUI auto-scroll now works on the first response in a new conversation
  when viewport height changes mid-stream (tool badge, elapsed timer).
  Root cause: `AtBottom()` was checked after `SetHeight()` altered
  `maxYOffset`, causing false-negative follow-bottom.

### Changed
- Trimmed `AGENTS.md` to project-specific rules only. Removed redundant
  ai-memory/codegraph blocks (covered by global config) and generic Go
  advice already duplicated elsewhere.

## [0.36.1] - 2026-06-28

### Fixed
- TUI now shares dreamer, nudgeBuffer and memoryCache with Telegram.
  Conversations in TUI generate automatic memory via nudge/review and
  reuse the mtime cache between sends (#43)

## [0.36.0] - 2026-06-28

### Security
- Enforce `SecurityContext` on orchestrator worker tasks
- Require explicit `/execute` confirmation before running LLM-generated plans
- Block cron `privileged` profile when `AllowPrivilegedAgents` is disabled
- Add SSRF filtering for `WebFetch` tool
- Restrict Bridge child process environment to an explicit allowlist
- Forward `SensitivePaths`/`AllowedOutsideCWD` and preserve `DisallowedTools` on privileged downgrade

### Fixed
- Nil orchestrator guard, shutdown recover, cron invalid-expression retry loop
- UTF-8 truncation in tool monitoring and prompt truncation
- PI session leaks on error paths and non-deterministic `rotate-session` sleep

### Changed
- Migrated `charmbracelet/huh` v1 → `charm.land/huh/v2`, removing Bubble Tea v1 stack duplication

## v0.35.2 - 2026-06-28

### Removed
- **`internal/engine` package** — interface `Engine`, `NoopEngine`, `MockEngine` removidos após migração completa da pipeline para `bridge.Bridge` directo
- **`internal/bridge/adapter.go`** — `PIAdapter` (tradutor `engine.Request`/`engine.Event` → bridge NDJSON) eliminado
- **`internal/pipeline/resilient_bridge.go`** — `ResilientBridge` removido; lógica de retry/fallback inlinada em `query_execute.go`
- **`internal/pipeline/circuit_breaker.go`** — circuit breaker removido (retry com backoff suficiente)
- **`internal/pipeline/transport_output.go`**, **`turn_context.go`** — dead code
- **`internal/i18n` package** — strings PT-BR inlinadas no Telegram
- **`internal/tui/ipc.go`**, **`internal/dream/helpers.go`** — re-exports e helpers de uma linha

### Added
- **`internal/pipeline/query_execute.go`** — retry com backoff exponencial (3 tentativas) + fallback OpenRouter com snapshot de continuidade
- **`internal/pipeline/query_execute_test.go`** — testes de retry, fallback, auth, cancelamento, process death
- **`pkg/idgen/idgen.go`** — geração de IDs curtas, substitui `google/uuid`

### Changed
- **Pipeline migrada para `bridge.Bridge` directo** — `buildBridgeRequest`, `ProcessBridgeEvents`, `executeAsync`, `applyVisionFallback`, `classifyFunc` usam `bridge.Request`/`bridge.Event` em vez de tipos `engine`
- **Comandos síncronos** — abort, steer, follow-up, get-state passam por `bridge.ExecuteSync` em vez de `engine.Command`
- **Cron colapsado** — `BridgeAdapter`/`NotifyingRuntime` → `BridgeCronRuntime` com `SetDelivery`

## v0.35.1 - 2026-06-26

### Added
- **IPC peer UID auth** — verifica o UID do processo cliente via `SO_PEERCRED` (Linux) / `LOCAL_PEERCRED` (macOS) na conexão e valida `user_id` nas mensagens

### Changed
- **Roadmap TUI** — Sprint J marcado como completo (Fases 0–5 + auth IPC)

## v0.35.0 - 2026-06-26

### Added
- **`internal/engine` package** — interface `Engine` (`Query`, `Command`, `Stats`) desacopla a pipeline do protocolo PI
- **`PIAdapter`** — implementação em `internal/bridge/adapter.go` traduz `engine.Request`/`engine.Event` para o bridge NDJSON
- **`NoopEngine` / `MockEngine`** — test doubles configuráveis para testes da pipeline e resilient bridge

### Changed
- **Pipeline migrada para `engine.Engine`** — `buildBridgeRequest`, `ProcessBridgeEvents`, `ResilientBridge` e lifecycle usam tipos engine em vez de `bridge.Request`/`bridge.Event`
- **Comandos síncronos** — abort, steer, follow-up e get-state passam por `engine.Command` via `PIAdapter`
- **`*bridge.Bridge` mantido** — apenas para APIs PI-specific (rotate, compact, cancel, model catalog, session stats)

## v0.34.0 - 2026-06-26

### Added
- **TUI tool activity panel** — mostra ferramentas activas (Bash, Read, Write, etc.) durante streaming
- **Flag `--session`** — `aurelia-tui --session work` abre ou cria sessão ao arrancar
- **`make tui-all`** — cross-compile para linux/darwin × amd64/arm64
- **CI artifacts TUI** — matrix GitHub Actions com binaries por arquitectura

### Changed
- **Divisores no transcript** — separação visual subtíl entre mensagens consecutivas
- **Roadmap TUI** — Sprint J / Fase 5 marcado como concluído

## v0.33.0 - 2026-06-25

### Added
- **TUI rich components** — sprint completo de componentes interactivos no terminal
- **Formulários huh** — `/model` (wizard por provider), `/cwd`, `/new`, `/clear`, `/reset` e confirmação de delete de sessão
- **Help overlay** — atalho F1, comando `/help`, painel contextual (chat, sidebar, search, form)
- **Painel de projeto** — `/status` e Ctrl+P abrem modal com cwd, agent, model, bridge, memory e último run
- **Histórico paginado** — Ctrl+B/Ctrl+F navegam páginas; Ctrl+S pesquisa inline no chat
- **Progresso de streaming** — barra e timer durante resposta do daemon; barra de upload para anexos
- **Badges de sessão** — contador de mensagens não lidas na sidebar (IPC `message_count`)
- **Mouse no TUI** — clique em sessões, model na status bar, project/cwd, + New session, F1 help
- **Animações** — typing dots, spinner e badges com `--no-animations` para desligar
- **Flags CLI** — `--no-mouse` e `--no-animations`

### Changed
- **Modais unificados** — help, project panel e forms com fundo escurecido e input bloqueado
- **Atalho de help** — `?` removido (conflito com autocomplete); F1 e `/help` abrem o overlay
- **Status bar dinâmica** — mantém-se visível com search, autocomplete, sidebar expandida ou badges
- **Cwd picker** — mostra caminho actual (`Current: …`) e pré-selecção no form

### Fixed
- **Wizard /model** — catálogo via IPC JSON; reload (`r`), back (`b`) e auto-submit
- **Scroll durante stream** — Ctrl+F no último página faz scroll do viewport
- **Status bar durante search** — não desaparece com barra de pesquisa activa
- **Ctrl+O** — toggle mouse funciona mesmo com form aberto

## v0.32.3 - 2026-06-25

### Changed
- **TUI component decomposition** — `Model` dividido em `transcriptModel`, `inputModel`, `chromeModel` (embedded) para preparar rich components

## v0.32.2 - 2026-06-25

### Fixed
- **Overlay compositing** — painéis centrais preservam chat nas laterais (`ansi.Cut`)
- **Scroll durante streaming** — viewport mantém posição quando utilizador leu mensagens anteriores
- **Troca de sessão durante stream** — open/create/delete bloqueados com aviso
- **Goroutine recover em attachments** — copy de ficheiros não derruba o daemon em panic

## v0.32.1 - 2026-06-25

### Fixed
- **TUI health check no boot** — polling periódico do daemon arranca após connect inicial
- **Fila pós-Esc** — mensagens enfileiradas drenam automaticamente após cancelar stream
- **Ordem da fila** — novos submits com fila pendente respeitam FIFO
- **Histórico vazio em troca de sessão** — transcript limpo quando sessão não tem histórico
- **Redacção de erros no TUI** — `SendError` usa `RedactSecrets` antes de mostrar no chat

## v0.32.0 - 2026-06-25

### Changed
- **TUI stack v2** — migração bubbletea/lipgloss/bubbles/glamour para charm.land v2
- **Sidebar table** — sessões renderizadas com bubbles/table (ícones, coluna model)

### Fixed
- **Paste de documentos** — drag-and-drop restaurado na migração v2
- **Sidebar sync** — ícones e coluna model actualizados após navegação e troca de sessão
- **Tema light** — estilos theme-aware na table (sem cores hardcoded)
- **Resize terminal** — altura da sidebar table adapta ao tamanho do terminal
- **Testes TUI** — suite migrada para API bubbletea/bubbles v2

## v0.31.2 - 2026-06-23

### Fixed
- **cron runtime sem modelo definido** — cronjobs sem agent (ou com agent sem `.Model`)
  usavam o default do PI SDK em vez do modelo configurado (`big-pickle`). Agora
  `cfg.DefaultModel` é propagado para o `BridgeCronRuntime` e usado como fallback
  quando `opts.Model` está vazio.

### Added
- **Testes de fallback de modelo** — `TestBridgeCronRuntime_DefaultModelFallback`
  (sem agent) e `TestBridgeCronRuntime_DefaultModelFallback_AgentOverrides`
  (agent model tem precedência).

## v0.31.1 - 2026-06-21

### Removed
- **project_team memory layer** — redundante para assistente pessoal. Escritas
  redirecionadas para `cwd_overlay`. Conhecimento compartilhado fica com ai-memory.

## v0.31.0 - 2026-06-21

### Added
- **TUI persona unification** — novo campo `default_persona_user_id` no config.
  TUI agora usa o mesmo persona ID do Telegram (50929027) em vez de `os.Getuid()`.
  Unifica memória, Dream e Nudge entre TUI e Telegram.

### Changed
- **`forceTUIIDs()`** — aceita `personaUserID` em vez de hardcoded `os.Getuid()`.
  Fallback chain: `default_persona_user_id` → `default_owner_user_id` →
  `TelegramAllowedUserIDs[0]` → `os.Getuid()` (comportamento original).

## v0.30.2 - 2026-06-21

### Changed
- **Docs: README atualizado** — reflete o estado atual do projeto, incluindo TUI local, anexos, imagens, comandos, build/deploy e versão corrente.

## v0.30.1 - 2026-06-21

### Fixed
- **TUI: horários de mensagens restauradas** — preserva timestamps reais do histórico PI e evita que mensagens antigas reapareçam com horários iguais ao recarregar a TUI.

## v0.30.0 - 2026-06-20

### Added
- **TUI: Anexo de documentos** — comando `/attach <path>`, colagem de paths absolutos (Ctrl+V), e drag-and-drop. Arquivos são copiados para `<cwd>/uploads/`. IPC estendido com `IPCAttachment` + validação de tipo de mensagem. Badges na TUI mostram documentos pendentes.
- **80+ novos testes** — cobertura em IPC, TUI, daemon, e integração.

### Fixed
- **Daemon: copyFileNoFollow preserva causa original de erros** — `io.Copy` agora usa `%w` em vez de descartar o erro com `fmt.Errorf`.
- **TUI: paste routing consistente** — `looksLikeFilePath` decide syntacticamente se um path colado é tentativa de anexo vs texto.
- **Segurança: TOCTOU em anexos** — `O_NOFOLLOW` + `Lstat` dupla verificação. Paths canônicos rejeitam `.`/`..`.
- **Daemon: MaxTotalAttachmentBytes enforcecido** — limite de 100MB total verificado antes da cópia.

## v0.29.0 - 2026-06-19

### Added
- **TUI: Painel de Estado do Projeto** — overlay `Ctrl+P` mostra cwd, binding source, agente ativo, modelo, bridge status, memory layers, checkpoint target e último run/checkpoint. Atualiza a cada 30s enquanto aberto.

### Changed
- **Makefile: `make deploy` também builda e instala o binary TUI** (`~/.aurelia/bin/aurelia-tui`), garantindo que daemon e TUI estejam sempre sincronizados.

### Fixed
- **IPC: validação de `project_state`** — adicionado `MsgTypeProjectState` à whitelist do server para que o daemon não rejeite o novo tipo de mensagem.
- **TUI: overlay preserva background do chat** — painel de estado renderiza sobre o chat em vez de substituí-lo.
- **TUI: cancelamento imediato do ping do bridge** no handler do project state.

## v0.28.1 - 2026-06-19

### Changed
- **Docs: roadmap TUI atualizado** — marca Fase 3 (multi-sessão) e Fase 4.5 (image input/vision) como concluídas e mergeadas em `main`; define Fase 4 (Painel de Estado do Projeto) como próximo marco.

## v0.28.0 - 2026-06-19

### Added
- **Pipeline: visão fallback inteligente** — `ModelCataloger` consulta o
  catálogo de modelos PI para verificar suporte a imagens antes de aplicar
  fallback. Três modos de lookup: provider+model exacto, modelo qualificado
  por provider (`openai/gpt-4`), e modelo não-qualificado (match único no
  catálogo). Cache de 30s para evitar chamadas redundantes ao bridge.
- **TUI: suporte a input de imagens** — comando `/img`, colagem de clipboard
  (`ctrl+v`), detecção de caminhos via drag-and-drop e badges indicadores de
  imagens pendentes.
- **`pkg/images`: pacote compartilhado** — extrai `Encode`, `ReadImageSafely`,
  `ValidateImagePath`, `SanitizedError`, `TooLargeError`, `HumanBytes` e
  `SupportedMIMEType` para reuso entre TUI e Telegram.

### Fixed
- **Segurança: O_NOFOLLOW no `ReadImageSafely`** — previne seguimento de
  symlinks (TOCTOU). Dupla verificação: cliente (Lstat) + daemon (O_NOFOLLOW).
- **Segurança: detecção de MIME por magic bytes** — `DetectMIMEFromFile` usa
  cabeçalhos de conteúdo, não extensão.
- **CI: todos os checks golangci-lint** — resolve 15 issues em errcheck,
  staticcheck, ineffassign e unused (código TUI pré-existente).
- **Test: `TestMIMEFromPath`** — substitui caso `.xyz` (dependente de sistema)
  por `.json` (tipo built-in Go), eliminando falha em CI Ubuntu.

## v0.27.1 - 2026-06-18

### Fixed
- **Bridge: symlink configurações do PI CLI** — partilha `settings.json`,
  `context/`, `prompts/`, e `skills/` via symlinks do PI CLI global para o
 -directório isolado do Aurelia, garantindo acesso a configurações, padrões
  anti-racionalização, templates de prompt e skills.
- **Cmd: sanitização de nomes de sessão TUI** — remove caracteres de controlo
  terminais (ANSI, OSC, C0/C1) e limita a 64 runes para renderização segura
  na sidebar. Alocação de ChatID é agora atómica via constraint SQL UNIQUE.
- **IPC: reader goroutine com writes serializados** — refatora `handleConnection`
  para usar goroutine dedicada para leituras e mutex per-connection para writes,
  prevenindo linhas JSON intercaladas. Queue de mensagens (capacidade 10)
  trata backpressure gracefully.
- **Cmd: cleanup de tuiSessionsStore** — deferred close garante que o store
  é fechado em todos os caminhos de erro durante bootstrap.
- **TUI: safe session label** — `safeSessionLabel()` remove caracteres de
  controlo terminais em nomes legados para exibição segura na sidebar e header.
- **TUI: tratamento de erro no histórico** — mostra mensagem de aviso quando
  o carregamento do histórico falha em vez de ignorar o erro silenciosamente.
- **Dependências: golang.org/x/net v0.38.0** — corrige vulnerabilidade
  GO-2025-3595 (neutralização incorreta de input durante geração de webpage).

## v0.27.0 - 2026-06-17

### Added
- **TUI: multi-sessão com sidebar** — cria, lista, navega e troca entre sessões
  isoladas (`ctrl+s`/`f2` foco, `↑↓`/`jk` navega, `enter` abre, `n` nova, `d`
  apaga). Cada sessão tem o seu próprio ChatID, histórico e project binding.
- **TUI: indicador visual de chat mode** — quando uma sessão não tem `/cwd`,
  o header mostra `chat mode` em âmbar e a sidebar mostra `(chat mode)`,
  indicando que ferramentas de ficheiro estão desactivadas.

### Fixed
- **TUI: pipeline não quebra ao cancelar com Esc** — usa per-connection context
  para abortar o pipeline correctamente sem "broken pipe".
- **TUI: histórico carrega ao trocar de sessão** — flag `switchingSession`
  garante que as mensagens correctas aparecem após navegar entre sessões.
- **TUI: DM default abre sem erro** — `ReservedTUIChatID` é tratado como
  implícito, sem necessidade de row na store.
- **Daemon: `/status` sem projecto** — `handleTUIStatus` agora emite
  "No project set" quando não há binding, permitindo à TUI detectar chat mode.

## v0.26.0 - 2026-06-17

### Added
- **TUI: histórico visual de sessão** — ao reabrir a TUI com uma sessão
  existente, o histórico de mensagens carrega automaticamente via PI
  `session_file`, permitindo continuar a conversa de onde parou.
- **TUI: navegação de input history** — as teclas `↑`/`↓` no modo de input
  permitem recuperar e editar prompts anteriores, com proteção contra
  sobrescrita durante a navegação.

## v0.25.1 - 2026-06-17

### Added
- **TUI: comandos locais `/help` e `/model`** — `/help` lista comandos e
  atalhos; `/model` lista modelos disponíveis, suporta refresh, seleção
  automática do PI e troca validada por nome.

### Changed
- **TUI: polimento visual e operacional** — adiciona blocos visuais para
  mensagens, estado vazio amigável, status bar responsiva, spinner durante
  respostas, scroll por teclado/mouse, cancelamento com `Esc` e health check
  periódico do daemon.

## v0.25.0 - 2026-06-16

### Added
- **TUI MVP local (`aurelia-tui`)** — novo binário Bubble Tea para conversar
  com o daemon Aurelia por Unix socket, com streaming de respostas, comandos
  `/cwd` e `/status`, renderização markdown, input multi-linha via
  `alt+enter`, sidebar mínima de sessão/projeto/daemon e status bar compacta.

### Fixed
- **TUI: atalhos não poluem o input** — `tab`/`ctrl+i` alternam sidebar sem
  inserir caracteres; atalhos `alt+<rune>` desconhecidos não vazam para o
  textarea; respostas OSC de cor do terminal (`1;rgb:...`) são ignoradas e o
  renderer usa tema fixo para evitar queries automáticas de background.

### Changed
- **IPC: handler TUI no daemon** — mensagens locais usam `ReservedTUIChatID`,
  suportam eventos streaming e comandos, mantendo o daemon Telegram existente
  como processo de produto principal.

## v0.24.2 - 2026-06-15

### Fixed
- **CI: corrige falhas no lint e sync do bridge bundle** — resolve 11 warnings
  `errcheck` do `golangci-lint` em `internal/ipc/client.go` e
  `internal/ipc/server.go`; retornos ignorados agora são explicitados com
  `_ = ...` ou tratados com log. Rebuilda e sincroniza `bridge/bundle.js` e
  `internal/bridge/bundle.js` com o TypeScript source, corrigindo o check de
  bundle out of sync no workflow `bridge-typecheck`.

## v0.24.1 - 2026-06-15

### Fixed
- **IPC: hardening do servidor Unix socket** — adicionado `defer recover()`
  nas goroutines `acceptLoop` e `handleConnection` para evitar que um panic
  derrube o daemon; `Start`/`Close` agora são thread-safe e idempotentes;
  conexões ativas são fechadas à força no shutdown para evitar hang;
  leituras/escritas possuem deadlines para mitigar slow-client DoS.

- **IPC: validação de mensagens e permissões seguras** — `IPCMessage` agora
  é validado antes do dispatch (tipo allow-list, limite de texto/IDs,
  tamanho do request ID); diretório do socket criado como `0o700` e socket
  criado atomicamente com `0o600` via umask; removido `ensureSingleInstance`
  morto.

- **IPC: protocolo robusto** — short writes agora são tratados corretamente
  em `writeEvent`/`writeBatch`/`Client.Send`; scanner do cliente alinhado
  com o servidor (64 KB); `Client.SendAndWait` retorna erro quando recebe
  `EventTypeError`.

- **Transport: timeouts e redação** — `transportOutput` usa
  `context.WithTimeout` em todas as chamadas de transporte e redig erros
  com `redactSecrets` antes de logar.

## v0.24.0 - 2026-06-15

### Added
- **IPC Layer para TUI (Fase 1)** — Unix socket (`~/.aurelia/aurelia.sock`)
  para comunicação entre o daemon `aureliad` e a futura TUI. Protocolo JSON
  lines, streaming de respostas, auth local por permissão de socket (0600).
  Novo pacote `internal/ipc/` com servidor, cliente e 14 testes. Servidor
  integrado ao ciclo de vida do daemon (start no boot, shutdown graceful no
  SIGTERM).

## v0.23.6 - 2026-06-15

### Changed
- **Transport abstraction para TUI (Fase 0)** — `pipeline.Output` agora é
  transport-agnóstico. Introduzido `transport.MessageHandle` e capacidades
  opcionais `DeletableTransport` / `ReactableTransport`. Criado
  `internal/pipeline/transport_output.go`, uma implementação genérica de
  `Output` sobre qualquer `transport.Transport`. `telegramPipelineOutput`
  foi refatorado para um thin adapter sobre `TelegramTransport`, preservando
  comportamentos específicos (progresso, reação 🎉, deleção de mensagem de
  reconexão, execução de planos). Todos os erros de envio de transporte são
  redigidos antes de serem logados. Zero regressão no Telegram validada ao
  vivo.

## v0.23.5 - 2026-06-13

### Fixed
- **Telegram `/model` agora reflete o catálogo atual do PI** — `/model` e
  `lista modelos` passam a forçar refresh do catálogo em vez de reutilizar
  cache de 5 min. O `models.json` isolado da Aurelia agora é symlink para
  `~/.pi/agent/models.json`, igual ao `auth.json`, evitando divergência entre
  PI CLI e Telegram. Bridge atualizado para PI SDK `0.79.2`.

## v0.23.4 - 2026-06-06

### Fixed
- **Bridge: `createPiSession` serializado com mutex** — O `handleRequest`
  processa comandos concorrentemente (query + lifecycle `get-session-stats`).
  Ambos chamavam `createPiSession` → `resourceLoader.reload()` que carrega
  extensions com I/O real (SQLite, network), causando crash silencioso do
  Node.js. Agora um lock FIFO garante que só uma sessão é criada por vez.

- **Bridge: report de tools agora usa `translateAllowedTools()` em vez de
  `getActiveToolNames()`** — O `getActiveToolNames()` do PI SDK retorna
  `agent.state.tools` que contém apenas as tools built-in (7) durante a
  inicialização, mesmo quando extensions registram tools adicionais
  (`mcp`, `code_search`, `fetch_content`, `get_search_content`).
  O `system` event e o log `session tools` agora usam a lista computada
  pelo bridge (13 tools), com `pi_active` mostrando a visão do PI SDK
  para diagnóstico. O modelo SEMPRE teve acesso às tools (o PI SDK as
  registra internamente), o bug era apenas no report.

- **PI SDK: extensions e MCP compartilhados via symlinks** — Aurelia usa
  `~/.aurelia/pi-agent/` como `PI_CODING_AGENT_DIR` isolado do PI CLI
  global. O `setup.go` agora cria symlinks automáticos em todo startup:
  `pi-mcp-adapter` e `pi-web-access` (extensions),
  `mcp.json`, `mcp-cache.json` e `mcp-npx-cache.json`. 
  `pi-hermes-memory` é intencionalmente excluído (seu SQLite pode
  causar hangs). Sem os symlinks, o modelo tentava usar `web_search` e
  `mcp` mas as extensions não estavam carregadas e os servidores MCP
  não eram descobertos.

- **PI: tools MCP e web search sumindo do `system` event** — Quando o
  perfil definia `allowed_tools`, o bridge passava a lista crua para
  `createAgentSession({ tools })` e o PI SDK filtrava as tools
  registradas por extensões (`mcp` do `pi-mcp-adapter`,
  `code_search`/`fetch_content`/`get_search_content` do `pi-web-access`).
  O modelo passava a "não conhecer" essas tools e qualquer chamada
  voltava com 401 sintético do provider de chat. O bridge agora
  mescla `EXTENSION_UTILITY_TOOLS` (constante) ao allowlist do
  perfil, respeitando o denylist. Helper legado `discoverMCPTools()`
  (que sintetizava nomes inacessíveis tipo `notebooklm__query`)
  removido — o proxy MCP do PI é uma única tool `mcp` com envelope
  JSON-schema. Log estruturado após o `system` event mostra
  `profile/active/mcp_proxy/web_search` para diagnóstico futuro.

## v0.23.3 - 2026-06-06

### Fixed
- **Regressão: Bash bloqueado nos builtins** — O `DefaultProfileForContext` usava
  `CapabilityProfile == ""` como heurística para "processo interno", rebaixando
  silenciosamente os perfis `general`, `developer` e `researcher` para
  `edit_project` (sem Bash, sem busca web). A heurística foi removida e os 3
  builtins agora declaram `CapabilityProfile: "execute_safe"` explicitamente.
  A regressão também afetava agentes legados e perfis canônicos sem
  `capability_profile` no YAML.

## v0.23.2 - 2026-06-03

### Added
- **Prompt Profiles** — canonical profile storage in `~/.aurelia/profiles/*.md`
  with YAML frontmatter (`name`, `description`, `public`, `model`, `cwd`,
  `capability_profile`, `allowed_tools`, `disallowed_tools`, `max_turns`,
  `tool_budget`, `tags`). Profiles resolve with precedence: canonical > legacy
  agent > builtin. Builtins (`general`, `developer`, `researcher`) cannot be
  silently deleted.
- **`/mode explain <profile>`** and **`/agents explain <profile>`** — show
  safe profile summary (name, description, tags, usage hints) without exposing
  prompt body, model, cwd, or tool policy.
- **`/mode <custom profile>`** — any visible profile (canonical, legacy, or
  builtin) can be set as the active default, not just the three builtins.

### Changed
- **`/mode`, `@profile`, `/agents` unified** — all three now share the same
  `internal/profiles.Resolver` engine, replacing ad-hoc agent routing and
  mode normalization. `@profile` is a one-shot override; `/mode` sets the
  persistent default; `/agents` lists available profiles.
- **Profile visibility enforced** — profiles marked `public: false` are hidden
  from non-owner users in listings, explain output, and `@profile`/`/mode`
  invocation. Legacy agents default to `public: true`.
- **Prompt preview removed** — `/agents explain` no longer shows raw prompt
  body; replaced with safe curated summary.
- **User-facing errors unified** — non-owner sees the same message for
  missing and forbidden profiles (preventing name enumeration); detailed
  distinction kept in logs only.

### Fixed
- **CI: bridge typecheck** — `package-lock.json` was gitignored, causing
  `setup-node` cache resolution to fail. Removed from `.gitignore` and
  committed.
- **CI: govulncheck** — Go `1.26.3` had stdlib CVEs (GO-2026-5039
  `net/textproto`, GO-2026-5037 `crypto/x509`). Bumped to `1.26.4`.
- **CI: gitleaks** — `gitleaks-action@v2` now requires `GITHUB_TOKEN`
  explicitly. Added `env: GITHUB_TOKEN` to the workflow step.
- **CI: missing source file** — `.gitignore` rule `aurelia` (intended for the
  binary) matched `cmd/aurelia/`, hiding `debug_cli.go`. Changed to `/aurelia`
  (root-anchored) and committed the file.
- **Lint warnings** — ineffectual assignment in `resolver.go`; unused
  `defaultLifecyclePolicy` function and `session` import in `commands.go`.
- **Flaky test** — `TestUpdateMemoryIndex_FailsOnUnwritableDir` used `chmod
  0500` (unreliable on CI: root bypasses, filesystem varies). Replaced with a
  file-as-parent-directory approach that fails reliably on all platforms.
- **Comment corrected** — loader comment said "Legacy agents override
  canonical" but code enforces canonical > legacy.

## v0.23.1 - 2026-06-03

### Fixed
- **Model config preserved on failed selection** — When a model selection fails
  (e.g., invalid model name), the previous model configuration is now preserved
  instead of being lost. Previously the config would be overwritten with the
  failed selection attempt.
- **Reset confirmation concise** — The `/reset` confirmation message is now kept
  concise, removing unnecessary verbosity.

### Documentation
- Updated project specs, README, AGENTS.md, and CLAUDE.md
- Added prompt-profiles feature spec
- Captured lessons learned on model selection config isolation and test config
  isolation

## v0.23.0 - 2026-06-03

### Security
- **Orchestrator verify allowlist** — plan/task `verify` commands no longer
  execute through free-form `sh -c`. Verification is parsed into an argv and
  accepted only for explicit build/test/typecheck commands (`go test/vet/build`,
  npm/pnpm/yarn test/typecheck/build/lint, `npx tsc`, `pytest`, `rspec`). Shell
  metacharacters are rejected before execution. This closes a repeated policy
  bypass class where execution paths outside the Bridge skipped Bridge Bash
  guardrails.
- **Read-like Bridge tools respect cwd boundary** — `Grep`, `Glob`, and `LS` now
  share the same `cwd` containment check as `Read`, preventing directory/content
  enumeration outside the bound project unless explicitly allowlisted.
- **Checkpoint redaction helper** — partial assistant checkpoints now use a
  redaction-before-truncation helper before persistence, preventing recurrence of
  the previously fixed secret-slicing class.

### Fixed
- **Runlog/tool state user isolation** — runlog state and live tool monitoring are
  keyed by `chatID:threadID:userID`, preventing users in the same group/topic from
  overwriting each other's run state, tool summaries, and `/status` diagnostics.
- **Bridge side-channel event routing** — `steer` and `follow-up` no longer replace
  the active query `request_id`, preventing live events from being emitted to a
  completed side-channel request and silently dropped.
- **Loop detector race/deadlock** — loop warning state and recent-tool snapshots
  are read under one mutex contract; race tests cover the pipeline/Telegram hot
  paths.
- **Silent error handling** — `/forgetme` now fails closed if cron job cleanup
  fails, `/debug run` surfaces `ListEvents` errors, and circuit-breaker open
  notifications are actually sent instead of computed and discarded.

### Changed
- **Validation guardrails** — `make check` now runs targeted race tests
  (`go test -race ./internal/pipeline ./internal/telegram`), CI runs the same race
  gate, and the PR template calls it out for async/session/pipeline/Telegram
  changes. `runLogKey` now requires an explicit `userID`, making user scoping a
  compile-time requirement instead of a convention.

## v0.22.0 - 2026-06-02

### Added
- **Per-agent tool budget** — agents can declare `tool_budget:
  <int>` in frontmatter to override tool-call warning/critical
  thresholds (default: 20/50). Warning = budget, critical = budget x 2.5.
- **Live tool state in /status** — active runs expose tool call
  count, loop detection status, and last 5 distinct tool names.
- **Loop detection events** — `loop_detected` is now recorded as
  a warn-level event in the run timeline with pattern type
  (consecutive_repeat, ping_pong, tool_spiral).

### Changed
- **Contextual loop steer** — loop warnings to the model now
  include the last 3 distinct tool names from the ring buffer
  (e.g. "Read -> Grep -> Read"), replacing the previous generic message.

## v0.21.1 - 2026-06-02

### Changed
- **Tool monitoring improvements** — `loopDetector.ResetForNewTurn()` resets
  warned flag and call history on `turn_start`, preventing stuck warnings and
  cross-turn false positives in multi-turn PI sessions.
- **Tool steer messages** now include elapsed time since run start
  (e.g. "Você já usou ferramentas 20 vezes (Bash) em 42s"), aiding
  diagnosis of tool-call explosions.
- **detectToolSpiral** uses case-insensitive prefix matching instead of exact
  equality, catching "Read", "ReadFile", "reading" and similar variants.

### Added
- **nudgeBuffer.AddToolEvent** — tool call summary from each successful turn
  is now attached to the nudge transcript, enriching nudge review context.

## v0.21.0 - 2026-06-02

### Added
- **Runlog Message Bridge** — `RunRecord` and `RunUpdate` now carry
  `InboundMessageID` and `OutboundMessageID`. Idempotent SQLite migration
  adds the columns on startup (zero default, COALESCE for legacy rows);
  the `idx_run_journal_session_outbound` index makes
  `GetLastOutboundMessage(session_file)` O(log n). Pipeline sets the
  inbound id at `Start` and best-effort updates the outbound id after
  the final `SendReply`. Content privacy preserved — only message IDs
  are persisted, never message text.
- **Mode Profiles** — per-user behavioural overlay system. New
  `Profile.ActiveMode` field (with PT/EN aliases: developer/dev/
  desenvolvedor, researcher/research/pesquisa/pesquisador, general/
  geral/auto). `mode_<name>.md` files in
  `users/<id>/personas/` are appended LAST in `BuildPromptForUser`
  (after IDENTITY/SOUL/USER/owner/project). Missing or invalid mode
  files are silently ignored. New `/mode` slash + natural-language
  command (registered via `bot.Handle` so Telegram's `@botname`
  suffix in groups is stripped). Active mode shown in `/agents` output
  with `(● ativo)` marker. Memory checkpoints get a `[mode:xxx]` tag
  in the note.
- **Profile enrichment** — new `Profile.Timezone` (IANA, empty = UTC)
  and `Profile.DefaultCWD` fields. Both decode from old JSON
  profiles as empty strings (backward-compat). `NormalizeTimezone`
  validates the IANA name and falls back to UTC on any error. Cron
  parser (`cronFastParse` + `parseCronWithLLM`) now uses
  user-local `now` and the timezone-aware prompt. Recurring cron
  jobs persist the timezone; the scheduler uses
  `computeNextRunInLocation` and normalizes the result to UTC so
  `ListDueJobs` comparisons remain correct. `DefaultCWD` is a final
  fallback in the CWD chain (agent > binding > session >
  `DefaultCWD`), applied only in private chats with no topic — never
  in groups or topics. Onboarding collects timezone (4 presets +
  manual IANA) after the profile step.

### Changed
- **Slash command dispatch is mandatory for new commands** — added
  `stripBotMention` defense in `MatchCommand` so any future slash
  command accidentally routed through text matching still works in
  groups/topics where Telegram appends `@<bot_username>`. The right
  fix remains `bc.bot.Handle("/cmd", handler)` so telebot strips the
  suffix and populates `c.Message().Payload`.
- **Cron time semantics use user-local time everywhere** — `now`
  passed through `cronFastParse` and the LLM prompt builder
  preserves the user's timezone, including in the rendered example
  (`%%s` placeholder ambiguity removed by substituting the actual
  offset directly).

### Fixed
- **`/mode` and `/agents` thread routing** — both now use
  `SendTextWithThread` so the reply stays in the forum topic where
  the command was sent. `/agents` was consolidated with the
  natural-language path (`lista agents` / `quais agents`) to use the
  same markdown + mode section output.
- **Stale-cache validation in `/model <name>`** — `cmdSetModel`
  now always force-refreshes from PI before validating, so a model
  added to PI 30 seconds ago can be set immediately. Cache is also
  cleared after the provider env refresh so the next listing
  reflects the new API key configuration.
- **`/model refresh` exposed as natural language** — `atualiza
  modelos`, `atualizar modelos`, `refresh modelos`, `recarregar
  modelos`, `atualiza a lista` all route to `cmdRefreshModels`.
- **Dead wrapper code** — removed the unused
  `BotController.buildSystemPrompt` wrapper in `telegram/pipeline.go`
  (it hardcoded `isPrivateChat: false`, which would have skipped the
  `DefaultCWD` fallback in private chats if ever called). The
  underlying `pipeline.Service.BuildSystemPrompt` is already
  thoroughly tested in `prompt_builder_test.go`.
- **Cron `%%s` in LLM prompt example** — was producing the literal
  `%s` in the rendered prompt, which could confuse the model into
  treating it as a format placeholder. Now substituted with the actual
  `offsetText` so the example is concrete
  (`2026-03-27T15:00:00-03:00`).
- **Code review remediation (PR #9)**:
  - `SendNudge` now wraps both HTML and plain-text retry errors
    instead of silently discarding the retry failure context.
  - `isMissingReplyTargetError` documented with migration path to
    `telebot.ErrNotFoundToReply` sentinel.
  - Dead legacy `processRun` (44 lines, `nolint:unused`) removed;
    active path is `processRunWithCancel`. Goroutine panic log
    messages corrected to reference the actual function name.
  - `GetLastOutboundMessage` error path now tested: when the run
    log returns an error, the nudge receipt is sent without reply
    targeting (no crash, no wrong reply).
  - Double-space formatting artifacts fixed in 3 test files.

### Migration Safety
- **Profile JSON** — new fields (`active_mode`, `timezone`,
  `default_cwd`) all use `omitempty` so existing profiles decode
  cleanly with empty values. No manual migration needed.
- **Runlog SQLite** — new columns are nullable with zero default;
  legacy rows return `0` via `COALESCE(...)` and remain valid.
- **Cron jobs** — no destructive change; existing rows have empty
  `timezone` and continue to run in UTC (the previous behavior).

## v0.20.4 - 2026-06-02

### Security
- **Context isolation in groups**: `ConversationKey` now includes `UserID`
  (3-column PK: `chat_id`, `thread_id`, `user_id`). Prevents user B in a
  group from seeing user A's continuity context. Legacy rows migrate
  automatically with `user_id=0` and remain accessible.
- **Session deactivation on crash**: `NewPersistentStore` now explicitly
  calls `DeactivateAll()` after loading the snapshot, guarding against
  stale active state on daemon crash between writes.

### Changed
- **Migration safety**: `ensureUserIDColumn()` runs inside a single SQLite
  transaction. If the daemon crashes mid-migration, the old table is
  untouched. Detection now uses `pragma_table_info.pk` instead of a
  fragile `strings.Contains` on the DDL.
- **Dream/nudge session accountability**: `SecurityContext` now includes
  `ChatID`, `ThreadID`, `UserID` in dream and nudge runs, enabling
  proper audit logging.

### Removed
- **Variadic `userID` from internal pipeline functions**: 8 functions now
  take `userID int64` directly instead of `...int64`. Removed the
  `sessionUserID()` helper — all call sites are explicit.

## v0.20.3 - 2026-06-01

### Fixed
- **Documentation drift**: corrected broken cross-references in
  `CONTRIBUTING.md` and `SECURITY.md`; aligned `README.md` current-state
  pointer and `internal/version/version.go` with the latest CHANGELOG entry.

## v0.20.2 - 2026-05-30

### Changed
- **Memory budget expanded**: `maxMemoryTotalChars` raised from 40K to 55K,
  `memorySummaryTriggerChars` from 30K to 45K. Compact mode now shows 5
  files (was 3), giving the model more context before switching to compact.
- **Memory cache TTL**: increased from 5s to 30s, reducing disk I/O during
  fast chat turns while still respecting explicit invalidations after writes.
- **Session lifecycle rotate threshold**: raised from 250K to 500K input
  tokens. The PI SDK handles auto-compaction internally (contextWindow -
  reserveTokens); rotation is now a last-resort safety net for corrupt
  sessions, not a routine token-management tool.
- **Compact threshold**: raised from 120K to 200K (informational only).
- **Post-rotate behavior**: after a successful rotation, `Continue` is now
  `true` instead of `false`, avoiding unnecessary cold_resume + checkpoint
  injection on the very next message.

### Fixed
- **MEMORY.md duplicate entries**: new `dedupMemoryIndex()` removes
  duplicate index entries by filename before loading memory into the prompt.
  Prevents duplicate entries from bloating the index and wasting token budget.

## v0.20.1 - 2026-05-29

### Fixed
- **Cron jobs without agent**: `BridgeCronRuntime` now extracts
  `Set cwd to <path>` from the cron prompt and elevates the capability
  profile to `execute_safe`, giving the LLM Bash/Read/Write tools.
  Previously, cron jobs without an explicit `AgentName` would run in
  `observe` mode (only Glob + LS) and fail to execute scripts.

## v0.20.0 - 2026-05-28

### Added
- **User × Project memory isolation**: `loadMemoryContents` now loads a
  user-scoped project memory layer between conversation project memory and
  user personal memory. Two users in the same project no longer share project
  memory. Cache invalidation covers the new directory.
  Closes Sprint E: user-scoped project memory is now wired end-to-end.

### Changed
- **Pipeline decomposition**: `pipeline.go` split into 4 cohesive files
  (`tool_monitoring.go`, `concurrent_message.go`, `redaction.go`,
  `turn_lifecycle.go`), reducing the file from 2586 to 1706 lines.
- **Bridge bundle sync**: `internal/bridge/bundle.ts` and compiled bundles
  synced with stall-steer fix and enhanced billing error detection.

### Fixed
- **Bridge billing error detection**: Added zero-token heuristic and
  diagnostic logging to detect silent PI SDK API errors (e.g., expired
  credits, auth failures) that previously returned empty unhelpful results.

## v0.19.8 - 2026-05-27

### Fixed
- **Session counter preservation**: `SetSession()` and `Set()` now use upsert
  pattern — suspect counters (emptyResults, processDeaths, suspectCount) and
  failure metadata are preserved when updating existing sessions. Fixes
  infinite cold-resume loop where rotation threshold could never be reached.
- **Streaming stall recovery**: `lastEventTime` now only updates on
  content-producing events (text deltas, tool execution), not lifecycle events
  (turn/compaction/retry). Steer flags reset when activity resumes, allowing
  repeated intervention on subsequent stalls. Added try/catch to prevent
  bridge crash on synchronous steer throw.
- **Stall observability**: Steer success now logged; urgent steer
  differentiated from regular steer in logs.
- **Silent PI SDK failure detection**: Added three detection paths for errors
  that the PI SDK clears from `state.errorMessage` between runs:
  `errorMessage`, last message `stopReason`/error fields, and a 0-token
  heuristic (session has prior work but returned no tokens). Previously
  sessions with API errors (e.g., 401 billing) would silently complete with
  zero tokens and contaminate suspect counters.
- **Billing error detection**: Added `isBillingError()` in Bridge to detect
  PI SDK credit/balance errors and surface a user-friendly Portuguese message
  ("Troque o modelo com /model ou adicione créditos"). Billing errors are
  flagged as `ACTION_REQUIRED` in the pipeline to prevent infinite rotation
  and noisy retries.

## v0.19.7 - 2026-05-26

### Fixed
- **Cold/inactive priority**: Sessions inactive without suspect failures now
  cold-resume regardless of enriched token stats, preventing unnecessary
  rotate+summary cycles on first message after idle.
- **Suspect thresholds**: Single empty result or process death no longer
  triggers rotation. Default thresholds increased from 1 to 2; only
  repeated suspect failures (≥2) cause rotation.
- **ActionRotate UX messages**: Replaced technical lifecycle phrases with
  neutral human-readable messages per Long Flow UX v2.

## v0.19.6 - 2026-05-26

### Added
- **Long Flow UX v2**: Lifecycle decision order updated so active healthy large
  sessions continue without Go-triggered compaction (PI SDK owns normal compaction).
  Cold/inactive sessions cold-resume before any compact decision. Dangerous
  sessions still rotate or recover safely.
- **UX message cleanup**: Tool-call tracker warnings, loop detector messages,
  and heartbeat updates now use human progress language without technical terms
  (`calls`, `ferramentas`, tool names, or raw counts).
- **Lifecycle tests**: Added `TestEvaluateLifecycle_InactiveAboveCompactThreshold`
  verifying cold resume takes priority over compaction for inactive sessions.
- **UX tests**: Added `TestToolCallTracker_WarningMessageOmitsTechnicalTerms`,
  `TestToolCallTracker_CriticalMessageOmitsTechnicalTerms`,
  `TestToolCallTracker_EveryNMessageOmitsTechnicalTerms`,
  `TestLoopDetector_UserMessageIsNeutral`,
  `TestHeartbeatMessage_OmitsChamadasDeFerramenta`, and
  `TestHeartbeatMessage_NormalModeOmitsToolCounts`.

### Changed
- `EvaluateLifecycle` no longer returns `ActionCompact` for sessions above
  `CompactAfterInputTokens`. Active healthy large sessions return `ActionContinue`.
- Cold/inactive check moved before the large-token check in `EvaluateLifecycle`
  priority order, ensuring cold sessions resume before any compaction decision.
- `toolCallTracker` user-facing messages: removed `calls`, `ferramentas`, tool
  name, and raw count; replaced with consolidation-focused progress language.
- `loopDetector` user-facing message: replaced "Pare o que está fazendo" with
  neutral "consolidar" wording; steer retains imperative instructions.
- `heartbeatMonitor` messages: removed `chamadas de ferramenta` and `ferramentas
  ativas`; normal mode shows simple "processando" notice.

## v0.19.5 - 2026-05-25

### Security
- Hardened Bridge Bash tool policy to fail closed for non-allowlisted commands.
- Blocked command-composition and sensitive-path bypasses in safe Git/build/test commands.
- Added Bridge policy regression tests and CI coverage for typecheck, build, and policy tests.
- Redacted sensitive tokens and paths before audit log persistence in Bridge and Go audit paths.

### Reliability
- Added panic recovery and bounded timeout handling for async runtime/pipeline paths.
- Ensured project index rebuild state resets after recovered panics.

## [0.19.4] - 2026-05-25

### Added
- **Cron thread isolation**: `TargetThreadID` for topic-thread delivery; jobs
  list/cancel scoped by owner+chat+thread
- **Cron SecurityContext**: attach enabled block-mode context with explicit
  safe `AllowedTools` (non-empty, excluding Read/Write/Edit/Bash for no-agent)

### Fixed
- **Bridge path traversal**: normalize relative/absolute paths before resolving;
  nested traversal via `subdir/../../outside` blocked
- **Bridge Bash/make policy**: block deploy/install/run; reject `-f`/`--file`/`-C`
  flags, variable assignments, and shell metacharacters in any position after `make`
- **Bridge orphan process**: kill/reap child on readLoop unexpected exit
- **Pipeline activeSessions race**: replace noop CancelFunc with real cancel
  context; `activeRun` struct + `CompareAndDelete` for race-free ownership
- **Pipeline runLogStates**: protect map iteration with mutex
- **Session persistence lost-update**: os.CreateTemp + atomic generation counter
  to prevent stale snapshots on concurrent persists
- **Cron no-agent/no-cwd**: defaults to observe profile with safe metadata-only
  tools instead of nil slice (avoid bridge SDK default fallback)

### Security
- **Cron security defaults**: always pass explicit non-nil `AllowedTools` to
  prevent bridge from applying SDK defaults (which may include Write/Edit/Bash)

## [0.19.3] - 2026-05-25

### Fixed
- Enforce Bridge source sync between `bridge/index.ts` and embedded `internal/bridge/bundle.ts`.
- Fix Bridge TypeScript type errors and add CI typecheck.
- Fix `make bridge` to use the canonical build script with `createRequire` banner.
- Resolve golangci-lint findings from review hardening.

## [0.19.2] - 2026-05-24

### Added
- **Long execution protection**: `toolCallTracker` warns user+model at 20, 50, and
  every 50 tool calls via `steer()` — prevents silent tool-call explosions
- **Loop detection**: `loopDetector` detects consecutive repeats, ping-pong
  patterns (A-B-A-B), and read-only spirals — breaks repetitive cycles with
  steer intervention
- **Timeout gradativo**: warns user at 25min and steers model to wrap up with
  partial summary, 5min before the 30-min hard timeout
- **Enhanced heartbeat**: includes tool call count every 8 beats
  (`"⏱️ 5m0s — processando (35 chamadas de ferramenta)"`)
- **Cold resume aprimorado**: checkpoint de timeout agora inclui a resposta
  parcial do assistente (`partialAssistant`) — modelo retoma de onde parou
  em vez de começar do zero
- **Streaming stall recovery**: bridge envia steer ao modelo após 60s e 120s
  de stall — quebra silêncio prolongado com instruções progressivas
  em vez de apenas logar o diagnóstico
- **Continuity snapshot**: inclui `LastCheckpoint` no fallback context para
  fornecer mais contexto no cold resume

## [0.19.1] - 2026-05-24

### Fixed
- **Goroutine recovery**: Added `defer recover()` to proxyChannel, album flush timer, and cmd.Wait() wrappers — prevents daemon crash on panic
- **Nil pointer safety**: Added nil bridge checks in `Cancel()` and `WorkStatus()` — prevents panic when called before bridge initialization
- **Process hang**: Added 5-second timeout to `cmd.Wait()` in `Stop()` and `cleanupAfterPanic()` — prevents infinite daemon hang on zombie processes
- **Mutex contention**: Released session mutex during disk I/O in `persistLocked()` — prevents cascading latency on all session operations
- **Race condition**: Fixed data race between `recordToolUse` and `completeRunLog` — prevents runlog corruption on concurrent tool updates
- **Goroutine leaks**: Added 30-min timeout to bridge Execute proxy and 30s timeout to ExecuteSync drain — prevents unbounded goroutine leaks
- **Audit reliability**: Logged audit write, file close, and rename errors instead of silently dropping them
- **Auth reliability**: Validated auth symlink target existence on startup — recreates broken symlink automatically
- **Secret redaction**: Applied redaction before truncation in 7 locations (cron memory loading, dream consolidation, prompt builder, document upload) — prevents secret leakage through truncated data
- **Secret leakage**: Added `RedactSecrets()` to 6 additional `log.Printf` calls in Telegram bootstrap and command handlers
- **Error visibility**: Logged 12 swallowed `SendError`/`SendText` failures — prevents silent message delivery failures
- **Session locking**: Reverted RLock to Lock in 5 session read methods that mutate `lastSeen` — prevents data races on concurrent reads

### Added
- **Regression tests**: 5 new tests for nil bridge guards and runLog WaitGroup correctness

## [0.19.0] - 2026-05-24

### Removed
- Plan Mode feature entirely removed (feature pruning)
  - Removed `internal/planning/` package and all planning state management
  - Removed `/plan*`, `/execute` Telegram commands, menu entries, help text
  - Removed Plan Mode prompt injection, offer heuristic, intent detection
  - Removed artifact observation and reconciliation
  - Planning remains conversational and user-driven, case by case
  - Orchestrator and `aurelia-plan` execution preserved for legacy path

## [0.18.0] - 2026-05-24

### Added
- **Plan Mode Architecture** (Sprint D, T0–T13):
  - `internal/planning/` package with `State`, `Store`, `OfferStore`, `Artifact`, `ProjectContext`
  - SQLite persistence for planning state and offers with optimistic locking
  - Stat-only project discovery: detects layouts (TLC, RFC, ADR, planning), stacks (Go, Node, Python, Rust), git, docs
  - `BuildPlanningPrompt()` — injects planning context into system prompt when state is active
  - Tool observer — watches Write/Edit/MultiEdit events and tracks materialized artifacts
  - Offer-only heuristic — offers Plan Mode on intent detection, never imposes; 5-minute throttle
  - Commands: `/plan`, `/plan status`, `/plan list`, `/plan cancel`, `/plan reset`, `/execute`
  - Safe handoff to orchestrator via `ExecutionContext` — only executes when state is `awaiting_exec`
  - State cleanup after successful execution; preservation on failure
  - E2E test covering full Plan Mode flow
- **Transport Abstraction** (T-1, from Sprint D):
  - `internal/transport/` package with generic `Transport` interface
  - `TelegramTransport` implementing `Transport`, reusing existing send helpers
  - Desacouples pipeline from Telegram-specific transport

### Changed
- `planningKeywords` no longer includes approval/execution terms ("aprovado", "execute", etc.)
- Replaced silent `BuildOrchestratorPrompt` injection with explicit Plan Mode offer

### Fixed
- **Plan Mode command registration** — wired `/plan*`, `/execute` handlers to Telegram bot routes, menu, and help text
- **Telegram menu registration** — removed invalid spaced commands (`plan status`, `plan list`, etc.) from `SetCommands` to prevent `BOT_COMMAND_INVALID (400)` failure
- **Plan Mode thread routing** — all plan command replies now include `ThreadID` so responses arrive in the correct topic/thread instead of the general chat

## [0.17.0] - 2026-05-24

### Added
- **transport**: Extract generic `Transport` interface from Telegram (T-1, Sprint D).
  - New `internal/transport/` package with `Transport`, `IncomingMessage`, `OutgoingMessage`, `ImageAttachment`.
  - `TelegramTransport` implements `Transport` reusing existing send/format helpers.
  - `telegramPipelineOutput` delegates `SendText`, `SendError`, `SendReply`, `StartTyping` to `Transport`.
  - `MockTransport` in `transport_test.go` for future pipeline tests.
  - Zero regressions: all Telegram and pipeline tests pass unchanged.
  - Prepares ground for TUI (Sprint J) and other future surfaces.

## [0.16.1] - 2026-05-24

### Security
- **H-01**: Fix topic memory containment root mismatch — topic memory writes now accepted under instance root.
- **H-02**: Prevent PII leakage in system prompt — absolute filesystem paths replaced with aliases.
- **M-01**: Cap memory file reads at 9000 bytes to prevent OOM.
- **M-02**: Cap memory fact writes at 1MB to prevent disk exhaustion.

### Changed
- Canonicalize topic memory path to `~/.aurelia/topics/...`.
- Canonicalize team memory path to `~/.aurelia/projects/<slug>/team/`.
- Update Node.js prerequisite to `>=20.6.0`.
- Refactor memory_writer.go and prompt_builder.go helpers for maintainability.

### Added
- `.specs/codebase/AGENT_RESPONSIBILITY_MODEL.md` — PI↔Aurelia responsibility boundary.
- Updated specs: project-memory, wiki-memory, ARCHITECTURE, STACK, ROADMAP.
- Updated README with 6-scope memory model.

## [0.16.0] - 2026-05-24

### Added

- **orchestration**: Close Orchestration Cycle — execution now closes end-to-end.
  - `ExecutionContext` with `RunID`, `RepoRoot`, `BaseBranch`, `ChatID`, `ThreadID`, `Feature`, `CreatePR`.
  - Git preflight validates clean base tree, correct branch, and `gh` availability.
  - Worktree run namespace (`worker/<runID>/<task>`) with isolation across runs.
  - Artifact collection per task: `git status`, `git diff --stat`, `git diff`, verify command.
  - Fail-closed validation with artifact-aware prompt; bridge/parse errors return error.
  - Per-task retry loop (up to 3 attempts) with feedback appended to user prompt.
  - Dependency skip: dependents of failed/unverified/escalated tasks are marked `skipped`.
  - Serial merge of approved worktrees in deterministic task-id order after each wave.
  - Merge conflict stops the run and preserves worktree/branch for manual recovery.
  - `ExecutionManifest` tracks task statuses: `pending`, `running`, `approved`, `failed`, `skipped`, `unverified`, `escalated`.
  - `UpdateTasksStatus` marks checkboxes only for `TaskApproved`.
  - `CommitChanges` stages only provided files; returns `ErrNothingToCommit`.
  - Optional PR creation when `plan.CreatePR=true` and `gh` available; friendly note otherwise.
  - Feature doc lookup via `plan.Feature` (`loadFeatureDocs`) instead of alphabetical glob.
  - Integration smoke test: one-task plan in temp repo on non-main branch.
- **plan schema**: `Plan` gains `Feature`, `CreatePR`, `Verify`; `Task` gains `Verify`.
- **worker prompt**: `BuildWorkerPrompt` no longer embeds full task body; uses summaries only.
- **orchestrator config**: `MaxValidationRetries` (default 3) and `VerifyTimeout` (default 2m).

### Changed

- `ExecutePlan` signature now accepts `ExecutionContext` and `Validator` callback, returning `(*ExecutionManifest, []TaskResult, error)`.
- `Validate` signature now accepts `*ArtifactSnapshot`; bridge/parse failures return error.
- `TaskResult` extended with `Status`, `Approved`, `Skipped`, `Attempts`, `ChangedFiles`, `Verify`.

### Fixed

- `BuildWorkerPrompt` duplicate task body removed (was wasting tokens and confusing log diffing).

## [0.15.0] - 2026-05-23

### Added

- **session-lifecycle**: gerenciamento automático de ciclo de vida de sessão PI.
  - Estados de saúde: healthy, large, suspect, dangerous, cold.
  - Decisões automáticas: continue, cold_resume, compact, rotate.
  - Estatísticas reais do PI (input_tokens) direcionam compactação/rotação.
  - Limiares `MaxEmptyResultsBeforeRotate` e `MaxProcessDeathsBeforeRotate`.
- **bridge**: novos comandos `get-session-stats`, `compact-session`, `rotate-session`.
- **bridge**: forwarding de eventos de lifecycle (compaction, agent, turn, auto_retry).
- **session**: metadados de falha (timeout, empty result, process death) persistem
  em `sessions.json` e sobrevivem a restart/deploy.
- **config**: seção `session_lifecycle` com validação de limites.
- **ux**: mensagens no Telegram para compactação e rotação de sessão.

### Fixed

- **session**: process death em retry agora marca o userID correto, preservando
  isolamento em grupos/forums.
- **session**: compactação/rotação com falha registra metadado de falha.
- **security**: summary de rotação passa por redaction e escape de delimitadores.

## [0.14.2] - 2026-05-23

### Added
- **ci**: adicionados gates paralelos de lint e segurança no GitHub Actions.
- **make**: adicionados `make lint`, `make sec` e `make check` para paridade local com CI.
- **session**: sessões PI do Telegram agora são persistidas e retomadas em modo frio após restart/deploy.
- **session**: notificação automática para sessões interrompidas recentemente, com retomada segura via `continuar`.

### Changed
- **lint**: baseline limpo com `errcheck`, `govet`, `ineffassign`, `staticcheck` e `unused` habilitados.

### Technical Debt
- **ci-hardening**: reavaliar futuramente `gocritic`, `misspell` e `goconst`.
  Eles ficaram fora do gate inicial por ruído de estilo/PT-BR/constantes artificiais.
- **staticcheck**: reavaliar checks de estilo `ST1020`, `ST1016` e `ST1005`,
  desabilitados no baseline atual para manter o gate high-signal.

## [0.14.1] - 2026-05-23

### Fixed
- **lint**: resolvidos 7 problemas de lint e testes identificados pelo relatório
  Conrado após o sprint de observabilidade v0.14.0.

## [0.14.0] - 2026-05-23

### Features

- **observability**: new local observability layer with run_events correlation,
  structured slog logging, phase constants, and Recorder interface.
- **schema**: run_journal extended with user_id, entrypoint, agent_name, provider,
  model, capability_profile, duration_ms, tokens, cost, error_class,
  timeout_origin, used_fallback, session_file, parent_run_id.
- **run_events table**: durable timeline per run with indexes.
- **pipeline correlation**: RunContext created before Bridge execution; events
  emitted for telegram_received, bridge_request_started, tool_use, tool_result,
  bridge_result, run_completed, run_failed, run_timed_out, retry, fallback.
- **/status upgrade**: now shows short run_id, provider/model, duration, tokens,
  cost, and error info for failed runs.
- **CLI debug**: `aurelia debug last|run|errors|metrics` with --json output.
- **Telegram debug**: owner-only /debug last, /debug run, /debug errors.
- **local metrics**: aggregate queries over time windows with breakdown by
  provider, model, and entrypoint (p50/p95 duration, tokens, cost).
- **docs/OBSERVABILITY.md**: operator guide covering CLI, Telegram, config.

## [0.13.9] - 2026-05-22

### Security
- Added environment variable overrides for API keys and Telegram bot token without writing env secrets back to config.
- Hardened `/cwd` path resolution with cleaned/symlink-resolved authorized prefix validation.
- Delimited and size-limited uploaded Markdown document content before prompt injection.
- Added dedicated rotating security audit log at `~/.aurelia/audit.log`.
- Differentiated `privileged` from `execute_safe` capability profile and added regression coverage.

## [0.13.8] - 2026-05-22

### Changed
- Roadmap/specs now mark User Isolation runtime hardening as complete and audited.
- Clarified that user×project private memory moved to Sprint D, while session/runtime/Bridge isolation is closed.

## [0.13.7] - 2026-05-22

### Fixed
- Bridge: modelo não encontrado agora lança erro claro em vez de log silencioso
  que fazia o processamento travar sem resposta.
- `/stop` agora passa `userID` para cancelar a sessão correta (antes usava
  `userID=0` que não casava com a chave de sessão).
- Daemon: `auth.json` agora é symlink para `~/.pi/agent/auth.json` em vez de
  cópia única, evitando credenciais stale que causavam hangs silenciosos.
- Config: `telegram_allowed_group_ids` não é mais perdido na serialização
  (removido `omitempty` que causava ciclo nil→vazio→omissão).
- Config: `default_owner_user_id` não é mais perdido, e normalize preenche
  do primeiro whitelist user quando zero.
- Goroutine `chatActionLoop` agora tem `defer recover()` para não morrer
  silenciosamente em caso de panic.

## [0.13.6] - 2026-05-22

### Fixed
- Model cache pre-warming: bridge agora inicia e popula cache de modelos durante
  a inicialização do bot, eliminando timeout de 10s e cache vazio por 5 minutos
  após restart do daemon.
- Timeout de `getModels` aumentado de 10s para 30s em operações de modelo
  (`cmdSetModel`, `handleModelCommand`) para garantir que bridge fria tenha
  tempo de iniciar.
- Resultado vazio do bridge não é mais cacheado — evita "modelo não encontrado"
  falso persistente quando a bridge retorna lista vazia temporariamente.
- Auto force-refresh: quando cache está vazio, `/model <nome>` tenta novamente
  com força total antes de declarar "não encontrado".
- `lista modelos` agora prioriza provedores locais (`ollama`, `ollama-tailscale`,
  `lm-studio`) antes do limite de exibição de 25 modelos.
- Botão refresh mostra resumo com timestamp e modelos locais, eliminando erro
  "message is not modified" do Telegram.
- Mensagem de permissão negada em callback de modelo restaurada para `c.Edit()`
  (Telegram inline), corrigindo teste quebrado `TestHandleModelCallback_NonOwnerSetDeniedWithoutMutation`.

### Dívida Técnica
- Model menu não mostra provedores locais (ollama-tailscale, lm-studio) em alguns
  cenários pós-restart. Suspeita: cache de modelos não é populado corretamente
  quando bridge inicia pela primeira vez (race condition entre prewarm e primeiro
  uso do `/model`). Solução permanente: migrar list-models para endpoint Go direto
  com PI SDK ou implementar descoberta Ollama nativa em Go.

## [0.13.5] - 2026-05-22

### Fixed
- Bridge `list-models` agora usa `ModelRegistry.getAvailable()` em vez de
  `getAll().filter(hasConfiguredAuth)`. O método anterior só verificava
  `auth.json`, omitindo provedores como Ollama cuja chave de API está definida
  no próprio `models.json` (ex: `"apiKey": "ollama"`).

## [0.13.4] - 2026-05-22

### Added
- `/model refresh` command and `🔄 Atualizar modelos` button for explicit PI model catalog refresh
- `mdl_refresh` callback handler with owner-gated force-refetch, cache update, and menu redraw
- `TestCmdRefreshModels_BridgeUnavailable`, `TestCmdSetModel_OwnerRefreshBypassesFreshCache`,
  `TestCmdSetModel_NonOwnerRefreshDeniedWithoutFetch`, and
  `TestHandleModelCallback_NonOwnerRefreshDeniedWithoutFetch` for refresh security boundary and edge cases

### Fixed
- Bridge `healthTimer` is now declared outside `try` to prevent `ReferenceError` in early-exit paths
- Removed redundant cache write in `handleModelCommand` (`getModels` already populates cache)
- `cmdRefreshModels` now handles empty model list gracefully instead of showing `✅ 0 modelos`

### Changed
- `getModels` uses `force` parameter to bypass 5-min cache TTL on refresh
- Model listing commands use `activeModelLister()` interface instead of direct `bc.bridge` access
- `sendProviderMenu` includes refresh button as first row

## [0.13.3] - 2026-05-22

### Changed
- Documentation and roadmap now describe the current architecture thesis: PI SDK owns the cognitive/execution engine, while Aurelia owns product identity, Telegram UX, scoped memory, Wiki direction, workflows, policy/audit and continuity.
- Updated stale specs to reflect v0.13.x state: PI compaction/context loading are active, security wraps `session.agent.beforeToolCall`, `internal/agents` remains an Aurelia product-layer boundary for now, and User Isolation hardening is focused on scoped `CancelAllForUser`.
- Added deterministic PI-boundary validation tests for Bridge compaction, context-file loading, `session_file` emission, security hook API usage, and Aurelia-owned specialist agent metadata.
- Orchestration handoff now preserves thread/cwd/user context, refuses plan execution without a bound cwd, runs git preflight before worker/doc operations, and uses run-scoped orchestrators for the handoff repository.
- Orchestration worktrees now use run-scoped branch/path namespaces, captured-base-branch merge, startup orphan cleanup counts, and per-repository serialization for base checkout mutations.
- Model selection now supports `PI default` mode via `/model auto`, allowing the PI SDK to choose the default model when no explicit Aurelia override is configured.

### Fixed
- Security guard-rails no longer throw "PI SDK version too old" — the bridge was using
  `session.on("tool_call")` which doesn't exist in the PI SDK. Replaced with wrapping
  `session.agent.beforeToolCall`, the correct hook for intercepting and blocking tool calls.
- `CancelAllForUser` now cancels only sessions owned by the target Telegram user and sends scoped bridge `abort` commands with `chat_id`, `thread_id`, and `user_id`, avoiding cross-user cancellation in shared chats/topics.
- Orchestration workers now use isolated non-persistent Bridge session scopes, worktree-required tasks fail closed if worktree creation fails, validation/consolidation run in the handoff cwd, and Telegram preflight errors no longer include dirty file paths or raw git output.
- Worktree merge failures now fail the task, emit a sanitized `merge_failed` event, preserve the worker branch/worktree for recovery, validate run IDs before git commands, and abort conflicted merges cleanly.
- Model switching is consistently owner-gated across slash commands, natural-language commands, and inline callbacks; callback selections are revalidated against the PI model list before persistence.

## [0.13.2] - 2026-05-21

### Fixed
- `EnsureBridge` now detects stale `bundle.js` on disk by comparing a SHA-256 hash of the embedded TypeScript source (`.source-hash`). When the source changes (e.g. timeout fix from 10min to 30min), the bundle is automatically rebuilt — eliminating the root cause of persistent query timeouts.

## [0.13.1] - 2026-05-21

### Fixed
- Reinstated per-user session scoping for bridge resume/session storage and bridge-side active session commands (`steer`, `follow-up`, `abort`, `get-state`), preserving User Isolation semantics.
- Migrated runtime reset, retry, timeout, empty-result, prompt continuity and status flows to user-scoped session APIs so two users in the same chat/topic do not share or clear each other's PI session.
- Increased the bridge idle watchdog from 2 to 15 minutes and aligned orchestration timeout to 30 minutes to avoid premature cancellation of long PI-managed runs.
- Timeout runlog/continuity entries now distinguish `max_execution_timeout`, `idle_bridge_timeout`, `bridge_query_timeout`, and `provider/pi_timeout` origins.

## [0.13.0] - 2026-05-21

### Changed
- Bridge model resolution: replaced custom `resolveModelFromRegistry()` (~42 lines of fuzzy matching) with native PI SDK `ModelRegistry.find()` + exact-ID fallback
- Bridge security hooks: simplified to single source of truth in TypeScript; Go now keeps only security config/profile types while enforcement runs in the Bridge
- Bridge session management: simplified `internal/session/store.go` to track `sessionFile` (disk path) instead of opaque `sessionID`; Bridge emits `session_file` in `system` and `result` events
- Bridge context pruning: enabled PI SDK `SettingsManager.compaction` (`enabled: true`); removed manual token-threshold auto-reset logic from the pipeline
- Bridge prompt assembly: delegated `CLAUDE.md`/`AGENTS.md` discovery to PI SDK `DefaultResourceLoader` (`noContextFiles: false`); removed `buildProjectDocsSection()` from prompt builder (~24 lines)
- `/usage` command now reports that token usage is managed by PI SDK compaction instead of manual tracking

### Removed
- `internal/security/security_test.go` — tests for removed Go policy evaluator
- `internal/session/tracker_test.go` — tests for removed manual tracker/reset behavior
- `buildProjectDocsSection()` from `internal/pipeline/prompt_builder.go`; PI SDK discovers context files natively
- Auto-reset logic in pipeline (`resetSessionAfterSuccessfulTurn`, token threshold checks)

### Fixed
- Reduced total codebase by ~1.312 lines while preserving all user-facing functionality

## [0.12.0] - 2026-05-20

### Added
- Bridge-side session management: sessions persist after query for steer,
  followUp, and abort commands
- New bridge commands: steer (interrompe e redireciona), follow-up
  (enfileira após atual), abort (cancela)
- get-state bridge command for pipeline to query session status
  (isStreaming, pendingCount)
- Idle timer (5 min) auto-disposes inactive sessions on the bridge

### Changed
- Pipeline no longer manages in-process queue — delegates
  cancel/supersede/follow-up classification to bridge commands
- Text splitting now converts markdown→HTML before splitting at tag
  boundaries, preventing broken HTML in Telegram messages
- ReportToolResult only appends " ✓" instead of full tool result
  for cleaner progress display

### Removed
- In-process runSupervisor (queue logic, cancel, supersede) — replaced
  by bridge-side session lifecycle

## [0.11.5] - 2026-05-20

### Changed
- Nomes das ferramentas no progresso encurtados de frases completas
  ("📖 lendo arquivo") para rótulos curtos ("📖 read")

### Removed
- Logs de debug do streaming (first-delta/first-3-chars) removidos do pipeline
  e do progress reporter — eliminando ruído nos logs.

## [0.11.4] - 2026-05-20

### Changed
- Nomes das ferramentas no progresso encurtados de frases completas
  ("📖 Reading file...") para rótulos curtos ("📖 read")

### Fixed
- Streaming: primeiro caractere do texto do assistente não é mais perdido
  — flush envia o texto completo acumulado (assistantText) em vez do
  incremental (textSinceLastFlush), evitando que o caracter inicial
  desapareça após tool_use intermediário

## [0.11.3] - 2026-05-20

### Corrigido
- Primeiro caractere do streaming não é mais cortado: `lastStreamFlush` agora
  inicializado com `time.Now()` em vez de zero value, evitando flush imediato
  do primeiro fragmento de texto (que sobrescrevia o início da frase).

### Adicionado
- Resumo dos resultados das tools agora aparece no progresso em tempo real:
  "📖 Reading file... → [3 files found, 240 lines]" em vez de apenas
  "📖 Reading file..."

## [0.11.2] - 2026-05-20

### Fixed
- Audio transcription failing: temp file now preserves original extension
  (.ogg/.mp3) so Groq Whisper API accepts the file format
- Error messages leaking to wrong chat in group topics: SendContextText now
  passes ThreadID via SendOptions, keeping responses in the correct topic
- Four additional SendContextText calls (album, document, image handlers)
  now also pass ThreadID for topic-safe error messages

### Changed
- Groq STT model upgraded from whisper-large-v3 to whisper-large-v3-turbo
  (faster, same accuracy)
- Added explicit language=pt and temperature=0.0 to Groq transcription
  requests for better Portuguese accuracy and deterministic output

## [0.11.1] - 2026-05-20

### Fixed
- Pipeline memory split: per-user memory layer added to loadMemoryContents,
  bridging nudge writes (~/.aurelia/users/<id>/memory/) with pipeline reads
- isOwner detection: UserGate now compares userID against config's
  DefaultOwnerUserID instead of hardcoded false
- Per-user USER.md stub fallback: when the per-user USER.md is an
  auto-generated stub, the rich global USER.md content is appended as
  "Legacy Preferences"
- migrate-multi-user --force flag: was defined but never actually
  bypassed conflict detection; now properly overwrites destination files

### Changed
- PromptBuilder.buildMemoryInstructions and loadMemoryContents accept
  userID int64 parameter for per-user memory loading
- NewUserGate accepts ownerUserID int64 for dynamic owner detection
- BotController wires ownerUserID from config.DefaultOwnerUserIDOrFallback()

## [0.11.0] - 2026-05-20

### Added
- User Isolation: runtime state now scoped per authorized Telegram user_id
- TurnContext, SessionKey{chat,thread,user}, ConversationKey{chat,thread}
- internal/users/ package: Profile (JSON), Resolver (paths), Store (CRUD)
- migrate-multi-user CLI with --dry-run, --resume, --force, two-phase moves
- Cron ownership: ListByOwner, GetByOwnerAndID, lifecycle by owner
- Session/persona per-user: BuildPromptForUser with per-user USER.md
- Memory/dream/nudge per-user: user-scoped dirs, per-SessionKey buffers
- Onboarding flow: conversational name+bio, language detection (pt/en)
- UserGate middleware: intercepts unprofiled users before commands/pipeline
- /users command (owner-only): list authorized users
- /forget-me command: self-deletion with inline confirmation
- Owner-only guard on /model and global config commands
- CancelAllForUser in pipeline for /forget-me cleanup

### Changed
- CWD remains shared per conversation (ConversationKey), not per-user
- Topic memory stays global in ~/.aurelia/topics/
- NudgeBuffer keyed by SessionKey (chat+thread+user)

## [0.10.0] - 2026-05-20

### Adicionado
- Timeout deslizante (idle timeout): substitui o timeout fixo de 10 minutos por
  um teto máximo de 30 minutos + janela deslizante de 2 minutos sem eventos.
  Se o bridge estiver produzindo eventos (text_delta, tool_use), o cronômetro
  reseta — eliminando timeouts falsos em tarefas longas mas ativas.
- Streaming de texto em tempo real: o texto gerado pelo modelo (eventos
  `assistant`/text_delta) é enviado ao usuário durante o processamento via
  edição da mensagem de progresso, eliminando o silêncio durante tarefas longas.
- Métricas de progresso: a barra de progresso agora exibe o número de
  ferramentas usadas, total aproximado de caracteres gerados, e um snippet
  do texto sendo produzido (truncado a 400 caracteres).

### Alterado
- `bridgeExecutionTimeout` aumentado de 10 para 30 minutos.
- Timeout do bridge JS (`timeoutMs`) aumentado de 10 para 30 minutos para
  alinhamento com o timeout máximo do Go.
- `handleContextOutcome` agora reconhece qualquer erro de contexto (`ctx.Err() != nil`),
  não apenas `DeadlineExceeded`, cobrindo corretamente cancelamentos por idle timeout.

## [0.9.0] - 2026-05-20

### Adicionado
- Progressive Summarization na Continuity Engine: a cada 5 turns, o LLM gera
  um resumo acumulado da conversa armazenado no `ConversationState`, substituindo
  o truncamento determinístico. Configurável via `summary_interval` (0 = desliga).
- Thinking heartbeat: quando o modelo processa sem ferramentas por >15s, envia
  "⏱️ Xm Xs — processando sem ferramentas ativas no momento" como feedback visual.

### Alterado
- Fila de mensagens agora aceita até 3 mensagens enfileiradas por chat/thread
  (antes: apenas 1, com sobrescrita silenciosa). Mensagens excedentes recebem
  aviso explícito. FIFO preservado.
- Continuity freshness: continuity block só é injetado quando necessário,
  economizando ~500-1000 tokens/turn em sessões ativas. Hot <5min + sessão ativa
  = skip; cold >7d = skip; continuation explícita = sempre injeta.
- Alinhamento com PI SDK: `MaxSessionTokens` aumentado de 100K para 180K, pois
  o PI SDK já gerencia compactação automática. Auto-reset agora é safety net.
- Fallback context transfer: antes de trocar para provedor secundário, captura
  resumo da continuidade e injeta no system prompt do fallback para minimizar
  perda de contexto.
- Warning zone adicionada ao tracker (log quando sessão atinge 80%+ do threshold)
  para futuros nudges informativos.

### Corrigido
- N/A (nenhum bug corrigido nesta versão; todas as mudanças são melhorias)

## [0.8.1] - 2026-05-20

### Corrigido
- Telegram reaction emojis agora usam apenas emojis permitidos (👀→👍, ✅→🎉),
  eliminando erros REACTION_INVALID nos logs.
- Log de divergência de conteúdo agora só dispara em diferenças significativas (>500 chars),
  reduzindo ruído de streaming normal do SDK.

### Removido
- Logs verbosos de session store e system prompt breakdown (~2 linhas/mensagem) removidos.

## [0.8.0] - 2026-05-20

### Segurança
- Implementado Security Guard-Rails completo com CapabilityProfile governance (5 níveis: observe, read_only, edit_project, execute_safe, privileged).
- Policy engine com EvaluateToolCall: detecção de comandos destrutivos, exfiltração e paths sensíveis (.env, ~/.ssh, etc).
- Bridge hook `pi.on('tool_call')` com fail-closed — bloqueia tools antes da execução.
- Audit trail em JSON lines (stderr) para todas as chamadas governadas.
- Duas fases: Warn (log only) e Block (padrão, bloqueia tudo) — configurável via `Security.Mode`.
- Integração com pipeline, config, dream, orchestrator e agents.
- 44 testes unitários no pacote `internal/security/`.

## [0.7.20] - 2026-05-20

### Segurança
- Fix path traversal em download de arquivos Telegram via `os.CreateTemp` + validação de `filepath.Base`.
- Fix vazamento entre chats no album buffer: chave do mapa agora inclui `chatID` (IDOR mitigation).
- Fix redaction de secrets antes de truncamento em `startRunLog`, evitando leak parcial de credenciais.
- Fix escape de `&` em delimitadores de continuity, prevenindo prompt injection via entidades HTML.

### Corrigido
- Fix falso sucesso em `ExecuteTask` quando o bridge fecha sem emitir evento `result` (regressão v0.7.2).
- Mitigação de DoS/OOM no bridge: `readLoop` agora usa `bufio.Scanner` com limite de 10MB por linha NDJSON.
- Adicionado `recover()` em 8 goroutines críticas (pipeline, bridge, dream, orchestrator) para prevenir morte do daemon.
- `cleanupAfterPanic` no bridge agora mata o processo filho zumbi e limpa estado.
- Log de erros de `SendText` nas branches de admission do pipeline.
- Timeout de 5s em `startRunLog` e 30min em execução de cron jobs.
- Log de worktree errors no orchestrator com fallback para repo root.
- Refatoração de `handleResultEvent` em helpers para reduzir complexidade ciclomática.

### Testes
- Testes para album buffer com chave composta por chat.
- Testes para `escapeUntrusted` com escape de `&`.
- Testes para bridge closed without result.
- Testes para panic recovery em callbacks e cleanup.

## [0.7.19] - 2026-05-19

### Corrigido
- Blocos internos `aurelia-plan` inválidos ou incompletos não são mais enviados crus ao Telegram.
- Runlog e continuidade agora armazenam versão sanitizada da resposta quando o modelo gera plano de execução interno.
- Parser do orquestrador agora detecta marcadores de plano mesmo quando o JSON está malformado, evitando fallback para resposta normal.

### Segurança
- Prompts internos de workers são omitidos das respostas de chat e da memória persistente quando a extração do plano falha.

## [0.7.18] - 2026-05-19

### Adicionado
- Preflight determinístico para pedidos de leitura/análise de codebase sem `cwd` ativo, respondendo localmente com orientação de `/cwd` e evitando chamada desnecessária ao LLM.
- Sugestões de projetos conhecidos são exibidas quando disponíveis, com comandos `/cwd <path>` prontos para uso.

### Alterado
- Prompt agora diferencia memória carregada/projetos conhecidos de `cwd` operacional ativo quando nenhum projeto está fixado.
- Quando há projetos conhecidos mas sem `cwd` ativo, o agente é instruído a sugerir `/cwd <path>` em vez de dizer que não lembra.
- `/cwd` sem argumentos agora mostra status efetivo com mais clareza e marca projetos conhecidos como sugestões, não como cwd ativo.

### Corrigido
- `/cwd` não mostra mais "nenhum cwd ativo" quando há binding ativo apenas no tópico.
- Numeração da cadeia de resolução de cwd agora é dinâmica.

## [0.7.17] - 2026-05-19

### Adicionado
- `/cwd` agora sugere projetos conhecidos do mesmo usuário quando o chat atual não tem projeto fixado.
- Pedidos de leitura/análise de codebase sem `cwd` agora recebem orientação explícita para fixar um projeto com `/cwd <path>`.
- Prompt breakdown agora inclui seções de `identity`, `continuity`, `last_run`, `long_task` e `project_docs`.

### Alterado
- Pipeline agora carrega `userID` até a montagem do prompt para permitir sugestões seguras de projetos por usuário.
- Logs em chat mode agora indicam quando ferramentas de arquivo foram desabilitadas por ausência de `cwd`.

### Segurança
- Sugestões de projetos conhecidos são filtradas por `created_by`, evitando exposição entre usuários.

## [0.7.16] - 2026-05-19

### Adicionado
- Continuity Engine v1 com estado persistente por chat/thread para preservar contexto mínimo entre rodadas.
- Novo store SQLite `conversation_state` para cwd, objetivo ativo, último intent, resumo, checkpoint, status de run e estado de sessão.
- Injeção de `Conversation Continuity` no prompt antes de memórias longas.
- Cobertura de lifecycle para sucesso, timeout, empty result, erro, process death, retry failure, auto-reset e bridge death.

### Segurança
- Dados de continuidade são redigidos e limitados antes da persistência.
- Blocos de continuidade/checkpoint escapam delimitadores para reduzir prompt injection persistente.

### Testes
- Adicionados testes de store, formatação, lifecycle e ordenação do prompt para continuidade.

## [0.7.15] - 2026-05-19

### Corrigido
- Auto-reset agora preserva `cwd` e project binding ao limpar apenas a sessão ativa.
- Turno atual é registrado antes do reset automático, preservando continuidade para nudge/memória.
- Uso de tokens agora é isolado por chat e tópico/thread.
- Memória de projeto e tópico agora tem prioridade sobre memória global no prompt.
- Checkpoints do run journal podem ser reinjetados no prompt para retomada após falhas, timeouts ou sessões frias.
- NudgeBuffer agora usa Snapshot/Commit com token de versão, evitando descarte de mensagens novas.
- Templates de nudge agora são JSON-only e não instruem uso de ferramentas desabilitadas.
- `/status` exibe checkpoint de forma segura, com truncamento UTF-8 e redaction ampliada.

### Segurança
- Transcripts enviados ao nudge são redigidos antes de chamadas ao LLM.
- `/memory checkpoint` sanitiza notas antes de persistir.
- Arquivos `.md` symlinkados em diretórios de memória são ignorados.

## [0.7.14] - 2026-05-19

### Corrigido
- Resultados vazios após execução com tokens/turns agora geram uma resposta de recuperação com checkpoint/resumo seguro.
- Sessões com resultado vazio após trabalho são desativadas para evitar continuar contexto PI suspeito.
- Nudge agora trata `{"updates":[]}` como noop válido.

### Alterado
- Injeção de memória entra em modo compacto quando o prompt ficaria grande demais, priorizando índices, `current_task.md` e arquivos recentes.

## [0.7.13] - 2026-05-19

### Adicionado
- Comando `/stop` para interromper o processamento ativo sem limpar sessão, uso, cwd ou memória.

## [0.7.12] - 2026-05-19

### Adicionado
- Run journal persistente para registrar progresso, status, checkpoints e resumo de ferramentas em tarefas longas.
- Detecção leve de tarefas longas com orientação para quebrar execução em etapas menores.
- `/status` agora inclui o último run persistido quando disponível.

### Corrigido
- Timeouts agora desativam a sessão corrente para evitar continuar sessões PI suspeitas.
- Nudge e dream agora parseiam respostas vindas em `text` ou `content`.
- Bridge embutido sincronizado com o source TypeScript atual.

### Segurança
- Redação reforçada de secrets em prompts, checkpoints, erros, logs e eventos do Bridge.
- Run journal usa permissões restritas para banco SQLite e sidecars.

## [0.7.11] - 2026-05-19

### Corrigido
- Nudge e dream agora aceitam respostas JSON com fences Markdown ou texto ao redor, reduzindo receipts `invalid`.
- Prompts de nudge/dream reforçados para retornar somente JSON.
- Receipts inválidos agora incluem diagnóstico seguro sem armazenar output bruto do modelo.

### Observabilidade
- Comandos `/memory status` e `/memory checkpoint` agora registram logs operacionais sem expor conteúdo sensível.
- Snippet de restart em `AGENTS.md` agora redireciona stdout/stderr para `~/.aurelia/logs/`.

## [0.7.10] - 2026-05-19

### Alterado
- Auto-Skills: specs revisadas para arquitetura PI-compatible (`<slug>/SKILL.md`), sem dependência de `pi-hermes-memory` ou escrita em `~/.pi/agent`.
- Learning Nudge: spec atualizada para detectar candidatos a skill sem escrever automaticamente.

### Adicionado
- Agent Comms: spec, design e tasks para comunicação entre agentes.
- Security Guard Rails: spec inicial com regras de segurança.

## [0.7.9] - 2026-05-18

### Corrigido
- Corrigido comando de rebuild do daemon em `AGENTS.md` para compilar `./cmd/aurelia/`, que contém o entrypoint real.

## [0.7.8] - 2026-05-18

### Adicionado
- Registro de receipts de atividade de memória em `memory_receipts.jsonl` para execuções de nudge e dream.
- `/memory status` agora mostra a última atividade de memória, incluindo fonte, status, itens aplicados, duração e custo quando disponíveis.

### Segurança
- Receipts armazenam apenas metadados sanitizados, sem transcripts, prompts, facts ou saída bruta do modelo.

## [0.7.7] - 2026-05-18

### Adicionado
- Comando `/memory status` para visualizar camadas de memória ativas, diretórios, arquivos Markdown e alvo de checkpoint.
- Comando `/memory checkpoint [nota]` para salvar `current_task.md` no melhor escopo disponível: project-private, topic ou global fallback.
- Matches naturais em português para status/checkpoint de memória.

### Segurança
- Checkpoints usam escrita atômica, diretórios `0700`, arquivos `0600` e proteção contra symlink escape.

## [0.7.6] - 2026-05-18

### Corrigido
- Lock file de instância agora usa permissão `0600` (owner-only) em vez de `0644`, reduzindo superfície de leitura por outros usuários do sistema.
- Removida função morta `isPersonasDirLexical` do código de produção (só usada em testes; substituída por helper em teste).

### Adicionado
- Testes de consolidação `applyMerge`: verificação de escrita de facts, atualização de `MEMORY.md`, remoção de source files, rejeição de symlink escape e permissões privadas em arquivos merged.

## [0.7.5] - 2026-05-18

### Corrigido
- `/cwd` voltou a aceitar diretórios de trabalho existentes mesmo sem marcadores de projeto como `.git`, `README.md` ou `go.mod`, preservando bloqueios para caminhos sensíveis.

## [0.7.4] - 2026-05-18

### Corrigido
- `/cwd` agora aceita `--group` e `--topic` para definir explicitamente se o projeto será persistido no grupo inteiro ou apenas no tópico atual.
- Ao definir `/cwd --group` dentro de um tópico, os caches de memória do grupo e do tópico atual são invalidados para refletir a nova herança.

## [0.7.3] - 2026-05-18

### Corrigido
- `/cwd` agora aceita caminhos com wrappers comuns de chat, como crases e aspas, e expande `~`/`~/...` antes da validação.
- Erros de `/cwd` agora incluem detalhe no log e na resposta do Telegram, facilitando diagnóstico em grupos e tópicos.

## [0.7.2] - 2026-05-18

### Corrigido
- Corrigido falso sucesso quando o Bridge retorna resultado vazio, evitando resposta "(sem resposta)" e contaminação da memória.
- Endurecido o sistema de nudge/dream para executar extração e consolidação de memória sem ferramentas de arquivo do PI SDK.
- Adicionado writer seguro em Go para memória, com validação de paths, bloqueio de `personas/`, proteção contra symlinks e sanitização de fatos/títulos.
- Adicionado rate limit por chat/thread para nudge, incluindo tentativas com erro ou JSON inválido.
- Memórias carregadas no prompt agora são marcadas como dados não confiáveis para reduzir risco de prompt injection persistente.

### Adicionado
- Testes de regressão para resposta vazia, parsing JSON de memória, path traversal, symlinks, sanitização, rate limit e consolidação segura.

## [0.7.1] - 2026-05-18

### Corrigido
- O lock do Dream agora preserva o timestamp da última consolidação entre conclusões (internal/dream/lock.go)
- As chaves do NudgeBuffer agora incluem chatID e threadID para evitar vazamento entre grupos (internal/session/nudge_buffer.go)
- A memória privada do projeto agora está isolada por conversa/thread, impedindo que anotações de um grupo/tópico do Telegram vazem para outra conversa vinculada ao mesmo repositório (internal/runtime/*, internal/pipeline/*, internal/telegram/bot_middleware.go)

### Adicionado
- Testes para preservação de timestamp do lock do Dream, isolamento do NudgeBuffer e memória de projeto escopo por conversa (internal/*_test.go)

## [v0.7.0] - 2026-05-17

### Added
- **Onboarding guardrail**: daemon now exits cleanly with instructions if run before `onboard` completes (`AppConfig.Onboarded()` check in `main.go`).
- **Telegram token validation**: onboarding wizard calls `getMe` API to verify bot tokens before saving config — catches invalid tokens immediately instead of failing at daemon startup.
- **Internationalization (i18n)**: new `internal/i18n/` package with Portuguese (pt-BR) default and English fallback. All user-facing Telegram messages now use the i18n bundle.
- **Linux systemd support**: `scripts/aurelia.service.tmpl` and `scripts/install-systemd.sh` for user-mode systemd installation. `Makefile` auto-detects OS (`install-service` works on both macOS and Linux).
- **Onboarding testability**: `validateToken` is overridable in tests to avoid real HTTP calls during onboarding unit tests.
- **Local models support**: Ollama provider added to onboarding wizard and configuration. README now includes a "Local Models" section with setup instructions for Ollama and OpenAI-compatible local inference servers.

### Changed
- `README.md` restructured with Prerequisites section, improved Quick Start flow, Linux service instructions, and Troubleshooting table.
- `internal/telegram/messages.go` migrated from hardcoded Portuguese constants to i18n-backed functions.
- **Provider rename**: "kilo" renamed to "opencode-go" throughout the codebase — provider ID, API key field, config migration, and onboarding UI all updated.
- **Documentation clarity**: README and onboarding wizard now explicitly state that the PI SDK installs automatically via npm on first run — no manual PI CLI installation required.
- **PI CLI isolation**: Aurelia now uses its own PI agent directory (`~/.aurelia/pi-agent/`) instead of sharing `~/.pi/agent/` with PI CLI. On first run, existing PI CLI auth/models config is automatically copied to the isolated directory. Credential conflicts between Aurelia and PI CLI are eliminated.

### Fixed
- **UX**: running daemon without onboarding produced cryptic Telegram API errors — now shows friendly step-by-step instructions.
- **UX**: invalid Telegram tokens were only discovered at runtime — now caught during onboarding wizard.
- **Reliability**: bridge setup now creates `~/.aurelia/pi-agent/` directory (instead of `~/.pi/agent/`) to ensure PI SDK has an isolated writable agent directory even when the user has never installed the PI CLI.

## [v0.6.9] - 2026-05-17

### Fixed
- **Security**: path traversal em `downloadTelegramFile` — sanitiza `filename` com `filepath.Base()` antes de `os.TempDir()`.
- **Crash**: panic não recuperado em `pipeline.processRun` goroutine — adiciona `recover()` com log.
- **Crash**: panic não recuperado em `orchestrator.ExecutePlan` worker goroutine — adiciona `recover()` que loga task ID e registra resultado falho.
- **Deadlock**: `cron.WithTx` sem `defer tx.Rollback()` — transação vazava conexão SQLite em panic, deadlockando o scheduler.
- **Hang**: `bridge.Stop()` esperava `<-done` sem timeout — adiciona 10s timeout antes de forçar kill.
- **Race**: `memoryCache.get()` validava mtimes fora do lock e retornava conteúdo stale se `invalidate()` deletasse a entrada no meio.
- **Leak**: erros de `worktree.Merge` e `worktree.Cleanup` eram descartados com `_` — agora logados explicitamente.
- **Data loss**: `dreamer.run()` zerava o turn counter no fim, perdendo turns que chegaram durante o dream — agora subtrai apenas os turns consumidos via CAS.
- **Logic**: `tryExecutePlan` retornava `OutcomeSuccess` sem chamar `afterSuccessfulTurn`, pulando dreamer update e memory invalidation.
- **Reliability**: `cron.scheduler.Start()` morria no primeiro erro do SQLite — agora loga e continua o loop.
- **Burst**: `computeNextRun` usava `now` (início do poll) em vez de `finishedAt` — jobs longos causavam reexecução imediata.
- **Resilience**: `agents.Load` abortava todo o registro no primeiro arquivo `.md` malformado — agora loga e pula o arquivo.
- **Thundering herd**: `getModels` tinha race no cache expiry — múltiplas goroutines batiam no bridge simultaneamente; agora o lock cobre toda a operação.
- **Silent errors**: `json.Unmarshal` no bridge, `os.Getwd` em `app.go` e `bot.go`, `os.UserHomeDir` em `app.go` — todos agora tratados ou logados.
- **Timeout**: `cmdCronCreate` usava `context.Background()` sem deadline para SQLite — agora usa 30s timeout.
- **Cleanup**: `worktree.Cleanup` não tentava deletar o branch se `git worktree remove` falhasse — agora tenta sempre.
- **Crash**: `onNotify` callbacks em `resilient_bridge.go` sem `recover()` — panic no output layer matava o daemon.

## [v0.6.8] - 2026-05-16

### Added
- `internal/telegram/cron_fast_parse.go` — regex parser for the common scheduling phrasings (`todo dia às Nh ...`, `toda <weekday> às Nh ...`, `amanhã às Nh ...`, `hoje às Nh ...`, `daqui N min ...`, `em N horas ...`). Bypasses the LLM round-trip in ~70% of cron creates — saves 1-3s and ~$0.001 per scheduled reminder.
- `BridgeCronRuntime` now injects scheduling instructions and global memory into the system prompt — cron-spawned agents can create follow-up jobs and have continuity across runs (parity with the Telegram pipeline).
- `BridgeCronRuntime.SetExePath()` so cron-injected CLI commands reference the real binary path.
- Album partial-success messages — when N of M photos fail to download or encode, the user gets a concrete `"⚠️ Consegui processar apenas X de Y imagens"` instead of silent log lines.
- `AppConfig.DiskScanEnabled` — opt-in flag for the disk-walking project auto-detection fallback.
- `collectPhotoAttachments` helper consolidating the album/single-photo download+encode loop.

### Changed
- `cmdCronCreate` tries `cronFastParse` before paying the LLM round-trip; falls through gracefully when the message doesn't match a supported pattern.
- `helpMessage` now documents cancel/supersede/status during processing and CWD inheritance between forum topics.
- `splitTelegramMarkdown` rune handling rewritten — converts to `[]rune` once and slices via rune index instead of re-decoding the tail per chunk (was O(n²) on long replies).
- `scanForProject` disk walk now gated by `DiskScanEnabled` (default false) — removes up to 3s of latency on the first message of a session. Project index and memory-file lookup still run.
- `sendProviderMenu` send arguments reordered so the inline keyboard markup is applied after send options (pre-existing fix in the working tree).

### Fixed
- N/A (no bug fixes in this release; all changes are quality-of-life improvements).

## [v0.6.7] - 2026-05-16

### Added
- `Makefile` com alvos `build`, `deploy` (atômico), `install-service`, `restart`, `stop`, `status`, `logs`
- `scripts/com.aurelia.agent.plist.tmpl` — template launchd com `KeepAlive` (auto-restart em crash) e `RunAtLoad` (start no login)
- `scripts/install-service.sh` — renderiza o plist e carrega o serviço (idempotente)
- `docs/OPERATIONS.md` — guia de deploy, recovery e troubleshooting do daemon
- `memoryCache.ttl` configurável (default 5s) para pular validação de mtime em chamadas rápidas
- `formatTokenCount()` — prefixa `~` somente quando o total é estimativa por turns

### Changed
- `ResilientBridge.validateChannel` agora valida só o primeiro evento e faz proxy live do restante — eventos `tool_use` voltam a chegar em tempo real ao `ProgressReporter` (antes ficavam buffered até o final da resposta)
- `progressReporter` aplica throttle de 1.5s entre edits para evitar `FloodError`
- `sendTextWithSender` / `sendTextReplyWithSender` pulam `sleep` de 200ms após o último chunk
- `routeAgent` pula classificação LLM quando há <2 agents ou texto curto (<10 chars); timeout reduzido de 15s → 5s
- TLC do orchestrator só é incluído no system prompt quando há `cwd` setado (economiza ~3-5k tokens em chats casuais)
- `MatchCommand` agora normaliza acentos — comandos funcionam com ou sem diacríticos
- `formatResetSummary` e `formatModelResetSummary` omitem `~` quando contagem de tokens é real
- `cmdCronCancel` distingue "ID não informado" de "ID não encontrado"

### Fixed
- `BotController` não cria `nudgeBuffer` redundante — ownership único no `pipeline.Service`

## [v0.6.6] - 2026-05-15

### Added
- Ack imediato 👀 com confirmação ✅ em todas as mensagens (middleware + pipeline)
- `/status` registrado como comando Telegram, com informações humanizadas (modelo, CWD, sessão, trabalho ativo, fila)
- Progress reporter com timer (⏱️ Xm Xs) e limite ampliado para 8 ferramentas
- Supressão de edits duplicados no progress reporter
- `/new` cancela processamento ativo (`pipeline.Cancel`) e mostra resumo da sessão resetada
- Active work status + queue info no `/status` via `pipeline.WorkStatus()`
- `pipeline.Service.Cancel()` e `runSupervisor.cancel()` para interromper execução ativa
- Mensagens de erro do bridge com dicas acionáveis (conexão, cooldown, timeout, retry)
- `FailureTracker.cooldownRemaining()` para mostrar tempo restante nas mensagens de cooldown
- Help com exemplos de comandos naturais
- Documentos não suportados com dica de conversão
- Fila transparente: mensagens incluem contexto do trabalho atual (`queueAdmittedMessage`, `queueStatusMessage`)
- `formatModelResetSummary()` com escopo (tópico/privado) e resumo de mensagens
- `humanBytes()` — bytes formatados como MB/KB/B legíveis
- Filtragem de formatos de imagem exóticos (`isSupportedImageMIME`)

### Changed
- `/model` agora limpa apenas a sessão do thread atual (`ClearSession(chatID, threadID)`, não `ClearAll`)
- `cmdSessionReset` refatorado para usar `resetCurrentSession` com captura de uso antes de limpar
- `cmdStatus` refatorado: remove session ID e warm/cold, adiciona CWD, resumo de sessão, emojis
- `progressReporter.startTime` inicializado no construtor
- `unsupportedDocumentMessage` atualizada com dica de conversão
- Mensagens de bridge error movidas para constantes centralizadas com dicas
- `imageTooLargeError.UserMessage()` usa `humanBytes()`

### Fixed
- Progress reporter não edita mensagem quando o texto não mudou (evita erro "message is not modified")
- `handleModelCommand` e handlers de comando usam `SendTextWithThread`/`SendErrorWithThread` (thread-aware)
- `handleCronCommand` usa `SendErrorWithThread` e `SendTextWithThread`
- `ReactToMessage` protege contra `bot` nulo
- `ackMiddleware` não reage a callbacks (só mensagens de texto/mídia)

### Validation
- **PI Resilience**: validation.md atualizado com evidências de todos os critérios (75 testes passando, circuit breaker, retry, fallback, error classification)
- **Agent Tools Fix**: validation.md atualizado, bundle rebuildado e instalado em `~/.aurelia/bridge/bundle.js`
- **UX Polish**: validation.md atualizado com status de cada user story e edge case

## [v0.6.5] - 2026-05-15

### Fixed
- `disallowed_tools` in agent frontmatter is now respected and filters tools sent to the PI SDK.
- Empty tool restriction (e.g. denylist removing all allowed tools) now returns `[]` instead of falling back to all default PI SDK tools.

### Added
- `Agent.IsReadOnly()` computes effective tool set considering both `allowed_tools` and `disallowed_tools`.
- Validation of unknown tool names in agent YAML frontmatter logs a warning instead of silently ignoring.
- `DisallowedTools` propagated through the full pipeline: pipeline, cron, orchestrator, and Telegram summaries.

## [v0.6.4] - 2026-05-15

### Added
- Run supervisor per chat/thread to serialize active Telegram agent work while allowing independent topics to run in parallel.
- Concurrent message handling for cancel, supersede/correction, status, and queued follow-up intents.
- Bridge cancel command for best-effort interruption of active PI SDK requests.

### Fixed
- Context cancellation and timeouts no longer look like bridge process death or trigger retry loops.
- Bridge pending requests are cleaned up when callers cancel.

## [v0.6.3] - 2026-05-14

### Refactor
- Extracted the LLM/message pipeline into `internal/pipeline.Service`, moving prompt building, project detection, memory cache, bridge execution, and event handling out of `internal/telegram`.
- Kept `BotController` focused on Telegram bootstrap, commands, and I/O through a `pipeline.Output` adapter.

### Changed
- Moved pipeline-focused tests for memory cache, prompt building, and project detection into `internal/pipeline`.
- Marked the optimization plan as fully complete after T14.

## [v0.6.2] - 2026-05-14

### Fixed
- Bridge first-run setup now embeds the TypeScript source, writes `index.ts`, installs `esbuild`, and builds `bundle.js` without requiring versioned JS bundles.
- Removed versioned bridge bundles from git while preserving runtime build support.
- Avoided nil-agent panics when the agent registry fails to load.
- Session GC now runs in production, uses configurable `session_ttl_hours`, and expires orphan CWD entries.
- Memory prompt injection now enforces the total character cap, including the first memory layer.
- Image uploads now honor configured `max_image_bytes` and return a clear user-facing error when oversized.
- Project detection fallback now respects cancellation and schedules debounced index rebuilds on misses.
- Bridge terminal events are preserved under backpressure so slow consumers do not turn dropped `result`/`error` events into false process deaths.

### Added
- Regression tests for bridge setup metadata, memory prompt cap, image size rejection, and orphan CWD GC.

## [v0.6.1] - 2026-05-14

### Added
- Memory cache by mtime — avoids redundant disk reads on every turn
- Project index for fast project lookup with background rebuild
- Album TTL GC — orphan albums cleaned up after 5 minutes
- Async album flush — handler returns immediately, no 900ms blocking
- Event drop logging + counter in bridge readLoop
- Structured logging (log/slog) with configurable level and format
- Image size limit (10 MB default) with validation
- Model list cache with 5-minute TTL
- ChatSender adapter — removes GetBot() leak
- Tests for album GC, memory cache, frontmatter extraction, dropped events

### Changed
- Whitelist lookup from O(n) slice to O(1) map
- SQLite DSN with busy_timeout=5000, synchronous=NORMAL, foreign_keys=ON
- Bridge readLoop: bufio.Scanner → bufio.Reader (no 1MB cap)
- Separated real tokens from estimated tokens in Tracker
- Session GC — periodic cleanup of stale entries
- Split input_pipeline.go (1138→5 files)
- Bundle.js removed from git — built from TS source on first use
- parseCronCreateResponse uses regex instead of manual fence stripping
- handleCwdCommand no longer triggers LLM classify
- deps.Check returns errors instead of log.Fatalf
- Normalized provider keys cached at startup

### Fixed
- Temp photo files now cleaned up after upload
- Bridge process.Kill checks ProcessState before killing
- SetOnDeath callback dispatched in goroutine
- Slice copy in bridgeFailureTracker to avoid backing array leak
- ResolveJobID rejects prefixes with % or _
- Silent event drops now logged + countable

## [v0.5.1] - 2026-05-14

### Changed
- Forum topic memory is now scoped per chat:
  `topics/chat_<chatID>/thread_<threadID>/` instead of `topics/<threadID>/`.
  Telegram threadIDs are only unique within a chat, so two groups with the
  same numeric topic id used to share memory. Existing memory under
  `topics/<id>/` will need to be moved manually (or left to be re-built by
  future nudges).
- `/cwd` display, memory layers, and Telegram instructions all resolve the
  effective working directory the same way the bridge does
  (`agent.Cwd > topic > group > none`). Previously the display claimed agent
  CWD was highest priority but only the bridge cwd and project-docs section
  honored it.
- `/model` (and its callback) now re-export the provider API key env vars
  after persisting, so the new provider's key is in place for the next query.
- Atomic write for `~/.aurelia/config/app.json` when `/model` changes the
  default — prevents truncated configs and lost API keys on mid-write crash.
- Bounded session-lookup cache in the bridge (256 entries, LRU-ish), so a
  long-running daemon does not grow it forever.

### Fixed
- `extractModelName` no longer falls back to the last word of the message.
  Messages misclassified as `CmdSetModel` (e.g. "olá tudo bem amigo") used to
  attempt model changes to garbage strings.
- `extractModelName` correctly handles leading whitespace; the prefix offset
  was computed off the trimmed text but slicing happened on the original.

### Refactor
- `NewBridgeCronRuntime` takes `defaultProvider string` instead of a variadic
  for a single optional argument; `startChatActionLoop` does the same for
  `threadID int`.
- `setupBridge` collapsed to a single `os.Stat` and a single return; the
  10 KB guard threshold now has a named constant and a comment explaining
  the reasoning (bundle is ~12 MB, anything tiny means a failed esbuild run).
- Dropped the unused `replyToID` parameter from `SendTextReply` /
  `SendTextReplyWithThread`.
- `gofmt` import order in `internal/dream/nudge.go`.

## [v0.5.0] - 2026-05-14

### Security
- **BREAKING:** Group chats now require both the group ID in
  `telegram_allowed_group_ids` AND the sender's user ID in
  `telegram_allowed_user_ids`. Previously, any member of a whitelisted group
  could interact with the bot regardless of the user allowlist. Existing
  groups will need user IDs added to keep working.

### Changed
- Removed bridge options that have no analogue in the PI SDK:
  `max_turns`, `permission_mode`, `mcp_servers`, `agents`, `disabled_tools`.
  These were silently ignored since v0.4.0; removing them prevents confusion
  in future development.
- `allowed_tools` no longer auto-includes `web_search`. Agents that need
  web search must list it explicitly in their markdown.

### Fixed
- Bridge no longer leaks PI sessions when `session.prompt()` throws
- Bundle.js is now written atomically (temp + rename) to avoid corruption
  during writes; startup fast-paths size check before reading 12 MB
- `setupBridge` falls back to tsx when bundle.js exists but is truncated
- Instance lock cleanup errors are logged instead of swallowed
- Session ID slicing in logs is now bounds-checked (was unsafe for tests)
- Bridge `duration_ms` reports real elapsed time (was hardcoded 0)

## [v0.4.2] - 2026-05-13

### Added
- Vision fallback model: configure `vision_model`/`vision_provider` in app.json
  for automatic model switching when images are present in the input
- Vision fallback step in onboarding TUI and prompt mode
- Bridge protocol for image attachments with proper PI AI SDK ImageContent format

### Fixed
- Bridge image format: was sending images in Anthropic API format
  (`source.media_type`/`source.data`), now uses PI AI SDK ImageContent
  (`data`/`mimeType`) — fixing silent vision API failures
- Removed invalid `deliverAs: "nextTurn"` from `sendUserMessage` call

## [v0.4.1] - 2026-04-06

### Added
- Runtime dependency checker: validates Node.js, npm, git, gh before startup
- Dependency checklist as Step 1 in onboarding TUI (blocks if required deps missing)
- Boot-time check with clear fatal/warning messages for missing dependencies
- Plain-text dependency check in non-TUI onboarding fallback

## [v0.4.0] - 2026-04-06

### Added
- Live model catalog for OpenRouter provider
- Periodic nudge review replacing per-turn extraction in dream system

### Fixed
- OpenRouter connectivity issues
- Nudge reliability for weak models
- Flush nudge state on session reset
- Windows bootstrap path resolution

## [v0.3.0] - 2026-03-27

### Added
- Project-scoped 3-layer memory system
- Persistent memory system with project context for Telegram
- Memory extraction and consolidation in dream system
- Feature specs for project memory and learning nudge

## [v0.2.0] - 2026-03-26

### Added
- Automatic bridge recovery with retry, session invalidation, and backoff
- LLM-generated bootstrap personas for Telegram
- Command layer for local system commands in Telegram
- Session token tracking with auto-reset and /usage command
- Cost, token, and session ID tracking per cron execution

### Changed
- Migrated documentation to .specs/ structure with CLAUDE.md
- Removed memory system from cron, added ResolveJobID to service
- Replaced magic numbers with named constants
- Broke bootstrapApp into focused sub-functions
- Encapsulated album buffering in dedicated struct
- Injected session.Store and session.Tracker via constructor
- Extracted LLM classification to registry with ClassifyFunc callback
- Extracted Telegram delivery to dedicated cron type
- Extracted session store and tracker from telegram package
- Removed dead code stubs from Telegram package
- Removed dead MemoryWindowSize config field

### Fixed
- Telegram typing indicator errors now logged instead of discarded
- Deactivate cron jobs with unknown schedule type
- Telegram reactions, chat index, and executable error handling
- Atomic transaction for RecordExecution and UpdateJob in cron
- Log swallowed Send and Close errors instead of discarding
- Normalize agent names to lowercase for case-insensitive routing
- Prevent bridge Stop() hang when called before Start()
- Prevent concurrent execution of same cron job

## [v0.1.0] - 2026-03-21

### Added
- TypeScript Bridge wrapping Claude Agent SDK
- Go client for the TypeScript Bridge
- Agent registry with markdown definitions
- Semantic memory with embeddings and cosine similarity
- Cron scheduler adapted to use Bridge for job execution
- Telegram bot with Bridge-based input pipeline
- End-to-end wiring tests
- App bootstrap wiring all components
- Long-lived Bridge process for session continuity
- Session resume for conversation continuity in Telegram
- Active session state tracking per chat
- Continue and agents options in Bridge request protocol
- Pre-fetch cloud MCPs from claude.ai for SDK queries
- Auto-update bundle.js on version mismatch
- LLM-based smart routing for agent classification
- Photo download and analysis via Bridge in Telegram
- Tool progress display during Bridge execution
- /cwd and /reset commands for session control
- Support for Anthropic subscription auth (Max plan)
- Full cron expression support via robfig/cron
- SDK-native agent delegation from Telegram
- BuildSDKAgents to convert registry to SDK format

### Changed
- Simplified persona loader, removed retrieval and memory dependencies
- Updated config schema for providers and embedding config
- Removed pkg/llm, inlined provider catalog for onboarding
- Removed replaced modules (agent, tools, llm, mcp, skill, observability, memory)
- Removed Voyage and Gemini embedders, kept local only

### Fixed
- Bridge SDK cli.js path resolution, always use ~/.aurelia/bridge
- Bridge tool_use emission, permissions flag, and SDK option mapping
- Telegram bypassPermissions for unattended execution
- Timeouts for bridge and memory operations
- Disabled session resume until Bridge became long-lived
- Bridge setup ensured on startup
