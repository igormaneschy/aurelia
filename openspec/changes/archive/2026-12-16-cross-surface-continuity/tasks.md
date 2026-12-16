# Tasks

## 1. Regressão e critérios de aceitação

- [x] 1.1 Testar mesmo projeto, projeto distinto, ausência de vínculo e isolamento — Files: `internal/memorycontext/scope_test.go` (edit) — Done: somente o escopo correspondente recebe indicação — Verify: `go test ./internal/memorycontext ./internal/pipeline ./internal/telegram` — Reqs: specs/ai-memory-context/spec.md Requirement: Visible project continuity across clients

## 2. Implementação e validação

- [x] 2.1 Verificar evidência de aceitação da extensão e mapear estado opcional — Files: `internal/memorycontext/working_set.go` (edit) — Done: contagem, falta de sinal e aceitação são distintas; nenhum consumo adicional — Verify: `go test ./internal/memorycontext ./internal/pipeline ./internal/telegram` — Reqs: specs/ai-memory-context/spec.md Requirement: Visible project continuity across clients
- [x] 2.2 Apresentar estado da retomada e origem disponível no Telegram — Files: `internal/telegram/commands.go` (edit) — Done: indisponibilidade não impede conversar — Verify: `go test ./internal/memorycontext ./internal/pipeline ./internal/telegram` — Reqs: specs/ai-memory-context/spec.md Requirement: Visible project continuity across clients
- [x] 2.3 Mostrar contexto confirmado na sessão correspondente no Rune — Files: `desktop-rune/src/main.rs` (edit) — Done: sem transcrição duplicada ou indicação cruzada — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` — Reqs: specs/ai-memory-context/spec.md Requirement: Visible project continuity across clients
- [x] 2.4 Documentar teste bidirecional e concorrente — Files: `docs/OPERATIONS.md` (edit) — Done: apenas uma sessão recebe cada handoff — Verify: Usar projeto de teste no NAS em ambas as direções; repetir com dois clientes, outro projeto e serviço indisponível — Reqs: specs/ai-memory-context/spec.md Requirement: Visible project continuity across clients

## Workflow follow-up

- Validar com `openspec validate cross-surface-continuity --strict` e cumprir a revisão e validação ao vivo do projeto antes da promoção.
