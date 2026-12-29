# Tasks

## 1. Trilha AUD-06: reprodução primeiro (reproduzida)

- [x] 1.1 Teste de aliasing de `chatScope` com capacidade livre — `internal/pipeline/chat_scope_alias_test.go` (novo). Vermelho registrado: "chat scope wrote \"Read\" into profile backing array at 1".
- [x] 1.2 Teste de concorrência com dois escopos sincronizados por canal — mesmo arquivo. Vermelho registrado: "race detected during execution of test".
- [x] 1.3 Decisão pela reprodução registrada em design.md (itens 1 e 3).
- [x] 1.4 Correção em `appendUniqueTools` (`slices.Clone`) — `internal/pipeline/pipeline.go`. Verde: 1.1 e 1.2, `-race -count=20` sem erro. Commit `1a8abb2`.
- [x] 1.5 Não aplicável (reproduzido). Impacto registrado em design.md: corrida de dados; lista de negações errada não observada; perfis do loader sem capacidade livre nos tamanhos medidos.

## 2. Trilha AUD-09: reprodução primeiro (reproduzida)

- [x] 2.1 Teste de tabela em `redacting_handler_test.go` nos formatos texto e JSON: []string, map, struct, ponteiro aninhado, []byte, json.RawMessage, TextMarshaler, json.Marshaler, erro com token, token após quebra de linha, WithAttrs e grupo. Vermelho registrado: 18 falhas.
- [x] 2.2 Teste de igualdade byte a byte para valores sem token (comparação com handler sem redação; chave de tempo removida).
- [x] 2.3 Decisão pela reprodução registrada em design.md (itens 6 e 7).
- [x] 2.4 Correção em `redactAny` (`valueForms`, sem `safeText`), `internal/observability/redacting_handler.go`. Verde: 2.1 e 2.2; `-race -count=20` sem erro. Commit `2c93880`; fixture cleanup `b7f44c0`.
- [x] 2.5 Não aplicável (reproduzido).
- [x] 2.6 Casos não cobertos registrados como limites (design.md, item 8): []byte dentro de struct/map em JSON; tipos só com TextAppender.
- [x] 2.7 Inventário de sites de produção com `slog.Any`: zero ocorrências (design.md, item 9).

## 3. Trilha sessão em logs do bridge (adição aprovada pelo Igor)

- [x] 3.1 Testes em `bridge/session-lifecycle.test.ts`: sink de log (erro SDK bruto) e resume não encontrado. Vermelho registrado nos dois.
- [x] 3.2 Correção em `redactedLog` e regex de `baseNameSessionPaths` (prefixo `=`) em `bridge/index.ts`. `query.ts` não muda (sink injetado). Verde: 3 testes do grupo. Commit `ccec979`.
- [x] 3.3 Inventário de sites (abaixo). Sem outro site de mesma classe além dos cobertos pelo sink.
- [x] 3.4 `make bridge` executado duas vezes, mesmo hash do bundle (`1573aff…`); bundle regenerado em `bridge/bundle.js`, `internal/bridge/bundle.js` e `internal/bridge/bundle.ts`.

### Inventário de sites de log com caminho de sessão (verificados)

Bridge (TypeScript):
- `bridge/query.ts:164` "query start … resume=" — corrigido via sink (`redactedLog`).
- `bridge/query.ts:371` "query error: rid= raw" — erro SDK bruto; corrigido via sink.
- `bridge/index.ts:2677` "session not found for resume=" — corrigido via sink (teste verde).
- `bridge/index.ts:3326, 3392, 3489` erros de estatísticas/compactação brutos via `redactedLog` — cobertos pelo sink (não reproduzidos com caminho real).
- `bridge/index.ts:3346, 3436, 3451, 3605, 3676, 3698, 3731` — já usavam `baseNameSessionPaths` explicitamente; idempotente, mantidos.
- `bridge/index.ts:338` "idle timeout: cleaning up session `sessionId`" — só id, sem caminho. Sem mudança.
- `bridge/query-session.ts:165, 172` — lista de ferramentas e MCP, sem caminho. Sem mudança.
- `bridge/index.ts:2226-2356` audit log — arquivo de auditoria, não sessão. Fora de escopo.

Go:
- `internal/pipeline/session_lifecycle.go:174, 234` — `RedactSessionErrorText`. OK.
- `internal/pipeline/session_lifecycle.go:302` — `filepath.Base`. OK.
- `internal/pipeline/session_lifecycle.go:343` — `filepath.Base` e `RedactSessionErrorText`. OK.
- `internal/pipeline/process_death_retry.go:186` — `RedactSessionErrorText`. OK. Linha 196 (texto de envio) sem caminho.
- `internal/pipeline/pipeline.go:737, 739` — `sidPreview` (id). OK.
- `internal/pipeline/pipeline.go:1652` — erro bruto de atualização do banco de execuções (`runlog`). Relatado, não alterado: banco de execuções fora de escopo.
- `internal/telegram/commands_status.go:141` — `filepath.Base` e `RedactSessionErrorText`. OK.
- `cmd/aurelia/tui_handler.go:870` e `tui_command_handler.go:41` — `filepath.Base` e `RedactSessionErrorText`. OK.
- `cmd/aurelia/migrate_memory.go:564` — `memory_receipts.jsonl`, não sessão. OK.
- Ponto aberto: `sessionFilePathRE` (`internal/pipeline/redaction.go:127`) tem o mesmo engolimento de prefixo `chave=`; não reproduzido por teste.

## 4. Validação

- [x] 4.1 `go build ./...` e `go vet` nos pacotes tocados — exit 0.
- [x] 4.2 `go test -count=1 ./... -short` — exit 0.
- [x] 4.3 `go test -race -count=20` para ChatScope (pipeline) e Redact (observability) — exit 0.
- [x] 4.4 `npm run typecheck` — exit 0; `npm test` — 905 aprovados, 0 falhas.
- [x] 4.5 `golangci-lint run` nos pacotes tocados — só o errcheck pré-existente em `internal/bridge/compaction.go:128`.
- [x] 4.6 `git diff --check` — sem problemas.
- [x] 4.7 `self-review` sobre o diff contra origin/main: QD_EXIT=1 (REVIEW). Exceções: `bridge/session-lifecycle.test.ts` já tinha 691 linhas (agora 742; testes adicionados no owner de resume); `internal/pipeline/pipeline.go` já tinha 1686 linhas (agora 1691; +5 da correção). Produção: +18 linhas nos arquivos tocados, sem função nova acima de 30 linhas ou CCN acima de 10 (`valueForms`: 18 linhas, CCN 6).
- [x] 4.8 `openspec validate runtime-isolation-regressions --strict`.

## 5. Deploy e arquivamento (pendentes)

- [ ] 5.1 Não fazer deploy nem promoção: o NAS só é atualizado após aprovação de promoção, conforme `AGENTS.md`.
- [ ] 5.2 Não arquivar o change até validação ao vivo e aprovação do Igor.
- [ ] 5.3 Versão e CHANGELOG: pendentes de aprovação (não feitos neste change).
