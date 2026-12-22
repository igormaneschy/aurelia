# Design

## Context

Ver proposal.md — Why. Estado verificado no código (base `f299113`):

- `accepts_epoch` (`desktop-rune/src/state_reconnect.rs`): para `UiEvent::Conn`, aceita quando `epoch > connection_epoch`, ou `epoch == connection_epoch && !reconnect_pending`, ou `!online && epoch < connection_epoch` (terceiro disjuntivo — o alvo desta change).
- `apply_conn` (mesmo arquivo): para `epoch < connection_epoch`, se `!online` define `conn = Conn::Offline` e `notice = "NAS · offline — …"` e retorna; para `epoch >`, avança o epoch, invalida caches uma vez (se ainda não invalidado) e define Online/Offline.
- `reconnect()` (`main.rs:379-386`): define `Conn::Connecting`, limpa `notice`, `reconnect_pending = true`, invalida estado do daemon e despacha `Job::Boot`; NÃO avança o epoch.
- `apply_bridge` (`events.rs:8-16`): porta única de todos os eventos via `accepts_epoch`.
- Emissores: `bridge.rs` (`online(epoch)`, `offline(epoch, error)`) e `bridge/reconnect.rs:306-320` (`disconnected_event(epoch, …)`) — a conexão antiga emite offline com o próprio epoch (antigo).

**Contrato vs hipótese** (evidência distinguindo os dois):

- Contrato (testado): eventos de epoch antigo são descartados (`assert_old_epoch_events_dropped` em `reconnect_cases.rs`; `stale_terminal_events_cannot_clear_new_item_or_restore_retry`); portaria por `reconnect_pending` (`state_reconnect_invalidates_cached_daemon_data`, asserts em `main.rs:3933`); invalidação única e attach único (`reconnect_boot_reattaches_active_run_once_without_old_epoch_events`).
- Hipótese (não testada): o terceiro disjuntivo de `accepts_epoch` e o branch stale-offline de `apply_conn`. Nenhuma teste do crate afirma `Conn::Offline` após online mais novo, nem fixa a aceitação de offline obsoleto (grep de `online: false` em testes devolve apenas construtores do bridge). O caminho legítimo de queda (mesmo epoch, sem pending) já é coberto pelo segundo disjuntivo e não precisa do terceiro.

## Goals / Non-Goals

**Goals:**
- Epoch como critério único de recência para eventos `Conn`: epoch anterior nunca altera `conn`/`notice`.
- Preservar a semântica de `reconnect_pending` e o caminho offline de mesmo epoch.
- Testes determinísticos em nível de estado (`apply_bridge`/`apply_conn`), síncronos, sem sockets nem sleeps.

**Non-Goals:**
- Alterar emissores de eventos do bridge (epochs, `disconnected_event`) ou o protocolo IPC.
- Alterar `reconnect()`, a invalidação de caches ou o attach de runs.
- Redesenhar o enum `Conn` ou a UI de conexão.

## Decisions

- **D1 — remover o terceiro disjuntivo (`!*online && *epoch < self.connection_epoch`) do ramo `Conn` de `accepts_epoch`** (dono: `accepts_epoch` em `state_reconnect.rs`). Após a remoção, `Conn` com `epoch < connection_epoch` é sempre descartado por `apply_bridge`. Alternativa considerada: aceitar offline obsoleto apenas quando o estado atual não é `Online` — rejeitada: a recência por epoch é mais simples, alinha com o texto do requirement modificado ("eventos de uma conexão anterior SHALL ser ignorados") e mensagem de geração anterior é obsoleta por definição mesmo quando o estado atual é `Connecting`.
- **D2 — tornar o branch obsoleto de `apply_conn` um no-op puro** (retorno antecipado sem alterar `conn`/`notice`). Defesa em profundidade: testes chamam `apply_conn` diretamente e um chamador futuro pudesse passar epoch obsoleto; o branch permanece como guarda. Alternativa rejeitada: remover o branch — perde a guarda para chamadores diretos.
- **D3 — manter `reconnect_pending` como está**: portaria de eventos de mesmo epoch; epoch novo sempre aceito e invalidando uma única vez (se `reconnect()` ainda não invalidou).
- **Fronteira de teste:** crate `aurelia-desktop-rune`; novos testes em `state_reconnect_tests.rs` seguindo o padrão `live_dm_state()` existente; asserções síncronas após `apply_bridge`/`apply_conn`.

## Risks / Trade-offs

- [Se o daemon realmente caiu e o único sinal fosse um offline de epoch obsoleto, a UI pode permanecer desatualizada] → o fluxo de reconexão despacha `Job::Boot` e mostra `Connecting`; a nova conexão emite eventos de epoch novo (online ou offline); `reconnect_cases.rs` fixa o reattach sem duplicar stream nem reenviar pedido.
- [Remover comportamento não testado pode surpreender quem o observou] → nenhum teste nem requirement da spec principal o sustentava; o delta explicita o contrato pretendido (requirement MODIFIED com cenário novo).
- [Regressão no caminho offline legítimo] → novo cenário "Same-epoch offline without pending still applies" + os 6 testes existentes de `state_reconnect_tests.rs` permanecem verdes.

## Open Questions

(Nenhuma — decisões resolvíveis com o código atual.)
