# Spec Delta: desktop-session-parity

## MODIFIED Requirements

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
