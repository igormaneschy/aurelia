# Proposal

## Why

Dois achados da auditoria v0.72.1 ([relatório](../../../.specs/project/REVIEW_2026_12_v0.72.1.md)) e um achado de logs observado no serviço ao vivo (v0.73.3). Revisão independente (rodada 2) corrigiu o desenho do AUD-09 e a regex de sessões; ver design.md.

- **AUD-06 (aliasing de slice): reproduzido.** `chatScope` (`internal/pipeline/chat_grant.go`) passa `pp.DisallowedTools` a `appendUniqueTools` (`internal/pipeline/pipeline.go`), que anexa sobre o próprio argumento. Com capacidade livre, a gravação cai no array do perfil. Impacto real: corrida de dados sob requisições concorrentes; a lista de negações lida por outras requisições não muda, porque só o comprimento é visível. Perfis carregados pelo loader não tiveram capacidade livre nos tamanhos medidos (1 a 17).
- **AUD-09 (slog.Any): reproduzido, e a proposta original estava incompleta.** `redactAny` só tratava valores que `safeText` converte em texto (error e fmt.Stringer). Usar `%+v` não basta: o handler de texto escreve `%+v`, TextMarshaler ou bytes entre aspas; o handler JSON escreve `json.Marshal`, que segue ponteiros aninhados e codifica `[]byte` em base64. Com 18 asserções vermelhas no teste de tabela, o vazamento apareceu em ambos os formatos.
- **Sessão em logs do bridge (aprovado pelo Igor como adição):** `query start` (`bridge/query.ts`) e `session not found for resume=` (`bridge/index.ts`) imprimiam o caminho completo do arquivo de sessão. Reproduzido no teste do sink de log e no caminho de resume.

As trilhas AUD-06 e AUD-09 seguem a regra de reprodução primeiro: o teste foi escrito e rodado sobre o código inalterado antes de qualquer mudança de produção.

## What Changes

- **Trilha AUD-06:** `appendUniqueTools` copia `existing` (`slices.Clone`) antes de anexar. Testes: aliasing com capacidade livre e concorrência com dois escopos sincronizados por canal, sob `-race`.
- **Trilha AUD-09:** `redactAny` formata o valor em cada forma que um handler pode escrever (%+v, json.Marshal, MarshalText, bytes) e redige a primeira forma que carrega um token. Valores sem token mantêm tipo e saída. Testes de tabela nos dois formatos e teste de igualdade byte a byte.
- **Trilha sessão em logs:** `redactedLog` (dono do sink injetado em `query.ts` e no gerenciador de sessão) passa a aplicar `baseNameSessionPaths`. A regex de caminhos sem aspas passa a encerrar o prefixo em `=`, para que `resume=` não seja engolido. `query.ts` não muda: a linha é corrigida pelo sink injetado.
- **Fora de escopo:** AUD-07 (lock em `approval_review.go`); mudança de protocolo; deploy; versão; CHANGELOG.

## Capabilities

### New Capabilities

- `pipeline-chat-scope-isolation`: o escopo de um pedido de chat não grava na lista de ferramentas do perfil compartilhado.
- `observability-log-redaction`: segredos em valores não textuais de `slog.Any` não aparecem em nenhum dos formatos do handler.
- `bridge-session-log-paths`: linhas de log do bridge mostram só o nome do arquivo de sessão.

### Modified Capabilities

Nenhuma.

## Impact

- `internal/pipeline/pipeline.go` (`appendUniqueTools`, único chamador: `chat_grant.go:35`) e `internal/pipeline/chat_scope_alias_test.go` (novo).
- `internal/observability/redacting_handler.go` e `redacting_handler_test.go` (existente).
- `bridge/index.ts` (`redactedLog`, regex de `baseNameSessionPaths`) e `bridge/session-lifecycle.test.ts` (existente). O bundle embutido foi regenerado com `make bridge` (`bridge/bundle.js`, `internal/bridge/bundle.js`, `internal/bridge/bundle.ts`).
- Sem mudança de protocolo, CI, NAS ou memória. Deploy e arquivamento permanecem pendentes.
