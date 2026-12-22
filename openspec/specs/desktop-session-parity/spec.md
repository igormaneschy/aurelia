# desktop-session-parity Specification

## Purpose

Garante que o Desktop usa a identidade canónica da persona e que os avisos
de sessão interrompida respeitam a fronteira entre o Telegram e as superfícies
locais.

## Requirements

### Requirement: Desktop uses the canonical persona identity

O cliente Desktop SHALL usar o `PersonaUserID` canónico resolvido pelo daemon em
todas as listagens e leituras de sessão, em vez de `os.Getuid()`. Quando não
existe persona configurada, SHALL usar o fallback local documentado.

#### Scenario: Listing uses the persona identity

- **WHEN** o Desktop pede a lista de sessões com uma persona configurada
- **THEN** o histórico e os metadados são lidos com o mesmo `UserID` usado pelo
  pipeline e pelo Telegram

#### Scenario: No persona falls back to the local user

- **WHEN** não existe `PersonaUserID` configurado
- **THEN** o Desktop usa o fallback local (`os.Getuid()`) sem falhar

### Requirement: Interrupted-session notices respect surface boundaries

O aviso de retoma do Telegram SHALL NOT enviar para IDs locais (TUI/Desktop,
negativos). O Desktop SHALL expor o estado frio/interrompido da sessão
seleccionada e mostrar um aviso informativo, sem retomar automaticamente.

#### Scenario: Telegram skips local IDs

- **WHEN** o daemon reinicia com sessões locais frias no store
- **THEN** o aviso de retoma só é enviado para chats do Telegram (IDs positivos)

#### Scenario: Desktop shows a cold-session notice

- **WHEN** o utilizador selecciona no Desktop uma sessão com `session_file` e
  sem execução activa
- **THEN** o Desktop mostra um aviso de sessão interrompida/fria
- **AND** não inicia uma retoma automática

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

### Requirement: Rune reconnect invalidates cached daemon state

Ao reconectar, o Rune SHALL invalidar ou refrescar caches derivados do daemon (sessões, histórico, projeto, continuidade, arquivos, cron e modelos) e reconciliar execuções ativas via lista e attach sem duplicar stream nem iniciar outro turno; rascunhos e filas locais permanecem preservados.

#### Scenario: Reconnect refreshes server-owned data
- **WHEN** o usuário reconecta ao daemon depois de uma queda
- **THEN** dados derivados do daemon são recarregados e entradas antigas de projeto, continuidade, arquivos, cron ou modelos não permanecem exibidas

#### Scenario: Active run is attached once
- **WHEN** a reconexão encontra uma execução ainda ativa no daemon
- **THEN** o Rune reata a execução uma única vez pela última sequência observada sem reenviar o pedido

### Requirement: Stale Rune events cannot affect a newer run or item

Eventos IPC de uma conexão, execução ou item anteriores SHALL ser ignorados — incluindo eventos de estado de conexão (`Conn`) com epoch anterior ao epoch atual, que SHALL NOT sobrescrever estado ou aviso de conexão mais novos; cancelamento ou falha SHALL afetar apenas o run e o item correspondentes e SHALL NOT limpar, editar ou finalizar execução, rascunho ou fila mais novos.

#### Scenario: Late event from old generation
- **WHEN** um chunk ou falha de uma execução antiga chega depois de um novo envio ou edição
- **THEN** o evento é descartado sem alterar o transcript, o rascunho ou o item ativo novo

#### Scenario: Late cancel without correlation
- **WHEN** uma confirmação de cancelamento antiga chega sem run ou item correspondente à execução atual
- **THEN** a execução atual, sua fila e seu transcript não são encerrados nem alterados

#### Scenario: Failure scoped to its item
- **WHEN** uma falha corresponde ao item ativo da sessão
- **THEN** apenas esse item é marcado como falho, a fila dessa sessão pausa e o rascunho de retry pertence a essa sessão

#### Scenario: Stale offline does not overwrite newer online
- **WHEN** um evento de conexão com epoch anterior e `online=false` chega depois de um epoch mais novo já ter estabelecido `online=true`
- **THEN** a conexão permanece online e nenhum aviso de offline obsoleto é criado

#### Scenario: Stale offline during pending reconnect keeps connecting
- **WHEN** uma reconexão está pendente (mesmo epoch, `reconnect_pending`) e um evento offline da conexão anterior chega
- **THEN** o estado permanece `Connecting` e o evento é descartado

#### Scenario: Same-epoch offline without pending still applies
- **WHEN** um evento offline com o epoch atual chega sem reconexão pendente
- **THEN** o estado passa a offline com o erro reportado (caminho legítimo de queda de conexão)

### Requirement: Rune state decomposition preserves session behavior

A separação das responsabilidades de estado do Rune SHALL preservar o comportamento observável de sessões, histórico, fila, streaming, cancelamento, reconexão, notificações, arquivos e downloads, sem alterar o protocolo IPC ou o estado persistido.

#### Scenario: Event categories produce equivalent state and jobs
- **WHEN** eventos de sessão, histórico, streaming, fila, arquivos, comandos ou downloads são aplicados
- **THEN** o estado resultante e os jobs retornados são os mesmos do comportamento anterior à separação

#### Scenario: Session and queue regressions remain green
- **WHEN** os cenários de troca de sessão, fila, cancelamento confirmado, reconexão com attach e cartões de arquivo são executados
- **THEN** todos mantêm o resultado observável anterior sem duplicar execuções ou mensagens
