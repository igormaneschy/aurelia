## Why

O PR #107 entregou a versão v0.63.0 com o cliente Tauri. A partir da v0.65.1 o Rune é o cliente principal. Os requisitos AUR-012/013/017/019 continuam válidos. A aceitação precisa ser demonstrada no Mac contra o NAS. A implementação de isolamento e retomada no Rune está em [desktop-rune-session-reliability](../desktop-rune-session-reliability/proposal.md). Esta change mantém a validação integrada, notificações e distribuição.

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
- **Cliente:** `desktop-rune/src/{bridge,main}.rs` e `desktop-rune/crates/aurelia-ipc`.
- **Distribuição:** `desktop-rune/scripts/install-app.sh` e documentação do cliente. Assinatura local disponível; notarização condicionada a Developer ID.
- **Testes:** daemon e IPC Go, cliente IPC Rust, Rune e verificação funcional no Mac.

**Non-goals:** AUR-016 (escopo do modelo), AUR-018 (STT), AUR-020/021/022/023
(repro/medição), transcript partilhado entre superfícies e notificações push com
o app totalmente fechado.
