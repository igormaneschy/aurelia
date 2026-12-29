## Owner

- `internal/cron`: detecção (trigger de definição, `discardMismatchedApproval`, `revokeApprovedCwdGrant`), fila e entrega.
- `internal/telegram`: apenas o envio de texto simples (`cronNoticeSender`).

## Detecção

Uma linha é inserida em `cron_approval_notices` somente quando uma aprovação existente deixa de valer:

- Edição de definição: o trigger `cron_job_definition_invalidates_approval` insere a linha no mesmo comando em que apaga a aprovação, e só se ela existia. Bancos antigos recebem o corpo novo ao abrir, pela rotina `replaceTriggerIfStale`.
- Mudança de política: `discardMismatchedApproval` insere a linha na mesma transação do DELETE, só quando uma linha foi apagada. O DELETE casa apenas a definição atual com outra política, então não remove uma aprovação concorrente válida; por isso não há guarda de revisão.
- Revogação definitiva de cwd: `revokeApprovedCwdGrant` insere na mesma transação, só quando apagou a linha.
- Sem linha de aprovação (nunca aprovado ou revogado pelo dono): nada é inserido. A loja não distingue os dois, e não precisa.
- Falha transitória de cwd não toca na aprovação: nada é inserido.

Uma aprovação salva apaga a linha de aviso na mesma transação. Assim a reaprovação encerra o aviso pendente, e uma nova invalidação gera outro.

## Entrega

- Seleção: somente avisos com `sent_at` nulo, cujo job está ativo e devido (`active = 1` e `next_run_at <= agora`, mesma forma da fila do agendador), e cujo backoff já passou. Sem esse filtro, avisos de jobs inativos bloqueariam o limite de lote.
- Poller próprio, com o mesmo intervalo dos cartões; não é o agendador. Timeout de envio de 10 s; `recover` no poll.
- Backoff: 1 min dobrando, teto de 1 h. A função de atraso para no teto antes de deslocar bits, então não transborda.
- Sem desistência: a linha só sai da fila com envio, aprovação ou exclusão do job. Log na primeira falha e em cada nova tentativa no teto.
- Destino: `cardDestinationFor`, o mesmo critério dos cartões de ativação. Após 3 falhas, a conversa privada do dono.

## Cartões de ativação

Cartões são criados só na criação do job, e a aprovação apaga o cartão na mesma transação. Um job tem cartão (pendente, sem aprovação) ou aviso (aprovado e depois invalidado), nunca os dois. Coberto por teste.

## Limites

- Rebaixar para binário anterior restaura o gatilho antigo: notificações de edição deixam de ser geradas até o binário novo voltar a abrir o banco.
- Job recorrente vencido, aprovado horas depois, roda uma vez no próximo tick (até 15 s). As execuções perdidas não são repostas; a próxima é calculada a partir do fim desta execução.
- Notificações ficam pendentes enquanto o job está inativo.
- Em grupo, o botão de revisão é "Revisar no privado"; o texto diz "Revisar".

## Pendências

- Encerramento: o poller de avisos não é aguardado no desligamento, ao contrário do poller de cartões. Aguardá-lo exige um campo novo em `app` e um segundo canal; fica para depois.
- Envio real no Telegram não foi validado em grupo ou privado; só o adaptador tem teste com transporte falso.
