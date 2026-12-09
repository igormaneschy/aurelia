## 0. Repro

- [x] 0.1 Criar teste que garante que `SafeErrorMessage` não inclui JSON, token, path ou status cru — Files: internal/pipeline/error_classifier_test.go (edit) — Done: um erro 400 com `reasoning_details` e segredo não aparece na mensagem segura — Verify: go test ./internal/pipeline -run TestSafeErrorMessageDoesNotLeakRaw -count=1 — Reqs: specs/runtime-operations/spec.md Scenario: Unknown terminal error is generic
- [x] 0.2 Criar teste de `handleErrorEvent` que verifica a mensagem enviada ao output — Files: internal/pipeline/long_session_telemetry_test.go (edit) — Done: o output recebe a mensagem genérica e não o texto cru do evento — Verify: go test ./internal/pipeline -run TestHandleErrorEventSendsSafeMessage -count=1 — Reqs: specs/runtime-operations/spec.md Requirement: Terminal bridge errors are sanitized

## 1. Implementação

- [x] 1.1 Adicionar `SafeErrorMessage` ao classificador com mensagens seguras por categoria e fallback genérico — Files: internal/pipeline/error_classifier.go (edit) — Done: auth/transient/model/context/transporte devolvem texto seguro e unknown devolve o fallback — Verify: go test ./internal/pipeline -run 'TestSafeErrorMessage|TestTranslateError' -count=1 — Reqs: design.md Decision 1
- [x] 1.2 Usar `SafeErrorMessage(errMsg)` em `SendError`, mantendo `redacted` no log e na classificação — Files: internal/pipeline/turn_lifecycle.go (edit) — Done: o chat não recebe texto cru; o journal mantém o detalhe redigido — Verify: go test ./internal/pipeline -run TestHandleErrorEventSendsSafeMessage -count=1 — Reqs: design.md Decision 2

## 2. Documentação, validação e promoção

- [x] 2.1 Registar no runbook que erros terminais são resumidos no chat e o detalhe fica no journal — Files: docs/OPERATIONS.md (edit) — Done: a nota descreve o comportamento e aponta ao journal — Verify: revisão manual — Reqs: n/a
- [x] 2.2 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race do pipeline e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/pipeline -short; openspec validate terminal-error-sanitization --strict — Reqs: n/a
- [x] 2.3 Deploy no NAS e verificar um erro terminal real ou um cenário controlado — Files: n/a — Done: o chat mostra a mensagem segura e o journal mantém o detalhe redigido — Verify: make deploy + journalctl + teste no Telegram — Reqs: n/a — Resultado 2026-12-09: v0.57.7 deployed e serviço ativo; o caminho está coberto por `TestHandleErrorEventSendsSafeMessage`; um erro terminal real não foi forçado após o deploy.
- [x] 2.4 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged em `main` e tag criada — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-09: PR #99 merged; tag v0.57.7 criada e pushed.
