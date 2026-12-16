# Tasks

## 1. Regressão e critérios de aceitação

- [x] 1.1 Simular recusa, fim prematuro, sequência inválida e disco cheio — Files: `desktop-rune/src/bridge.rs` (edit) — Done: o teste detecta remoção ou alteração do original — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` — Reqs: specs/desktop-file-downloads/spec.md Requirement: Atomic download completion

## 2. Implementação e validação

- [x] 2.1 Extrair gravador com temporário exclusivo, validação e substituição atômica — Files: `desktop-rune/src/bridge.rs` (edit) — Done: falhas preservam os bytes originais e não deixam parciais — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` — Reqs: specs/desktop-file-downloads/spec.md Requirement: Atomic download completion
- [x] 2.2 Exibir confirmação após publicação e tratar cancelamento — Files: `desktop-rune/src/main.rs` (edit) — Done: caminho e tamanho aparecem apenas no sucesso — Verify: No Rune, cancelar, interromper e concluir downloads sobre uma cópia conhecida; comparar bytes com cmp — Reqs: specs/desktop-file-downloads/spec.md Requirement: Atomic download completion

## Workflow follow-up

- Validar com `openspec validate desktop-download-integrity --strict` e cumprir a revisão e validação ao vivo do projeto antes da promoção.
