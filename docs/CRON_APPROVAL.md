# Cron: revisão e autorização

> O fluxo de aprovação entrou no daemon em v0.56.0. A resiliência do runtime
> de cron (entrega separada, cancelamento sem órfãos e cwd inválido fail-closed)
> entrou em v0.57.0.

Jobs do cron precisam de revisão antes da execução. O diretório `--cwd`, o
conteúdo do prompt, um perfil de agente ou argumentos do CLI não são aprovação.
Jobs existentes também precisam ser revisados novamente.

1. Crie o job pelo Telegram ou pelo CLI. Guarde o ID completo. Jobs criados
   pelo CLI precisam de `--owner-user-id` ou de um dono padrão configurado;
   sem dono, o job não pode ser revisado e não é criado.
2. Em conversa **privada** com o bot, envie `/cron review <id completo>`.
3. Confira tarefa, horário/fuso, destinatário, diretório, modelo/provider e
   permissões antes de pressionar o botão. A confirmação expira em cinco
   minutos e só o dono pode aprovar. Alterar a definição, o modelo ou a
   política requer nova revisão.
4. Consulte `/cron list` no Telegram (ou `aurelia cron list` no CLI) para ver
   se existe uma revisão registrada. O sistema verifica novamente a autorização
   no momento da execução; uma revisão registrada não garante que a política
   ainda coincida.
5. Para revogar, envie `/cron revoke <id completo>` em conversa privada. Um
   job pontual que aguardou aprovação pode ser executado logo após a aprovação
   se o horário solicitado já tiver passado.

Agentes com `schedule` definido são registrados no cron pelo daemon e também
exigem revisão: o job recebe o dono padrão configurado
(`default_owner_user_id` ou o primeiro usuário permitido) e aparecem como
`review-pending` no `/cron list`, mas nunca são aprovados automaticamente. Se
não houver dono padrão, o agente não é registrado e um aviso é registrado no log.
Jobs internos sem chat de entrega aparecem na revisão como “sem entrega no
Telegram (job interno)” e continuam exigindo aprovação.

A aprovação vincula a tarefa, o modelo/provider, as permissões efetivas, o
diretório e o destinatário. Persona, prompt do agente e memória global montados
pelo daemon não fazem parte da autorização: mudanças neles não invalidam a
revisão. Já mudanças de modelo/provider, ferramentas, perfil, modo de política,
diretório ou definição do job exigem nova revisão.

O ponto de início da execução é a confirmação transacional do despacho. Pausar
ou revogar **antes** desse ponto impede o despacho; após ele, a execução já em
curso não é cancelada. Uma falha depois desse ponto e antes do envio ao bridge
pode provocar uma nova tentativa; operações externas não têm garantia de
execução exatamente uma vez.

Jobs de cron podem receber um grant explícito de MCP por servidor. Sem
`mcp_servers`, o proxy `mcp` continua negado. Com a lista, a revisão mostra os
servidores resolvidos e o hash da configuração; toda chamada `mcp` precisa
nomear um servidor permitido. Ações mutáveis do gateway (install, auth,
save-script) e scripts (`mcp__script__*`) ficam bloqueadas. Sem `WebFetch` concedido, o bridge recebe `code_search`, `fetch_content` e `get_search_content` negadas. A regra depende só de `WebFetch`: um job com `WebSearch` concedido e sem `WebFetch` mantém `WebSearch`. Com `WebFetch`, essas três ficam disponíveis e têm acesso à rede. Não conceder web não quer dizer sem rede: grant MCP e Bash também acessam a rede. A linha `Rede:` da revisão lista as ferramentas web que o job tem de fato; quando há grant MCP ou Bash, ela diz que esses também acessam a rede.

O grant MCP pode ser por servidor ou por ferramenta. Um grant `server-a` aprova todas as
tools que ele expõe. Um grant `server-a/tool-name` aprova só essa tool: o job roda somente
com o gateway `mcp` (sem memória, `find`, `ls` nem outras ferramentas), e o bridge aceita só
chamadas com `server` e `tool` exatos, pelo nome cru concedido; o nome com prefixo do servidor não é aceito, porque o adaptador resolve primeiro o nome exibido. Outras
formas, outros nomes e campos desconhecidos são bloqueados. Um servidor não pode ser concedido
inteiro e por ferramenta ao mesmo tempo; a criação recusa a combinação. A restrição a um
calendário específico é só regra do prompt: o grant não olha argumentos.

Limites do grant por ferramenta: (1) um servidor cujos nomes de ferramenta já começam com o próprio nome só pode ser concedido inteiro (`server-a`), porque o nome exibido colide com o de outra ferramenta; (2) se uma ferramenta concedida deixar de existir no servidor e outra ferramenta diferir dela só por `-` ou `_`, o adaptador pode executar essa outra (ele troca `-` por `_`; `.` não é normalizado e não entra); (3) um `toolPrefix` definido globalmente fica fora do hash de aprovação; só o `toolPrefix` dentro da entrada do `mcp.json` está coberto.

O grant MCP por servidor O hash cobre os entries dos servidores permitidos no `mcp.json`; mudar
qualquer um deles invalida a aprovação. Aprovações gravadas antes desta versão
são descartadas na primeira abertura do store e todos os jobs voltam a
`review-pending`. Memory admin exige o perfil `privileged` e
`--allow-memory-admin`; não é herdado só do perfil. O grant MCP pode dar acesso
a credenciais e a conteúdo externo; trate o job como autônomo e revise o
servidor antes de aprovar.

Para criar um job com MCP:

```bash
aurelia cron add "0 8 * * *" "resuma o notebook X" --mcp-server server-a
aurelia cron add "0 8 * * *" "resuma todos os notebooks" --mcp-servers server-a,server-b
aurelia cron add "0 7 * * *" "liste os eventos de hoje" --mcp-server server-a/tool-name
```

No Telegram, as mesmas flags valem para `/cron add` e `/cron once`:
`--mcp-server server-a[/tool-name]` (repetível), `--mcp-servers <a,b>` e
`--allow-memory-admin`. O caminho natural (linguagem livre) não define grant de
MCP; use o comando explícito.

Esta é uma confirmação de produto, não uma barreira contra código malicioso
com acesso local ao daemon ou ao seu banco. O ai-jail do NAS permanece uma
proteção adicional contra acidentes, não um sandbox completo contra código
hostil.

## Menu no Telegram

`/cron` e `/cron list` abrem um menu com botões inline, um por job do owner,
com paginação. O detalhe mostra status, agenda, aprovação, MCP, memory admin,
diretório e prompt. No detalhe:

- Pausar/Retomar.
- Revisar (somente no privado; em grupo o botão orienta a abrir o privado).
- Revogar aprovação (somente no privado, quando aprovado).
- Excluir (pede uma confirmação separada).
- Atualizar, Voltar e Fechar.

O ID completo aparece no detalhe. Os comandos `/cron add` e `/cron once`
continuam sendo a forma de criar jobs. O menu não altera as regras de
aprovação: pausar ou revogar não cancela uma execução já iniciada.

## Execução, entrega e falhas

Cada execução regista dois resultados independentes. O `status` descreve
apenas o run do agente (`running`, `success`, `failed` ou `interrupted`). A entrega é
registada em `delivery_status` (`success`, `failed` ou `skipped`) e
`delivery_error`; uma falha de envio não reescreve uma execução bem-sucedida
como falha, e um job interno sem chat de destino fica com entrega `skipped`.
O `last_status`/`last_error` do job continuam a refletir a execução.

Operações de `delete`, `pause` e `resume` resolvem o ID apenas dentro do dono
autenticado. Um prefixo que só coincide com job de outro dono não é
encontrado, e um prefixo ambíguo dentro do próprio dono é rejeitado.

Se o diretório aprovado desaparecer ou ficar inválido entre a aprovação e o
dispatch, o job não executa em read-only silencioso: o pedido efetivo deixa
de coincidir com o aprovado, o dispatch falha com `ErrApprovalRequired` e o
job permanece pendente de nova revisão.

Quando uma execução é cancelada, o bridge recebe um `CancelRequest`
best-effort para o pedido em voo e a execução é registada como interrompida,
sem ficar órfã.

Até dois jobs devidos podem correr em paralelo; um terceiro espera por um slot.
O mesmo job nunca corre em duplicado: o lock por `jobID` mantém a exclusão.

## Liveness e retry

Antes de preparar, aprovar ou executar um job, o runtime faz um ping ao bridge
com timeout de 30 segundos. Se o ping falhar, o job não executa e a aprovação
não é consumida. Depois do dispatch não há retry automático: falhas ficam
registadas; jobs recorrentes tentam no próximo agendamento e jobs `once` exigem
nova criação/aprovação. Isto evita duplicar efeitos externos de um prompt.

Uma execução é registada como `running` antes do despacho. Se o daemon for
reiniciado ou morto durante o run, o arranque seguinte marca a execução como
`interrupted` antes de o scheduler começar. Um job `once` é desativado e não
volta a correr; um job recorrente mantém o próximo agendamento. O
`last_status`/`last_error` do job refletem o estado interrompido.

## Aviso quando a aprovação deixa de valer

Quando um job devido não pode rodar porque a aprovação que ele tinha deixou de casar, o dono recebe uma mensagem no Telegram:

> Aurelia não executou o job <id>: a aprovação dele deixou de valer. Para revisar, abra /cron na conversa privada comigo, escolha o job e toque em Revisar.

Para um `once` cujo horário já passou, a mensagem diz que o job precisa ser recriado com `/cron once`, porque o horário já não aceita aprovação.

- **Quando é gerado:** quando a definição do job muda, quando a política do grant muda, ou quando o cwd aprovado falha de forma definitiva e o grant é revogado. Não é gerado para job que nunca foi aprovado, para revogação feita pelo próprio dono, nem para falha transitória de cwd.
- **Quando é enviado:** com o job ativo, devido (`next_run_at` já passou) e sem aprovação. Uma edição feita antes da execução prevista espera essa hora; uma reaprovação cancela o aviso pendente.
- **Destino:** o chat e o tópico do job, se o bot ainda aceitar esse grupo; caso contrário, a conversa privada do dono. Após 3 falhas seguidas no grupo, a mensagem vai para a conversa privada.
- **Retentativas:** não há desistência. O intervalo dobra a partir de 1 minuto e para em 1 hora. O log registra a primeira falha e cada nova tentativa no teto. Envio, nova aprovação ou exclusão do job encerram o aviso.
- **Entrega:** pelo menos uma vez. Se o envio der certo mas a gravação do registro falhar ou passar de 5 s, o aviso pode sair de novo.
- **Limites:**
  - Se a gravação do aviso falhar, ou o processo cair entre a remoção da aprovação e a gravação, a aprovação continua removida e o aviso se perde (registrado no log). A remoção nunca é desfeita.
  - Rebaixar para um binário anterior restaura o gatilho antigo; os avisos de edição deixam de ser gerados até o binário novo abrir o banco de novo.
  - Um job recorrente vencido, aprovado horas depois, roda uma vez no próximo tick (até 15 s); as execuções perdidas não são repostas.
  - A migração de cwd roda a cada abertura, mas só grava em job com cwd vazio e `Set cwd to` extraível; se esse job estava aprovado, a aprovação cai pelo gatilho existente e o aviso segue a regra normal.
  - Em grupo, o botão de revisão é "Revisar no privado"; o texto manda para a conversa privada, onde a lista do dono mostra "Revisar" só para os jobs sem aprovação válida que estejam ativos ou com próxima execução; jobs aprovados mostram "Revogar aprovação".
  - Com `toolPrefix` `none`, a checagem de nomes de exibição não se aplica.
  - Se um job for aprovado de novo e invalidado de novo enquanto um aviso ainda está sendo enviado, o segundo aviso pode se perder.
