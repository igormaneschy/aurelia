# Tasks

## 1. Regressão e critérios de aceitação

- [x] 1.1 Adicionar conversões paralelas de listas e parágrafos — Files: `internal/telegram/markdown_test.go` (edit) — Done: teste reproduz a corrida antes da correção — Verify: `go test -race -count=3 ./internal/telegram` — Reqs: specs/telegram-formatting/spec.md Requirement: Independent message formatting

## 2. Implementação e validação

- [x] 2.1 Isolar conversor e estado por documento — Files: `internal/telegram/markdown.go` (edit) — Done: saída preservada e detector limpo — Verify: `go test -race -count=3 ./internal/telegram` — Reqs: specs/telegram-formatting/spec.md Requirement: Independent message formatting
- [x] 2.2 Medir custo por documento curto e longo — Files: `internal/telegram/markdown_test.go` (edit) — Done: registrar tempo e alocações antes e depois — Verify: `go test ./internal/telegram -run '^$' -bench Markdown -benchmem` — Reqs: specs/telegram-formatting/spec.md Requirement: Independent message formatting

## Workflow follow-up

- Validar com `openspec validate telegram-renderer-concurrency --strict` e cumprir a revisão e validação ao vivo do projeto antes da promoção.
