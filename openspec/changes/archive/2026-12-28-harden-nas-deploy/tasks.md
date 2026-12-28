# Tasks

Implementação local e primeiro deploy no NAS. Os testes usam um ambiente isolado, sem acesso ao NAS, a credenciais ou a bancos de produção. A seção 6 exige aprovação explícita de Igor. O A1 continua em branch própria.

## 1. Verificações somente leitura

- [x] 1.1 Confirmar o texto exato do log de "bridge carregado" em `bridge/index.ts` e `internal/bridge/` (Q4). Aceite: marcador citado com arquivo e linha.
  - Resultado 2026-12-28: marcador de inicialização encontrado. `bridge/index.ts:3920` chama `log("bridge started — waiting for commands on stdin")`; `log()` (`bridge/index.ts:844-845`) escreve em `process.stderr`; `internal/bridge/bridge.go:166` define `cmd.Stderr = os.Stderr`. O bundle embutido também contém o marcador (`internal/bridge/bundle.ts`, linha 4178). Prova só o início do bridge, não a saúde. Inferência a confirmar no NAS: o journal captura o stderr do unit (padrão do systemd).
- [x] 1.2 Registrar a linha de base local: `sh scripts/deploy-guard_test.sh`, `make validate-tests`, `make validate`. Aceite: códigos de saída anotados.
- [x] 1.3 Verificar no NAS, em leitura e somente após aprovação de Igor: presença de `flock`, `jq`, `sqlite3`; mount ID de `/home/<nas-user>/backups` e de `/home/<nas-user>/.aurelia/bin` (o slot e o alvo precisam estar no mesmo mount, D4). Aceite: comandos e mount verificados. A prova de RENAME_EXCHANGE pertence à tarefa 6.0 (D13).
  - Resultado 2026-12-28 (SSH somente leitura, usuário `maneschy`): `flock=/usr/bin/flock`, `jq=/usr/bin/jq`, `sqlite3=/usr/bin/sqlite3` presentes. `/home/maneschy/backups` e `/home/maneschy/.aurelia/bin` estão no mesmo mount (ID 995, `/home`, ext4). `/tmp` é tmpfs, dev=54: serve só como transporte (D3), não como par de troca.
  - A verificação inicial era somente leitura. A prova prática de suporte consta da tarefa 6.0.

## 2. Testes negativos do deploy, do rollback e do utilitário (escritos antes da implementação)

Os testes de shell rodam em diretórios temporários com `ssh`, `systemctl`, `flock`, `aurelia`, `sqlite3`, `findmnt` e troca simulados. A leitura de manifest usa `jq` local. Nos testes de queda, o simulador de `flock` usa o lock real do kernel local. Nenhum teste de deploy acessa host real.

Exclusão e interrupção
- [x] 2.1 `flock` ausente → aborta antes de qualquer escrita.
- [x] 2.2 Segundo deploy com o lock já mantido por outra sessão → aborta sem escrita.
- [x] 2.3 Arquivo de lock existente e inerte → deploy obtém o lock e não remove o arquivo (nenhum `rm` emitido).
- [x] 2.4 Sessão encerrada no meio da fase mutante → próximo deploy obtém o lock e reconcilia antes de escrever. — `scripts/nas-test/{fixtures,recovery}.sh`: SIGKILL no shell da sessão antes/depois da troca e após restart. Um descritor independente confirma a contenção antes da queda; a próxima sessão adquire o lock real no sandbox. Cobertos também rollback e contagens divergentes.

Evidência de runs e cron
- [x] 2.5 `RunsRunning` ausente, negativo, não numérico ou JSON inválido → aborta antes da troca.
- [x] 2.6 Contagem de cron em execução maior que zero, na primeira ou na segunda leitura → aborta.
- [x] 2.7 `FORCE=1` no ambiente → as checagens continuam.
- [x] 2.8 `jq` ausente → aborta.

Estado do alvo e par de hashes (D5)
- [x] 2.9 Dois deploys sucessivos com sucesso: o segundo classifica `conhecido` pelo manifest do primeiro e não compara o SHA instalado com o backup do anterior após o sucesso.
- [x] 2.10 Alvo ausente (sem binário e sem manifest) → recusa sem escrita e sem nenhuma chamada ao utilitário de troca.
- [x] 2.11 Legado sem manifest → backup independente do binário atual com SHA antes da troca.
- [x] 2.12 Manifest ilegível, SHA instalado divergente, backup ausente ou com SHA divergente, ou staging/slot residual → `incerto`, aborta sem escrita.

Staging, slot e mount (D3, D4)
- [x] 2.13 Staging fora de `/tmp`, ou slot ou staging dentro de `~/.aurelia` → recusado.
- [x] 2.14 Slot e alvo em mounts diferentes (mount ID diferente) → aborta antes da troca; o utilitário de troca não é chamado.
- [x] 2.15 SHA do slot diferente do binário local → aborta sem chamar a troca.
- [x] 2.16 Staging ou slot já existente com o mesmo id → criação exclusiva recusa sem sobrescrever.

Backup e integridade (D6)
- [x] 2.17 `integrity_check` diferente de `ok` → aborta antes da troca.
- [x] 2.18 Destino de backup dentro de `~/.aurelia` → aborta.
- [x] 2.19 Divergência de contagem de jobs ou aprovações após restart → falha reportada; saída sem conteúdo de jobs, comandos, cwd ou aprovações.

Interrupção nos pontos do D7
- [x] 2.20 Interrupção durante o upload para `/tmp` → nenhuma troca; staging residual reportado.
- [x] 2.21 Interrupção após a cópia para o slot e antes da troca → alvo intacto com o SHA do manifest; manifest anterior preservado.
- [x] 2.22 Interrupção após a troca pelo utilitário e antes da saúde → manifest `installed-pending-health`; próxima execução lê o par de hashes e a saúde antes de escrever.
- [x] 2.23 Interrupção após o restart e antes do registro final → próxima execução reconcilia.

Saúde e rollback (D10, D11)
- [x] 2.24 `is-active` `active` com marcador de inicialização do bridge ausente no journal → manifest `unhealthy`, encerra com falha e não emite nenhum comando de rollback.
- [x] 2.25 Rollback recusado quando há run ativa, cron em execução, evidência inválida, estado `incerto`, SHA do backup divergente do manifest, ou utilitário sem suporte comprovado.
- [x] 2.26 Rollback com pré-condições atendidas → troca o alvo pelo backup independente via utilitário, confere SHA, preserva o binário que falhou em backup próprio e não escreve em nenhum arquivo de banco.
- [x] 2.27 Caminho de backup relativo ou com variável não resolvida → rollback recusa.

Utilitário de troca (D13)
- [x] 2.28 Sonda de RENAME_EXCHANGE sem confirmação → recusa com código próprio, sem tentar outro mecanismo.
- [x] 2.29 Mount ID diferente entre slot e alvo → recusa com código próprio, sem chamada de troca.
- [x] 2.30 Alvo ausente → recusa com código próprio; `renameat2` não é chamado.
- [x] 2.31 Caminho relativo, vazio ou com variável não expandida → recusa antes de qualquer syscall.
- [x] 2.32 SHA do slot ou do alvo divergente no momento da troca → recusa antes do RENAME_EXCHANGE; alvo intacto (teste de falha antes de substituir).
- [x] 2.33 Troca bem-sucedida (simulada) → alvo recebe o binário novo, slot recebe o anterior, SHA de cada lado confere.

Remoção e fallback proibido (D12)
- [x] 2.34 Nenhum comando emitido pelos fakes contém `rm`, `rsync --delete`, `mv` sobre o alvo ou variável não expandida em caminho de escrita.
- [x] 2.35 Nenhum caminho de código aceita cópia seguida de remoção como substituto da troca: o teste rejeita `mv`, `rm` e `rsync` no script remoto renderizado.
- [x] 2.36 `NAS_USER` vazio ou fora do padrão → aborta antes de qualquer comando remoto.

## 3. Implementação (somente após aprovação de Igor)

- [x] 3.1 `scripts/deploy-nas-lib.sh`: validação de entradas, leitura de evidências, classificação de estado com par de hashes, hash, cópias SQLite, contagens e checagem de mount ID. Funções até 30 linhas.
- [x] 3.2 `scripts/deploy-nas.sh` e `scripts/nas-remote/deploy.sh.in`: sessão única com lock `flock`, reconciliação, ociosidade e `READY` antes de qualquer upload; o payload entra em staging exclusivo `$TMP_DIR/aurelia-deploy-<id>/` e é recheckado; depois cópia para o slot, backups, `aurelia-swap check`, manifest pendente, troca e restart. Coberto por `scripts/deploy-nas_test.sh`.
- [x] 3.3 `scripts/rollback-nas.sh <backup-dir-absoluto>`: pré-condições de D10, troca pelo slot via utilitário, preservação do binário que falhou, sem rollback automático.
- [x] 3.4 `Makefile`: alvo `deploy` com a mesma assinatura; alvo `rollback-nas`.
- [x] 3.5 `scripts/deploy-guard.sh`: sem mudança; registrado no runbook como fora do caminho de deploy.
- [x] 3.6 `docs/NAS_OPERATIONS.md`: runbook de deploy e rollback, estados do alvo, par de hashes, riscos residuais, regra de caminhos literais e o pré-requisito de suporte RENAME_EXCHANGE.
- [x] 3.7 Utilitário de troca (D13): fonte no repositório com a linguagem decidida em Q5; sonda de suporte; checagem de mount ID; SHA; `renameat2(RENAME_EXCHANGE)`; códigos de saída por motivo. Não é instalado no NAS nesta fase.

## 4. Validação local da change

- [x] 4.1 Todos os testes da seção 2 passam; ao menos um caso por requisito falha quando o código de proteção é removido (verificação por mutação). — 77/77 testes de shell (incluindo timeout antes de `READY`, ordem dos IDs, identificação via cgroup e revalidação manual), saída 0; 27/27 mutações detectadas em cópias isoladas. Após o deploy, mais 6/6 verificações por mutação detectaram regressões na identificação do daemon, espera do bridge e comparação de contagens. A remoção de `flock -n 9` deu 91 em vez de SIGKILL (137); retirar a reconciliação do rollback ou o recheck de contagens também fez os testes falharem. `go test -race -count=1 ./cmd/aurelia-swap ./internal/nasswap` e `sh scripts/deploy-guard_test.sh` passaram.
- [x] 4.2 `make validate` (perfil completo) e `make validate-tests` (84 casos): saída 0. Node 26.14.0 e `UNAME_S=LocalTest` para isolar a configuração do NAS.
- [x] 4.3 `openspec validate harden-nas-deploy --strict` verde.
- [x] 4.4 `self-review` no diff final: tamanhos, complexidade e linhas antes e depois, com exceções justificadas. — Base `acb679d`: `quality_diff` sem alertas (Go: 0→693 linhas de produção e 0→671 de testes; maior função 28 linhas). `dispatch` (CCN 14) e `ExitCode` (12) concentram as alternativas de CLI e o mapeamento de erros. Shell: produção 67→619 linhas, testes 0→916, máximo 299 por arquivo e 27 por função. Revisões de segurança e backend sem defeito impeditivo; a sonda no NAS está registrada em 6.0. `git diff --check`, `go build ./...` e `go vet ./...` passaram.
- [x] 4.5 Simulação local da troca, sem SSH: arquivos reais em diretório temporário local, com RENAME_EXCHANGE real somente se houver Linux disponível localmente (container ou VM). No macOS, o teste usa fake e fica registrado como NÃO exercitando a syscall real. O utilitário e o teste Linux foram compilados para linux/amd64.

## 5. Testes A1 isolados (não são teste de deploy)

Pertencem à change do A1 (`cron-transient-cwd-recovery`). Rodam sem serviço, daemon ou banco de produção.

- [x] 5.1 Preparar relógio falso e bridge falso, e um SQLite isolado real com paginação da feature A1, num arquivo temporário sob `/tmp` com identificador próprio. Aceite: nenhum caminho de `~/.aurelia`, do NAS ou de `cron.db` de produção é aberto. — evidência externa do A1 (commit 1830a4c: go test -overlay -race, 50/120 jobs, SQLite PASS); não reexecutada aqui e sem teste live.
- [x] 5.2 Cenário de 50 jobs: 50 jobs com cwd transitoriamente indisponível à frente de 1 job saudável; o saudável executa no tick 2. Aceite: nenhum dos 50 executa fora do cwd aprovado enquanto estiver indisponível. — evidência externa do A1 (commit 1830a4c: go test -overlay -race, 50/120 jobs, SQLite PASS); não reexecutada aqui e sem teste live.
- [x] 5.3 Cenário de 120 jobs: 120 jobs adiados à frente de 1 job saudável; o saudável executa no tick 3. Aceite: nenhum dos 120 executa fora do cwd aprovado enquanto estiver indisponível. — evidência externa do A1 (commit 1830a4c: go test -overlay -race, 50/120 jobs, SQLite PASS); não reexecutada aqui e sem teste live.
- [x] 5.4 Nos dois cenários: restaurar o cwd, revalidar `definition_hash` e `policy_hash` antes de executar, cada ocorrência executa exatamente uma vez, e um tick extra não duplica a execução. Aceite: contagem de execução por ocorrência igual a 1. — evidência externa do A1 (commit 1830a4c: go test -overlay -race, 50/120 jobs, SQLite PASS); não reexecutada aqui e sem teste live.
- [x] 5.5 Limite de 50 execuções por tick, sem limpeza remota. Este teste não é o teste live; o live é a seção 6. — evidência externa do A1 (commit 1830a4c: go test -overlay -race, 50/120 jobs, SQLite PASS); não reexecutada aqui e sem teste live.

## 6. Validação no NAS (sonda e primeiro deploy autorizados)

Pré-condições para o deploy: seções 1–4 aprovadas; suporte RENAME_EXCHANGE comprovado pela sonda (6.0); aprovação de Igor do caminho absoluto de backup e do slot.

- [x] 6.0 Sonda de RENAME_EXCHANGE no NAS e instalação do utilitário, somente após aprovação explícita de Igor do caminho exato. Sem suporte comprovado, o deploy e o rollback não rodam.
  - 2026-12-28 14:30:08 UTC: instalado `bin/aurelia-swap` em `/home/maneschy/backups/aurelia-deploy/` (0700; SHA-256 `f2bf55bb16f204912cf44063c0851f360bea7e0419d3b5a8224805b547ef89d4`). `prepare` e `probe` concluídos em `probe/a` e `probe/b`; conteúdos distintos e hashes originais confirmados após a troca e restauração.
  - Linux 6.18.15 x86_64, ext4, mount ID 995. `probe/proof-<boot_id>.json` (0600) validado contra o boot, kernel, mount e SHA do utilitário. `check` somente leitura passou. PID, invocação e SHA do daemon preservados, serviço ativo, `NRestarts=0`. Sem deploy. A prova precisa ser renovada após reboot.
- [x] 6.1 Ler `RunsRunning` e a contagem de cron em execução no NAS; só prosseguir se ambos forem zero e válidos. — 2026-12-28 14:38:40 UTC: `run_journal` e `cron_executions` com zero em execução. 7 jobs e 5 aprovações. Prova e SHA pré-deploy verificados. `aurelia version`: `Aurelia v0.72.1`.
- [x] 6.2 Backup pré-deploy consistente (D6) em `/home/<nas-user>/backups/aurelia-deploy/`, fora de `~/.aurelia`, com integridade e contagens registradas. — `/home/maneschy/backups/aurelia-deploy/20261228T143852Z-bf6b39f7/`: `cron.db`, `runlog.db`, `project_bindings.db` e `continuity.db` com `integrity_check=ok` e binário anterior com SHA confirmado. Cópia extra do cron em `/home/maneschy/backups/aurelia-deploy/preflight-20261228T143319Z/cron.db` (7 jobs, 5 aprovações).
- [x] 6.3 Deploy do candidato pelo orquestrador: staging em `/tmp`, slot no mesmo mount, troca pelo utilitário; verificar saúde (D9). — 2026-12-28 14:39 UTC, `20261228T143852Z-bf6b39f7`: troca e restart executados. O script saiu com 77 (`unhealthy`) por comparar o SHA de `ai-jail` com o do daemon. A checagem corrigida, executada em leitura na mesma invocação, confirmou processo único no cgroup com o inode instalado e SHA `cd472e098877a23e9cc756a66798dcd79e77b6777ade2fa076463f1702ef90f0`, versão 0.72.1, bridge iniciado, `active`, `NRestarts=0`. O comando `/status` via socket do Mac retornou `Bridge: online` e encerrou o stream sem erro. Manifest original preservado; revalidação aprovada e registrada em 6.4.
- [x] 6.4 Se a saúde falhar: não há rollback automático. Igor decide e roda `rollback-nas` com as pré-condições de D10. — Igor aprovou manter o deploy. Em 2026-12-28 14:48:34 UTC, sob lock exclusivo, a revalidação confirmou a mesma invocação, SHA do daemon, prova, backup e 7 jobs/5 aprovações. Criado `/home/maneschy/backups/aurelia-deploy/state/20261228T143852Z-bf6b39f7.3-revalidated.json` (0600). Leitura independente: `healthy`; SHA do registro `2-unhealthy` preservado. Sem rollback ou restart adicional.
- [x] 6.5 Comparar contagens de jobs e aprovações; divergência é reportada, sem restauração de dados. — 7 jobs e 5 aprovações antes, na cópia e depois do restart. Nenhuma restauração.
- [x] 6.6 Sem limpeza: staging em `/tmp`, slot, backups e leftovers permanecem listados com caminhos absolutos para aprovação de Igor. — Preservados `/tmp/aurelia-deploy-20261228T143852Z-bf6b39f7/`, `/tmp/aurelia-deploy.lock`, `/home/maneschy/backups/aurelia-deploy/slot/aurelia.slot-20261228T143852Z-bf6b39f7`, `/home/maneschy/backups/aurelia-deploy/state/` e os backups da tarefa 6.2.

## 7. Fechamento

- [x] 7.1 Dependência sinalizada no roadmap antes da validação live do A1 (feito no planejamento). — comprovado: link em .specs/project/ROADMAP.md:50 (pré-requisito antes da validação live do A1).
- [x] 7.2 Versão e `CHANGELOG.md` somente com proposta e aprovação de Igor. — v0.73.0 aprovada em 28/12/2026.
- [x] 7.3 Sincronização de `nas-deploy-safety` e arquivamento após a publicação da v0.73.0.
