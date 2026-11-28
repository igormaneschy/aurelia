## Why

A aprovação humana do cron (AUR-028, v0.56.0) fechou o caminho de autorização, mas o runtime ainda tem falhas de robustez e isolamento: um erro de persistência aborta todo o lote de jobs devidos, uma falha de entrega reescreve uma execução bem-sucedida como falha, a resolução de prefixo de ID ignora o dono, e o cancelamento pode deixar uma execução órfã no bridge. Esses modos de falha afetam a operação diária e a garantia de que um job pertence a um único dono.

## What Changes

- Isolar falhas de persistência por job: um erro ao gravar a execução ou o estado de um job não impede o processamento dos demais jobs devidos; o scheduler registra o erro e continua, devolvendo um resumo agregado no fim.
- Separar o resultado da execução do resultado da entrega: sucesso de execução permanece sucesso mesmo se a entrega falhar; a falha de entrega é registrada e visível, e um job sem destino (chat 0) é explicitamente “sem entrega”, não uma falha de execução.
- Escopar a resolução de prefixo de ID por dono nas operações destrutivas e de pausa/retomada, incluindo o CLI; um prefixo não pode resolver ou alterar job de outro owner.
- Garantir limpeza best-effort do pedido pendente no bridge quando a execução de cron é cancelada, evitando execução órfã.
- Verificar e testar que um cwd efetivo inválido após a aprovação falha fechado (job pendente), em vez de degradar silenciosamente para read-only.
- Fora do escopo desta slice: concorrência limitada (AUR-024), starvation de prioridade (AUR-026), contrato de retry/liveness do cron (AUR-027) e os itens operacionais/bridge AUR-033–AUR-041. Ficam para follow-ups depois de medição ou decisão.

## Capabilities

### New Capabilities

- `cron-runtime-resilience`: comportamento observável do scheduler e do runtime de cron em falhas parciais, separação entre execução e entrega, isolamento por dono na identificação de jobs, cancelamento sem órfãos e fail-closed de cwd inválido.

### Modified Capabilities

- `cron-execution-authorization`: a resolução de job por prefixo passa a ser escopada ao dono, preservando a garantia de que uma aprovação e uma operação só alcançam o job do owner autenticado.

## Impact

`internal/cron/scheduler.go`, `delivery.go`, `store_jobs.go`, `service.go`, `runtime.go`, `cmd/aurelia/cron_cli.go`, handlers do Telegram e `internal/bridge/bridge.go`. O schema de `cron_executions` pode ganhar estado/erro de entrega separados, com migração compatível. Testes novos de lote, entrega, owner scoping, cancelamento e cwd inválido; atualização de `REVIEW_2026_11.md` e documentação operacional.
