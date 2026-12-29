## ADDED Requirements

### Requirement: Voice replies are opt-in and requested explicitly
O sistema SHALL gerar resposta em áudio somente quando o usuário pedir, por `/voz` ou por pedido explícito na mensagem. O sistema MUST NOT gerar áudio por padrão.

#### Scenario: resposta sem pedido não gera áudio
- **WHEN** o usuário envia uma mensagem sem pedido de voz
- **THEN** a resposta é só texto e o provedor de síntese não é chamado

#### Scenario: pedido de voz gera áudio junto do texto
- **WHEN** o usuário pede resposta em voz
- **THEN** o texto é enviado e, em seguida, o áudio pt-BR é enviado no mesmo chat e thread

### Requirement: Voice failure never blocks or changes the text delivery
O sistema SHALL tratar a falha de síntese ou de envio de voz como falha isolada. O sistema MUST NOT atrasar, reenviar ou alterar o estado de entrega do texto por causa do áudio.

#### Scenario: falha do provedor não atrasa o texto
- **WHEN** o provedor de síntese excede o timeout
- **THEN** o texto já foi entregue, o erro é registrado sem segredos e nenhum aviso bloqueia a resposta

#### Scenario: resultado incerto do áudio não reenvia
- **WHEN** o envio do áudio termina com resultado incerto
- **THEN** o sistema não reenvia o áudio automaticamente e registra a incerteza

### Requirement: Text sent to speech is redacted, cleaned and bounded
O sistema SHALL preparar o texto para síntese removendo código, tabelas e URLs, redigindo segredos antes de qualquer truncamento e aplicando limites de caracteres, tempo e tamanho de áudio.

#### Scenario: segredo é redigido antes do corte
- **WHEN** um segredo começa antes do limite de caracteres
- **THEN** o texto enviado ao provedor não contém nenhum fragmento do segredo

#### Scenario: resposta acima do limite não gera áudio parcial
- **WHEN** o texto preparado excede o limite configurado
- **THEN** nenhum áudio é gerado e o usuário recebe a informação de que o áudio foi omitido

#### Scenario: conteúdo que não é MP3 não é enviado
- **WHEN** a resposta do provedor não tem cabeçalho MP3 válido
- **THEN** o sistema descarta o áudio e registra o motivo sem o conteúdo

### Requirement: Speech provider key stays out of logs and Git
O sistema SHALL ler a chave do provedor de síntese pela configuração existente e MUST NOT registrá-la em log, erro ou arquivo versionado.

#### Scenario: erro de autenticação não expõe a chave
- **WHEN** o provedor rejeita a chave
- **THEN** a mensagem de erro e o log não contêm o valor da chave