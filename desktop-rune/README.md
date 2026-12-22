# Aurelia Desktop — spike Rune (P0)

Spike isolado do client desktop do Aurelia construído sobre [Rune](https://github.com/anomalyco/rune)
(`rune` + `rune-kit`). O objetivo do P0 é provar, sem IPC real, que o stack entrega:

- shell de app agente-chat (sidebar de sessões com seções, abas de sessão, transcript centrado,
  composer em card, inspector);
- build e verificação **headless** (PNG + árvore de elementos) sem abrir janela;
- streaming fake token a token com pill de run na toolbar;
- Markdown completo (heading, listas, código `rust` com syntax highlight, tabela GFM, link);
- composer funcional (Enter e o botão "Enviar" passam pelo mesmo `send_draft`, Shift+Enter
  quebra linha, fila durante o run);
- tema **opencode** do próprio repo do Rune (`rune-theme-opencode`), claro e escuro.

Sem argumentos nada aqui toca o daemon: o state é 100% fake. `--live` liga o IPC real
(veja a seção P1 abaixo). `desktop/` (Tauri atual) e o Go/bridge ficam intactos.

## Rodar

```bash
cd desktop-rune
cargo run
```

A primeira compilação baixa e compila o Rune (~800 crates) e leva alguns minutos. Depois disso o
incremental é rápido.

## Headless (verificação)

```bash
cd desktop-rune
cargo run -- --snap /caminho/aurelia-rune-p0-session.png --scene session
cargo run -- --snap /caminho/aurelia-rune-p0-streaming.png --scene streaming
cargo run -- --snap /caminho/aurelia-rune-p0-inspector.png --scene inspector
cargo run -- --snap /caminho/aurelia-rune-p0-light.png --scene session --theme light
cargo run -- --tree /caminho/tree.json --scene streaming   # árvore de elementos em JSON
```

`--scene session` mostra a conversa completa; `--scene streaming` mostra a resposta pela metade,
o pill "Aurelia trabalhando…" e a faixa "Na fila: …"; `--scene inspector` abre o painel da direita
(`inspector.set_open(true)`); `--theme light` renderiza com a metade clara do tema. O tooling headless (`--snap`, `--tree`,
`--script`) existe sempre em builds `debug`; em `release` exige a feature `tooling` do `rune`.

Testes (78, sem rede):

```bash
cargo test --locked --manifest-path desktop-rune/Cargo.toml
cargo test --manifest-path desktop-rune/crates/aurelia-ipc/Cargo.toml
```

Os testes cobrem render headless, streaming/fila/compositor por sessão, eventos live,
cancelamento confirmado, reconexão/attach UDS, anexos (imagem vs documento), unread
persistente, foco por notificação, cron list/review, downloads e formatação.

## Tema

O `view` pede os tokens do tema oficial do Rune:

```rust
let k = rune_theme_opencode::kit(cx.system_dark());   // &'static Kit
```

`AppSpec` usa `FONTS`/`FAMILIES` do mesmo crate (Inter + IBM Plex Mono). Para voltar ao kit
neutro do `rune-kit` (sem fontes do tema), troca-se a linha do `view` por
`let k = Kit::neutral(cx.system_dark());` e passam-se as referências com `&k` (`build(&k)`,
`sidebar(s, &k)`, …), já que ali o kit é um valor e não um `&'static`. As cores continuam vindo
de `k.c`/`k.ty`/`k.radius`, então nada mais muda.

## Pin do Rune e como bumpar

O rev está fixado em três lugares do `Cargo.toml`: as três dependências (`rune`, `rune-kit`,
`rune-theme-opencode`) e o bloco `[patch.crates-io]` (`winit`, `sctk-adwaita`,
`parley_engine`, `wgpu-hal`, `naga`).

```toml
rune = { git = "https://github.com/anomalyco/rune", rev = "<rev>" }
rune-kit = { git = "https://github.com/anomalyco/rune", rev = "<rev>", features = ["markdown"] }
rune-theme-opencode = { git = "https://github.com/anomalyco/rune", rev = "<rev>" }
```

Para bumpar:

1. Escolha um rev de `dev` novo (o `dev` nunca é reescrito).
2. Troque o `rev` nas dependências **e** no `[patch.crates-io]` — todos no mesmo rev e mesma URL.
3. Confira `[patch.crates-io]` do `Cargo.toml` raiz do Rune naquele rev: a lista de forks
   (`winit`, `sctk-adwaita`, `parley_engine`, `wgpu-hal`, `naga`) pode mudar.
4. `cargo update -p rune -p rune-kit -p rune-theme-opencode` e `cargo check`. O Cargo avisa
   `Patch ... was not used in the crate graph` se um patch sobrar ou faltar — deve ficar zerado.

> Nota: `rune-kit` **não** aceita `path = "crates/rune-kit"` junto de `git` (o Cargo recusa
> "only one of `git` or `path`"). Como `rune-kit` é membro do workspace do repo, o Cargo o resolve
> pelo nome no próprio git source; a dependência fica só com `git` + `rev` + `features`.
>
> `markdown` é feature opt-in do `rune-kit`; `syntax` já é default, então o fence ```` ```rust ````
> sai colorido.

## O que é fake no P0

- Sessões, mensagens, títulos, horários ("há 2 h"), cwd, modelo, ambiente e cron são constantes
  em memória.
- As **abas** (TabStrip horizontal sob a toolbar) listam as sessões fake: selecionar troca a aba
  ativa, o × fecha enquanto houver mais de uma, arrastar reordena o `Vec` de sessões. Nada é
  persistido e não há tear-out para janela nova.
- Trocar de sessão **só muda o título da toolbar e a aba ativa**; o transcript é um só
  (aceitável no P0).
- A sidebar separa "Fixadas" (a primeira sessão) de "Sessões"; o horário ao lado é texto fixo.
- O composer é um card (TextArea sem borda + linha de ações): "Anexar" e "modelo · fake" só
  escrevem notice, "Enviar" chama o mesmo `send_draft` do Enter.
- O ícone de copiar sob a última resposta do assistente copia o texto daquela mensagem pelo
  `Tx` e escreve "Copiado"; não há cópia por bloco nem de código isolado.
- A resposta do assistente é o mesmo texto fixo (`FAKE_ANSWER`), revelado 3 chars por frame pelo
  `AppSpec::poll`. Não há rede, stream, daemon ou persistência.
- Enviar durante um run só enfileira (`Na fila: …`); ao terminar, o primeiro item da fila inicia
  um novo streaming fake.
- Links passam por allowlist (`http`/`https`/`mailto`) e só escrevem uma linha de notice; nada abre.
- Botões de download do inspector só escrevem notice ("Download via IPC chega no P1").
- ⌘K só escreve notice; ⌘N cria sessão fake; ⌥⌘I e o toggle abrem o inspector (que começa
  colapsado); ⇧⌘B (shell) alterna a sidebar.
- Rename por duplo-clique na sidebar funciona (padrão do `shell.rs`), inclusive persistindo em
  memória.

## P1 — IPC real (`--live` / `--probe`)

Arquitetura:

```
UI (thread do Rune)                          thread "aurelia-ipc"
State::dispatch(Job) ──── mpsc ──────▶  tokio current_thread + IpcClient
State::apply_bridge(UiEvent) ◀────── AppHandle::update
                                             │ Unix socket (JSON por linha)
                                             ▼
                                     aurelia-ipc ─▶ daemon Aurelia (NAS)
```

- A UI nunca faz I/O: `State` guarda um `Bridge` (fila `mpsc` de `Job`). O worker resolve o
  socket uma vez, roda `Boot` (`ping` + `sessions` + `run_list` da primeira sessão) e devolve
  `UiEvent`s via `AppHandle::update`, aplicados por `State::apply_bridge` — método puro, testável
  sem rede.
- Streaming: chunks são coalescidos no worker (50 ms, ou no fim do turno) antes de tocar a UI.
  Respostas curtas chegam como `message` inteira (`StreamMessage`) e substituem o texto streamado.
- Uma bolha assistant vazia + pill de progresso abrem no `StreamStarted`; `progress` é traduzido
  para PT (`working` → "Aurelia trabalhando…", `waiting` → "Aguardando o modelo…",
  `stall_*` → "Sem resposta há Xs…").
- Cancelar: o botão "Parar" (o Enviar vira Parar durante o run live) manda `run_cancel` e encerra
  o stream local; a bolha recebe o sufixo `(cancelada)`.
- Falha de turno: a bolha fica com o texto parcial (ou `_(sem resposta)_`), aparece "Tentar de
  novo" sob ela (`State.last_failed` reenvia pelo mesmo `send_draft`) e o erro vira notice.
- Erros nunca derrubam a UI: falha de conexão pinta o footer "NAS · offline — <erro curto>",
  acende o botão "Reconectar" na toolbar e vira notice. Nenhum texto de launchctl.

Flags:

```bash
cargo run                      # live (janela); demo em headless (--snap/--tree)
cargo run -- --demo            # demo, 100% fake
cargo run -- --live            # IPC real (explícito)
cargo run -- --probe           # round-trip sem UI; exit 0 só com stream_end
AURELIA_PROBE_TEXT="diz oi" cargo run -- --probe
```

`--probe` usa o DM `-9000001`: ping, lista de sessões, histórico, um `send` e coleta até
`stream_end` (timeout 180 s), imprimindo duração, número de chunks e 200 chars da resposta.
Roda antes de montar a UI.

Resolução do socket (`IpcClient::default_path`):

1. `AURELIA_IPC_SOCKET` (caminho explícito);
2. no macOS, `~/Library/Application Support/Aurelia/nas.sock` (túnel NAS; persistente, 64 bytes num home típico);
3. fora do macOS, `~/.aurelia/nas.sock` quando existe o marcador `~/.aurelia/nas-tunnel.enabled`, senão `~/.aurelia/aurelia.sock` (daemon local).

`user_id` = `AURELIA_IPC_USER_ID` ou 0 (o daemon resolve a persona canônica). Cada request usa
`request_id` `rune-<pid>-<n>`.

Dependência: `aurelia-ipc = { path = "../desktop/crates/aurelia-ipc" }`. O crate é membro do
workspace de `desktop/`, mas o Cargo aceita path de um pacote de outro workspace (os campos do
manifesto dela não usam inheritance), então **não há cópia**: é o mesmo client que o Tauri usa e
drift de protocolo aparece no `cargo check`, não em runtime. `tokio` (rt/time/sync) e `serde`
entram só para o worker e o parse dos bodies.

O que é real desde o P1.2a:

- Transcript por sessão (`by_chat`): cada chat tem o seu; chunks de um turno em outra sessão
  entram no transcript dela e marcam unread, e selecionar zera o unread.
- CRUD de sessões: "Nova sessão", fechar pela sidebar (sem confirmação ainda), rename por
  duplo-clique e fechar pela aba mandam `session_create`/`session_delete`/`session_rename`.
- Modelo real: o evento `models` alimenta o Select do composer; escolher dispara
  `/model <id>` e o `project_state` seguinte atualiza o chip.
- Cron real no inspector: `/cron list` parseado (`commandresult.CronList`), Pausar/Retomar,
  Revisar e Apagar via `/cron`, com refresh da lista após cada ação. A linha mostra o
  estado de aprovação e o Revisar vira um card no transcript.
- **Aprovação de cron é Telegram-only por design** (`cmd/aurelia/cron_cli.go:253`): só a
  conversa privada com o bot emite o token de 5 min e o botão Aprovar. O desktop mostra
  `Aprovado`/`Pendente` e, quando pendente, orienta e copia `/cron review <id>` — não há
  botão Aprovar no desktop e o IPC/daemon não expõe approve.
- Comandos slash digitados no composer são roteados como `command` (comandos não levam anexos).
- Anexos: seletor nativo multi-arquivo, chips com nome/tamanho e remover (limite 10 × 25 MB). No
  NAS o worker faz upload chunked (`upload_file`) e envia só `upload_id`; no socket local envia
  o caminho absoluto, como o Tauri.
- Download: diálogo de salvar nativo + progresso coalescido (100 ms) na linha do arquivo,
  gravando em streaming no destino.

O que continua fake/limitado:

- Criar cron pelo desktop: o daemon só expõe list/review/pause/resume/del; o botão "Novo cron"
  explica a limitação.
- Thumbnails de anexo (só nome + tamanho), paste e drag & drop.
- Demo (sem `--live`): downloads e anexos só escrevem notice; o Select de modelo troca apenas o
  label local.
- Reconexão é manual (botão "Reconectar"); não há retry automático com backoff.
- Enviar com anexos durante um run ativo é recusado ("Anexe após o turno atual"): a fila carrega
  só texto.
- A validação live interativa (envio real, upload, download) não foi exercitada nesta lane; só o
  boot headless.

## Roadmap

### P1 — IPC real (feito; ver a seção acima)

- Sessões, histórico, envio, streaming, cancelamento, projeto e arquivos reais via
  `desktop/crates/aurelia-ipc`, com status de conexão e latência no rodapé.
### P1.2a — dados reais (feito; ver a seção acima)

- Transcripts por sessão com unread por chat.
- CRUD de sessões (criar, renomear, fechar) via IPC.
- Modelo real no composer (Select + `/model`).
- Cron real no inspector (list/review/pause/resume/del; **sem create** no daemon).
- Anexos com upload chunked no NAS e caminho no socket local.
- Downloads com diálogo de salvar e progresso.
- Comandos slash roteados pelo composer.

### P1.2b — pendente

- Confirmação ao fechar sessão.
- Autocomplete visual de slash commands.
- Formulário de criação de cron (depende do daemon).
- Thumbnails de anexo e drop/paste.
- Retry automático com backoff na reconexão.
- Validação interativa completa no desktop (envio/upload/download reais).

### P2 — usabilidade

Backlog priorizado vindo da auditoria do client atual (nada disto está implementado no P0):

**Alta**

- ⌘K command palette.
- Esc consistente e focus trap em diálogos.
- Banner offline sem `launchctl` obsoleto: checar `~/Library/Application Support/Aurelia/nas.sock` + retry.
- Botão "ir para o fim" no transcript.
- Retry de mensagem falhada (sem deixar bolha fantasma).
- Copiar mensagem / copiar código.
- Anexos em modo NAS: thumbnail + tamanho + warning.
- Navegação por setas na sidebar + badges com contagem.
- Enfileirar envio durante run (parcial no P0).

**Média**

- Foco gerenciado ao trocar de sessão/painel.
- Um único seletor de modelo.
- Criar cron por formulário.
- Autocomplete de slash commands.
- Paste de imagem + overlay de drop.
- Progresso em download.
- Reduced motion.
- Metadados com pelo menos 11 px.

**Preservar do client atual**

- Enter / Shift+Enter / IME.
- Stick-to-bottom por intenção (não forçado).
- Status de run em pt-BR.

## P1.2b — usabilidade

Feito nesta lane (19 testes no total):

- **⌘K palette**: Dialog modal com busca (sessões, comandos `/…` com descrição em pt-BR e
  ações), ↑↓/Enter/Esc no campo, foco devolvido ao composer. Cena `palette` para snapshot.
- **Autocomplete de `/`** no composer: menu filtrado por prefixo acima do card,
  ↑↓/Tab/Enter aceitam (Enter não envia nesse estado), Esc dispensa.
- **Setas ↑↓** trocam de sessão fora do editor (`tx.text_focused()`), com clamp;
  selecionar/histórico carregado devolve o foco ao composer.
- **Drop de arquivos** sobre a coluna principal com card "Solte para anexar"
  (mesma validação de anexos do seletor).
- **Copiar** em toda mensagem (usuário e assistente), não só na última.
- **Estados**: "Carregando histórico…" bloqueando o envio sem perder o rascunho;
  conversa vazia acionável; sem sessões com CTA; banner offline com Reconectar e
  dica do túnel (sem `launchctl`).
- **Excluir sessão** pede confirmação em Dialog (Esc cancela).

Não feito: pill "↓ Novas mensagens" no transcript. `on_scroll_offset` do Rune só
escreve em `Live<T>` (captura), sem visibilidade declarativa dirigida por `Live` no
`El`; existe `Tx::scroll_to_bottom`, mas sem gatilho de sessão confiável a pill
ficaria sempre visível ou nunca. Fica para quando a API permitir.

**Workaround macOS 27 (rev pinada `798164a`)**: `Spinner`/`dot_cycle` do kit panica
neste SO (`-[NSColor CGColor]` type code, upstream #5908; fix no PR #5917 ainda
aberto). Por isso `RowStatus::Busy` esta mapeado para `Attention` e a pill de run
nao usa `Loader`. Restaurar os spinners quando o pin subir para um rev pos-merge
 do #5917. Sintoma ate la: sessao em run mostra icone de atencao em vez de spinner.

Pendente de validação interativa (o usuário): passe clicando no `--live` —
⌘K de verdade, anexar/baixar arquivos reais, dropdown de modelo contra o daemon.

## P1 — confiabilidade de sessão (desktop-rune-session-reliability)

Estado por sessão no Rune:

- **Compositor por sessão** (`composers` em `src/main.rs`): rascunho, anexos e histórico
  de prompts pertencem a cada conversa; trocar A/B preserva o que cada uma tem.
- **Fila por sessão** (`queues` + `QueueItem.id`): o envio captura o item por ID (texto e
  anexos), a fila avança só ao concluir o item ativo e mostra destino, pausa, remover e
  retomar. Consultas auxiliares (histórico, projeto, arquivos, `/cron list` de paleta) não
  consomem itens. Sequência texto → comando → texto avança item a item.
- **Execuções independentes**: o worker IPC (`src/bridge.rs`) processa cada stream/attach
  em task própria com limite de concorrência (4) e consultas fora do caminho do stream;
  A e B progridem ao mesmo tempo. `run_cancel` envia o `run_id` da sessão alvo e só há
  `StreamCancelled` após confirmação terminal; timeout ou execução já terminada consulta
  `run_list` e não declara cancelamento sem confirmação.
- **Correlação e reconexão**: eventos carregam `chat_id`/`run_id`/`seq`; eventos de outra
  geração ou duplicados são descartados. Reconectar lista runs (`run_list`) e reata pela
  última sequência vista (`run_attach`), sem novo `send`; `run_gap`/lacuna de sequência
  aparece na UI e dispara atualização do histórico.

Evidência automatizada (macOS, 2026-12-16):

- `cargo test --locked --manifest-path desktop-rune/Cargo.toml`: 71 testes verdes, incluindo
  IPC simulado por UDS com dois streams concorrentes, cancelamento de B preservando A,
  timeout de `run_cancel` com consulta de estado, execução já terminada, reconexão por
  `run_list`/`run_attach` sem duplicar, lacuna com histórico atualizado e eventos tardios.
- `cargo test --manifest-path desktop-rune/crates/aurelia-ipc/Cargo.toml`: 10 testes verdes.
- CI macOS: job `desktop-rune` em `.github/workflows/ci.yml` (visível, condicional à seleção de impacto, restrito a eventos de distribuição — workflow_dispatch e tags `v*` — nunca em pull requests, pushes de branch ou eventos de release, e não bloqueante para `ci-required`) executa os dois conjuntos em `macos-latest` com Rust 1.100.1; o CI final usa apenas `ci.yml` e `gitleaks.yml`.

**Tarefa 2.7 — validação ao vivo pelo túnel NAS (2026-12-16):** Rune `--live` pelo
túnel NAS com duas sessões simultâneas: a sessão A executou uma tarefa longa com
ferramentas (bash/read) por ~54s e a sessão B respondeu "oi" em ~1s com run id distinto
enquanto A continuava gerando; A concluiu depois com o transcript preservado. O
cancelamento confirmado por estado terminal e a reconexão sem novo envio são cobertos
pelos testes UDS acima.

## P1 — desktop-improvements no Rune (2026-12-16)

- **Anexos no modo NAS:** imagens `.png`, `.jpg`/`.jpeg`, `.gif` e `.webp` são enviadas
  como `upload_begin kind=image` + `images` (bytes chunked; o daemon valida, converte e
  guarda também uma cópia em `<cwd>/uploads/`); PDFs/documentos seguem como
  `kind=document` e são copiados para `<cwd>/uploads/`. Ambos entram na nota de anexos
  do turno. Caminho local continua suportado no modo socket local.
- **Comandos e perfil:** o composer/paleta expõem `/usage`, `/cron`
  (`list`, `review`, `pause`, `resume`, `del`), `/stop`, `/mode` e `/agents`; o perfil
  local é criado pelo daemon sem depender do onboarding do Telegram.
- **Não lidos persistentes:** no macOS,
  `~/Library/Application Support/Aurelia/desktop-rune-state.json` (fora do macOS,
  `~/.aurelia/desktop-rune-state.json`) guarda por chat o contador `unread` e o último
  `run_id` visto; o boot consulta `run_list` no daemon (`LatestRuns`) para marcar
  conclusões ocorridas com o app fechado. Abrir a sessão limpa o indicador e persiste.
- **Notificações macOS:** quando um run termina noutra sessão com o app aberto, o Rune
  chama o helper `aurelia-rune-notify` (compilado por `scripts/install-app.sh` a partir de
  `scripts/notify.swift`). Clicar na notificação grava
  `~/Library/Application Support/Aurelia/rune-focus-request` no macOS (fora do macOS,
  `~/.aurelia/rune-focus-request`) e ativa `com.aurelia.desktop`; o `poll` do Rune lê o
  pedido e seleciona a conversa certa.
  Sem o helper (ex.: `cargo run`), usa `osascript display notification` como fallback.
  Com o app fechado não há push: o resultado fica no daemon e aparece como não lido ao
  reabrir.
- **Cartões de ficheiro no turno:** o cartão `Baixar` aparece na conversa apenas para os
  ficheiros do turno atual; ao enviar uma nova mensagem, cartões antigos deixam de ficar
  fixos no rodapé e continuam acessíveis no Inspector. Se o pedido pedir download de um
  ficheiro existente citado na resposta final, o daemon emite/regista o ficheiro nesse
  turno.

Evidência live (macOS/NAS, 2026-12-16, Rune release local + daemon v0.66.0): imagem
(`AssMarina.jpeg`) e documento (`APA_20L_receita.txt`) enviados em conjunto ficaram ambos
em `<projeto>/uploads/`; o pedido de download de `tapo_snapshot_1080p.jpg` existente gerou
`file_generated` no turno (11:39); anexos e cartões antigos no rodapé foram validados pelo
utilizador.

### Instalação local e assinatura

```bash
make install-desktop-rune   # cargo build --release + bundle ~/Applications/Aurelia.app
```

O bundle local é assinado **ad-hoc** (`codesign --sign -`) para uso pessoal e compila o
helper de notificações quando `swiftc` está disponível. Distribuição externa com
Developer ID/notarização (Gatekeeper em Mac limpo) continua condicionada às credenciais
Apple (tarefa 7.5/5.5) e não é necessária para o uso local. Para rodar direto da fonte:
`cargo run -- --live` (conecta ao túnel NAS).

## Estrutura

- `Cargo.toml` — pin do Rune + patches.
- `src/main.rs` — state, sidebar em seções, abas, transcript centrado com labels
  e copy, composer em card, inspector, streaming fake, persistência de unread,
  notificações, scenes (`session`, `streaming`, `inspector`, `cron-review`) e testes.
- `src/bridge.rs` — worker do IPC: thread `aurelia-ipc`, runtime tokio, fila de
  `Job`, scheduler concorrente, attach/reconnect, anexos chunked (imagem/documento),
  coalescing de chunks, mapeamento de eventos para `UiEvent` e `Bridge::channel_for_test`.
- `src/probe.rs` — `--probe`: round-trip sem UI (ping, sessões, histórico, um
  `send`), com timeouts de 20 s por request e 180 s para o stream.
- `scripts/install-app.sh` — build release, bundle `Aurelia.app`, helper de
  notificação e assinatura ad-hoc local.
- `scripts/notify.swift` — helper opcional de notificação com clique para focar a sessão.