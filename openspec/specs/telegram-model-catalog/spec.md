# telegram-model-catalog Specification

## Purpose
Define how the Telegram bot refreshes and presents the model catalog when the
user explicitly asks for an update.

## Requirements

### Requirement: Model refresh has a visible result

O refresh explícito do catálogo de modelos no Telegram SHALL usar o mesmo
orçamento de tempo do menu inicial, SHALL devolver uma mensagem nova com o
resultado e SHALL registar falhas no servidor. Uma mensagem de callback antiga
SHALL NOT impedir a resposta.

#### Scenario: Refresh succeeds

- **WHEN** o owner pressiona o botão de atualizar modelos e o bridge devolve o
  catálogo
- **THEN** o bot envia uma mensagem nova com o resumo e o menu atualizado

#### Scenario: Refresh fails

- **WHEN** o bridge falha ou expira durante o refresh
- **THEN** o bot envia uma mensagem de erro visível e regista a falha no journal

#### Scenario: Callback message is stale

- **WHEN** a mensagem original do callback já não pode ser editada
- **THEN** o resultado é enviado numa mensagem nova em vez de ficar silencioso
