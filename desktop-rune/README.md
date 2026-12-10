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

Nada aqui toca o daemon: o state é 100% fake. `desktop/` (Tauri atual) e o Go/bridge ficam intactos.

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

Testes:

```bash
cargo test    # render headless sem panic + streaming até o fim, drenando a fila
```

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

## Roadmap

### P1 — IPC real

- Reusar `desktop/crates/aurelia-ipc` (SSH stream local → daemon no NAS) num cliente Rune novo:
  sessões reais, envio, streaming de verdade via poll/waker.
- Downloads reais dos arquivos gerados (hoje só notice).
- Status de conexão real (NAS) no rodapé da sidebar.

### P2 — usabilidade

Backlog priorizado vindo da auditoria do client atual (nada disto está implementado no P0):

**Alta**

- ⌘K command palette.
- Esc consistente e focus trap em diálogos.
- Banner offline sem `launchctl` obsoleto: checar `nas.sock` + retry.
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

## Estrutura

- `Cargo.toml` — pin do Rune + patches.
- `src/main.rs` — arquivo único (~730 linhas): state, sidebar em seções, abas, transcript
  centrado com labels e copy, composer em card, inspector, streaming fake, `on_key`, scenes
  (`session`, `streaming`, `inspector`) e testes.