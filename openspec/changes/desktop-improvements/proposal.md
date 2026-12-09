## Why

O Desktop é a superfície principal de trabalho local, mas o planeamento atual
(`desktop-session-parity`) cobre apenas identidade canónica e aviso de sessão
fria. Ficaram de fora lacunas que afetam o uso diário no modo NAS: execução
serial e cancelamento indireto, anexos que enviam caminhos do Mac que o daemon
no NAS não consegue ler, comandos/perfil incompletos, ausência de notificações e
de resultados estruturados, e um bundle não assinado. Esta change consolida
essa frente e absorve a slice 2 (AUR-012) da change anterior.

## What Changes

- **Concorrência e controlo de execução:** guard por sessão no daemon, comando
  explícito de cancelamento e runs em background que sobrevivem ao fecho do
  app; ao reabrir, o Desktop reata ao run e recebe o estado/output em falta.
- **Anexos no modo NAS:** o cliente envia os bytes de imagens e documentos; o
  daemon materializa-os num diretório temporário seguro e o pipeline usa esses
  caminhos. O envio por caminho local mantém-se apenas como compatibilidade.
- **Comandos e perfil:** `/usage`, `/cron` e `/stop` no Desktop; criação do
  perfil inicial sem depender do onboarding do Telegram; resultados de comando
  passam a ter um payload estruturado para a UI, mantendo o texto como fallback.
- **Notificações e não lidos:** notificação de conclusão de run quando o app
  está a correr e indicador de resultado por ler ao reabrir. Com o app
  totalmente fechado, o resultado fica disponível para reatar; não há push.
- **Distribuição:** assinatura e notarização do bundle macOS, condicionadas a
  credenciais Apple Developer. Sem credenciais, a slice fica documentada e o
  build continua a ser assinado localmente como hoje.
- **Bookkeeping:** a `desktop-session-parity` é arquivada como parcialmente
  entregue (slice 1 em v0.60.0); a slice 2 passa a ser a tarefa inicial desta
  change.

## Capabilities

### New Capabilities

- `desktop-session-control`: concorrência por sessão, cancelamento explícito e
  runs em background com reattach.
- `desktop-attachments`: upload de bytes e materialização segura de anexos no
  daemon para o modo NAS.
- `desktop-command-surface`: paridade de comandos/perfil e resultados
  estruturados para a UI.
- `desktop-notifications`: notificações de conclusão e estado de não lidos por
  sessão.
- `desktop-distribution`: assinatura e notarização do bundle macOS.

### Modified Capabilities

Nenhuma. O transporte e a identidade do Desktop já estão cobertos por
`nas-personal-runtime`; esta change acrescenta comportamento novo.

## Impact

- **Daemon:** `internal/ipc` (tipos, validação e server), `cmd/aurelia/tui_handler.go`,
  `cmd/aurelia/tui_*_handler.go`, `internal/pipeline` (execução destacada da
  conexão), `internal/session`/runlog (estado de runs para reattach) e
  `internal/users`/profiles (bootstrap do perfil Desktop).
- **Cliente:** `desktop/crates/aurelia-ipc`, `desktop/src-tauri/src/{commands,state}.rs`,
  `desktop/src/**` (composer, sidebar, transcript, notificações).
- **Release:** `Makefile`, `desktop/src-tauri/tauri.conf.json`, scripts e docs de
  assinatura/notarização.
- **Testes:** IPC Go/Rust, pipeline, sessão, comandos e `npm --prefix desktop run
  check`.

**Non-goals:** AUR-016 (escopo do modelo), AUR-018 (STT), AUR-020/021/022/023
(repro/medição), transcript partilhado entre superfícies e notificações push com
o app totalmente fechado.
