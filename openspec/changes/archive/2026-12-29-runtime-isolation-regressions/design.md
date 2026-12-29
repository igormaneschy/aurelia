## Context

Três trilhas independentes, mais uma correção de desenho em AUD-09:

- **AUD-06** (`internal/pipeline`): `chatScope` passa `pp.DisallowedTools` a `appendUniqueTools`.
- **AUD-09** (`internal/observability`): redação de tokens em valores `slog.Any` e em chaves, nomes de grupo e textos de erro. O desenho anterior, que refazia a formatação de cada valor, foi rejeitado nesta rodada.
- **Cron** (`internal/cron`): `removeToolNames` e `appendToolNames` escrevem em listas do agente.
- **Sessão em logs do bridge** (adição aprovada): `redactedLog` em `bridge/index.ts`.

## Goals / Non-Goals

**Goals:** reproduzir cada trilha com teste determinístico antes de mudar a produção; corrigir no dono; manter os testes como regressão.

**Non-Goals:** AUD-07; refatorar `chatScope`, `query.ts` ou o pacote de redação além do ponto de correção; decodificar base64 de `[]byte` em JSON.

## Decisions

### Trilha AUD-06 (reproduzida, corrigida)

1. **Vermelho registrado:** `chat scope wrote "Read" into profile backing array at 1`; corrida em `appendUniqueTools (pipeline.go:799)` sob `-race`.
2. **Correção:** `appendUniqueTools` devolve `slices.Clone(existing)` mais os acréscimos. Verde, `-race -count=20`.
3. **Impacto:** corrida de dados. Lista de negações errada não observada: as gravações são as mesmas negações do modo chat e leitores veem só o comprimento. O loader produziu capacidade igual ao comprimento para 1 a 16, 18 e 20 entradas; `profiles/mode_overlay.go:52-56` (`append(nil, …)`) produz capacidade livre para 17 e 19 entradas (medido com sonda temporária, removida).

### Trilha cron (reproduzida, corrigida nesta rodada)

4. **Vermelho registrado** (`go test ./internal/cron/ -run 'CronGrant|RemoveToolNames|ToolNameHelpers'`):
   - `grant wrote "mcpScript" into the agent deny-list backing array at 1`: capacidade livre no deny-list do agente.
   - `first job lost its mcp denial: [Bash mcpScript memory_delete_page]`: dois jobs sequenciais no mesmo agente; o segundo sobrescreve a negação do primeiro.
   - `agent allow-list changed to [Read Write Write]`: `removeToolNames` escreve em `tools[:0]` mesmo sem capacidade livre.
   - `input changed to [Read Write Write]`: o próprio parâmetro é modificado.
5. **Origem das listas:** `runtime.go:361-362` passa `agent.AllowedTools` e `agent.DisallowedTools` por referência. `runtime.go:517` substitui `opts.AllowedTools` pela lista nova de `BuildSecurityContext` antes de `applyCronCapabilityGrant` (`:526`), então a lista de permissões compartilhada não chega à concessão. Carregamento por `yaml.v3` (`internal/agents/registry.go:187`) deu capacidade igual ao comprimento para 1 a 20 entradas (sonda temporária, removida). Logo a escrita além do comprimento em `DisallowedTools` exige capacidade livre que a origem não produz.
6. **Correção no dono:** `removeToolNames` devolve slice novo (`make(…, 0, len)`); `appendToolNames` anexa uma cópia (`slices.Clip`) e devolve a mesma lista quando nada é acrescentado. Nil continua nil; lista vazia continua não nil. Verde, `-race -count=20`.
7. **Impacto real (com file:line): nenhuma corrupção de produção observada.** Esta rodada trata a trilha como endurecimento.
   - A única lista compartilhada que a concessão escreve é `DisallowedTools` do agente (acréscimo de `mcpScript` e `mcp` em `approval_tools.go`), e isso exige capacidade livre que o YAML não produz para 1 a 20 entradas.
   - Negação perdida: não alcançável com as listas atuais do agente (cap == len). O teste `TestCronGrantsDoNotOverwriteEachOthersDenials` cobre o caso com capacidade livre.
   - Hash de aprovação: `approval_review.go:88` calcula o fingerprint sobre a requisição. Para listas limpas o hash não muda; a equivalência entre pedidos do mesmo job está em `TestCronJobRequestsShareApprovalFingerprint`.
   - Lista vazia: `runtime.go` recusa o despacho quando a concessão esvazia a lista (`TestPrepareJobRequestRejectsEmptyGrantedToolList`). Antes dessa guarda, a aprovação já falhava fechada (`approvalRequestFingerprint` recusa lista vazia), e o único envio ao bridge de cron está em `runJob`, depois de `verifyApproval` (`runtime.go:286`).
8. **Busca de escritas in-place em listas de perfil, agente ou config** (`internal/`, `cmd/`, sem testes):
   - `cron/approval_tools.go:101` (`tools[:0]`): corrigido.
   - `cron/approval_tools.go:122` (`append` sobre a entrada): corrigido.
   - `security/extension_tools.go:98` (`GrantExtensionTools`): seguro. O único chamador passa o resultado de `ResolveProfile`, que é fresco: `ProfileTools` devolve literais (`security/profiles.go:58-70`) e os filtros criam slices novos.
   - `pipeline/bridge_failure.go:87`, `telegram/bridge_failure.go:66`, `localrun/manager.go:380`: estado próprio, não lista de perfil. Seguro.
   - Sorts: `cron/mcp_servers.go:52`, `cron/mcp_config.go:55`, `agents/registry.go:87,101`, `cmd/aurelia/app.go:1051` ordenam listas construídas na própria função. `profiles/resolver.go:261`: `} else {
			seen[key] = true
			result = append(result, up)
		}
	}

	sort.Slice(` (trecho lido nesta rodada; verdito: ordena `result` construído na função).
   - `internal/tui/*` e `telegram/progress.go:107` não são listas de perfil ou config.

### Trilha AUD-09 (reproduzida; desenho corrigido)

9. **Vermelho do desenho anterior:** o teste de linha escrita, com o handler de origem e um sink de escrita nos dois formatos, falhou em sete casos antes da correção, com o segredo de 35 caracteres: `failing MarshalText`, `failing MarshalJSON`, chave de atributo, nome de grupo (texto e JSON). Vermelho adicional com escapes literais na fonte, que a versão de valor não cobria.
10. **Rejeitado:** refazer a formatação de cada valor. Problemas: aumentou o arquivo de 114 para 191 linhas; avalia cada valor duas vezes; não cobria chaves, nomes de grupo, texto de `MarshalText`/`MarshalJSON` que falha, nem escapes na linha; e escondia o texto `!PANIC` do próprio slog atrás de `<nil>`. A premissa "o logger entraria em pânico" estava errada: `log/slog` recupera em `handler.go:584-590` e escreve o próprio marcador.
11. **Correção adotada:** redigir a linha final. `redactingWriter` (`internal/observability/redacting_writer.go`) envolve o `io.Writer` em `initLogger`. `slog` faz uma escrita por registro, sob o mutex do handler (`log/slog/handler.go:319-321`); o escritor chama `redact.LogLine` na linha e devolve `len(p)` em caso de sucesso. Erros de escrita são propagados. `redactingHandler` e `redactAny` voltam ao conteúdo de `origin/main`.
12. **Escapes na linha:** `redact.LogLine` (`internal/redact/redact.go`) mascara cada escape (`\\uXXXX`, `\\xXX`, barra e um caractere) com espaços do mesmo tamanho em uma cópia usada só para achar tokens. Os deslocamentos continuam válidos, o texto do escape não muda, e o `\\b` passa a casar. Como os dígitos do escape viram espaço, `\\u0007` seguido de token não se funde com os dígitos. `BotTokens` não mudou para os outros chamadores.
13. **JSON:** a redação troca apenas trechos de token, que não têm aspas nem barras invertidas; a linha continua JSON válido (testado com `json.Unmarshal` em cada linha).
14. **Limites documentados:**
    - `[]byte` em JSON é base64 e não é decodificado. Nenhum site de produção do inventário passa esse tipo. A garantia é só que o token não aparece em texto puro na linha.
    - Token colado a caractere de palavra no texto decodificado não é token para `BotTokens` (mesma regra de antes). Escape literal digitado no código-fonte (`x\\x1b<token>`) segue essa regra.
    - Custo: ver tasks.md, seção 5 (medição).
15. **Inventário de valores não textuais** (ferramenta temporária com `go/ast` e `go/types`, fora do repositório, de 2026-12-29): 146 chamadas de log; 134 candidatos em `internal`, 2 em `cmd`. Não textuais e não erro: 12 valores de `recover()` (`ipc/server.go:141,214,267`, `bridge/bridge.go:194,290,309,364,500`, `bridge/cancel_coalescer.go:72`, `bridge/compaction.go:109`, `pipeline/query_execute.go:218,247`); `conn.RemoteAddr()` (`ipc/server.go:155`); `unknown` ([]string, `agents/registry.go:203,206`); `level` (`observability/logger.go:48`); `ev.Phase` (`pipeline/long_session_telemetry.go:582`) e `req.Options.Model` (`pipeline/pipeline.go:634`), tipos não resolvidos pelo importador. Erros à parte: 14 sites de tipo `error`.
    - **Conclusão:** nenhum valor não textual carrega token nesse inventário de 2026-12-29. Não é prova de ausência para código futuro.

### Trilha sessão em logs (adição aprovada)

16. `redactedLog` aplica `baseNameSessionPaths(redactSDKError(msg))`. Regex final: `(?<![^\\s"'\`])((?:[\\w-]+=)?)[^\\s"'\`]*\\/([^\\s"'\`/]+\\.jsonl)` → `$1$2`.
17. **Pior caso medido** (1 MB, sink completo, incluindo redação e truncamento a 2048 caracteres): 30 a 68 ms conforme a forma da linha (`word a=b/c` 60 ms; `/a` repetido 61 ms; `a.jsonl:file=/b/y.jsonl` 31 ms; `x=y/z=` 68 ms; caminhos entre aspas 46 ms). Medido com script temporário, removido.
18. **Limites cosméticos (registrados, não corrigidos):**
    - `(/d/x.jsonl)` perde o parêntese de abertura: a parte antes do caminho entra no grupo de prefixo e é descartada. Resultado: `x.jsonl)`.
    - `a.jsonl:file=/b/y.jsonl` mantém só o último nome: `y.jsonl`. O prefixo `a.jsonl:file=` é descartado.
19. **Teste de `query start`:** `createQueryRequest` exportado; stub com as cinco dependências que ele chama; `log` é o sink real. Vermelho sem o basename; verde com ele.

### Go `sessionFilePathRE` (follow-up, não alterado)

`internal/pipeline/redaction.go:127`: a correspondência inteira, incluindo a chave colada e o diretório, é trocada pelo nome. Consequência: a chave é descartada; o diretório também, salvo quando há espaço no diretório (fragmento após o espaço, limite já documentado no código). Não reproduzido por teste de execução.

### Trilha ferramentas do bridge (lista vazia com contexto de segurança)

- **Vermelho:** `sessionToolAllowlist` (bridge/session-tool-allowlist.test.ts) falhou para observe com cwd: a lista ficou `undefined`, que o SDK trata como defaults (built-ins, Bash e Write).
- **Correção no ponto de decisão:** com `security.enabled` e sem ferramenta concedida, o bridge envia `tools: []`. Sem lista, `utility tools` (mcp incluído) não são acrescentadas.
- **Verificação no SDK instalado:** `dist/core/sdk.js` (`allowedToolNames = options.tools ?? …`) passa `[]` adiante; `dist/core/agent-session.js` (`_isAllowedTool`) bloqueia tudo quando a lista está vazia, inclusive ferramentas MCP.
- **Chamadores com contexto de segurança:** em `internal/`, `Options.Security` é definido por `buildBridgeRequest` (`pipeline.go:701`, usado pelo turno de chat em `processRunWithCancel`, `compaction_lifecycle.go:73`) e pelo cron (`cron/runtime.go:516`). Telegram (`commands_cron.go:302`, `bootstrap_profile.go:135`), `steer`, `follow-up`, `abort`, `get-state` e `compact-session` não definem contexto e mantêm o comportamento atual.
- **TUI:** a sessão TUI usa o mesmo `processRunWithCancel` (`pipeline.go:320`, `:423`) e, portanto, o mesmo `buildBridgeRequest`. Só muda o rótulo `EntryPoint` (`prompt_builder.go:291`, `chat_grant.go:70`).
- **Quem muda:** só os turnos cuja lista resolve para vazio, ou seja o perfil observe, com ou sem diretório. Chats comuns mantêm lista não vazia e `mcp` (medido com `buildBridgeRequest`: sem perfil com raiz do bot 16 ferramentas; sem perfil e raiz vazia 7; sem perfil com diretório 23; nenhum deles com `mcp` na lista Go, porque o bridge o acrescenta). Antes, observe com a denylist de chat (raiz do bot definida) virava "built-ins menos os negados" e perdia com isso `web_search`, `web_search_premium`, `mcp`, `code_search`, `fetch_content` e `get_search_content` (medido com `translateAllowedTools`). Agora não recebe nenhuma ferramenta, como o prompt de observe já afirma. Ferramentas de memória ai-memory já não existiam nesse perfil.
- **`waitForRegisteredTools` com lista vazia** devolve as ferramentas já registradas sem esperar (`query-session.ts`, `expectedExtensionTools` vazio): não há espera nem travamento.
- **Prompt:** `prompt_builder.go:479` já omite a seção de segurança para observe ("no tools"), coerente com a lista vazia.

### Trilha web (cron)

- **Origem:** o bridge adiciona `code_search`, `fetch_content` e `get_search_content` a qualquer allowlist que não as negue. Um job sem `WebFetch` acabava com acesso à rede sem que a revisão dissesse isso.
- **Correção:** `applyCronCapabilityGrant` nega `WebToolNames` quando `WebFetch` não está concedido (sem duplicatas, via `appendToolNames`). Jobs com `WebFetch` não mudam.
- **Fonte única:** `cron.WebToolNames` alimenta a concessão e a linha `Rede:` do cartão. `TestWebToolNamesMatchBridgeUtilityTools` lê `EXTENSION_UTILITY_TOOLS` de `bridge/index.ts` e falha se uma ferramenta utilitária nova não for web (exceto `mcp`).
- **Cartão:** a frase fixa sobre ferramentas web sai; a linha `Rede:` lista só o que não está negado.
- **Aprovações invalidadas:** todo job aprovado cuja lista final não contém `WebFetch` ganha três negações novas, muda de hash e não é despachado até nova revisão. Inclui read_only, edit_project e observe com a guarda de lista nula. Jobs execute_safe/privileged com `WebFetch` não mudam.
- **Falha fechada, mas sem mensagem:** a divergência de aprovação vira `ErrApprovalRequired` e é tratada como ocorrência adiada (`cwd_dispatch.go:57`, `scheduler.go:166-172`): nada é executado e nada é enviado ao dono. Ver pontos em aberto.
- **Job `once`:** o `scheduler.go:207-209` que desativa um job `once` só roda para execuções que chegaram ao fim. Ocorrências adiadas retornam antes, então o job continua ativo e é reavaliado a cada ciclo; sem nova revisão ele não roda. Um `once` cujo horário já passou não pode ser aprovado (ver o cartão).

## Risks / Trade-offs

- Lista do agente, após a correção, é um slice novo por job: custo de cópia por requisição de cron, desprezível (listas de dezenas de nomes).
- Escritor de linha: custo por linha de log (medido em tasks.md).
- Hash de aprovação: pedidos com as mesmas listas mantêm o hash (golden `26e2e16e…` em `TestCronWebRuleKeepsFingerprintForUnchangedRequests`). Jobs sem `WebFetch` ganham as negações web, mudam de hash e as aprovações anteriores deixam de valer (ver trilha web).

## Validation

- `go test -race -count=20` para `./internal/observability/ ./internal/redact/`, `./internal/cron/ -run 'CronGrant|RemoveToolNames|ToolNameHelpers'` e `./internal/pipeline/ -run ChatScope`.
- `go build ./...`, `go vet`, `go test -count=1 ./... -short`.
- Bridge: `npm run typecheck`; `npm test`; `make bridge` duas vezes, sem diferença depois do commit.
- `golangci-lint`: só o errcheck pré-existente em `internal/bridge/compaction.go:128`.
- `self-review` sobre o diff contra `origin/main`.
