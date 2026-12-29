# Tasks

Cada item marcado foi reproduzido por um comando desta rodada. Itens não marcados não foram feitos.

## 1. AUD-06 pipeline (chat scope)

- [x] 1.1 Teste vermelho registrado: `chat scope wrote "Read" into profile backing array at 1` sob `-race`.
- [x] 1.2 `appendUniqueTools` copia a lista antes de anexar; `go test -race -count=20 ./internal/pipeline/ -run ChatScope` sai com 0.
- [x] 1.3 `redact.LogLine` aplica `BotTokens` antes do passe de sombra; teste com `\12345678:` e `\bbot`.

## 2. Cron grants

- [x] 2.1 Testes vermelhos registrados (`go test ./internal/cron/ -run 'CronGrant|RemoveToolNames|ToolNameHelpers'`): escrita além do comprimento, negação perdida do primeiro job, lista de permissões `[Read Write Write]`, parâmetro alterado.
- [x] 2.2 Correção em `internal/cron/approval_tools.go`; commit `f07fade`; `-race -count=20` sai com 0.
- [x] 2.3 Inventário de escritas in-place: `approval_tools.go:101,122` corrigidos; demais sítios verificados e listados em design.md.
- [x] 2.4 Premissa corrigida: nenhuma corrupção de produção de `AllowedTools` (runtime.go:517 substitui a lista antes da concessão); trilha tratada como endurecimento.
- [x] 2.5 Guarda de lista vazia após a concessão, com teste vermelho antes e verde depois.
- [x] 2.6 Dois pedidos do mesmo job com capacidade livre na negação geram o mesmo fingerprint.

## 3. Redação de logs (AUD-09)

- [x] 3.1 Teste de linha escrita pelo `initLogger` vermelho no desenho anterior (7 casos: MarshalText, MarshalJSON, chave, grupo; mais escapes).
- [x] 3.2 `redactingWriter` e `redact.LogLine`; `redactingHandler` restaurado ao conteúdo de `origin/main`; commit `92e34ac`; `-race -count=20` sai com 0.
- [x] 3.3 Benchmark: `BenchmarkRedactingWriterOrdinaryLine` ~4,7 µs e 128 B/op por linha de ~190 bytes; `BenchmarkBareWriterOrdinaryLine` ~2 ns (sem escritor).
- [ ] 3.4 Inventário de valores não textuais repetido por ferramenta fora do repositório (não reexecutado nesta rodada).

## 4. Bridge: sessão em logs

- [x] 4.1 Teste de `query start` e teste de linha longa com asserção sobre a mensagem inteira (commit `f0e8797`).
- [x] 4.2 Nota datada (2026-12-29, medição única, não reexecutável por este checklist): pior caso de 1 MB com script temporário removido, 30 a 68 ms por forma de linha, no Mac de desenvolvimento.
- [ ] 4.3 Limites cosméticos registrados em design.md; não corrigidos.

## 5. Medição de custo

- [x] 5.1 Custo por linha comum: ver 3.3. Delta de produção: ver relatório final.

## 6. Validação

- [ ] 6.1 Build, vet, testes curtos completos, `-race`, `npm`, `make bridge`, golangci-lint, `openspec validate --strict`, `git diff --check`, self-review: ver relatório final.

## 7. Rodada 5: lista vazia do bridge, web do cron, documentação

- [x] 7.1 Vermelho do bridge: `sessionToolAllowlist` devolvia `undefined` para observe com cwd e para denylist sem allowlist (2 casos, `bridge/session-tool-allowlist.test.ts`, `npx tsx --test` saiu com 1).
- [x] 7.2 Verde do bridge: os 5 casos passam; `npm test` com 919 de 919 passam; `npm run typecheck` sai com 0.
- [x] 7.3 Chamadores com contexto de segurança listados em design.md (trilha do bridge). Só observe perde ferramentas; chats comuns mantêm lista não vazia e `mcp` (7.10).
- [x] 7.4 Vermelho web: `TestCronJobWithoutWebFetchDeniesWebToolNames` falhou (`code_search denied 0 times`) antes da correção; verde depois.
- [x] 7.5 Fingerprint golden `26e2e16e…` para requisição sem negação web: teste verde antes e depois da mudança.
- [x] 7.6 Cartão: `TestCronApprovalCardStatesWebAccessForEachCase` vermelho antes e verde depois; linha `Rede:` nos dois casos.
- [ ] 7.7 Contagem de jobs aprovados que serão invalidados no banco do NAS: não feita (sem acesso neste turno).
- [ ] 7.8 Mensagem ao dono quando a aprovação diverge: não existe no código; falha fechada confirmada por leitura, sem teste de mensagem.
- [x] 7.9 Job `once` com ocorrência adiada: `scheduler.go:166-172` retorna antes de `scheduler.go:207-209`; o job permanece ativo (confirmado por leitura, sem teste).
- [x] 7.10 Chat comum não recebe lista vazia: `TestOrdinaryChatGetsToolsAndObserveGetsNone` (buildBridgeRequest real: sem perfil com raiz 16, sem raiz 7, com diretório 23) e `chat-tool-allowlists.test.ts` (mcp mantido por sessionToolAllowlist; observe recebe []). Vermelho: nenhum (guarda de regressão; o comportamento já estava correto no Go).
- [x] 7.11 Cartão, quatro casos: vermelho para três casos antes da redação nova (`TestCronApprovalCardStatesNetworkAccessForEachCase`), verde depois.
