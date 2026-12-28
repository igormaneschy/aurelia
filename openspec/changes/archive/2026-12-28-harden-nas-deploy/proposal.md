# Proposal

## Why

O deploy para o NAS (`make deploy` → `scripts/deploy-nas.sh`) substitui o binário e reinicia `aurelia.service` sem verificar runs ativas no NAS, sem backup consistente dos bancos SQLite em WAL nem de `cron.db`, sem comparar jobs e aprovações antes e depois, sem exclusão entre deploys, sem rollback verificável e sem checagem de saúde além de `is-active`. O `scripts/deploy-guard.sh` tem a regra de drenagem, mas nenhum alvo o chama e ele lê o binário do launchd, caminho desativado.

O incidente de 24/12/2026 (um `rm -r` remoto com variável vazia apagou `~/.aurelia` no NAS; as cópias pré-deploy estavam dentro da mesma pasta) mostra o risco: backup dentro do diretório protegido e comando remoto com variável. A validação live do A1 (`cron-transient-cwd-recovery`) reinicia o serviço no NAS, então o caminho de deploy precisa ser seguro antes. Igor priorizou segurança operacional antes do A1.

## What Changes

- **Precheck de runs e cron**: antes do upload, na mesma sessão com o lock, e de novo após o upload e antes da troca, o remoto lê `runlog.db` (`run_journal` com `status='running'`) e `cron.db` (`cron_executions` com `status='running'`) com `sqlite3 -readonly`. Arquivo ausente, consulta com falha ou contagem não numérica falham fechado. `debug metrics` não é usado: ele abre o store. Atividade em qualquer etapa interrompe antes de escrever.
- **Exclusão por lock de sessão**: `flock` com descritor mantido aberto pela sessão SSH remota que executa a fase mutante. O arquivo de lock nunca é apagado; a existência do arquivo não significa lock ativo.
- **Estado conhecido do alvo com par de hashes**: o manifest registra o SHA do binário instalado e o SHA do binário anterior guardado em backup independente. Antes de qualquer troca, os dois são reconciliados com o que está no disco. Após sucesso, o SHA instalado não é comparado com o backup do anterior. Primeira instalação (alvo ausente) fica recusada nesta change, pois a troca exige os dois lados existentes.
- **Transporte transitório em `/tmp`, recuperação permanente no mesmo mount do alvo**: o binário é enviado a um diretório único em `/tmp` apenas como transporte; nunca é estado de recuperação. Dentro da sessão mutante, é copiado para um slot permanente exclusivo em `/home/<nas-user>/backups/aurelia-deploy/slot/`, que está no mesmo mount do alvo, e conferido por SHA-256. O slot e o alvo formam o par de troca.
- **Troca atômica real por utilitário**: um pequeno utilitário Linux troca slot e alvo com `renameat2(RENAME_EXCHANGE)`, uma operação atômica no mesmo mount, deixando o binário anterior no slot. O utilitário recusa sem escrita quando não há suporte comprovado do kernel e do filesystem, quando os caminhos estão em mounts diferentes, quando o alvo está ausente ou quando um caminho não é absoluto e literal. Não há fallback por cópia e remoção, nem `mv` sobre o alvo. O utilitário não é instalado no NAS nesta fase.
- **Backup consistente antes da troca**: binário atual em backup independente com SHA; cópias `sqlite3 -readonly` de `cron.db`, `runlog.db` e `project_bindings.db` (bancos em `~/.aurelia/data/`) e de `continuity.db` somente se existir, fora de `~/.aurelia`, com integridade e contagens conferidas contra o banco vivo.
- **Saúde pós-deploy** além de `is-active`. Falha de saúde é reportada; não dispara rollback automático.
- **Rollback manual de binário** com as mesmas pré-condições de exclusão e evidência. Troca o alvo pelo backup independente com o mesmo utilitário. Falha antes de substituir o alvo (SHA ou mount não conferem) deixa o alvo intacto. O binário que falhou é preservado em backup próprio. Nunca restaura bancos.
- **Sem remoção remota**: nenhum `rm`, caminhos literais absolutos em todo comando remoto de escrita, leftovers reportados e não limpos.
- **Testes isolados**: testes negativos do deploy com SSH, systemd, flock, aurelia, sqlite3, jq e utilitário de troca falsos; testes de troca, interrupção e rollback em simulação local sem SSH quando houver Linux disponível; testes A1 com dados fake, separados desta change.

## Capabilities

### New Capabilities
- `nas-deploy-safety`: deploy e rollback do daemon no NAS com exclusão por sessão, estado do alvo com par de hashes, transporte em `/tmp`, slot permanente no mesmo mount, troca atômica por utilitário sem fallback, backup consistente, saúde pós-deploy e reconciliação após interrupção.

### Modified Capabilities
- Nenhuma. `nas-personal-runtime` e `runtime-operations` são referenciados como donos de comportamento existente e não mudam de requisito.

## Impact

- Produção de deploy: `Makefile` (alvo `deploy` e novo alvo `rollback-nas`), `scripts/deploy-nas.sh`, `scripts/deploy-nas-lib.sh`, `scripts/rollback-nas.sh`, e a fonte do utilitário de troca (local da fonte a definir, Q5). `scripts/deploy-guard.sh` fica sem mudança, fora do caminho de deploy.
- Testes: `scripts/deploy-nas_test.sh`, `scripts/rollback-nas_test.sh` e testes do utilitário, com fakes ou simulação local. Testes A1 isolados ficam na change do A1, não aqui.
- Documentação: `docs/NAS_OPERATIONS.md` (runbook). `CHANGELOG.md` só com aprovação de versão.
- Go: nenhuma mudança no daemon. Saúde e pré-checagens usam `systemctl`, `journalctl` e SQLite somente leitura; `debug metrics` não é dependência.
- Sem acesso ao NAS nesta fase, sem `.env`, sem dados reais. Nenhum utilitário é instalado no NAS sem aprovação de Igor.
- Roadmap: a validação live do A1 fica bloqueada até esta change estar implementada e aprovada (`.specs/project/ROADMAP.md`).