# Spec Delta

## ADDED Requirements

### Requirement: Session-owned composer and queue

O Desktop SHALL vincular texto, anexos e fila à sessão original, mantendo ordem e destino visíveis.

#### Scenario: Troca de sessão
- **WHEN** A tem rascunho e anexo e o usuário abre B
- **THEN** B usa seu próprio compositor e ao voltar A conserva os itens

#### Scenario: Confirmação tardia
- **WHEN** o envio anterior começa após uma nova edição
- **THEN** a nova edição permanece disponível

#### Scenario: Comando intermediário
- **WHEN** uma resposta termina com /status e outro texto na fila
- **THEN** o comando termina e o texto sai uma vez, mesmo com consultas auxiliares

#### Scenario: Pausa e remoção
- **WHEN** um item falha ou é cancelado
- **THEN** a fila pausa e permite remover ou retomar itens identificados por sessão

### Requirement: Independent session controls

O Desktop SHALL permitir progresso simultâneo em sessões distintas e só indicar cancelamento após confirmação terminal da execução correspondente.

#### Scenario: Sessão em segundo plano
- **WHEN** A está gerando e o usuário abre e envia em B
- **THEN** B carrega histórico e progride antes do fim de A; parar B preserva A

#### Scenario: Resposta incerta
- **WHEN** o pedido de parada expira ou a execução já terminou
- **THEN** a interface consulta o estado e não declara cancelamento sem confirmação

#### Scenario: Reconexão
- **WHEN** o cliente reabre com uma execução em andamento
- **THEN** a interface recupera o progresso sem iniciar outra execução nem duplicar mensagens; lacunas ficam visíveis
