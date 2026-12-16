# Design

## Context

O resultado do bridge contém métricas distintas. O cron descarta os tokens. A configuração inicial chama Telegram de forma síncrona.

## Goals / Non-Goals

**Goals:** Histórico interpretável e formulário recuperável.

**Non-Goals:** estimar consumo antigo ou trocar provedor.

## Decisions

Entregar em duas etapas independentes. No cron, medir entrada e saída sem cache por execução, usando diferença somente se a origem for cumulativa e comparável. Gravar turnos à parte, com versão de métrica e migração aditiva; leitores tratam registros antigos como desconhecidos. Registrar ausência de conteúdo antes de chamar o envio, preservando mensagens de erro. No onboarding, usar validação cancelável com 15 s de prazo e ID de tentativa no assistente e no prompt.

## Risks / Trade-offs

Evitar somar cache duas vezes ou interpretar reset como consumo negativo. Distinguir indisponibilidade de rejeição explícita e apresentar apenas mensagens sanitizadas.
