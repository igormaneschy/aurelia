# runtime-operations Specification

## Purpose
Define reliable runtime operations for bridge event streaming, configuration
persistence, and structured startup logging.

## Requirements

### Requirement: Bridge event proxies stop on cancellation

O proxy de eventos do bridge e o drain de erro SHALL terminar quando o contexto
da query for cancelado, mesmo que o canal de origem nunca feche e o consumidor
deixe de ler. O canal de saída SHALL ser fechado na terminação.

#### Scenario: Source channel never closes

- **WHEN** o contexto da query é cancelado enquanto o canal de origem do bridge
  continua aberto sem eventos
- **THEN** o proxy termina, fecha o canal de saída e não deixa goroutine
  bloqueada

#### Scenario: Consumer stops reading

- **WHEN** o consumidor deixa de ler o canal de saída e o contexto é cancelado
- **THEN** o proxy deixa de tentar entregar eventos e termina

#### Scenario: Error drain stops on cancellation

- **WHEN** o bridge emite um evento de erro terminal e o canal de origem nunca
  fecha
- **THEN** o drain de erro termina com o cancelamento do contexto em vez de
  bloquear para sempre

### Requirement: Config writes are atomic

A gravação do ficheiro de configuração SHALL usar um ficheiro temporário no
mesmo diretório e um rename atómico, mantendo as permissões 0600. Um leitor
concorrente SHALL ver a versão antiga ou a nova, nunca um JSON parcial. `Load`
SHALL NOT regravar um ficheiro já normalizado.

#### Scenario: Concurrent reader during write

- **WHEN** outro processo lê o ficheiro enquanto a configuração está a ser
  gravada
- **THEN** o leitor vê o conteúdo antigo ou o novo, e o JSON permanece válido

#### Scenario: Normalized file is not rewritten

- **WHEN** `Load` lê um ficheiro que já contém os valores normalizados
- **THEN** o ficheiro não é reescrito e o `mtime` não muda

### Requirement: Logging uses the configured format from bootstrap

Depois de a configuração ser carregada, o daemon SHALL inicializar o logger
estruturado antes de emitir os restantes logs de bootstrap. As chamadas legacy
do pacote `log` SHALL ser encaminhadas para o handler slog configurado.

#### Scenario: JSON format applies to bootstrap logs

- **WHEN** a configuração pede `log_format=json`
- **THEN** os logs de bootstrap após o carregamento da configuração, incluindo
  linhas legacy de `log`, aparecem como JSON com o nível configurado

#### Scenario: Invalid format falls back

- **WHEN** a configuração contém um `log_format` inválido
- **THEN** o logger usa texto e regista o fallback, sem bloquear o arranque

### Requirement: User-facing errors do not expose raw provider details

Quando um erro do provider não é classificado numa categoria conhecida, a
mensagem devolvida por `TranslateError` SHALL ser genérica e SHALL NOT incluir o
texto cru do erro. O erro cru SHALL ser registado no servidor com redacção de
segredos. Categorias conhecidas SHALL manter mensagens acionáveis.

#### Scenario: Unknown error is generic

- **WHEN** um erro do provider não corresponde a nenhuma categoria conhecida
- **THEN** a mensagem ao utilizador é genérica e não contém o texto cru do erro

#### Scenario: Known error keeps its actionable message

- **WHEN** um erro corresponde a autenticação, modelo, contexto ou transporte
- **THEN** a mensagem mantém a orientação específica da categoria

#### Scenario: Raw error is logged server-side

- **WHEN** um erro não retryable é traduzido para o utilizador
- **THEN** o erro cru redigido é registado no log do servidor para diagnóstico

### Requirement: Runlog retention is enforced periodically

O daemon SHALL aplicar o prune de retenção do runlog no arranque e depois
periodicamente, enquanto a retenção estiver configurada. Runs `running` e runs
dentro da janela de retenção SHALL ser preservados. Retenção 0 SHALL desativar
o prune automático.

#### Scenario: Long-running daemon prunes old terminal runs

- **WHEN** o daemon está em execução há mais de um intervalo de prune e existem
  runs terminais fora da janela de retenção
- **THEN** esses runs e os respetivos eventos são removidos sem reiniciar o
  daemon

#### Scenario: Running and recent runs are preserved

- **WHEN** o prune corre e existe um run `running` antigo ou um run terminal
  dentro da janela
- **THEN** ambos permanecem no runlog

#### Scenario: Retention disabled

- **WHEN** a retenção está configurada como 0
- **THEN** nenhum prune automático é agendado

### Requirement: Terminal bridge errors are sanitized

Quando um evento terminal de erro do bridge é apresentado ao utilizador, a
mensagem SHALL omitir o texto cru do provider. O daemon SHALL registar o erro
cru redigido para diagnóstico. Categorias conhecidas SHALL manter uma mensagem
segura e acionável.

#### Scenario: Unknown terminal error is generic

- **WHEN** o bridge devolve um erro terminal que não corresponde a nenhuma
  categoria conhecida
- **THEN** o chat mostra uma mensagem genérica e não contém o texto cru, JSON ou
  detalhe interno do provider

#### Scenario: Known terminal error keeps guidance

- **WHEN** o erro terminal corresponde a auth, transitório, modelo, contexto ou
  transporte
- **THEN** o chat mostra a mensagem segura da categoria, sem interpolar o texto
  cru

#### Scenario: Raw error stays in the journal

- **WHEN** o erro terminal é apresentado ao utilizador
- **THEN** o erro cru redigido continua registado no journal e no runlog para
  diagnóstico
