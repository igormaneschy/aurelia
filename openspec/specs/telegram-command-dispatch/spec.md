# telegram-command-dispatch Specification

## Purpose

Define o reconhecimento determinístico e o despacho autorizado de comandos do Telegram em domínios coesos, preservando o comportamento observável.

## Requirements

### Requirement: Telegram command matching and dispatch preserve behavior

A separação por domínio dos comandos do Telegram SHALL preservar o matching determinístico, a ordem de reconhecimento, o dispatch, as guardas de owner e as respostas e erros observáveis de cada comando, sem alterar textos, escopo ou efeitos.

#### Scenario: Slash and natural commands match unchanged
- **WHEN** o usuário envia comandos slash, naturais ou narrativas que antes correspondiam ou não a um comando
- **THEN** o comando reconhecido e o domínio de despacho permanecem os mesmos

#### Scenario: Owner guard remains enforced
- **WHEN** um usuário sem permissão tenta um comando restrito ao owner
- **THEN** a mesma negação é devolvida sem efeitos colaterais

#### Scenario: Command error remains observable
- **WHEN** um comando reconhecido falha durante o tratamento
- **THEN** a mensagem de erro e o log preservam o comportamento anterior sem expor segredo
