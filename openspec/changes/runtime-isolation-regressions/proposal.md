# Proposal

## Why

Dois achados da auditoria v0.72.1 ([relatório](../../../.specs/project/REVIEW_2026_12_v0.72.1.md)) têm mecanismo plausível, mas nenhum foi reproduzido:

- **AUD-06 (aliasing de slice).** `chatScope` (`internal/pipeline/chat_grant.go:35`) passa `scope.DisallowedTools`, que vem por referência de `pp.DisallowedTools`, para `appendUniqueTools` (`internal/pipeline/pipeline.go:790-803`). Esse helper faz `append` sobre o próprio argumento. Se o slice do perfil tiver capacidade livre, a gravação cai no array compartilhado com o perfil. A auditoria cita `pipeline.go:790`; a leitura desta lane confirmou o mecanismo no chamador, não em `pipeline.go:785-793`.
- **AUD-09 (`slog.Any` em `redacting_handler.go`).** `redactAny` (`internal/observability/redacting_handler.go`) só trata valores que `safeText` converte em texto (`error` e `fmt.Stringer`). Outros tipos dinâmicos em `slog.Any` passam sem redação. Nenhum vazamento foi constatado.

As duas trilhas são independentes. Nenhuma muda código de produção antes de um teste determinístico reproduzir o problema.

## What Changes

- **Trilha AUD-06:** teste determinístico de aliasing (capacidade livre no slice do perfil) e teste de concorrência sob `-race`. Se reproduzir, a correção fica no dono `appendUniqueTools`, que passa a devolver slice novo. Se não reproduzir, o teste é mantido como caracterização e a produção não muda.
- **Trilha AUD-09:** teste de vazamento com token sintético dentro de tipos dinâmicos de `slog.Any`. Se reproduzir, `redactAny` é ampliado no próprio dono. Se não reproduzir, o teste é mantido como caracterização e a produção não muda.
- **Fora de escopo:** AUD-07 (lock em `approval_review.go`) não entra neste change.
- Nenhum teste loga dado real: os segredos são sintéticos e no formato que `internal/redact` reconhece.

## Capabilities

### New Capabilities

- `pipeline-chat-scope-isolation`: o escopo de um pedido de chat não grava na lista de ferramentas do perfil compartilhado.
- `observability-log-redaction`: segredos passados por `slog.Any` não aparecem na saída do handler de redação.

### Modified Capabilities

Nenhuma.

## Impact

- `internal/pipeline/` (`chat_grant.go`, `pipeline.go`) e um teste de escopo de chat novo ou existente no mesmo pacote.
- `internal/observability/redacting_handler.go` e `redacting_handler_test.go` (existente).
- Sem mudança de protocolo, bridge, CI, NAS ou memória.