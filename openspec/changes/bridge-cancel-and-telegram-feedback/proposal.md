# Proposal

## Why

Três achados dos testes Telegram no NAS (dados sanitizados de 17/12/2026): durante streaming, `/new` disparou `abort`; +2 ms um `cancel` do watcher Go foi recusado no único slot de controle (não nos 32 slots normais); +18 ms o PI encerrou com `stopReason=aborted` sem terminal do provedor; reset e nova query funcionaram. O dono do slot não foi observado e a colisão watcher/proxy é hipótese forte não provada; houve 6 e 4 ocorrências das assinaturas antes do deploy, sem comparação de taxas, e stats sem erro observado. Às 14:56, 5/5 `/usage` responderam com 5 `REACTION_INVALID`. Sem validar o Telegram, não se afirma a causa exata. A base `feature/bridge-session-lifecycle` (`2ded4dc`) tem AUR-103 18/18 implementado, mas watcher e proxy ainda podem emitir cancelamentos concorrentes para o mesmo alvo, o caminho de aborto do PI pode confundir aborto intencional com falha, e a confirmação por reação ✅ pode gerar erro 400 repetido.

## What Changes

- Coalescer cancelamentos concorrentes no bridge Go por `(instância/geração do child, request ID alvo)`, com single-flight que só confirma sucesso após ack real, respeita o deadline de cada chamador, não aumenta slots/timeouts e não agrupa `abort` nem IDs distintos; invalidar voos em teardown/reuso e preservar o contrato assíncrono de `get-session-stats` (AUR-103).
- Distinguir no bridge PI aborto intencional correlacionado do pedido/sessão de falha real: não classificar `stopReason=aborted` correlacionado como erro por zero tokens/no work, sem mascarar erros reais; garantir um terminal e um cleanup em ambas as ordens abort/cancel e recuperação para nova query.
- Tornar o feedback de confirmação por reação opcional e não bloqueante: resolver o `REACTION_INVALID` 400 observado no caminho real de `/usage`/`confirmMessage` (emoji de reação suportado e degradação limitada por chat/emoji, sem retry nem log repetido), preservando falhas reais e redação de token/URL.
- Atualizar `.specs/project/ROADMAP.md` para corrigir referências contraditórias de AUR-103 (18/18 na feature `2ded4dc`, deploy/testes funcionais, cancel de stats não diretamente provado live, sem promoção/archive) e registrar este follow-up sem reordenar as linhas 6–9 nem atribuir prioridade aprovada.

## Capabilities

### New Capabilities

### Modified Capabilities

- `pi-sdk-bridge`: coalescência de cancelamentos concorrentes por alvo/instância/geração, sem falso sucesso e com deadlines individuais; correlação de aborto intencional vs falha real no PI com terminal/cleanup únicos e recuperação; preservação do contrato AUR-103 e dos limites existentes.
- `telegram-delivery`: feedback de reação de confirmação opcional e não bloqueante; tratamento não retryable de `REACTION_INVALID` 400 no caminho real, sem supressão global, preservando falhas reais e redação.

## Impact

`internal/bridge` (`bridge.go`, `bridge_cancel.go`, `pending.go` e extração privada coesa), `internal/pipeline/pipeline.go` (watcher), `bridge/index.ts` (e bundles gerados via `make bridge`), `internal/telegram` (`bot.go`, `output.go`, `transport.go`/helper privado de reações), testes Go/TS e mock Node em `internal/bridge/testdata`, `.specs/project/ROADMAP.md`. Sem mudança de protocolo público, payload, timeout de 15 s, limites de 32/1 slots ou cache de stats; implementação e validação live ficam para etapas posteriores autorizadas.