# Tasks

## 1. Trilha AUD-06: reprodução primeiro

- [ ] 1.1 Escrever teste de aliasing de `chatScope` com `DisallowedTools` de capacidade livre (perfil de `make([]string, 1, 8)`) — Files: `internal/pipeline/chat_scope_alias_test.go` (create) — Done: teste falha quando o array do perfil é alterado — Verify: `go test ./internal/pipeline/ -run ChatScopeAlias -count=1` — Reqs: Requirement "Chat scope MUST NOT write into the profile's tool list backing array"
- [ ] 1.2 Escrever teste de concorrência com duas montagens paralelas sobre o mesmo perfil, sincronizado por canal — Files: `internal/pipeline/chat_scope_alias_test.go` (edit) — Done: teste sem `sleep` — Verify: `go test -race ./internal/pipeline/ -run ChatScopeAlias -count=20` — Reqs: Requirement "Chat scope MUST NOT write into the profile's tool list backing array"
- [ ] 1.3 Decidir pela reprodução: se algum teste falhar no código atual, seguir para 1.4; se todos passarem, pular para 1.5 — Files: nenhum — Done: decisão registrada em `design.md` com a saída do comando — Verify: saída de 1.1 e 1.2 — Reqs: Requirement "Reproduction MUST precede any production change"
- [ ] 1.4 (somente se reproduzido) Mudar `appendUniqueTools` para devolver slice novo, copiando `existing` antes de anexar — Files: `internal/pipeline/pipeline.go` (edit) — Done: testes de 1.1 e 1.2 passam — Verify: `go test -race ./internal/pipeline/ -run ChatScopeAlias -count=20` — Reqs: Decisions 2
- [ ] 1.5 (se não reproduzido) Manter os testes como caracterização e registrar AUD-06 como não reproduzido em `design.md` — Files: `openspec/changes/runtime-isolation-regressions/design.md` (edit) — Done: sem alteração de produção — Verify: `git diff --name-only -- internal/pipeline/pipeline.go` vazio — Reqs: Requirement "Reproduction MUST precede any production change"

## 2. Trilha AUD-09: reprodução primeiro

- [ ] 2.1 Escrever teste de vazamento de `redactAny` com token sintético em `[]string`, `map[string]string`, struct com `string`, `[]byte` e erro que embrulha valor com token — Files: `internal/observability/redacting_handler_test.go` (edit) — Done: cada caso afirma que a saída não contém o token sintético — Verify: `go test ./internal/observability/ -run Redact -count=1` — Reqs: Requirement "slog.Any values MUST be redacted when they carry a bot token"
- [ ] 2.2 Escrever teste de valor sem token com saída igual à do valor não envolvido — Files: `internal/observability/redacting_handler_test.go` (edit) — Done: comparação de saída exata — Verify: `go test ./internal/observability/ -run Redact -count=1` — Reqs: Requirement "Values without a token keep their output"
- [ ] 2.3 Decidir pela reprodução: se algum caso de 2.1 vazar, seguir para 2.4; caso contrário, pular para 2.5 — Files: nenhum — Done: decisão registrada em `design.md` — Verify: saída de 2.1 — Reqs: Requirement "Reproduction MUST precede any production change"
- [ ] 2.4 (somente se reproduzido) Ampliar `redactAny` para formatar valores que não são texto sob `recover`, redigir com `redact.BotTokens` e devolver string apenas quando houver redação — Files: `internal/observability/redacting_handler.go` (edit) — Done: 2.1 e 2.2 passam — Verify: `go test -race ./internal/observability/ -count=20` — Reqs: Decisions 5
- [ ] 2.5 (se não reproduzido) Manter os testes como caracterização e registrar AUD-09 como não reproduzido em `design.md` — Files: `openspec/changes/runtime-isolation-regressions/design.md` (edit) — Done: sem alteração de produção — Verify: `git diff --name-only -- internal/observability/redacting_handler.go` vazio — Reqs: Requirement "Reproduction MUST precede any production change"

## 3. Validação

- [ ] 3.1 Rodar `go vet` e `go build` — Files: nenhum — Done: ambos sem erro — Verify: `go vet ./internal/pipeline/... ./internal/observability/... && go build ./...` — Reqs: Validation
- [ ] 3.2 Rodar testes curtos do repositório — Files: nenhum — Done: suíte verde — Verify: `go test ./... -short` — Reqs: Validation
- [ ] 3.3 Carregar `self-review` sobre o diff final e registrar métricas antes/depois e exceções — Files: nenhum — Done: relatório com delta — Verify: saída do `self-review` — Reqs: Validation
- [ ] 3.4 Não fazer deploy nem promoção: o NAS só é atualizado após aprovação de promoção, conforme `AGENTS.md` — Files: nenhum — Done: nenhum comando de deploy executado — Verify: histórico de comandos — Reqs: Validation