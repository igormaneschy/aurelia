# Design

## Context

A extensão PI gerencia handoffs. O conjunto de trabalho em Go expõe contagem pendente, insuficiente para inferir aceitação.

## Goals / Non-Goals

**Goals:** Exibir evidência de retomada por projeto.

**Non-Goals:** compartilhar transcrições, criar armazenamento paralelo ou reintroduzir ProjectWorkState.

## Decisions

Usar o vínculo e a persona existentes. Verificar o sinal de aceitação oferecido pela extensão PI; se necessário, definir evento opcional de confirmação com escopo e origem conhecida. A extensão continua responsável pelo consumo único. Go projeta apenas estado de apresentação para Telegram e Rune. Sem confirmação, indicar estado desconhecido; sem vínculo, não buscar em outro escopo.

## Risks / Trade-offs

Clientes antigos podem omitir o evento. Preservar funcionamento degradado, sem segundo consumo, bloqueio do turno ou inferência a partir de contadores.
