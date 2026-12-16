## Why

O agente corre no daemon do NAS e pode criar ficheiros no projeto, mas o
Desktop não tem como os receber: o utilizador só vê o texto da resposta. O
Telegram não é uma alternativa adequada para descarregar artefactos de trabalho.

## What Changes

- Sessões locais sem projeto passam a ter um workspace temporário por sessão
  (`~/.aurelia/tmp/desktop/<chat_id>`) para permitir criar ficheiros.
- No fim de cada run, o daemon deteta ficheiros novos/alterados no cwd do run
  (projeto ou temporário), com limites e exclusões.
- O Desktop recebe eventos `file` e mostra um cartão com nome/tamanho e botão
  **Descarregar** na conversa.
- O download valida que o caminho pertence ao projeto/temporário, faz stream
  dos bytes pelo IPC e grava no destino escolhido pelo utilizador no Mac.
- Telegram não é alterado.

## Capabilities

### New Capabilities

- `desktop-file-downloads`: deteção, apresentação e download de ficheiros
  gerados por runs locais.

### Modified Capabilities

Nenhuma.

## Impact

`internal/runtime` (temp workspace), `internal/pipeline` (cwd efectivo e runlog),
`internal/localrun` (scan/eventos), `internal/ipc` (tipos e validação),
`cmd/aurelia` (handler de download), `desktop/crates/aurelia-ipc`,
`desktop/src-tauri/src/commands.rs`, `desktop/src/**`.
