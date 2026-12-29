## ADDED Requirements

### Requirement: Rich output is opt-in and sends the classic request when off
O sistema SHALL usar a mensagem rica somente quando `rich_messages` estiver ativo. Com a flag desligada, MUST enviar as mesmas requisições de hoje.

#### Scenario: flag desligada mantém o caminho atual
- **WHEN** `rich_messages` está desligado
- **THEN** nenhuma chamada a `sendRichMessage` é feita e a resposta usa `sendMessage` com `parse_mode` HTML

#### Scenario: flag ligada envia uma mensagem rica
- **WHEN** `rich_messages` está ligado e a resposta cabe nos limites
- **THEN** a resposta é enviada como uma única `sendRichMessage` com o thread id informado

### Requirement: Rich HTML uses only allowlisted tags
O sistema SHALL montar o HTML rico com o próprio renderizador e uma allowlist de tags. Todo conteúdo do modelo que não seja tag permitida MUST ser escapado como texto, e o campo `markdown` MUST NOT receber texto do modelo.

#### Scenario: HTML bruto e botões forjados
- **WHEN** o modelo responde com `<tg-button type="callback_data">`, `<script>` ou `<tg-button type="web_app">`
- **THEN** a saída não contém tag fora da allowlist e o texto aparece escapado

#### Scenario: links e imagens
- **WHEN** a resposta traz `javascript:`, `tg://user` ou uma imagem
- **THEN** o link sem `http` ou `https` vira texto, e a imagem vira link `http` ou `https`, ou texto

### Requirement: Rich output respects Telegram's bounds
O sistema SHALL usar o caminho clássico quando o texto ultrapassar 32768 caracteres, 500 blocos, 16 níveis ou 20 colunas.

#### Scenario: acima do limite de blocos
- **WHEN** a resposta tem 501 blocos
- **THEN** a renderização rica é recusada e o caminho clássico envia a resposta

### Requirement: Fallback only on a definite refusal
O sistema SHALL reenviar pelo caminho clássico somente quando o Telegram recusar a mensagem rica com erro 4xx, e MUST registrar o motivo da recusa.

#### Scenario: recusa 400
- **WHEN** `sendRichMessage` responde 400
- **THEN** o caminho clássico envia a resposta uma vez e o motivo é registrado em log

#### Scenario: método inexistente
- **WHEN** `sendRichMessage` responde 404
- **THEN** o caminho clássico envia a resposta uma vez e o motivo é registrado em log

### Requirement: Uncertain rich delivery is never repeated
O sistema SHALL tratar resultado incerto de `sendRichMessage` como incerto. MUST NOT reenviar o mesmo conteúdo, nem em rico nem em HTML, sem confirmação explícita.

#### Scenario: conexão caída após o envio
- **WHEN** a conexão cai durante `sendRichMessage`
- **THEN** a entrega fica incerta, nenhuma mensagem é reenviada e as partes clássicas ficam pendentes para `/recuperar confirmar`

#### Scenario: resposta sem message_id
- **WHEN** a API responde com sucesso sem `message_id`
- **THEN** a entrega é tratada como incerta e nada é reenviado