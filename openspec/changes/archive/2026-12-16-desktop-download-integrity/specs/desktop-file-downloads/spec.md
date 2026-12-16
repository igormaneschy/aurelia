# Spec Delta

## ADDED Requirements

### Requirement: Atomic download completion

O Desktop SHALL preservar o destino até validar e concluir a transferência. Uma falha SHALL remover apenas os temporários desta operação.

#### Scenario: Recusa antes de iniciar
- **WHEN** o daemon recusa o download antes do primeiro bloco
- **THEN** um arquivo anterior permanece idêntico e o erro é visível

#### Scenario: Transferência incompleta
- **WHEN** há desconexão, bloco repetido ou fora de ordem, fim sem início, tamanho divergente ou falha de escrita
- **THEN** nenhum arquivo parcial é publicado e o destino anterior permanece intacto

#### Scenario: Substituição confirmada
- **WHEN** o usuário confirma a substituição e todos os bytes são validados
- **THEN** o arquivo completo substitui o anterior e o cliente exibe caminho e tamanho

#### Scenario: Seleção cancelada
- **WHEN** o usuário cancela a escolha do destino
- **THEN** nenhum arquivo é criado ou alterado
