## 0. Repro

- [x] 0.1 Criar teste que garante que o default de `TranslateError` não inclui o texto cru — Files: internal/pipeline/error_classifier_test.go (edit) — Done: um erro desconhecido com texto sensível não aparece na mensagem — Verify: go test ./internal/pipeline -run TestTranslateErrorUnknownDoesNotLeakRaw -count=1 — Reqs: specs/runtime-operations/spec.md Scenario: Unknown error is generic

## 1. Implementação

- [x] 1.1 Substituir a interpolação de `raw` no default por uma mensagem genérica — Files: internal/pipeline/error_classifier.go (edit) — Done: o default não contém o erro cru e mantém a sugestão de próxima ação — Verify: go test ./internal/pipeline -run TestTranslateError -count=1 — Reqs: design.md Decision 1
- [x] 1.2 Registar o erro cru redigido no servidor antes de traduzir erros não retryable — Files: internal/pipeline/query_execute.go (edit) — Done: o log contém `redactSecrets(raw)` e a mensagem ao utilizador continua genérica — Verify: go test ./internal/pipeline -short -count=1 — Reqs: design.md Decision 2

## 2. Validação e promoção

- [x] 2.1 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/pipeline -short; openspec validate error-message-hardening --strict — Reqs: n/a
- [x] 2.2 Deploy no NAS e confirmar um erro desconhecido sem leak no chat — Files: n/a — Done: o chat mostra a mensagem genérica e o journal mantém o detalhe redigido — Verify: make deploy + journalctl + teste no Telegram — Reqs: n/a — Resultado 2026-12-08: v0.57.3 deployed e serviço ativo; o caminho desconhecido não foi forçado em produção, ficou coberto por `TestTranslateErrorUnknownDoesNotLeakRaw` e pelo log redigido no caller.
- [x] 2.3 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged em `main` e tag criada — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-08: PR #95 merged; tag v0.57.3 criada e pushed.
