## Context

Duas trilhas, sem dependência entre si. Mecanismos e donos:

- **AUD-06:** `chatScope` (`internal/pipeline/chat_grant.go:35`) é o único chamador de `appendUniqueTools` (`internal/pipeline/pipeline.go:790-803`). Esse helper faz `append` sobre `existing`; quando `existing` vem de `pp.DisallowedTools` com capacidade livre, a gravação altera o array do perfil. O mesmo array é lido por outras requisições, o que cria corrida sob concorrência.
- **AUD-09:** `redactAny` (`internal/observability/redacting_handler.go`) usa `safeText`, que cobre apenas `error` e `fmt.Stringer`. Para outros tipos dinâmicos, o valor é devolvido sem passar por `internal/redact.BotTokens`.

## Goals / Non-Goals

**Goals:**
- Decidir cada trilha por reprodução determinística.
- Corrigir no dono, com a menor mudança, apenas o que for reproduzido.
- Manter os testes como regressão em qualquer resultado.

**Non-Goals:**
- Não tratar AUD-07.
- Não refatorar `chatScope` nem o pacote de redação além do ponto de correção.
- Não mudar formato de log para valores sem segredo.

## Decisions

### Trilha AUD-06 (`internal/pipeline`)

1. **Gate de reprodução.** Escrever primeiro o teste de aliasing: perfil com `DisallowedTools := make([]string, 1, 8)`; após `chatScope` sem diretório de trabalho, as posições além do comprimento continuam zero e o slice do perfil é igual ao original. Escrever o teste de concorrência com duas montagens paralelas sobre o mesmo perfil, sincronizadas por canal para não depender de tempo, e rodar sob `-race`.
2. **Dono da correção.** Se reproduzir, mudar `appendUniqueTools` para devolver um slice novo (copiar `existing` antes de anexar). Antes disso, confirmar com `grep` que não há outro chamador (hoje há um, em `chat_grant.go:35`).
3. **Alternativa rejeitada.** Clonar só em `chatScope`: deixa o helper inseguro para o próximo chamador.

### Trilha AUD-09 (`internal/observability`)

4. **Gate de reprodução.** Escrever primeiro o teste de vazamento com token sintético em `[]string`, `map[string]string`, struct com campo `string`, `[]byte` e erro que embrulha valor com token, cada um em `slog.Any`. Verificar a saída do handler.
5. **Dono da correção.** Se reproduzir, `redactAny` passa a formatar valores que não são texto (`fmt.Sprintf("%+v")` com `recover`, mesmo padrão de `safeText`), redige com `redact.BotTokens`, e devolve string somente quando houver redação. Valores sem token mantêm o tipo original.
6. **Alternativa rejeitada.** Lista de tipos conhecidos: incompleta por construção.

### Independência

7. As trilhas não compartilham arquivo de produção e podem ser aplicadas separadamente.

## Risks / Trade-offs

- **Mudança de saída para valores com token**: a representação muda de `slog` tipado para string. Mitigação: só valores redigidos mudam; teste de valor sem token garante saída idêntica.
- **Teste de concorrência instável**: mitigado por sincronização por canal, não por `sleep`, e por `-count=20` como no precedente de `localrun`.
- **Reprodução negativa**: se nenhum teste falhar, o change entrega apenas testes de caracterização e o registro do achado como não reproduzido.

## Validation

- `go test -race -count=20 ./internal/pipeline/ -run 'ChatScope'` (nome final definido no teste novo).
- `go test -race -count=20 ./internal/observability/ -run 'Redact'`.
- `go vet ./internal/pipeline/... ./internal/observability/...` e `go build ./...`.
- `go test ./... -short`.
- `self-review` sobre o diff final, com métricas antes/depois.