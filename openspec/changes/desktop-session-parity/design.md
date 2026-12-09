## Context

Ver `proposal.md`. O Desktop fala com o daemon por IPC; `handleTUISessions`
lista `tuisessions` e calcula `message_count` com `os.Getuid()`. O aviso de
retoma vive em `internal/telegram/resume_notice.go` e usa
`RecentColdSessions`, que devolve também IDs locais negativos. O
`tuiRunGuard` em `cmd/aurelia/tui_handler.go` tem um único slot global.

## Goals / Non-Goals

**Goals:**

- Alinhar a identidade do Desktop com a persona canónica.
- Impedir notificações do Telegram para sessões locais.
- Mostrar no Desktop o estado frio/interrompido sem retomar sozinho.
- Permitir uma execução por sessão local, com cancelamento isolado.

**Non-Goals:**

- Partilhar transcript/continuidade entre superfícies (AUR-011).
- Implementar AUR-020/022/023 antes de repro/medição.
- Adicionar STT ao Desktop (AUR-018).

## Decisions

1. **Identidade única:** `handleTUISessions` passa a usar
   `tuiPersonaUserID(a)`; os testes de listagem/`message_count` mudam para a
   persona. O fallback `os.Getuid()` mantém-se quando não há persona.
2. **Filtro na borda do Telegram:** `NotifyRecentInterruptedSessions` ignora
   `info.ChatID <= 0`. Alternativa: filtrar em `RecentColdSessions`; rejeitada
   porque o store deve continuar genérico para TUI/Desktop.
3. **Estado frio no wire:** `sessionJSON` ganha `cold` (bool) e `active` (bool),
   calculados por uma leitura **sem touch** do session store
   (`GetSessionState` ou equivalente). Evita que listar sessões rejuvenesça
   `lastSeen` e altere a janela do aviso de retoma. O Desktop mostra um banner
   quando `cold=true`; não envia retoma automática.
4. **Guard por sessão:** `tuiRunGuard` passa a mapear `chatID` → cancel/estado,
   com `tryAcquire(chatID)`, `release(chatID)` e `cancelIfActive(chatID)`. O
   `selectSession` do Desktop deixa de bloquear por uma execução noutra sessão.
   Sem cap global nesta slice; se o uso real mostrar pressão, adicionar um
   limite configurável numa slice futura.

## Risks / Trade-offs

- [Duas execuções locais consomem mais recursos] → aceitável para uso pessoal;
  medir e adicionar cap só se necessário.
- [Banner de sessão fria pode confundir com erro] → texto informativo e sem
  acção automática; o histórico continua disponível.
- [Leitura de estado sem touch] → pequena API nova no store; testar que
  `lastSeen` não muda ao listar.