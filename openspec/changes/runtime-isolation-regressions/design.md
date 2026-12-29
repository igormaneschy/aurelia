## Context

Três trilhas, sem dependência entre si. Donos e mecanismos:

- **AUD-06:** `chatScope` (`internal/pipeline/chat_grant.go:35`) é o único chamador de `appendUniqueTools` (`internal/pipeline/pipeline.go`).
- **AUD-09:** `redactAny` (`internal/observability/redacting_handler.go`). Os handlers de texto e JSON de `log/slog` (Go 1.27.5) renderizam valores não textuais de formas diferentes; ver a correção abaixo.
- **Sessão em logs:** `redactedLog` (`bridge/index.ts`) é o sink injetado em `query.ts` (`queryRuntimeDeps.log`) e em `productionSessionManagerDeps().log`.

## Goals / Non-Goals

**Goals:**
- Decidir cada trilha por reprodução determinística, com saída vermelha registrada.
- Corrigir no dono, com a menor mudança.
- Manter os testes como regressão.

**Non-Goals:**
- AUD-07. Refatorar `chatScope`, o pacote de redação ou `query.ts`. Walker geral de valores.

## Decisions

### Trilha AUD-06 (reproduzida)

1. **Gate de reprodução (vermelho registrado).** Com o código original, `go test ./internal/pipeline/ -run ChatScope -count=1` falhou com `chat scope wrote "Read" into profile backing array at 1`, e `go test -race -run ChatScopeConcurrent -count=20` reportou corrida em `appendUniqueTools (pipeline.go:799)`.
2. **Correção no dono.** `appendUniqueTools` passa a devolver slice novo via `slices.Clone(existing)`. Verde: ambos os testes, `-race -count=20` sem erro.
3. **Impacto real (sem exagero):**
   - Perfil do loader: `yaml` produziu capacidade igual ao comprimento para 1, 3, 5, 9 e 17 entradas (sonda temporária, removida). Capacidade livre pode existir em outras origens, como `profiles/mode_overlay.go`, que copia com `append([]string(nil), ...)`; não medido.
   - Ponteiro de perfil: o loader guarda ponteiros de longa duração, então o mesmo array é compartilhado entre requisições quando há capacidade livre.
   - Lista de negações errada: não observada. As gravações escrevem as mesmas negações do modo chat e só o comprimento do perfil é visível a leitores. O efeito demonstrado é corrida de dados.
4. **Jusante verificado.** `security.ResolveProfile` só lê `agentDisallowed` e monta slices novos; `GrantExtensionTools` anexa só ao slice que recebe, não à lista de negações; não há `sort` em `internal/security` nem `internal/bridge` sobre essas listas.
5. **Alternativa rejeitada.** Clonar só em `chatScope`: deixa o helper inseguro para o próximo chamador.

### Trilha AUD-09 (reproduzida; correção do design original)

6. **Correção do design.** O design original propunha `fmt.Sprintf("%+v")`. Isso não basta. Com o código original, 18 asserções falharam nos dois formatos (`go test ./internal/observability/ -run RedactingHandler -count=1`), entre elas:
   - `[]byte` no JSON: a base64 do token apareceu; no texto, o token aparece entre aspas.
   - `TextMarshaler` e `json.Marshaler` no texto e no JSON: os campos não mostram o token, só o método.
   - Ponteiro aninhado no JSON: `json.Marshal` segue o ponteiro; `%+v` imprime um endereço.
   - Token logo após quebra de linha em `[]string`: o JSON escreve `\\n`, e o `\\b` da regex não casa entre `n` e o dígito. A forma `%+v` mantém a quebra crua e casa.
7. **Correção.** `redactAny` examina as formas `%+v`, `json.Marshal`, `MarshalText` (quando implementado) e o texto de `[]byte`/`json.RawMessage`. Se alguma forma carrega token, o valor vira a string redigida dessa forma; senão mantém o tipo. Um `recover` evita pânico de método. `safeText` foi removido: `Error` e `String` já estão em `%+v`.
8. **Limites conhecidos (não cobertos):**
   - `[]byte` dentro de struct ou map: o JSON codifica em base64 e `%+v` imprime números; não é detectado. Sem caminho de produção que passe esse tipo (ver inventário).
   - Tipos que implementam só `encoding.TextAppender`: o texto usa `AppendText`, não coberto.
   - Custo: cada atributo `KindAny` é formatado duas vezes. Aceito para logs.
9. **Inventário de produção.** `grep -rn 'slog.Any(' internal cmd pkg` (sem testes) retorna zero ocorrências. Chamadas chave/valor com valores não textuais existem, mas os tipos passados são erro, inteiro ou texto. Portanto é endurecimento, sem caminho de vazamento confirmado hoje.

### Trilha sessão em logs (aprovada pelo Igor como adição)

10. **Reprodução (vermelho).** `npx tsx --test --test-name-pattern='session paths in bridge log lines' session-lifecycle.test.ts` falhou: o sink imprimiu `/private/agent-home/sessions/abc.jsonl`; o resume imprimiu o caminho completo. Após a correção do sink, o teste do resume falhou de novo com `session not found for abc.jsonl`: a regex engolia `resume=`. Corrigido com `=` como delimitador de prefixo.
11. **Dono.** `redactedLog` aplica `baseNameSessionPaths(redactSDKError(msg))`. Isso cobre `query start` (`query.ts:164`, via sink injetado), `session not found` (`index.ts:2677`) e erros SDK brutos que chegam ao sink. Nenhum import novo; sem ciclo.
12. **Duplicidade aceita.** Os sites existentes que já chamam `baseNameSessionPaths` explicitamente (`index.ts:3346,3436,3451,3605,3676,3698,3731`) continuam; a aplicação é idempotente. Candidato a limpeza futura.
13. **Inventário dos sites verificados** (ver tasks.md, seção 4).

## Risks / Trade-offs

- **Mudança de saída para valores com token**: a representação muda de tipo para string. Mitigação: só valores redigidos mudam; teste de igualdade garante saída idêntica sem token.
- **Teste de concorrência**: sincronização por canal, sem `sleep`; `-count=20` sob `-race`.
- **Basename por regex**: caminhos com espaço sem aspas mantêm o primeiro fragmento (limite já existente, documentado no código).
- **Go `sessionFilePathRE`** (`internal/pipeline/redaction.go:127`): o mesmo engolimento de prefixo `chave=` por leitura do código; não reproduzido por teste e não alterado neste change.

## Validation

- `go test -race -count=20 ./internal/pipeline/ -run ChatScope` e `./internal/observability/ -run Redact`.
- `go build ./...`, `go vet`, `go test -count=1 ./... -short`.
- Bridge: `npm run typecheck`, `npm test` (905 aprovados: 903 da linha de base mais 2 novos), `make bridge` duas vezes com o mesmo hash.
- `golangci-lint`: só o errcheck pré-existente em `internal/bridge/compaction.go:128`.
- `self-review` sobre o diff final (ver tasks.md).
