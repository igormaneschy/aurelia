## Context

Ver `proposal.md` para a motivação. O estado atual que condiciona o desenho:

- O daemon fala JSON lines por Unix socket (`internal/ipc`); cada pedido do
  cliente abre uma conexão própria.
- `handleTUISend` corre o pipeline dentro do handler da conexão e usa
  `tuiRunGuard` global. O `tuiOutput` escreve diretamente no `emit` da
  conexão; quando o cliente fecha, o `ctx` cancela e o pipeline aborta.
- `IPCImage` já aceita `data` base64, mas o Desktop envia `path`. Os
  documentos (`IPCAttachment`) só têm `path`.
- O scanner do servidor aceita linhas até 64 KB; o cliente Rust aceita eventos
  até 1 MB. Um anexo de 25 MB não cabe numa linha.
- `/usage` e `/cron` existem no Telegram, não no handler TUI/Desktop.
  `/mode` exige perfil criado pelo onboarding do Telegram.
- O bundle macOS é assinado localmente (ad-hoc/self-signed), sem notarização.

## Goals / Non-Goals

**Goals:**

- Desacoplar a execução do pipeline da conexão IPC, mantendo uma execução por
  sessão e concorrência entre sessões.
- Reatar a runs activos/recentes sem duplicar output e com buffer limitado.
- Transportar anexos por bytes sem rebentar o limite de 64 KB por linha.
- Reutilizar serviços existentes (pipeline, bridge stats, cron, users) para
  comandos e perfil, sem importar o pacote Telegram.
- Manter compatibilidade com clientes antigos através de capacidades opt-in.
- Deixar a distribuição assinada/notarizada pronta a executar quando houver
  credenciais, sem bloquear as restantes slices.

**Non-Goals:**

- Transcript ou sessão PI partilhada entre Telegram e Desktop.
- Mais de uma execução simultânea na mesma sessão local.
- Push para o Mac com a aplicação totalmente fechada.
- Alterar o escopo global vs por sessão do `/model` (AUR-016), STT (AUR-018) ou
  os itens de repro AUR-020/021/022/023.
- Substituir o protocolo JSON lines por HTTP/WebSocket.

## Decisions

### 1. Gestor de runs no daemon, dono do ciclo de vida

Criar um pacote `internal/localrun` com um `Manager` detido pelo `app`:

- `Start(chatID, requestID, capabilities, startFn)` cria um `Run` e corre o
  pipeline numa goroutine com contexto próprio do daemon, não com o `ctx` da
  conexão. O manager impõe no máximo um run activo por `chatID`.
- `Run` guarda estado (`starting|running|completed|cancelled|failed`),
  `run_id`, `chat_id`, timestamps, último `seq` e um buffer circular de
  eventos limitado (proposta: 256 eventos ou 512 KB por run, o que ocorrer
  primeiro).
- `Attach(chatID, runID, afterSeq, emit)` envia os eventos bufferizados com
  `seq > afterSeq` e depois liga o cliente ao stream vivo. Se o buffer tiver
  descartado eventos, envia primeiro um evento `run_gap` com a contagem; o
  cliente recarrega o histórico e continua a partir do último `seq` conhecido.
- `Cancel(chatID, runID)` cancela o contexto do run e chama o `Cancel` do
  pipeline; espera pelo terminal com timeout e emite `cancelled`.
- `List(chatID)` devolve runs activos do manager e runs terminais recentes do
  runlog (`ListRuns`), com retenção limitada.
- O manager substitui o `tuiRunGuard`. `handleTUIReset` passa a cancelar
  apenas o run do `chatID` alvo.

Alternativa rejeitada: manter o pipeline dentro do handler e apenas destacar o
`emit` numa goroutine. O buffer, o reattach, o cancelamento e o limite por
sessão teriam de ser reinventados em cada handler; o manager centraliza e testa
o ciclo de vida.

### 2. Protocolo opt-in por capacidades

Adicionar a `IPCMessage` um campo `Capabilities []string` (limitado e
validado). O Desktop declara `background_runs`, `run_reattach`,
`structured_commands` e `chunked_uploads`.

- Sem `background_runs`, o comportamento é o atual: o run está ligado à
  conexão e o disconnect cancela. Isto preserva clientes antigos e a TUI.
- Novos tipos de mensagem: `run_attach`, `run_cancel`, `run_list`,
  `upload_begin`, `upload_chunk`, `upload_end`, `upload_abort`.
- Novos eventos: `run_state`, `run_gap`, `upload_started`,
  `upload_ack`, `upload_completed`, `command_result`.
- Eventos de stream existentes ganham `run_id` e `seq` opcionais. Campos
  novos são omitidos quando vazios, pelo que um cliente antigo continua a
  descodificar a mensagem.

Alternativa rejeitada: um campo `Payload json.RawMessage` genérico. O
codebase usa tipos explícitos e validação por campo; campos opcionais mantêm a
validação simples e o contrato legível.

### 3. Upload em chunks para anexos

O limite de 64 KB por linha obriga a um upload faseado:

1. `upload_begin` com `name`, `media_type`, `kind` e `size` cria um
   ficheiro temporário em `~/.aurelia/tmp/uploads/` com nome gerado, modo
   `0600` e um `upload_id`.
2. `upload_chunk` transporta base64 de até 32 KB de dados por mensagem
   (aprox. 44 KB em JSON). O daemon valida `upload_id`, `seq` e tamanho,
   descodifica e escreve; responde com `upload_ack` para backpressure.
3. `upload_end` valida o tamanho total e fecha o ficheiro; devolve
   `upload_completed`.
4. O `send` seguinte referencia `upload_id` em `IPCImage`/`IPCAttachment`.
   O daemon consome o ficheiro: imagens são lidas e convertidas para o bridge;
   documentos são movidos/copiados para `<cwd>/uploads/` com o nome seguro.
5. `upload_abort`, disconnect e TTL (10 min) removem uploads incompletos. Há
   quotas por conexão e globais de bytes em disco.

Alternativas rejeitadas: aumentar o limite de linha para 40 MB (memória e
DoS), usar um endpoint HTTP separado (mais superfície e autenticação), ou
limitar anexos a 32 KB (inútil para documentos).

O caminho por `path` e o `data` inline existentes mantêm-se como fallback
local; o Desktop passa a preferir `upload_id`.

### 4. Resultados de comando estruturados

Adicionar `EventTypeCommandResult` com `Body` JSON no formato
`{kind, text, data}`. O Desktop pede `structured_commands`; sem essa
capacidade, o daemon responde como hoje com `message` + `stream_end`.

- `/usage`: reutiliza `bridge.GetSessionStats` e o session store; o payload
  tem tokens, custo e janela de contexto.
- `/cron`: reutiliza `cron.Service` com `ListJobsByOwner` e as operações
  `DeleteJobByOwner`/`PauseJobByOwner`/`ResumeJobByOwner`; o owner é o
  `userID` resolvido, nunca um ID do cliente.
- `/stop`: chama `localrun.Manager.Cancel(chatID, "")`.
- `/status`, `/agents`, `/mode`, `/cwd` e `/help` ganham payloads
  estruturados; o texto continua a ser o fallback.

Para evitar acoplar ao Telegram, os formatadores partilhados passam para um
pacote fino (`internal/commandresult`) usado pelos handlers TUI/Desktop. O
Telegram pode migrar depois; não é requisito desta change.

### 5. Perfil inicial sem Telegram

Adicionar `users.Store.EnsureProfile(userID, defaults)` (ou equivalente no
handler) que cria um `Profile` mínimo quando `Get` devolve `nil`:
`UserID`, nome da persona (fallback `Desktop`), `Language: "pt"`,
`IsOwner: true`, `OnboardedAt`/`LastSeenAt` agora, `ActiveMode` vazio
(general). Se o perfil já existir, não é alterado. O onboarding do Telegram
continua a poder completar nome/bio mais tarde.

### 6. Notificações e não lidos

- Adicionar `tauri-plugin-notification`; pedir permissão na primeira execução.
- O Rust traduz o `run_state` terminal e o `stream_end` nos eventos
  existentes do stream; o frontend usa os eventos terminais para notificar e
  marcar não lido. Clicar na notificação foca a sessão.
- O estado de não lido é guardado no cliente (`localStorage` por socket e
  `chat_id`, com o último `run_id`/timestamp visto). Ao abrir a sessão, o
  marcador é limpo.
- Ao arrancar, o Desktop pede `run_list`; runs activos são reatados e runs
  terminais recentes do runlog marcam não lido.
- Com o app fechado não há push; o run continua no daemon e o resultado aparece
  como não lido na próxima abertura.

Alternativa rejeitada: guardar o “seen” no daemon. É mais robusto entre
dispositivos, mas adiciona estado e mensagens; o app é single-Mac e o runlog já
dá a lista de runs recentes.

### 7. Assinatura e notarização condicionadas

- `make desktop-build` continua a gerar o bundle; um novo
  `scripts/desktop-sign.sh` assina com Developer ID se existir, senão ad-hoc,
  e imprime o modo usado.
- `make desktop-notarize` usa `xcrun notarytool submit --wait` e
  `xcrun stapler staple`. Credenciais vêm do keychain/ambiente
  (`APPLE_TEAM_ID`, `APPLE_ID`, app-specific password ou API key).
- Sem credenciais, o alvo falha com uma mensagem accionável e não publica
  artefacto; o build normal continua a funcionar.
- `tauri.conf.json` ganha `hardenedRuntime` e entitlements mínimos; não são
  gravados segredos no repositório.

## Risks / Trade-offs

- **[Memória por runs em background]** → buffer circular por run, limite total
  de runs activos, retenção curta dos terminais e métricas de drops.
- **[Reattach duplicado ou fora de ordem]** → `seq` monotónico por run,
  `run_gap` quando o buffer descarta, e cliente idempotente que recarrega o
  histórico.
- **[Pipeline não thread-safe entre sessões]** → uma instância de
  `pipeline.Service` por run; serviços partilhados (`bridge`, stores) já são
  usados concorrentemente pelo cron/Telegram. Testes com `-race`.
- **[Upload chunked como superfície de DoS]** → quotas por conexão/global,
  limites de tamanho, TTL, validação de `seq`, ficheiros `0600` e cleanup no
  disconnect.
- **[Compatibilidade]** → todas as extensões são opt-in por capacidades;
  clientes antigos mantêm o caminho atual. Teste de contrato com o cliente Rust
  antigo.
- **[Notarização bloqueada]** → sem Developer ID a slice fica em “condicionada”;
  o resto da change não depende dela. O artefacto ad-hoc é marcado como não
  distribuível.
- **[Perfil Desktop e onboarding Telegram]** → `EnsureProfile` só cria quando
  não existe; o onboarding posterior actualiza o mesmo registo. Teste de
  precedência.

## Migration Plan

1. **Bookkeeping (feito):** `desktop-session-parity` foi arquivada com a
   slice 1 entregue; a exigência de concorrência foi movida para
   `desktop-session-control` e a spec principal `desktop-session-parity` ficou
   só com identidade e aviso de sessão fria.
2. **Slice A — controlo de execução:** `localrun.Manager`, guard por sessão,
   `run_cancel`, `run_list`, `run_attach`; Desktop com estado por sessão e
   cancelamento explícito. Deploy no NAS e validação com duas sessões.
3. **Slice B — background/notificações:** buffer, reattach, TTL, eventos
   `run_state`/`run_gap`, plugin de notificação e não lidos.
4. **Slice C — anexos:** upload chunked, validação/quota, consumo no `send`,
   conversão de imagens e documentos; teste Mac→NAS com imagem e PDF.
5. **Slice D — comandos/perfil:** `/usage`, `/cron`, `/stop`, payloads
   estruturados e `EnsureProfile`.
6. **Slice E — distribuição:** assinatura e notarização quando houver
   credenciais; documentar o modo ad-hoc até lá.

Cada slice é deployável e reversível. O rollback do daemon mantém o protocolo
antigo porque os campos novos são opcionais; o rollback do Desktop é a versão
anterior do bundle. A remoção do `tuiRunGuard` só acontece depois de a Slice A
estar validada.

## Open Questions

- Limite exacto do buffer por run e TTL dos runs terminais: começar com 256
  eventos/512 KB e 15 min; ajustar com medição.
- Se o “não lido” deve passar para o daemon numa fase futura (multi-dispositivo).
- Texto/UX exacto do pedido de permissão de notificações no macOS.
