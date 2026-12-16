# Design

## Context

O conversor global guarda profundidade, numeração e estado de lista no renderer.

## Goals / Non-Goals

**Goals:** Isolar o estado de cada documento.

**Non-Goals:** alterar a sintaxe Markdown.

## Decisions

Instanciar um renderer e conversor por documento, preservando as extensões registradas. Um mutex global serializaria todos os chats. Comparar a saída com exemplos fixos e a execução sequencial.

## Risks / Trade-offs

Medir alocações e tempo com mensagens curtas e longas. Considerar reutilização apenas se o custo justificar e os testes provarem isolamento.
