## Context

Três trilhas, sem dependência entre si:

- **AUD-06:** `chatScope` (`internal/pipeline/chat_grant.go:35`) é o único chamador de `appendUniqueTools` (`internal/pipeline/pipeline.go`).
- **AUD-09:** `redactAny` (`internal/observability/redacting_handler.go`). O formato escrito depende do handler embrulhado: `slog.TextHandler` ou `slog.JSONHandler` (Go 1.27.5, `log/slog`).
- **Sessão em logs:** `redactedLog` (`bridge/index.ts`), sink injetado em `query.ts` e no gerenciador de sessão.

## Goals / Non-Goals

**Goals:** decidir cada trilha por reprodução; corrigir no dono com a menor mudança; manter testes de regressão.

**Non-Goals:** AUD-07; refatorar `chatScope`, o pacote de redação ou `query.ts`; um walker geral de valores.

## Decisions

### Trilha AUD-06 (reproduzida)

1. **Vermelho registrado** no código original: `chat scope wrote "Read" into profile backing array at 1`; corrida reportada em `appendUniqueTools (pipeline.go:799)` sob `-race`.
2. **Correção:** `appendUniqueTools` devolve `slices.Clone(existing)` mais os acréscimos. Verde nos dois testes, `-race -count=20`.
3. **Impacto:** corrida de dados sob requisições concorrentes; lista de negações errada não observada (leitores veem só o comprimento; as gravações são as mesmas negações). Loader: capacidade igual ao comprimento para 1, 3, 5, 9 e 17 entradas (sonda temporária, removida). `mode_overlay.go` copia com `append(nil, ...)`, origem possível de capacidade livre (não medida).
4. **Jusante:** `ResolveProfile` só lê a lista; `GrantExtensionTools` anexa só ao slice de resultado; sem `sort` sobre essas listas.

### Trilha AUD-09 (reproduzida)

5. **Vermelho original:** 18 asserções falharam nos dois formatos. O design anterior propunha `%+v`; isso não basta (base64 de `[]byte` em JSON, ponteiro aninhado em JSON, `MarshalText`/`MarshalJSON` fora do `%+v`, token após quebra de linha escapada em JSON).
6. **Versão intermediária rejeitada (commit `2c93880`):** aplicava `json.Marshal` a todo valor `KindAny`, inclusive erros, também em modo texto. Riscos: `json.Marshal` percorre campos exportados e segue ponteiros; ler estado compartilhado pode gerar leitura concorrente de mapa, que é erro fatal do runtime e não pode ser capturado por `recover`; custo extra em cada erro. Vermelho registrado: `plain error was marshalled 1 times` (texto) e `text mode marshalled the value 1 times`.
7. **Princípio:** o wrapper inspeciona só o que o handler embrulhado escreve, na ordem dele. Mirror de `log/slog` (Go 1.27.5):
   - `json_handler.go:128-135`: erro que não é `json.Marshaler` é escrito como `Error()`; qualquer outro valor por `appendJSONMarshal` (`json.Marshal`).
   - `text_handler.go:103-126`: `encoding.TextAppender`, depois `encoding.TextMarshaler`, depois byte slice (`byteSlice`, `text_handler.go:136-142`, inclui tipos nomeados), depois `%+v`.
8. **Formato derivado do handler embrulhado:** `writesJSON()` testa `h.inner.(*slog.JSONHandler)`. Não há campo extra para propagar em `WithAttrs`/`WithGroup`, e o formato não pode divergir do handler. Handler desconhecido é tratado como texto; `InitLogger` só cria os dois.
9. **Formas:**
   - JSON: `json.Marshal` sem `\\n`, `\\r`, `\\t` escapados (para o `\\b`); bytes brutos de byte slice (base64 no JSON).
   - Texto: formas de `TextAppender`/`TextMarshaler`/bytes/`%+v`; `json.Marshal` nunca é chamado.
10. **Pânico:** `valueForms` tem `recover`. Um método que o próprio handler chamaria e que entra em pânico faz o valor virar `<nil>` (o handler entraria em pânico no mesmo ponto). Erro tipado nil e `Stringer` nil não geram pânico.
11. **Limites conhecidos:**
    - `[]byte` aninhado em struct ou map, em JSON, é base64 e não é detectado (`%+v` imprime números). Sem caminho de produção com esse tipo (inventário abaixo).
    - Custo: uma formatação por atributo `KindAny` no caminho de texto; no JSON, uma serialização. Aceito para logs.

### Inventário de valores não textuais em produção

Método: `go/ast` + `go/types` (ferramenta temporária fora do repositório) sobre chamadas de `slog.Info/Warn/Error/Debug/Log*/*Context/With` e `slog.Any`, em `internal` e `cmd` (sem testes). 146 chamadas; 134 valores candidatos em `internal`, 2 em `cmd`. Valores escalares (string, int, bool, int64) e erros ficam fora desta lista.

**Erros (contados à parte):** 14 sites com tipo `error` (ex.: `setup.go:151,352`; `activation_dispatch.go:226,254`; `delivery.go:38`; `ipc/server.go` 9 sites). Tratados por `Error()` em ambos os formatos.

**Não textuais, não erro (KindAny):**
- `recover()` (`interface{}`), 12 sites: `ipc/server.go:141,214,267`; `bridge/bridge.go:194,290,309,364,500`; `bridge/cancel_coalescer.go:72`; `bridge/compaction.go:109`; `pipeline/query_execute.go:218,247`. Valores de pânico em produção são erros de runtime (erros, tratados à parte) ou strings de `panic("literal")`; a única chamada `panic(` fora de testes com outro argumento é a única do pacote, sem valor com token.
- `conn.RemoteAddr()` (`net.Addr`), `ipc/server.go:155`: endereço de socket local.
- `unknown` (`[]string` de nomes de ferramenta), `internal/agents/registry.go:203,206`: nomes de configuração.
- `level` (`slog.Level`, inteiro nomeado), `internal/observability/logger.go:48`.
- `ev.Phase` (`pipeline/long_session_telemetry.go:582`) e `req.Options.Model` (`pipeline/pipeline.go:634`): tipo não resolvido pelo importador de origem; pelo contexto são nomes de fase e de modelo.

**Conclusão:** nenhum valor não textual pode carregar token hoje. Não há parada. Os valores de pânico, se fossem strings com token, seriam redigidos pelo wrapper de qualquer forma.

### Trilha sessão em logs (adição aprovada)

12. **Vermelho original:** sink imprimia `/private/agent-home/sessions/abc.jsonl`; resume imprimia o caminho completo.
13. **Dono:** `redactedLog` aplica `baseNameSessionPaths(redactSDKError(msg))`. Cobre `query start` (`query.ts:164`, via sink injetado), `session not found` (`index.ts:2677`) e erros SDK brutos. `query.ts` só exporta `createQueryRequest` para o teste.
14. **Regex:** a primeira versão excluía `=` do diretório e quebrava `/home/a=b/s/x.jsonl`; a versão atual captura a chave opcional: `(?<![^\\s"'\`])((?:[\\w-]+=)?)[^\\s"'\`]*\\/([^\\s"'\`/]+\\.jsonl)` → `$1$2`. Vermelho na versão anterior: `/home/a=b/s/x.jsonl` e `resume=/home/a=b/s/x.jsonl` falharam; a regex atual passa em todos os casos.
15. **Linearidade:** o lookbehind só deixa iniciar casamento no começo de cada token; cada token é varrido uma vez. Testes com linha longa sem caminho e token longo de separadores.
16. **Teste de `query start`:** `createQueryRequest` exportado; stub com as cinco dependências que ele chama (`log` real, `chatKey`, `emit`, `createRequestLifecycle`, `createToolDurationTracker`). Vermelho com a chamada de basename removida; verde restaurado.

### Go `sessionFilePathRE` (follow-up, não alterado)

Leitura de `internal/pipeline/redaction.go:127`: `[^\\s"'\\x60]*/([^\\s"'\\x60/]+\\.jsonl)` substitui a correspondência inteira pelo nome. Consequência: a chave colada (`resume=`) é descartada e o diretório também, exceto quando o diretório tem espaço (fragmento após o espaço, limite já documentado no código). Não vaza diretório sem espaço. Não reproduzido por teste de execução.

## Risks / Trade-offs

- Mudança de saída para valores com token: tipo vira string. Só valores redigidos mudam.
- Teste de concorrência: canal, sem `sleep`; `-count=20` sob `-race`.
- Basename por regex: caminho com espaço sem aspas mantém o primeiro fragmento (limite documentado).

## Validation

- `go test -race -count=20 ./internal/pipeline/ -run ChatScope` e `./internal/observability/`.
- `go build ./...`, `go vet`, `go test -count=1 ./... -short`.
- Bridge: `npm run typecheck`; `npm test` (914 aprovados: 905 da etapa anterior mais 9); `make bridge` duas vezes, sem diferença depois do commit.
- `golangci-lint`: só o errcheck pré-existente em `internal/bridge/compaction.go:128`.
- `self-review` sobre o diff contra `origin/main`.
