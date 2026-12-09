## Why

O `/cron` é textual e exige que o usuário copie IDs completos para pausar, retomar, revisar, revogar ou excluir. O `/model` já mostra que botões inline reduzem erro e tornam as operações visíveis. A gestão de cron precisa da mesma fluidez, sem mudar as regras de autorização ou execução.

## What Changes

- `/cron` e `/cron list` abrem um menu inline owner-scoped com paginação.
- Cada job vira um botão; o detalhe mostra status, agenda, aprovação, MCP, memory admin, diretório e prompt.
- Ações no detalhe: pausar/retomar, revisar (somente no privado), revogar (somente no privado), excluir com confirmação, atualizar, voltar e fechar.
- O callback usa um token curto e estável (SHA-256) para caber no limite de 64 bytes do Telegram, inclusive para IDs longos de agentes agendados.
- Comandos de criação (`/cron add`, `/cron once`) e o CLI permanecem inalterados.
- Nenhuma mudança em autorização, aprovação ou execução de jobs.

## Capabilities

### New Capabilities

- `cron-telegram-management`: menu inline para listar e operar jobs de cron no Telegram.

### Modified Capabilities

Nenhuma.

## Impact

`internal/telegram/cron_menu.go` (novo), `internal/telegram/bot_middleware.go`, `internal/telegram/cron_handlers.go`, testes do pacote Telegram e `docs/CRON_APPROVAL.md`. O backend de cron e o formato do `cron.db` não mudam.
