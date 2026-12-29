## ADDED Requirements

### Requirement: Rich output is opt-in and falls back only on format rejection
O sistema SHALL usar o método de mensagem rica somente quando `rich_messages` estiver ativo. O sistema MUST voltar ao caminho HTML atual somente quando o Telegram rejeitar o formato, e MUST registrar esse fallback.

#### Scenario: flag desligada mantém o caminho atual
- **WHEN** `rich_messages` está desligado
- **THEN** nenhuma chamada a `sendRichMessage` é feita

#### Scenario: rejeição de formato usa HTML e registra o motivo
- **WHEN** `sendRichMessage` é rejeitado por formato
- **THEN** a parte é enviada pelo caminho HTML e há uma linha de log com o motivo e o índice da parte

### Requirement: Uncertain rich delivery is never repeated as HTML
O sistema SHALL tratar resultado incerto de `sendRichMessage` como incerto e MUST NOT reenviar o mesmo conteúdo pelo caminho HTML.

#### Scenario: timeout após envio não duplica
- **WHEN** a chamada `sendRichMessage` expira sem resposta conhecida
- **THEN** a parte fica marcada como incerta e nenhuma versão HTML é enviada automaticamente

### Requirement: Rich sender reuses existing error classification
O adaptador SHALL classificar erros de flood e de falha definitiva com as funções já existentes e MUST NOT criar classificação paralela.

#### Scenario: flood aguarda o tempo informado
- **WHEN** a API responde com limite de taxa e tempo de espera
- **THEN** o envio aguarda o tempo informado e tenta de novo, como o caminho atual