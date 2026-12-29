## ADDED Requirements

### Requirement: Rich output is opt-in and sends the classic request when off
O sistema SHALL usar a mensagem rica somente quando `rich_messages` estiver ativo. Com a flag desligada, MUST enviar as mesmas requisições de hoje.

#### Scenario: flag desligada mantém o caminho atual
- **WHEN** `rich_messages` está desligado
- **THEN** nenhuma chamada a `sendRichMessage` é feita e a resposta usa `sendMessage` com `parse_mode` HTML

#### Scenario: resposta simples mantém o caminho atual
- **WHEN** `rich_messages` está ligado e a resposta não tem tabela, título, lista de tarefas, `details` nem bloco de código cercado, e cabe em uma parte clássica
- **THEN** a resposta é enviada com `sendMessage`, como hoje

#### Scenario: estrutura ou várias partes usa uma mensagem rica
- **WHEN** `rich_messages` está ligado e a resposta tem uma estrutura rica, ou o HTML clássico precisaria de várias partes e o rico cabe nos limites
- **THEN** a resposta é enviada como uma única `sendRichMessage` com o thread id informado

### Requirement: Rich HTML uses only allowlisted tags and explicit breaks
O sistema SHALL montar o HTML rico com o próprio renderizador e uma allowlist de tags. Todo conteúdo do modelo que não seja tag permitida MUST ser escapado como texto, e o campo `markdown` MUST NOT receber texto do modelo. Quebras de linha MUST ser `<br>`; nenhum `\n` fora de `pre` ou `code` MUST aparecer na saída.

#### Scenario: HTML bruto e botões forjados
- **WHEN** o modelo responde com `<tg-button type="callback_data">`, `<script>` ou `<tg-button type="web_app">`
- **THEN** a saída não contém tag fora da allowlist e o texto aparece escapado

#### Scenario: quebras de linha
- **WHEN** um parágrafo ou item de lista tem quebra suave ou forte
- **THEN** a saída usa `<br>` e não contém quebra de linha literal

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

#### Scenario: limite de envio (429)
- **WHEN** `sendRichMessage` responde 429 com `retry_after`
- **THEN** a espera do `retry_after` (no máximo 60 s) acontece antes do envio clássico, e a mensagem rica não é reenviada

### Requirement: Uncertain rich delivery is never repeated
O sistema SHALL tratar resultado incerto de `sendRichMessage` como incerto. MUST NOT reenviar o mesmo conteúdo, nem em rico nem em HTML, sem confirmação explícita.

#### Scenario: conexão caída após o envio
- **WHEN** a conexão cai durante `sendRichMessage`
- **THEN** a entrega fica incerta, nenhuma mensagem é reenviada e as partes clássicas ficam pendentes para `/recuperar confirmar`

#### Scenario: resposta sem message_id
- **WHEN** a API responde com sucesso sem `message_id`
- **THEN** a entrega é tratada como incerta e nada é reenviado

### Requirement: Secrets are redacted before any rich payload
O sistema SHALL redigir tokens do bot antes de montar qualquer payload rico.

#### Scenario: token na resposta
- **WHEN** a resposta contém um token do bot e a regra de conteúdo escolhe o rico
- **THEN** o token não aparece no corpo enviado

### Requirement: A cancelled reply sends nothing through the rich path
O sistema SHALL não enviar pelo caminho rico quando o contexto já estiver cancelado.

#### Scenario: contexto cancelado
- **WHEN** a resposta chega com contexto cancelado
- **THEN** nenhuma requisição é feita e o resultado segue o caminho clássico