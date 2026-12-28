# nas-deploy-safety Specification

## Purpose

Proteger os dados e a disponibilidade do Aurelia no NAS durante o deploy e o rollback manual. A troca do binário exige ausência de execuções ativas, backups verificados e evidências que permitam identificar o estado do serviço após uma interrupção.

## Requirements

### Requirement: Deploy só troca o binário com evidência confiável de runs e cron ociosos
O deploy no NAS SHALL ler, por evidência do binário instalado no NAS, `RunsRunning` (`run_journal` em `runlog.db`) e cron em execução (`cron_executions` em `cron.db`), lidos por `sqlite3 -readonly` (sem `debug metrics`). SHALL trocar o binário somente quando ambos forem inteiros, não negativos e iguais a zero, lidos antes da troca e novamente imediatamente antes dela. Ausência, JSON malformado, métrica não numérica, comando com falha ou `jq` ausente SHALL abortar sem escrita no NAS.

#### Scenario: Runs ativas bloqueiam o deploy
- **WHEN** `RunsRunning` é maior que zero em qualquer das duas leituras
- **THEN** o deploy aborta com código diferente de zero, informa a quantidade sem exibir conteúdo, e não altera o alvo

#### Scenario: Evidência inválida falha fechada
- **WHEN** a leitura de métricas ou de cron sai com erro, ou devolve JSON inválido ou campo ausente
- **THEN** o deploy aborta antes da troca

#### Scenario: Sem bypass
- **WHEN** a variável `FORCE` está definida no ambiente
- **THEN** o deploy ignora-a e mantém todas as checagens

### Requirement: Exclusão por lock de sessão remota
A fase mutante do deploy e do rollback SHALL obter um `flock` exclusivo mantido por descritor aberto na sessão SSH que executa a fase. O arquivo de lock SHALL NOT ser removido por nenhum comando. Existência do arquivo SHALL NOT ser tratada como lock ativo. Se `flock` não existir ou a trava não for obtida, a execução SHALL abortar antes de qualquer escrita.

#### Scenario: Segundo deploy durante o primeiro
- **WHEN** um deploy mantém o lock e um segundo deploy ou rollback é iniciado
- **THEN** o segundo aborta sem escrita e informa que a exclusão está em uso

#### Scenario: Arquivo de lock inerte
- **WHEN** o arquivo de lock existe, mas nenhum processo mantém o `flock`
- **THEN** o deploy obtém o lock normalmente e não remove o arquivo

#### Scenario: Interrupção libera o lock
- **WHEN** a sessão SSH cai durante a fase mutante
- **THEN** o kernel libera o lock, o próximo deploy o obtém e reconcilia o estado antes de qualquer escrita

#### Scenario: flock indisponível
- **WHEN** o NAS não tem o comando `flock`
- **THEN** o deploy e o rollback abortam antes de qualquer escrita

### Requirement: Estado do alvo e par de hashes classificados antes da troca
Antes de qualquer escrita, o deploy SHALL classificar o estado do alvo como `conhecido`, `legado-sem-historico` ou `incerto`, pelo manifest e pelo par de hashes (alvo e backup independente). Somente `conhecido` e `legado-sem-historico` permitem troca; `incerto` SHALL abortar. Primeira instalação SHALL ser recusada nesta change.

#### Scenario: Estado conhecido exige par de hashes
- **WHEN** o SHA do binário instalado coincide com o do manifest e o SHA do backup independente listado coincide com o do manifest
- **THEN** o estado é `conhecido` e o deploy pode prosseguir para as checagens seguintes

#### Scenario: Dois deploys sucessivos
- **WHEN** o primeiro deploy termina com sucesso e um segundo inicia
- **THEN** o segundo classifica o alvo como `conhecido` pelo manifest do primeiro, registra o SHA do binário instalado como anterior, troca o binário e não exige que o SHA instalado coincida com o backup do binário anterior após o primeiro sucesso

#### Scenario: Legado sem histórico
- **WHEN** existe binário no alvo e nenhum manifest
- **THEN** o deploy faz backup independente do binário atual com SHA registrado, grava o manifest marcando o anterior como `legado-sem-historico` e só então troca

#### Scenario: Primeira instalação recusada
- **WHEN** o alvo não existe (sem binário e sem manifest)
- **THEN** o deploy recusa sem escrita, pois não há alvo para a troca por par; nenhuma troca é tentada sobre alvo ausente

#### Scenario: Estado incerto
- **WHEN** o manifest é ilegível, o SHA do binário instalado não corresponde ao manifest, o backup listado está ausente ou com SHA divergente, ou existe staging residual de outro id
- **THEN** o deploy aborta sem escrita

### Requirement: Transporte transitório em /tmp e slot permanente no mesmo mount
O binário SHALL ser enviado a um staging único em `/tmp`, criado sem sobrescrita e usado somente como transporte. Antes da troca, SHALL ser copiado para um slot permanente novo em `/home/<nas-user>/backups/aurelia-deploy/slot/`, no mesmo mount do alvo, verificado por mount ID e SHA-256. Staging e slot NÃO SHALL ficar dentro de `~/.aurelia`.

#### Scenario: Staging e slot fora da aplicação
- **WHEN** o deploy envia o binário
- **THEN** o caminho de upload começa com `/tmp/`, o slot começa com `/home/<nas-user>/backups/`, e nenhum dos dois contém `.new` ou fica dentro de `~/.aurelia`

#### Scenario: Mounts diferentes
- **WHEN** o slot e o alvo estão em mounts diferentes
- **THEN** o deploy aborta antes da troca, o binário instalado permanece idêntico e o utilitário de troca não é chamado

#### Scenario: Upload íntegro
- **WHEN** o SHA-256 do slot difere do binário local
- **THEN** o deploy aborta sem trocar o alvo

### Requirement: Troca atômica por utilitário, sem fallback
A troca do alvo SHALL ser feita pelo utilitário com `renameat2(RENAME_EXCHANGE)` entre slot e alvo, sem fallback por cópia, remoção ou `mv`. O utilitário SHALL recusar sem escrita quando o suporte não estiver comprovado pela própria sonda, os mounts diferirem, o alvo estiver ausente, um caminho não for absoluto e literal, ou o SHA divergir. Suporte NÃO SHALL ser presumido.

#### Scenario: Suporte não comprovado
- **WHEN** a sonda do utilitário não confirma RENAME_EXCHANGE no NAS
- **THEN** o deploy e o rollback recusam com o motivo, sem escrita e sem qualquer troca alternativa

#### Scenario: Falha antes de substituir o alvo
- **WHEN** o SHA do slot não confere no momento da troca
- **THEN** o utilitário recusa antes do RENAME_EXCHANGE e o alvo permanece intacto

#### Scenario: Troca bem-sucedida
- **WHEN** todas as pré-condições são atendidas
- **THEN** o alvo passa a ter o binário novo, o slot passa a ter o binário anterior, e o SHA de cada lado é conferido contra o manifest

### Requirement: Backup consistente com integridade antes da troca
Antes da troca, o deploy SHALL gravar cópias consistentes pela API de backup do SQLite de `cron.db`, `runlog.db`, `continuity.db` e `project_bindings.db`, e um backup independente do binário atual com SHA, em diretório de backup absoluto fora de `~/.aurelia`. Cada cópia SHALL passar em `PRAGMA integrity_check` igual a `ok`. Falha em qualquer cópia SHALL abortar antes da troca.

#### Scenario: Cópia consistente com WAL
- **WHEN** existe arquivo `-wal` com transações pendentes
- **THEN** a cópia inclui essas transações por API de backup, não por cópia simples dos arquivos

#### Scenario: Integridade falha
- **WHEN** o `integrity_check` de uma cópia não é `ok`
- **THEN** o deploy aborta antes da troca

### Requirement: Jobs e aprovações conferidos antes e depois
O deploy SHALL registrar contagens de jobs de cron e de aprovações antes da troca e depois do restart, lidas em leitura. Divergência SHALL ser reportada como falha de verificação. A saída SHALL conter somente contagens e hashes, nunca conteúdo de jobs, comandos, cwd ou aprovações.

#### Scenario: Divergência após restart
- **WHEN** as contagens pós-restart diferem das anteriores
- **THEN** o deploy registra falha de verificação, não restaura dados e não faz rollback automático

### Requirement: Troca somente após pré-condições
O deploy SHALL chamar o utilitário de troca somente após: lock obtido, estado classificado como permitido, slot íntegro no mesmo mount, backup independente íntegro e evidência de runs e cron ociosos. Todos os caminhos de escrita SHALL ser absolutos e literais no script gerado; nenhuma variável de shell compõe caminho remoto de escrita.

#### Scenario: Caminho de usuário inválido
- **WHEN** o nome do usuário do NAS está vazio ou fora do padrão validado
- **THEN** o deploy aborta antes de qualquer comando remoto

### Requirement: Saúde pós-deploy além de is-active
Após o restart, o deploy SHALL verificar `is-active` igual a `active`, `NRestarts=0`, versão instalada igual à construída, processo verificado e bridge da invocação atual (detalhes no cenário de saúde). O marcador de inicialização é `bridge started — waiting for commands on stdin` (`bridge/index.ts:3920`); ele prova somente o início, não a saúde. Falha em qualquer verificação SHALL gravar o manifest como `unhealthy` e encerrar com código de falha, sem rollback automático.

#### Scenario: is-active verde sem bridge
- **WHEN** `is-active` é `active` mas o journal não mostra o marcador de inicialização do bridge
- **THEN** o manifest é gravado como `unhealthy`, o deploy encerra com falha e nenhum rollback é iniciado

### Requirement: Rollback manual só com pré-condições verificadas
O rollback SHALL ser um comando separado iniciado pelo operador e SHALL NOT ser disparado pelo deploy. Ele SHALL executar somente se o lock foi obtido, `RunsRunning` e os jobs de cron em execução forem zero e válidos, o estado do alvo for `conhecido` ou `legado-sem-historico` com aprovação explícita, o SHA do backup independente indicado conferir com o do manifest, e o utilitário de troca confirmar suporte e mount. Em qualquer outro caso SHALL recusar com o motivo, sem escrita.

#### Scenario: Rollback recusado com cron ativo
- **WHEN** há job de cron em execução ou a contagem é inválida
- **THEN** o rollback recusa sem alterar o alvo

#### Scenario: Rollback recusado por estado incerto
- **WHEN** o estado do alvo é `incerto` ou o SHA do backup diverge do manifest
- **THEN** o rollback recusa sem escrita

### Requirement: Rollback restaura somente o binário
O rollback SHALL trocar o alvo pelo backup independente do binário anterior por RENAME_EXCHANGE via o utilitário, verificar o SHA do alvo contra o manifest, reiniciar o serviço e verificar a saúde. SHALL preservar o binário que falhou em backup próprio, sem sobrescrever o backup independente. SHALL NEVER restaurar bancos SQLite. Falha antes de substituir o alvo SHALL deixar o alvo intacto.

#### Scenario: Rollback de binário
- **WHEN** as pré-condições são atendidas
- **THEN** o binário anterior volta ao alvo, o SHA confere com o manifest, o serviço reinicia, a saúde é verificada e o binário que falhou fica preservado em backup separado

#### Scenario: Dados não restaurados
- **WHEN** o rollback executa
- **THEN** nenhum arquivo de banco é escrito e o relatório lista os backups para restauração manual

### Requirement: Reconciliação após interrupção
Na entrada, o deploy e o rollback SHALL classificar o manifest, o staging residual e o par de hashes (alvo e slot). Um manifest em `installed-pending-health` SHALL exigir leitura de saúde antes de qualquer escrita. Staging residual SHALL ser reportado com caminho absoluto e não SHALL ser sobrescrito nem removido. Alvo e slot SHALL casar com o par do manifest pendente.

#### Scenario: Interrupção após a troca e antes da saúde
- **WHEN** o manifest está em `installed-pending-health` e a sessão anterior caiu
- **THEN** a nova execução lê a saúde, grava o resultado e não executa troca nova sem reconciliar

#### Scenario: Interrupção antes da troca
- **WHEN** o slot existe, o alvo ainda tem o SHA do manifest e a troca não ocorreu
- **THEN** a execução classifica o alvo pelo manifest anterior e prossegue só se o estado for permitido

### Requirement: Nenhuma remoção remota
Nenhum comando de deploy, rollback ou teste SHALL remover arquivo no NAS, e nenhum fallback de cópia seguida de remoção SHALL existir. Temporários SHALL ficar em `/tmp` e backups fora de `~/.aurelia`. Leftovers SHALL ser listados com caminho absoluto. Limpeza exige aprovação de Igor do caminho exato.

#### Scenario: Testes não contactam host real
- **WHEN** os testes de deploy rodam
- **THEN** usam `ssh`, `systemctl`, `flock`, `aurelia` e o utilitário de troca falsos; o fake de `ssh` recusa qualquer host real e registra os comandos recebidos

#### Scenario: Slot ausente ou par divergente no pendente
- **WHEN** o manifest está em `installed-pending-health` e o slot está ausente, corrompido ou não casa com o alvo (alvo anterior com slot instalado, ou alvo instalado com slot anterior)
- **THEN** a execução classifica o estado como `incerto`, não troca e não faz rollback automático
