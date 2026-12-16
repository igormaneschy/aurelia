# telegram-delivery Specification

## Purpose

Entrega, recuperação e interrupção de respostas em conversas Telegram.

## Requirements

### Requirement: Delivery confirmation and recovery

O Telegram SHALL confirmar sucesso apenas após entregar todas as partes. O histórico SHALL distinguir geração, falha total, parcial e entrega incerta.

#### Scenario: Primeira parte falha
- **WHEN** o envio é recusado antes de qualquer confirmação
- **THEN** o histórico registra falha de entrega sem reação de sucesso

#### Scenario: Retomar entrega parcial
- **WHEN** a segunda de três partes falha e o autor pede recuperação na mesma conversa
- **THEN** apenas as partes pendentes disponíveis são reenviadas na ordem original, sem executar o agente

#### Scenario: Confirmação perdida
- **WHEN** não há certeza de que o Telegram recebeu uma parte
- **THEN** o usuário vê o risco de duplicidade antes de decidir reenviar

#### Scenario: Recuperação indisponível
- **WHEN** o conteúdo expirou ou o pedido vem de outro escopo
- **THEN** nenhum conteúdo é reenviado e a indisponibilidade é informada

### Requirement: Transient failures preserve formatting

A entrega SHALL manter o tópico e o formato nas tentativas transitórias e respeitar cancelamento.

#### Scenario: Limite temporário
- **WHEN** o Telegram informa tempo de espera
- **THEN** a próxima tentativa respeita o prazo e mantém HTML

#### Scenario: Marcação recusada
- **WHEN** o Telegram rejeita a formatação
- **THEN** a parte é reenviada como texto legível sem tags artificiais

#### Scenario: Parada durante espera
- **WHEN** o usuário interrompe a resposta antes da próxima tentativa
- **THEN** o envio pendente é interrompido sem confirmar sucesso
