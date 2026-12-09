## 0. Repro

- [x] 0.1 Criar teste do callback de refresh que exige refresh forçado e nenhuma edição da mensagem original — Files: internal/telegram/model_security_test.go (edit) — Done: o callback chama `ListModels(refresh=true)` e não preenche `editedText` — Verify: go test ./internal/telegram -run TestHandleModelCallback_OwnerRefreshSendsNewMessage -count=1 — Reqs: specs/telegram-model-catalog/spec.md Scenario: Refresh succeeds

## 1. Implementação

- [x] 1.1 Unificar o timeout do catálogo em 30s para menu, callback, `/model refresh` e `lista modelos` — Files: internal/telegram/bot_middleware.go (edit), internal/telegram/commands.go (edit) — Done: todas as chamadas usam `modelCatalogTimeout` — Verify: go test ./internal/telegram -short -count=1 — Reqs: design.md Decision 1
- [x] 1.2 Enviar o resultado do refresh numa mensagem nova e fazer fallback de texto se o menu não enviar — Files: internal/telegram/bot_middleware.go (edit) — Done: o callback não edita a mensagem original e regista falhas — Verify: go test ./internal/telegram -run TestHandleModelCallback_OwnerRefreshSendsNewMessage -count=1 — Reqs: design.md Decision 2
- [x] 1.3 Registar falhas de `getModels` e de envio do menu no journal — Files: internal/telegram/bot_middleware.go (edit) — Done: o journal mostra `model refresh failed` ou `model refresh: send menu failed` — Verify: go test ./internal/telegram -short -count=1 — Reqs: design.md Decision 3

## 2. Validação e promoção

- [x] 2.1 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race do telegram e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/telegram -short; openspec validate model-refresh-fix --strict — Reqs: n/a
- [x] 2.2 Deploy no NAS e validar o botão de refresh no Telegram — Files: n/a — Done: o menu abre, o botão devolve uma mensagem nova e o journal não mostra falha silenciosa — Verify: make deploy + teste no Telegram + journalctl — Reqs: n/a — Resultado 2026-12-09: logs confirmam `model callback: data="mdl_refresh" owner=true` e `model refresh: start`; o menu atualizado abriu. O conteúdo do catálogo é limitado pelo PI SDK 1.6.1, tratado numa change de bump separada.
- [x] 2.3 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged em `main` e tag criada — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-09: PR #101 merged; tag v0.58.1 criada e pushed.
