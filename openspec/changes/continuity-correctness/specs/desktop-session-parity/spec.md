# Spec Delta

## ADDED Requirements

### Requirement: Rune reconnect invalidates cached daemon state

Ao reconectar, o Rune SHALL invalidar ou refrescar caches derivados do daemon (sessões, histórico, projeto, continuidade, arquivos, cron e modelos) e reconciliar execuções ativas via lista e attach sem duplicar stream nem iniciar outro turno; rascunhos e filas locais permanecem preservados.

#### Scenario: Reconnect refreshes server-owned data
- **WHEN** o usuário reconecta ao daemon depois de uma queda
- **THEN** dados derivados do daemon são recarregados e entradas antigas de projeto, continuidade, arquivos, cron ou modelos não permanecem exibidas

#### Scenario: Active run is attached once
- **WHEN** a reconexão encontra uma execução ainda ativa no daemon
- **THEN** o Rune reata a execução uma única vez pela última sequência observada sem reenviar o pedido

### Requirement: Stale Rune events cannot affect a newer run or item

Eventos IPC de uma conexão, execução ou item anteriores SHALL ser ignorados; cancelamento ou falha SHALL afetar apenas o run e o item correspondentes e SHALL NOT limpar, editar ou finalizar execução, rascunho ou fila mais novos.

#### Scenario: Late event from old generation
- **WHEN** um chunk ou falha de uma execução antiga chega depois de um novo envio ou edição
- **THEN** o evento é descartado sem alterar o transcript, o rascunho ou o item ativo novo

#### Scenario: Late cancel without correlation
- **WHEN** uma confirmação de cancelamento antiga chega sem run ou item correspondente à execução atual
- **THEN** a execução atual, sua fila e seu transcript não são encerrados nem alterados

#### Scenario: Failure scoped to its item
- **WHEN** uma falha corresponde ao item ativo da sessão
- **THEN** apenas esse item é marcado como falho, a fila dessa sessão pausa e o rascunho de retry pertence a essa sessão