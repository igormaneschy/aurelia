# Design

## Context

Hoje `scripts/deploy-nas.sh` (67 linhas) envia o binário por `ssh ... cat >` para `~/.aurelia/bin/aurelia.new`, confere só o tamanho, copia o binário anterior para `~/.aurelia/bin/aurelia.pre-deploy-<stamp>` (dentro da pasta protegida), faz `mv`, reinicia e imprime `is-active`. Não há lock, precheck de cron, backup de SQLite, manifest, nem rollback.

Donos: `Makefile` (alvo `deploy`, `NASH`, `NAS_USER`); `scripts/deploy-nas.sh`; `scripts/deploy-guard.sh` (regra de `RunsRunning` reaproveitada, não chamada); `scripts/macos/env-nas.sh` (lê `.env.nas` sem expor segredos); `cmd/aurelia/debug_cli.go` (`debug metrics --json`); `internal/runlog` (`runlog.db`, `run_journal`); `cmd/aurelia/app.go` (`reconcileStaleRuns` marca runs órfãs como `interrupted`); `cron.db` via `resolver.DBPath`. Specs de referência sem mudança: `nas-personal-runtime`, `runtime-operations`.

## Goals / Non-Goals

**Goals**
- Nenhuma escrita no NAS sem evidência válida de runs e cron ociosos e sem estado do alvo conhecido.
- Troca atômica real do binário, sem fallback de cópia seguida de remoção.
- Exclusão real entre deploys e rollbacks, sem depender da existência de arquivos.
- Nenhum comando remoto de remoção; nenhum rollback automático.

**Non-Goals**
- Não mudar cron, runlog, bridge ou aprovações.
- Não executar nada no NAS nesta fase, e não instalar o utilitário de troca no NAS.
- Não assumir que o kernel do NAS suporta RENAME_EXCHANGE; isso é verificado pela sonda do utilitário antes de qualquer uso.
- Não criar backup off-volume (o backup interino do runbook continua).
- Não aposentar `scripts/deploy-guard.sh` sem aprovação.

## Decisions

**D1. Orquestração fina.** `scripts/deploy-nas.sh` coordena as etapas; `scripts/deploy-nas-lib.sh` tem as funções (validação, hash, backup, verificação, manifest); `scripts/rollback-nas.sh` é o caminho manual; o utilitário de troca (D13) faz somente a troca atômica. Cada função tem até 30 linhas e cada arquivo até 300.

**D2. Exclusão por `flock` de sessão, não por arquivo.** A fase mutante inteira roda numa única sessão SSH (`ssh -T <host> sh -s -- <argumentos literais>`, script gerado localmente com caminhos literais). Na primeira linha, o script abre `/tmp/aurelia-deploy.lock` no descritor 9 e executa `flock -n 9`. Se o comando `flock` não existir ou a trava não for obtida, o script sai antes de qualquer escrita. O lock dura enquanto a sessão viver. O arquivo nunca é apagado: existência do arquivo é inerte; só o estado do kernel (`flock`) indica lock ativo. Se a sessão cair, o kernel libera o lock, e o próximo deploy ou rollback o obtém, mas antes reconcilia o estado (D8). O rollback usa o mesmo descritor e a mesma regra. Alternativa rejeitada: `mkdir` como lock, que deixa lock órfão e impede o segundo deploy.

**D3. Transporte transitório em `/tmp`; recuperação permanente no mesmo mount.** O binário é enviado antes da sessão mutante para `/tmp/aurelia-deploy-<id>/aurelia.staged`, onde `<id>` é UTC mais sufixo aleatório gerado localmente e validado por regex. A criação usa `set -C` (noclobber). `/tmp` é só transporte: nunca guarda binário de recuperação, porque é tmpfs e some em reinicialização. Dentro da sessão mutante, o staging é copiado para o **slot permanente** `/home/<nas-user>/backups/aurelia-deploy/slot/aurelia.slot-<id>`, um arquivo novo criado com `set -C`, nunca sobre o alvo, e seu SHA-256 é conferido contra o binário local. O staging nunca fica na pasta da aplicação (`~/.aurelia/bin/`).

**D4. Par de troca no mesmo mount.** Antes de qualquer alteração do alvo, a sessão confere que o slot e o alvo estão no mesmo mount, pelo mount ID (`findmnt -n -o ID -T <caminho>`), não só pelo dispositivo. Mounts diferentes abortam com o alvo intacto e o utilitário de troca não é chamado. O alvo é `/home/<nas-user>/.aurelia/bin/aurelia`. A troca é feita pelo utilitário D13, com `renameat2(RENAME_EXCHANGE)`, e não por `mv`: nenhum passo usa `mv` sobre o alvo, e nenhum passo usa cópia seguida de remoção como substituto.

**D5. Estados do alvo, antes de qualquer troca.** A sessão classifica o alvo a partir de dois registros em `/home/<nas-user>/backups/aurelia-deploy/state/` (fora de `~/.aurelia`) e dos arquivos reais: o **manifest** (id do deploy, SHA do binário instalado, SHA do binário anterior registrado, caminho absoluto do backup independente e estado) e o par de hashes do alvo e do backup independente.
- **conhecido**: o manifest existe; o SHA do binário instalado coincide com o do manifest; o backup independente listado no manifest existe e seu SHA coincide com o do manifest. Só este estado permite deploy normal.
- **legado sem histórico**: há binário no alvo e não há manifest. Permitido somente após backup independente do binário atual com SHA registrado; o manifest novo marca o anterior como `legado-sem-historico`. Rollback para este estado só com aprovação.
- **primeira instalação**: alvo ausente e sem manifest. **Recusada nesta change**: a troca por par exige os dois lados existentes, e não se troca sobre alvo ausente. Instalação inicial, se necessária, exige desenho separado e aprovação.
- **incerto**: manifest ilegível, SHA do instalado diferente do manifest, backup listado ausente ou com SHA divergente, ou staging/slot residual de outro id. Aborta sem escrita.

Após a troca bem-sucedida, o deploy grava o novo manifest e **não compara o SHA instalado com o backup do binário anterior**; binários diferentes são o resultado esperado. O slot passa a conter o binário anterior, que é o backup independente desta rodada.

**D6. Backup consistente, fora da aplicação.** Antes da troca, `sqlite3 -readonly <src> ".backup '<dst>'"` de `cron.db`, `runlog.db` e `project_bindings.db` em `~/.aurelia/data/` (resolver `DBPath`), e de `continuity.db` apenas se existir (nunca criado). Destinos novos em `/home/<nas-user>/backups/aurelia-deploy/<id>/`, com integridade e contagens conferidas contra o banco vivo. Nenhum outro arquivo entra no backup sem nova aprovação.

**D7. Ordem da sessão mutante.** (1) abre e trava o lock; (2) classifica o estado (D5); (3) recheck de runs e cron ociosos; (4) confere SHA do staging e copia para o slot, conferindo SHA do slot; (5) confere mount ID do slot e do alvo (D4); (6) cópias SQLite, integridade e backup independente do binário atual (D6); (7) recheck de runs e cron, imediatamente antes da troca; (8) grava o manifest em `installed-pending-health`; (9) chama o utilitário D13 para RENAME_EXCHANGE entre slot e alvo; (10) confere SHA do alvo e do slot contra o manifest; (11) `systemctl --user restart aurelia.service`; (12) saúde (D9); (13) grava `healthy` ou `unhealthy` no manifest; (14) libera o lock ao sair da sessão. Qualquer falha antes do passo (9) deixa o alvo intacto.

**D8. Interrupção e reconciliação.** O estado `installed-pending-health` no manifest indica que a troca pode ter ocorrido. Na próxima execução, o deploy e o rollback leem o par de hashes (alvo e slot) e classificam o estado (D5). Se o alvo tem o SHA novo e o slot tem o anterior, a troca ocorreu: a execução lê a saúde antes de qualquer escrita. Se o alvo ainda tem o SHA anterior, a troca não ocorreu. Staging residual só é reportado. Nenhuma correção automática.

**D9. Saúde pós-deploy.** Após o restart, saudável só se: `is-active` = `active`; `NRestarts=0`; `InvocationID` diferente da invocação anterior; `MainPID` > 0, daemon identificado pelo inode instalado e SHA de `/proc/<pid>/exe` igual ao binário esperado (no NAS, `MainPID` é `/usr/local/bin/ai-jail`; o wrapper e um único processo com o inode instalado devem pertencer ao mesmo cgroup da unit); `aurelia version` contém a versão esperada como token inteiro (deploy: versão do repo; rollback: versão registrada no manifest); e o marcador do bridge aparece no journal da invocação atual desde o epoch UTC do restart (`--since @<epoch>`). `debug metrics` não entra na saúde.

**D10. Sem rollback automático.** Falha de saúde **nunca** dispara rollback dentro do deploy. A razão: a falha pode coincidir com uma run ou job de cron ativo, e um segundo restart o interromperia. O rollback é um comando separado, iniciado por Igor, que só executa se: o lock foi obtido; `RunsRunning` é zero e válido; a contagem de jobs de cron em execução é zero e válida; o estado é `conhecido` ou `legado-sem-historico` com aprovação; o SHA do backup independente confere com o do manifest; e o utilitário D13 confirma suporte e mesmo mount. Se qualquer condição falhar, recusa e informa o motivo.

**D10.1. Revalidação manual de falso alerta.** Sob aprovação explícita e lock de sessão, o operador pode registrar a saúde confirmada em `<id>.3-revalidated.json` após repetir as verificações de identidade, saúde, inatividade, hashes e contagens. O leitor exige o `<id>.2-unhealthy.json` original e compara todos os campos, exceto o estado e os dois campos adicionais de hora UTC e invocação da revalidação. Qualquer divergência bloqueia a operação. O deploy e o rollback nunca geram essa aprovação automaticamente.

**D11. Rollback só de binário, com troca pelo slot.** `scripts/rollback-nas.sh <backup-dir-absoluto>` faz: copia o backup independente para um slot novo (D3), confere SHA, e chama o utilitário D13 para RENAME_EXCHANGE. Após a troca, o binário que falhou está no slot e é preservado em backup próprio (`<backup-dir>/failed-<id>`, sem sobrescrever o backup independente). Depois reinicia e verifica a saúde (D9). Nenhum banco é restaurado. Falha antes do RENAME_EXCHANGE deixa o alvo intacto. Restauração de dados exige aprovação explícita de Igor com caminho absoluto.

**D12. Sem remoção e caminhos literais.** Nenhum comando remoto usa `rm`, `rsync --delete`, `mv` sobre o alvo ou variáveis para compor caminhos de escrita; o script gerado localmente embute os caminhos absolutos literais, validados (`NAS_USER` por regex, id por regex). Leftovers (staging, slot antigo, lock arquivo inerte, backups antigos) são listados com caminho absoluto e não são limpos.

**D13. Utilitário de troca atômica (novo).** Um pequeno utilitário Linux, fonte no repositório e **não instalado no NAS nesta fase**, expõe um único comando de troca: `<utilitário> swap <slot-absoluto> <alvo-absoluto> <sha-esperado-do-slot> <sha-esperado-do-alvo>`. Ele:
- rejeita caminhos relativos, com variável não expandida ou fora do padrão validado;
- confirma a prova de sonda explícita (`aurelia-swap probe`, operação do operador) para o boot, kernel, SHA da ferramenta e mount atuais, e recusa sem prova válida; deploy e rollback só verificam a prova com `aurelia-swap check` e nunca sondam;
- confere mount ID de slot e alvo, e recusa se diferirem;
- recusa se o alvo estiver ausente;
- confere SHA-256 do slot e do alvo contra os valores informados, antes de trocar;
- executa `renameat2(RENAME_EXCHANGE)` numa única chamada; não tem caminho de cópia nem de remoção;
- retorna código de saída distinto por motivo (sem suporte, mount diferente, alvo ausente, caminho inválido, SHA divergente, falha da chamada).

Suporte a RENAME_EXCHANGE no kernel e no filesystem do NAS **não é presumido**: é comprovado somente pela sonda no NAS, cuja execução exige aprovação de Igor (ver tasks 6). Sem suporte, a change não usa nenhum outro mecanismo de troca.

## Risks / Trade-offs

- **Janela entre o recheck (D7.7) e o restart** → a corrida reduz-se a poucos segundos; `reconcileStaleRuns` marca runs interrompidas. Risco residual aceito, registrado no runbook.
- **`flock` ausente no NAS** → deploy aborta (falha fechada); verificado: presente (Q3).
- **Prova ausente ou inválida** → deploy e rollback recusam. Depois de reiniciar o NAS, execute novamente a sonda explícita.
- **Mesmo volume para backup e slot** → mitigado por estarem fora de `~/.aurelia`; o volume `/home` é compartilhado com a aplicação, aceito no runbook.
- **Sem rollback automático** → recuperação exige operador; trade-off escolhido para não interromper runs.
- **Utilitário novo** → superfície nova para revisão e testes; fica isolado em uma função de troca com códigos de saída explícitos.

## Migration Plan

1. Implementar em `feature/harden-nas-deploy`, começando pelos testes negativos (seção 2 de `tasks.md`) e pelos testes do utilitário com simulação.
2. Validar localmente (`make validate`, testes de shell, `openspec validate`).
3. Sonda de RENAME_EXCHANGE no NAS e instalação do utilitário só após aprovação explícita de Igor.
4. Live no NAS só após aprovação de Igor e, para o A1, após esta change estar aprovada.
5. Para reverter um deploy com falha: `scripts/rollback-nas.sh` com o backup do manifest, sujeito a D10.

## Open Questions

- **Q2 (reaberta e reconciliada pela revisão de 28/12/2026).** `/tmp` é tmpfs (dev 54), e a pasta do binário está em `/home` (dev 64768). O bloqueio antigo por dispositivo deixa de valer: `/tmp` é só transporte, e a recuperação usa o slot no mesmo mount do alvo (mount ID 995 para `/home/maneschy/backups` e `/home/maneschy/.aurelia/bin`, ext4). **Validado em 28/12/2026:** a sonda da tarefa 6.0 comprovou `RENAME_EXCHANGE` no mount 995.
  - Verificado (leitura): `sqlite3` em `/usr/bin/sqlite3`.
- **Q3.** `flock` e `jq` estão instalados no NAS.
  - **Resultado 2026-12-28:** `flock=/usr/bin/flock` e `jq=/usr/bin/jq` presentes (PATH SSH não-interativo; PATH da unit não verificado, pois exigiria ler env).
- **Q4.** Texto exato do log de bridge carregado.
  - **Resultado 2026-12-28:** marcador de inicialização `bridge started — waiting for commands on stdin`, `bridge/index.ts:3920`; `log()` em `bridge/index.ts:844-845`; `internal/bridge/bridge.go:166` repassa stderr. Prova só início (D9).
- **Q5 (decidida por Igor, 28/12/2026).** Go com `golang.org/x/sys/unix` (`Renameat2`, `Statx`, já no `go.mod`). Fonte: `cmd/aurelia-swap` e `internal/nasswap`; syscalls só em `exchange_linux.go`. **Sonda:** nomes inexistentes não servem, pois o lookup falha com ENOENT antes de o filesystem checar a flag. A sonda cria um diretório `exchange-probe-*` com dois arquivos vazios no mesmo diretório do slot, troca uma vez e deixa o resíduo listado. **Gate 1.3 dividido:** fatos (flock, jq, sqlite3, mount ID coincidente) já registrados; a prova real de RENAME_EXCHANGE é o gate 6.0, obrigatório antes de qualquer troca e fora da implementação e da simulação.
## Contrato revisado (28/12/2026, confirmado por Igor)

Estas regras substituem as respectivas decisões acima onde houver conflito.

- **D6 (bancos).** Os bancos ficam em `~/.aurelia/data/` (`resolver.DBPath`), não em `~/.aurelia/`. Entram no backup somente `cron.db`, `runlog.db` e `project_bindings.db`. `continuity.db` é legado opcional: é copiado só se existir e nunca é criado. Nenhum outro arquivo é incluído sem nova aprovação. Cada origem é aberta com `sqlite3 -readonly`, e uma origem ausente interrompe a execução antes de qualquer escrita.
- **D7 (pré-checagens).** `RunsRunning` vem de `run_journal WHERE status='running'` em `runlog.db`, e o cron vem de `cron_executions WHERE status='running'` em `cron.db`, ambos somente leitura. Arquivo ausente, consulta com falha ou contagem não numérica falham fechado. `debug metrics` não é usado nas pré-checagens, porque abre o store e pode mutar.
- **D9 (saúde).** Saúde = `is-active` igual a `active`, `NRestarts=0`, versão com o valor exato como token (`0.72.1` não casa com `0.72.10`) e o marcador do bridge no journal desde o restart. `debug metrics` saiu da saúde. O restart já mantém o store aberto, então a checagem de saúde não adiciona leitura nova. Substitui o D9 original, que citava `debug metrics`.
- **D13 (sonda explícita, sem sonda implícita).** O utilitário tem três operações:
  1. `aurelia-swap prepare <probe-dir> <a> <b>` cria, uma única vez, o diretório e dois arquivos permanentes em caminhos literais, separados dos binários. Nunca sobrescreve nem remove.
  2. `aurelia-swap probe <probe-dir> <a> <b>` é operação explícita de operador. Troca `a` e `b`, verifica os dois sentidos, restaura os originais e grava `proof-<boot_id>.json` com `O_EXCL`. A prova vincula boot, versão do kernel, SHA do próprio binário e mount do diretório de prova. Uma segunda execução no mesmo boot é recusada sem tocar nos arquivos.
  3. `aurelia-swap swap <slot> <target> <slot-sha> <target-sha> --probe-dir <probe-dir>` só troca se a prova do boot atual existir e for válida. Prova ausente sai com código 9; prova inválida com código 10. O deploy e o rollback apenas verificam a prova; não sondam.
  O nome da prova é derivado do `boot_id` do kernel, nunca de texto do chamador. Sem `MkdirTemp` no slot, sem apagar nada, sem fallback por cópia.
- **Limite da prova.** Em 28/12/2026, a sonda confirmou `RENAME_EXCHANGE` com os dois arquivos de teste no NAS (tarefa 6.0). A prova vale para o boot, kernel, mount e binário verificados. O primeiro deploy e a revalidação em leitura estão registrados na tarefa 6.3.
