# telegram-formatting Specification

## Purpose

Formatação determinística de respostas Telegram enviadas simultaneamente.

## Requirements

### Requirement: Independent message formatting

Cada resposta SHALL conservar sua hierarquia e numeração independentemente de mensagens simultâneas.

#### Scenario: Listas simultâneas
- **WHEN** dois tópicos recebem listas numeradas e aninhadas ao mesmo tempo
- **THEN** cada resposta tem a mesma apresentação que teria sozinha

#### Scenario: Fim de lista
- **WHEN** um parágrafo é enviado enquanto outra resposta termina uma lista
- **THEN** o parágrafo não herda prefixo ou recuo dessa lista
