# Design

## Context

O pipeline gera a resposta uma vez e o transporte a divide em trechos. O resultado atual não distingue confirmações individuais.

## Goals / Non-Goals

**Goals:** Recuperação explícita por execução.

**Non-Goals:** repetir ferramentas ou prometer entrega exatamente uma vez.

## Decisions

Propagar contexto e resultado de entrega pelo adaptador. Persistir no runlog estado, índice confirmado e motivo. Manter partes pendentes em memória por até 15 min, uma resposta por usuário, chat e tópico, com limite de tamanho e descarte no reset. Oferecer recuperação pelo último status no mesmo escopo. Após reinício ou descarte, indicar indisponibilidade. Exigir confirmação se a aceitação for incerta.

## Risks / Trade-offs

Não registrar texto adicional. Diferenciar recusa de HTML, espera solicitada e resultado de rede incerto. Limitar tentativas ao prazo da execução e permitir cancelamento entre blocos. Preservar clientes locais.
