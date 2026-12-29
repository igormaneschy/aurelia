## Contexto verificado

Leitura do código em 29/12/2026, sem executar produção.

- Política atual de cron para `mcp`: `bridge/index.ts:2138-2220`. A função `evaluateCronMCPPolicy` (2165-2220) confere só `server`, `connect`, `instructions`, bloqueia `action` e `cancelTask`, e aceita qualquer `tool` quando `server` está concedido.
- Campos do `mcp` no adaptador 7.0.1: `pi-mcp-adapter/index.ts:2734-2760`. `extract` existe só com extração configurada (`index.ts:2743`, erro em `:2912-2916`).
- Grant: `internal/cron/approval_tools.go:50-68` (grant MCP e `AllowedMCPServers`), `internal/cron/mcp_config.go:41-88` (`resolveMCPGrant`, hash das entradas concedidas), `internal/cron/mcp_servers.go:14-45` (normalização; curinga exclusivo).
- Armazenamento: `internal/cron/store_jobs.go:27,42,99` (coluna `mcp_servers`, `encodeMCPServers`).
- Fingerprint da definição: `internal/cron/approval_fingerprint.go:13-44` (inclui `mcp_servers` como lista JSON).
- Fingerprint do request: `internal/cron/approval_request.go:31-60` (copia `Security`, inclui `DisallowedTools`).
- Cartão: `internal/telegram/cron_approval.go:42-44` (linha "Servidores MCP" com hash curto); texto fixo em `:50`.
- Prompt: `internal/cron/runtime.go:538-548` (`buildMCPInstructions`).
- Flags: `internal/telegram/cron_handlers.go:126-136` (`--mcp-server`, `--mcp-servers`).
- Grant de agente: `internal/agents/types.go:10` e `cmd/aurelia/app.go:1043-1053` (chaves de `mcp_servers`).
- Decisão de base: `decisions/cron-autorizacao-humana-vinculada.md` (ai-memory): o grant vincula-se a `definition_hash` e `policy_hash`; ampliar ferramentas exige nova revisão.

## D1. Forma do grant

`server-a/<ferramenta>`, com `/` como único separador. Servidor: `^[A-Za-z0-9_-]+` (`translatePiMcpServer`, `config.ts:1388`). Ferramenta: `^[A-Za-z0-9_.-]+$`, sem `*`. Motivo: é o formato que cabe na lista atual sem migração e não colide com nomes de servidor.

## D2. Armazenamento e fingerprint

- Mesma lista `mcp_servers`. Grants por ferramenta ficam como strings `servidor/ferramenta` nela.
- Fingerprint da definição: a lista já entra no JSON. Grants só de servidor produzem o mesmo JSON de hoje, então o hash fica **byte-idêntico**. Teste de regressão com hash gravado antes da mudança.
- Fingerprint do request: campo novo `allowed_mcp_tools` com `omitempty`. Ausente quando não há grant por ferramenta, então o JSON do request não muda. Tipo de `map[string][]string`, no contexto de segurança do bridge (struct a confirmar em `internal/bridge`).
- Jobs existentes com grant só de servidor: nenhum hash muda. Isso precisa de teste, não de suposição.

## D3. Política no bridge

Uma função nova `evaluateCronMCPCall` em `bridge/cron-mcp-policy.ts`, chamada por `evaluateCronMCPPolicy`. Regras, em ordem:

1. `toolName` tem de ser `mcp` (já é).
2. As chaves de `input` devem estar em `{tool, server, args}`. Qualquer outra chave bloqueia (negar por padrão).
3. `tool` é obrigatório, string não vazia, sem `trim`, sem normalização.
4. `server` é obrigatório e tem de estar no grant (`allowed_mcp_servers`).
5. Se o servidor tem grant por ferramenta, `tool` tem de ser **igual, byte a byte**, a uma ferramenta concedida para ele. Se o servidor tem grant de servidor inteiro, a ferramenta é livre (comportamento atual).
6. `args` é dado: string JSON ou objeto. Não é lido como roteamento. (Verificar com o log do servidor falso que nenhuma chave dentro de `args` causa outra chamada; hoje não confirmado.)
7. Qualquer outra forma bloqueia: sem `tool`, com `connect`, `describe`, `search`, `instructions`, `extract`, `action`, `url`, `target`, `cancelTask` ou campos de busca.

Consequência: o bloqueio de `action` e `cancelTask` que já existe passa a ser um caso da regra 2.

## D4. Campos do `mcp` (adaptador 7.0.1, `index.ts:2734-2760`)

| Campo | Pode causar chamada ao servidor? | Decisão |
|---|---|---|
| `tool` | Sim: chama a ferramenta | Permitido só com grant exato e `server` |
| `args` | Não: é o argumento da chamada | Permitido com `tool`; tratado como dado |
| `server` | Sim, junto com `tool` | Obrigatório e concedido |
| `extract` | Resultado passa por extração (só com extração configurada) | Negado |
| `connect` | Sim: conecta e lista | Negado |
| `describe` | Não verificado se conecta | Negado por precaução |
| `instructions` | Não verificado se conecta | Negado |
| `search` | Enumera ferramentas, inclusive de outros servidores | Negado |
| `searchMode`, `regex`, `includeSchemas`, `limit`, `offset` | Campos da busca | Negados |
| `action` | Sim (install, auth, save-script) | Negado (já era) |
| `url`, `target` | Só com `action: install` | Negados |
| `cancelTask` | Sim: tarefa em segundo plano | Negado (já era) |

Não há campo `list`. Uma chamada sem `tool` e sem outros campos é bloqueada hoje e continua bloqueada.

Ponto para Igor: a regra 2 bloqueia formas que hoje passam (por exemplo `connect` e `describe` de servidores concedidos). Isso muda comportamento de jobs com grant de servidor inteiro, mas não muda nenhum hash. Ver pergunta 2.

## D5. Conflitos (rejeitados na criação e na aprovação)

| Entrada | Resultado |
|---|---|
| `server-a` e `server-a/calendar_list_events` juntos | Recusado: servidor inteiro e ferramenta do mesmo servidor |
| `*` com qualquer `servidor/ferramenta` | Recusado: curinga é exclusivo (já vale para servidores) |
| `server-a/` ou `/calendar_list_events` | Recusado: nome vazio |
| `server-a/calendar/list` (barra na ferramenta) | Recusado: separador só uma vez |
| `server-a/*` | Recusado: sem curinga de ferramenta |
| `desconhecido/calendar_list_events` | Recusado: servidor não configurado (`resolveMCPGrant`) |
| `server-a/calendar_list_events` repetido | Deduplicado (como hoje, `mcp_servers.go:21-45`) |

## D6. Cartão e prompt

- Cartão (`cron_approval.go:42-44`): mantém a linha "Servidores MCP" com o hash. Para cada grant por ferramenta, acrescenta uma linha `  - servidor/ferramenta`. Servidor de grant inteiro aparece como "todas as ferramentas". O texto fixo de `:50` deixa de afirmar que o bridge soma utilitárias web quando elas estão negadas.
- Prompt (`runtime.go:538-548`): lista as ferramentas permitidas e diz para chamar `mcp` com `server` e `tool` exatos. Não substitui a política: o bridge bloqueia de qualquer forma.

## D7. Interação com v0.73.5

- v0.73.5 nega as utilitárias web (`code_search`, `fetch_content`, `get_search_content`) quando o perfil efetivo não concede `WebFetch`. Um job com grant por ferramenta e sem cwd cai nesse caso.
- Restam, num job sem agente e sem cwd: as sete ferramentas `memory_*` de leitura, `find` e `ls` (nomes traduzidos de `Glob` e `LS`). Medido no teste temporário de 29/12/2026.
- **Recomendação:** para jobs com grant por ferramenta, negar também essas ferramentas, deixando só `mcp`. Risco se deixar: o job lê texto não confiável (evento de agenda) e tem acesso à memória do dono; o que ele escreve vai só ao chat do dono, mas pode colocar conteúdo da memória na mensagem. `find`/`ls` listam o diretório do processo do bridge; caminhos sensíveis continuam bloqueados pela política de caminhos.
- Para o piloto: manter a recomendação (só `mcp`) salvo decisão de Igor.

## D8. Testes e gate

- **Tabela da política (bridge):** cada forma de D3 e D4, mais tentativas de desvio: nome prefixado `server-a_calendar_list_events` e `leitura_calendar_list_events`, caixa trocada, espaço no fim, `tool` como lista, `server` com espaço, `args` com chave `tool`, campo desconhecido, `server` em maiúscula. Esperado: bloqueado, exceto a forma exata permitida.
- **Go:** parse e validação dos conflitos de D5; `resolveMCPGrant` com grant por ferramenta; hash de grant de servidor inteiro igual ao valor gravado antes da mudança.
- **Fingerprint:** definição com grant só de servidor produz o mesmo hash de antes; com grant por ferramenta, o hash muda; request sem grant por ferramenta não ganha o campo.
- **Cartão e prompt:** texto com uma linha por ferramenta; prompt lista as ferramentas permitidas.
- **Gate com servidor falso:** cada entrada com o próprio arquivo de log (o log compartilhado do teste anterior não identificava a entrada). Chamadas de escrita são recusadas pelo bridge antes do adaptador; o log do servidor não pode registrar nenhuma delas. Uma leitura permitida aparece no log. Nunca enviar nome de escrita a servidor real.

## Tamanho estimado (produção, sem testes)

| Arquivo | Linhas |
|---|---|
| `bridge/cron-mcp-policy.ts` (novo) | ~110 |
| `bridge/index.ts` (chamada, remoção do bloco atual) | ~-30 / +8 |
| `internal/cron/mcp_servers.go` (parse e conflitos) | ~45 |
| `internal/cron/mcp_config.go` (resolução por ferramenta) | ~25 |
| `internal/telegram/cron_approval.go` (cartão) | ~20 |
| `internal/cron/runtime.go` (prompt) | ~15 |
| `internal/bridge` (campo do contexto) | ~10 |
| `internal/telegram/cron_handlers.go` (flags e uso) | ~10 |
| Total | ~205 |

Nenhum arquivo passa de 500 linhas por esta mudança; `bridge/index.ts` continua grande e não cresce.

## Perguntas abertas para Igor

1. Jobs com grant por ferramenta rodam só com `mcp` (sem memória, `find`, `ls`)? Recomendado: sim.
2. Negar `connect`, `describe`, `search` e `instructions` também para jobs com grant de servidor inteiro? Recomendado: sim; muda comportamento, não hash.
3. Restrição de calendário `primary`: fica no prompt, sem enforcement. Aceitar esse limite para o piloto?

## Correções de 2026-12-29 (prevalecem sobre o texto acima)

Decisões de Igor, aplicadas na implementação:

1. **Job com grant por ferramenta roda só com `mcp`** (`AllowedTools = ["mcp"]`). Sem leituras de memória, `find`, `ls` nem outra ferramenta. O cartão diz isso. Web continua negada.
2. **Grant de servidor inteiro não muda:** mesmos campos aceitos, mesmo comportamento, mesmo hash de definição e de request. Os valores golden são de `stable/0.73.5` e estão em `internal/cron/mcp_tool_grants_test.go`.
3. **`describe`:** aceito só com `server` e o nome exato concedido. `executeDescribe` resolve o alvo dentro do servidor (`proxy-modes.ts:763-781`) e devolve a descrição e o schema da ferramenta casada, sem chamá-la. `executeGuardedDescribe` (`proxy-modes.ts:964-977`) acrescenta a assinatura de executor, que conecta só servidores executor (`proxy-modes.ts:861-870`). `describe` sem `server` busca em todos os servidores e é negado.
4. **Calendário principal:** continua regra do prompt, registrada como limite. O grant não olha argumentos.
5. **Cache frio ou vencido:** `executeCall` chama `lazyConnect` no ramo de chamada (`proxy-modes.ts:1509`) antes de resolver a ferramenta. A verificação é feita no gate com servidor falso; ver o relatório da implementação.
6. **Forma do nome em `tool`:** o adaptador casa, dentro do servidor, o nome exato (`tool.name` ou `originalName`) e o nome completo `server-a_<ferramenta>` (`proxy-modes.ts:197-221`, precedência 0). O bridge aceita só essas duas formas, byte a byte. O prompt manda o nome cru.

**Resíduo conhecido:** o casamento normalizado de hífen (`proxy-modes.ts:212-215`) pode resolver um nome concedido que não existe exatamente no servidor para outra ferramenta cujo nome tem hífen, no mesmo servidor. O gate testa esse caso.

## Correções da revisão independente (2026-12-29)

**Forma do `tool`: só o nome cru.** O adaptador resolve primeiro o nome exibido (`proxy-modes.ts:208-209`) e depois o nome original (`proxy-modes.ts:210-211`). O bridge aceita só o nome cru concedido, byte a byte. Não aceita `<servidor>_<ferramenta>`. O mesmo vale para `describe`.

**Prefixos de exibição (`types.ts`).** O nome exibido é `joinToolName(name, servidor, modo)` (`types.ts:978-985`): com o modo `server` vira `<servidor>_<nome>`, e se o nome original já começa com `<servidor>_` ele é mantido como está. `getServerPrefix` (`types.ts:944-956`) deriva os modos:
- `server`: o nome do servidor (`sanitizeServerPrefix` mantém letras, dígitos, `_` e `-`).
- `short`: o nome do servidor sem `-?mcp` final; vazio vira `mcp`.
- `mcp`: `mcp__` + nome do servidor.
- `none`: sem prefixo; o nome exibido é o próprio nome, com `.` trocado por `_`.

Nomes com 64 caracteres ou mais são cortados e recebem um hash de 8 hex (`types.ts:963-972`). Um nome exibido nessa forma tem exatamente 64 caracteres.

**Regra no Go (`validateMCPGrantEntry`).** A parte `tool` é recusada quando:
- começa com `<prefixo>_` para algum prefixo derivado do nome do servidor (modos `server`, `short` e `mcp`), porque pode ser igual ao nome exibido de outra ferramenta;
- tem 64 caracteres ou mais, porque o nome exibido cortado com hash também tem 64.

O nome do servidor também é recusado quando é uma chave do protótipo de objetos (`__proto__`, `constructor`, `toString` e as demais), em qualquer grant.

**Limites documentados (não resolvidos aqui):**
1. Modo `none` e `toolPrefix` personalizado (global em `mcp-adapter.json` ou por entrada): o prefixo muda e não é coberto pela regra acima. Essa configuração está fora do hash de aprovação, porque o hash cobre a entrada do `mcp.json`, não as configurações globais do adaptador.
2. Colisão de nomes exibidos: quando duas ferramentas do mesmo servidor têm o mesmo nome exibido, o adaptador exclui as duas (`resolveUniqueNameOwnership`, `types.ts:1013-1029`). Observado no gate com um servidor fake que expõe `x` e `twin_x`: nenhuma das duas resolve. Isso depende do servidor e não é conhecido na aprovação.
3. Fallback de hífen e underscore (`proxy-modes.ts:212-215`): só vale quando não há casamento exato. Um nome concedido que não existe no servidor pode resolver para uma ferramenta cujo nome tem hífen no mesmo servidor. Não consultei servidores reais; a regra acima impede o caso em que o nome concedido é um nome exibido de outra ferramenta, mas não o caso com hífen.

**Memória admin.** Um job com grant por ferramenta não pode ter `--allow-memory-admin`: a recusa é feita na criação (`CreateJob`) e na montagem do request (`applyCronCapabilityGrant`). Motivo: o job roda só com `mcp`, então a flag não teria efeito, e o cartão mostraria um direito que o job não usa. Jobs com grant por servidor não mudam.

**Grant corrompido.** Um `mcp_servers` que não decodifica vira "sem grant" (`store_scan.go:42-50`): sem `mcp` no request e com aprovação que deixa de casar, nunca com servidor inteiro.

**Cartão.** O aviso é escolhido antes da formatação (argumento do `fmt.Sprintf`), e não substituído no texto final; um prompt que cita o aviso não é alterado.

## Limites (segunda rodada, 2026-12-29)

1. **Servidor cujos nomes de ferramenta já começam com o próprio nome** (`server-a_*`) só pode ser concedido inteiro. Um grant por ferramenta desse servidor colide com o nome exibido de outra ferramenta, e a aprovação não vê os nomes crus do servidor vivo.
2. **Fallback de `-` e `_`** (`proxy-modes.ts:212-215`): se uma ferramenta concedida deixa de existir no servidor e outra ferramenta difere dela só por `-` ou `_`, o adaptador pode executar essa outra. O Go refusa grants cujo nome, comparado com `-` e `_` iguais, começa com o prefixo de exibição; o caso de ferramenta ausente não é coberto.
3. **`toolPrefix` global** (em `mcp-adapter.json`) fica fora do hash de aprovação. O hash cobre o `toolPrefix` dentro da entrada do `mcp.json`.
