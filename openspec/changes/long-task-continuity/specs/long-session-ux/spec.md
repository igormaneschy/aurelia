## ADDED Requirements

### Requirement: LT1 — Progresso de ferramentas passivo, sem steer por contagem

O runtime MUST expor a contagem de ferramentas da execução como progresso passivo (`/status` e relatório de progresso). O runtime MUST NOT enviar aviso ao usuário nem `steer` ao modelo com base apenas na contagem de chamadas de ferramenta, nos limiares de 20, 50, 100 ou em qualquer limiar configurado. A detecção de loop por padrão, o watchdog de liveness e o cancelamento MUST permanecer ativos.

#### Scenario: execução produtiva passa de 50 ferramentas sem steer

- **GIVEN** uma execução produtiva com eventos recentes e 60 chamadas de ferramenta distintas
- **WHEN** a contagem cruza 20, 50 e 60
- **THEN** nenhum `steer` ou aviso por contagem é emitido
- **AND** a contagem atual aparece no snapshot de progresso

#### Scenario: loop repetitivo continua sendo detectado

- **GIVEN** a mesma ferramenta com a mesma entrada repetida no limiar de repetição
- **WHEN** a detecção de loop avalia a janela
- **THEN** o `steer` de loop e o evento `loop_detected` são emitidos uma vez
- **AND** nenhum aviso por contagem é adicionado

### Requirement: LT2 — Teto de segurança configurável com padrão de 120 minutos

O teto de segurança de execução MUST ser configurável, com padrão de 120 minutos, e MUST substituir o limite fixo de 30 minutos. O valor MUST ser validado na carga de configuração, com limites inferiores e superiores explícitos. O watchdog de idle e a probe de liveness MUST continuar ativos dentro do teto.

#### Scenario: execução produtiva dentro do teto não é cancelada

- **GIVEN** uma execução produtiva com 45 minutos de duração e eventos recentes
- **WHEN** o teto configurado é 120 minutos
- **THEN** a execução não é cancelada pelo teto

#### Scenario: teto configurado é respeitado

- **GIVEN** o teto configurado com valor válido diferente do padrão
- **WHEN** a execução atinge esse valor
- **THEN** a execução é cancelada com origem de teto de segurança
- **AND** a mensagem ao usuário informa o limite configurado sem dados sensíveis

#### Scenario: valor inválido é rejeitado na carga

- **GIVEN** um valor de teto fora dos limites explícitos
- **WHEN** a configuração é carregada
- **THEN** a carga falha com erro acionável que nomeia a chave e os limites

### Requirement: LT3 — Refinamento de falsos loops

A detecção de loop MUST NOT emitir `steer` para padrões legítimos de leitura e edição de arquivos diferentes. A detecção MUST continuar emitindo `steer` para repetição idêntica de mesma ferramenta e mesma entrada e para ping-pong real.

#### Scenario: leitura de arquivos diferentes não é loop

- **GIVEN** uma sequência de leituras de arquivos distintos dentro da janela
- **WHEN** a detecção avalia a janela
- **THEN** nenhum `steer` de loop é emitido

#### Scenario: repetição idêntica continua sendo loop

- **GIVEN** a mesma ferramenta com a mesma entrada repetida no limiar
- **WHEN** a detecção avalia a janela
- **THEN** um `steer` de loop é emitido

### Requirement: LT4 — Feedback temporizado e de baixo ruído

O feedback de execução longa MUST ser temporizado, com no máximo uma mensagem de progresso por intervalo configurado, e MUST NOT repetir a mesma mensagem enquanto o estado não mudar. Mensagens de liveness existentes (LT2 do watchdog) MUST permanecer como estão.

#### Scenario: progresso repetido é suprimido

- **GIVEN** uma execução longa sem mudança de estado
- **WHEN** o intervalo de feedback passa várias vezes
- **THEN** no máximo uma mensagem de progresso é enviada por intervalo
- **AND** mensagens idênticas consecutivas não são reenviadas
