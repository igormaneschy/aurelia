# Tasks

## 1. Trilha AUD-06 (reproduzida, corrigida)

- [x] 1.1 Teste de aliasing em `internal/pipeline/chat_scope_alias_test.go`. Vermelho: "chat scope wrote \"Read\" into profile backing array at 1".
- [x] 1.2 Teste de concorrência sincronizado por canal. Vermelho: "race detected during execution of test".
- [x] 1.3 Decisão registrada em design.md (itens 1 e 3).
- [x] 1.4 Correção em `appendUniqueTools` (`slices.Clone`). Verde, `-race -count=20`. Commit `1a8abb2`.
- [x] 1.5 Não aplicável (reproduzido).

## 2. Trilha AUD-09 (reproduzida, corrigida em duas rodadas)

- [x] 2.1 Teste de tabela nos formatos texto e JSON (`redacting_handler_test.go`). Vermelho original: 18 falhas.
- [x] 2.2 Teste de igualdade byte a byte para valores sem token.
- [x] 2.3 Decisão registrada em design.md (itens 5 a 11).
- [x] 2.4 Primeira correção (`2c93880`) rejeitada: `json.Marshal` em todo valor, inclusive erros e modo texto. Vermelho registrado nela: "plain error was marshalled 1 times", "text mode marshalled the value 1 times".
- [x] 2.5 Correção final (`daadc64`): formas por handler embrulhado; sem `json.Marshal` em texto; erro comum em JSON via `Error()`; pânico vira `<nil>`. Verde no pacote e em `-race -count=20`.
- [x] 2.6 Testes novos: erro com `MarshalJSON` que registra chamada (texto e JSON); valor com `MarshalJSON` em texto; erro tipado nil, Stringer nil, `MarshalJSON` e `MarshalText` com pânico.
- [x] 2.7 Limites registrados em design.md (item 11) e na spec.
- [x] 2.8 Inventário de valores não textuais (design.md, seção "Inventário"): 146 chamadas, 134 candidatos em `internal`, 2 em `cmd`, 14 erros à parte. Nenhum valor não textual pode carregar token hoje.

## 3. Trilha sessão em logs do bridge (adição aprovada)

- [x] 3.1 Testes do sink e do resume não encontrado. Vermelho registrado.
- [x] 3.2 Correção em `redactedLog`, commit `ccec979`.
- [x] 3.3 Regex corrigida para não quebrar `/home/a=b/s/x.jsonl` (commit `8e75ec6`). Vermelho nos casos `a=b`; verde na tabela de seis casos e nos dois testes de linha longa.
- [x] 3.4 Teste da linha `query start` com `createQueryRequest` exportado e stub mínimo. Vermelho com a chamada de basename removida; verde restaurado.
- [x] 3.5 Inventário de sites (design.md e tabela abaixo). Sem outro site da mesma classe além dos cobertos pelo sink.
- [x] 3.6 `make bridge` duas vezes, mesmo hash; depois do commit, sem diferença.

### Sites com caminho de sessão (verificados)

Bridge: `query.ts:164` (corrigido via sink), `query.ts:371` (erro bruto, via sink), `index.ts:2677` (corrigido via sink), `index.ts:3326, 3392, 3489` (erros brutos, via sink), `index.ts:3346, 3436, 3451, 3605, 3676, 3698, 3731` (já tinham basename; idempotente), `index.ts:338` (só id), `query-session.ts:165, 172` (sem caminho).

Go: `session_lifecycle.go:174, 234, 302, 343`, `process_death_retry.go:186`, `commands_status.go:141`, `tui_handler.go:870`, `tui_command_handler.go:41` já usam `RedactSessionErrorText` ou `filepath.Base`. `pipeline.go:737, 739` (id). `pipeline.go:1652` (erro bruto do banco de execuções; relatado, fora de escopo). `migrate_memory.go:564` (não é sessão).

Aberto: `sessionFilePathRE` (`internal/pipeline/redaction.go:127`): descarta a chave e o diretório; só vaza fragmento após espaço no diretório (limite documentado). Follow-up.

## 4. Validação

- [x] 4.1 `go build ./...` e `go vet` nos pacotes tocados: exit 0.
- [x] 4.2 `go test -count=1 ./... -short`: exit 0, 34 pacotes ok.
- [x] 4.3 `go test -race -count=20` (observability inteiro; ChatScope em pipeline): exit 0.
- [x] 4.4 `npm run typecheck`: exit 0. `npm test`: 914 aprovados, 0 falhas.
- [x] 4.5 `golangci-lint run`: exit 1, só o errcheck pré-existente em `internal/bridge/compaction.go:128`.
- [x] 4.6 `git diff --check`: exit 0 (linha em branco no fim da spec corrigida).
- [x] 4.7 `openspec validate runtime-isolation-regressions --strict`: exit 0.
- [x] 4.8 `self-review`: ver relatório de delta de produção no resumo final.

## 5. Deploy e arquivamento (pendentes, fora deste escopo)

- [ ] 5.1 Sem deploy, promoção, versão, CHANGELOG, push, PR ou acesso ao NAS neste change.
- [ ] 5.2 Arquivamento só após validação ao vivo e aprovação do Igor.
