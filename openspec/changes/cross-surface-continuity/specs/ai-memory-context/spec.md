# Spec Delta

## ADDED Requirements

### Requirement: Visible project continuity across clients

Ao iniciar uma sessão, Aurelia SHALL distinguir retomada confirmada, ausência de contexto e indisponibilidade. O aviso SHALL respeitar o escopo do projeto e a política de isolamento da conversa.

#### Scenario: Telegram para Rune
- **WHEN** um handoff foi aceito no Rune para o mesmo projeto do Telegram
- **THEN** a interface identifica o projeto e a origem quando disponível, sem copiar o histórico da conversa

#### Scenario: Rune para Telegram
- **WHEN** um handoff do Rune foi consumido no Telegram e outra sessão abre
- **THEN** o mesmo handoff não é apresentado novamente como novo

#### Scenario: Projeto diferente ou sem vínculo
- **WHEN** a sessão não tem projeto correspondente ou possui isolamento próprio
- **THEN** nenhum conteúdo externo é exibido ou consumido

#### Scenario: Serviço indisponível
- **WHEN** a origem de memória não responde
- **THEN** a conversa continua com aviso de contexto indisponível e sem declarar retomada

#### Scenario: Sessões concorrentes
- **WHEN** duas sessões tentam retomar o mesmo handoff
- **THEN** apenas a sessão que recebeu confirmação informa retomada; contagem pendente não é confirmação
