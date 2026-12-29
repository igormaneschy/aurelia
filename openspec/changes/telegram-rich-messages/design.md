## Context

- Caminho atual: Markdown para HTML (`MarkdownToHTML`), divisão em partes (`splitHTML`, `internal/telegram/html_chunk.go:29`), envio com fallback para texto puro em rejeição (`output.go:426`, log presente).
- Rastreio de entrega: `pendingDelivery` com `Uncertain` (`internal/telegram/delivery_store.go:26`); `DeliveryResult` com `Uncertain` e `Reason` (`internal/pipeline/delivery.go:35-42`).
- Recuperação manual existe (`internal/telegram/delivery_recovery.go:16`, `:22`). **Não li** o corpo de `resendPendingDelivery` (`:67`) para confirmar se ele repete partes incertas. Isso é tarefa de verificação antes de qualquer mudança.
- Erros: `floodRetryAfter` (`output.go:468`) e `isDefiniteTelegramFailure` (`:516`) já classificam falhas. Reusar.

## Decisions

1. **Adaptador.** Implementa `Send(to, what, opts...)` sobre `Raw("sendRichMessage", payload)`, decodificado com `extractMessage`. Assim o chamador continua recebendo `*telebot.Message` e `sendChunkWithRetries` não muda de contrato.
2. **Fallback só por rejeição de formato.** Usa `isFormattingRejected` (`output.go:490`). Cada fallback gera uma linha de log com motivo e índice da parte.
3. **Incerteza não cai em HTML.** Se o resultado for incerto, o sistema marca `Uncertain` e deixa a recuperação existente decidir. Trocar para HTML nesse caso poderia duplicar a mensagem.
4. **Flag.** `rich_messages` com padrão desligado até o gate passar. Não há detecção de cliente no servidor; por isso o padrão é conservador.
5. **Superfícies.** Primeiro `/usage` e respostas longas; depois cron.

## Risks / Trade-offs

- Clientes antigos podem não renderizar: não detectável no servidor. Mitigação: flag e validação com o cliente de Igor (Telegram e Rune).
- `extractOk` pode tratar erros de flood de forma diferente do caminho atual: verificar no gate (tarefa 1.2).