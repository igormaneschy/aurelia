## Why

Um job recorrente cuja aprovação deixa de casar é adiado a cada tick, em silêncio. O dono só percebe pela ausência de execução. Esta change cobre o item S.1 de `cron-mcp-tool-grants`.

## What Changes

- Uma notificação no Telegram por invalidação, em pt-BR, com o id do job e o próximo passo.
- Estado em tabela aditiva `cron_approval_notices`; nenhuma escrita em aprovações, revisões ou fingerprints.
- Entrega por poller próprio, com retentativas sem limite (backoff até 1 h); após 3 falhas em grupo, a conversa privada do dono.

## Non-goals

- Notificar job que nunca foi aprovado ou cuja aprovação o próprio dono revogou.
- Notificar falha transitória de cwd.
- Repor execuções perdidas ou mudar a semântica de execução: nada roda sem aprovação válida.
- `once` vencido (S.2) e data de término (S.3) continuam abertos.

## Impact

- Go: `internal/cron` (`approval_notice*.go`, `approval_store.go`, `store_triggers.go`, `store_schema.go`, `cwd_dispatch.go`, `activation_dispatch.go`), `internal/telegram` (`cron_notice_dispatch.go`), `cmd/aurelia` (ligação).
- Tamanho: cerca de +300 linhas de produção, aceito pelo dono como uma só change.
