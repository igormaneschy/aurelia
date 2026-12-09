## 0. Repro

- [x] 0.1 Teste de listagem com persona: `handleTUISessions` lê o histórico com `tuiPersonaUserID`, não `os.Getuid()` — Files: cmd/aurelia/tui_session_handler_test.go (edit) — Done: o teste falha com a implementação actual — Verify: go test ./cmd/aurelia -run TestTUISessionsUsePersonaAndReportColdState -count=1 — Reqs: specs/desktop-session-parity/spec.md Scenario: Listing uses the persona identity
- [x] 0.2 Teste de aviso: sessões locais negativas não recebem `NotifyRecentInterruptedSessions` — Files: internal/telegram/resume_notice_test.go (create) — Done: o fake bot só recebe chats positivos — Verify: go test ./internal/telegram -run TestTelegramNotifiableColdSessionsSkipsLocalIDs -count=1 — Reqs: specs/desktop-session-parity/spec.md Scenario: Telegram skips local IDs
- [x] 0.3 Teste do wire: `sessionJSON` distingue `cold`/`active` sem alterar `lastSeen` — Files: cmd/aurelia/tui_session_handler_test.go (edit) — Done: sessão com ficheiro e inactiva devolve `cold=true`; `lastSeen` não muda — Verify: go test ./cmd/aurelia -run TestTUISessionsUsePersonaAndReportColdState -count=1 — Reqs: specs/desktop-session-parity/spec.md Scenario: Desktop shows a cold-session notice

## 1. Slice 1 — identidade e aviso de sessão fria

- [x] 1.1 Usar `tuiPersonaUserID(a)` em `handleTUISessions` e actualizar testes — Files: cmd/aurelia/tui_session_handler.go, cmd/aurelia/tui_session_handler_test.go (edit) — Done: listagem usa a persona; fallback local mantém-se — Verify: go test ./cmd/aurelia -run TestTUISessions -count=1
- [x] 1.2 Ignorar IDs locais (`ChatID <= 0`) em `NotifyRecentInterruptedSessions` — Files: internal/telegram/resume_notice.go (edit) — Done: Telegram não envia para TUI/Desktop — Verify: go test ./internal/telegram -run TestTelegramNotifiableColdSessions -count=1
- [x] 1.3 Adicionar leitura de estado sem touch ao session store e expor `cold`/`active` em `sessionJSON` — Files: internal/session/store.go, cmd/aurelia/tui_session_handler.go (edit) — Done: listar não altera `lastSeen`; wire inclui os campos — Verify: go test ./internal/session ./cmd/aurelia -run 'TestSessionStateDoesNotTouchLastSeen|TestTUISessionsUsePersonaAndReportColdState' -count=1
- [x] 1.4 Actualizar `SessionInfo` e mostrar banner de sessão fria no Desktop — Files: desktop/src/lib/types.ts, desktop/src/App.svelte (edit) — Done: banner informativo quando `cold=true`, sem retoma automática — Verify: npm --prefix desktop run check (ou build) + inspecção manual

## 2. Slice 2 — transferida

> A concorrência por sessão (AUR-012) passou para
> `openspec/changes/desktop-improvements` (capability
> `desktop-session-control`). As antigas tasks 0.4, 2.1 e 2.2 não são
> executadas nesta change.

## 3. Validação e promoção

- [x] 3.1 Correr gates locais completos — Files: n/a — Done: build, vet, testes short/race, check do Desktop e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./cmd/aurelia ./internal/telegram -short; npm --prefix desktop run check; openspec validate desktop-session-parity --strict — Reqs: n/a
- [x] 3.2 Deploy no NAS e validar duas sessões + aviso de sessão fria — Files: n/a — Done: serviço activo, Desktop lista com persona, duas execuções concorrentes, banner visível — Verify: make deploy + teste no Desktop — Reqs: n/a
- [x] 3.3 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged; tag criada — Verify: gh pr view + git tag — Reqs: n/a

## 4. Deferido — repro/medição

> AUR-020, AUR-022 e AUR-023 continuam em repro/medição e não foram taskados
> nesta change. A nova frente `desktop-improvements` lista-os como non-goals.

**Estado 2026-12-09:** Slice 1 concluída e entregue em v0.60.0 (PR #106); Slice 2
transferida para `desktop-improvements`; esta change fica fechada para arquivo.
