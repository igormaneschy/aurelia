# onboarding-validation Specification

## Purpose
Validação de conectividade recuperável durante a configuração inicial.

## Requirements

### Requirement: Recoverable Telegram validation

A configuração SHALL permitir cancelar a validação e repetir após falha preservando o formulário, com prazo total de até 15 segundos por tentativa.

#### Scenario: Rede indisponível
- **WHEN** o serviço não responde dentro do prazo
- **THEN** o assistente informa indisponibilidade temporária e permite nova tentativa

#### Scenario: Rejeição explícita
- **WHEN** o serviço recusa a configuração
- **THEN** a interface indica o campo a corrigir sem expor o valor

#### Scenario: Cancelamento
- **WHEN** o usuário cancela a espera
- **THEN** o formulário volta a aceitar edição e ignora uma resposta tardia
