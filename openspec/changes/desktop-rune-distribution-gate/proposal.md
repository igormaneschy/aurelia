# Proposal

## Why

O job visível `desktop-rune` é o único consumidor de runner macOS do
`ci.yml`, e pull requests e pushes de branch alocavam macOS em todo
desenvolvimento, mesmo quando Rune/IPC não eram o alvo da mudança. O usuário
aprovou retirar a dependência de runners macOS do desenvolvimento: macOS deve
ficar restrito a eventos de distribuição, preservando a validação de
Rune/IPC onde ela importa.

## What Changes

- `desktop-rune` em `.github/workflows/ci.yml` passa a executar somente
  quando selecionado pelo seletor de impacto E o evento é de distribuição
  (`workflow_dispatch`, push em `refs/tags/v*`; o gatilho `release`
  published foi aposentado na revisão de 2026-12-22 — ver design.md);
  pull requests e pushes de branch nunca alocam macOS (job pulado).
- Teste de regressão em `internal/ciworkflow` passa a exigir a condição
  completa normalizada do job (igualdade exata), rejeitando qualquer cláusula
  OR/AND adicional que reabrisse macOS para desenvolvimento.
- Referências operacionais/contratuais conflitantes alinhadas:
  `desktop-rune/README.md`, `docs/OPERATIONS.md`,
  `.specs/codebase/TESTING.md`.
- Contratos preservados: `desktop-rune` segue fora do `needs` do
  `ci-required` (distribuição selecionada não bloqueante); no runner local
  `make validate`, job selecionado continua bloqueante e a validação local
  não é acionada automaticamente.

## Capabilities

### New Capabilities

Nenhuma.

### Modified Capabilities

- `ci-quality-gates`: o requisito "Go, bridge, Rune and IPC gates remain"
  passa a exigir, para o job `desktop-rune` (único consumidor de macOS),
  seleção de impacto + evento de distribuição; o cenário "Rune and IPC gate"
  é atualizado conforme.
