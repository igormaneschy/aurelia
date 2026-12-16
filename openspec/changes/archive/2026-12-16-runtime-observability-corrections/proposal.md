# Proposal

## Why

P2 · #8, #9 e #10 · Roadmap de 15/12/2026. O cron grava turnos como tokens e pode declarar sucesso sem envio. No onboarding, uma indisponibilidade pode parecer configuração inválida.

## What Changes

Corrigir unidades e estados de entrega, limitar a espera da validação e preservar o formulário.

## Capabilities

### New Capabilities

- `onboarding-validation`: Validação de conectividade recuperável durante a configuração inicial.

### Modified Capabilities

- `cron-runtime-resilience`: Unidades de consumo e motivo de entrega ignorada em agendamentos.

## Impact

internal/cron, internal/onboarding, bridge/index.ts e leitores de histórico. Validar as duas frentes separadamente.
