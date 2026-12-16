# Tasks

## 1. Regressão e critérios de aceitação

- [x] 1.1 Testar envios atrasados, troca A/B e sequência texto–comando–texto — Files: `desktop-rune/src/main.rs` (edit) — Done: casos reproduzem a perda de estado e a fila parada — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` — Reqs: specs/desktop-session-parity/spec.md Requirement: Session-owned composer and queue

## 2. Implementação e validação

- [x] 2.1 Separar compositor, anexos e identificação do envio por sessão — Files: `desktop-rune/src/main.rs` (edit) — Done: resposta tardia preserva edição nova — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` — Reqs: specs/desktop-session-parity/spec.md Requirement: Session-owned composer and queue
- [x] 2.2 Avançar fila por item e expor destino, remover e retomar — Files: `desktop-rune/src/main.rs` (edit) — Done: consultas auxiliares não consomem itens — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` — Reqs: specs/desktop-session-parity/spec.md Requirement: Session-owned composer and queue
- [x] 2.3 Testar worker com dois streams IPC, timeout, lacuna e eventos tardios — Files: `desktop-rune/src/bridge.rs` (edit) — Done: testes distinguem pedido de parada e término real — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` — Reqs: specs/desktop-session-parity/spec.md Requirement: Independent session controls
- [x] 2.4 Processar sessões independentes e correlacionar parada com run_id — Files: `desktop-rune/src/bridge.rs` (edit) — Done: B progride enquanto A responde e a parada não afeta A — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` — Reqs: specs/desktop-session-parity/spec.md Requirement: Independent session controls
- [x] 2.5 Reconectar via lista e reanexar pela última sequência — Files: `desktop-rune/src/bridge.rs` (edit) — Done: reabrir preserva progresso e sinaliza lacuna sem novo envio — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` — Reqs: specs/desktop-session-parity/spec.md Requirement: Independent session controls
- [x] 2.6 Executar testes do Rune e do cliente IPC em CI macOS — Files: `.github/workflows/ci.yml` (edit) — Done: os dois conjuntos são executados com dependências disponíveis — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml && cargo test --manifest-path desktop-rune/crates/aurelia-ipc/Cargo.toml` — Reqs: specs/desktop-session-parity/spec.md Requirement: Independent session controls
- [x] 2.7 Registrar evidência de retomada e cancelamento no Rune — Files: `desktop-rune/README.md` (edit) — Done: duas sessões funcionam pelo túnel NAS — Verify: Abrir A e B, parar B, reabrir A durante geração e comparar histórico e IDs — Reqs: specs/desktop-session-parity/spec.md Requirement: Independent session controls — Evidência no README: validação ao vivo A/B pelo túnel NAS em 2026-12-16 + testes UDS de cancelamento/reconexão.

## Workflow follow-up

- Validar com `openspec validate desktop-rune-session-reliability --strict` e cumprir a revisão e validação ao vivo do projeto antes da promoção.
