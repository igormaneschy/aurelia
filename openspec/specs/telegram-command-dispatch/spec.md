# telegram-command-dispatch Specification

## Purpose

Define o reconhecimento determinístico e o despacho autorizado de comandos do Telegram em domínios coesos, preservando o comportamento observável.

## Requirements

### Requirement: Telegram command matching and dispatch preserve behavior

A separação por domínio dos comandos do Telegram SHALL preservar o matching determinístico, a ordem de reconhecimento, o dispatch, as guardas de owner e as respostas e erros observáveis de cada comando, sem alterar textos, escopo ou efeitos. Erros de comando visíveis ao usuário SHALL passar pelo mesmo sanitizador de segredos do log antes do envio, preservando a causa empacotada do erro.

#### Scenario: Slash and natural commands match unchanged
- **WHEN** o usuário envia comandos slash, naturais ou narrativas que antes correspondiam ou não a um comando
- **THEN** o comando reconhecido e o domínio de despacho permanecem os mesmos

#### Scenario: Owner guard remains enforced
- **WHEN** um usuário sem permissão tenta um comando restrito ao owner
- **THEN** a mesma negação é devolvida sem efeitos colaterais

#### Scenario: Command error remains observable
- **WHEN** um comando reconhecido falha durante o tratamento
- **THEN** a mensagem de erro enviada ao usuário e o log usam o mesmo texto sanitizado (segredos substituídos por marcadores de redação), a causa empacotada é preservada e o comportamento anterior é mantido no que não envolve segredos

#### Scenario: Command error with embedded credentials is sanitized end to end
- **WHEN** um erro de comando carrega credenciais embutidas (tokens, chaves de API, cabeçalhos de autorização)
- **THEN** a mensagem enviada ao usuário não contém os segredos e contém marcadores de redação, em ambos os caminhos de envio (HTML e fallback texto puro)
