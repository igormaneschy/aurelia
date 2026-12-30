---
name: aurelia-release
description: Use when Igor asks to prepare, publish or verify an Aurelia release, promote a branch, deploy Aurelia to the NAS, or just restart it there (for example after changing an MCP).
---

# Aurelia release

O ciclo de branches, deploy no NAS e convenções gerais estão no `AGENTS.md` do checkout — ler primeiro e segui-lo. Esta skill cobre só gates de release e armadilhas já observadas (última revisão 2026-12-27).

1. **Estado e escopo**:
   - Ler memória com escopo explícito (`workspace="default"`, `project="igormaneschy-aurelia"`) e checar branch, diff, untracked, refs remotas, tags e CI do SHA exato. Preservar trabalho alheio e branches não mergeadas e untracked (estado atual em `~/.local/share/opencode/files/memory/projects/aurelia/status.md`).
   - Ao retomar, confirmar passos já concluídos (merge, tag, deploy) antes de repetir.
2. **Validação**:
   - `make validate` para impacto e `make validate-full` para matriz completa, com revisão independente. Rune/IPC selecionados são bloqueantes localmente (no `ci-required` remoto `desktop-rune` é não-bloqueante — ficar `queued` numa tag não trava merge).
   - `bridge-typecheck` exige a versão exata do Node fixada pelo projeto. Confira o pin do CI e use essa versão isolada, sem mudar a global. Se os bundles forem idênticos mas a validação falhar, confira o índice e os arquivos novos num checkout isolado.
   - PR sem checks e dispatch com HTTP 422 (“Actions has been disabled”): verifique o aviso de suspensão na aba Actions do fork, mesmo se a API mostrar `enabled: true`. Não altere configurações sem autorização. Confirme o SHA e o intervalo do scan: um disparo manual já examinou o histórico inteiro.
   - Triggers remotos desde PR #125 (`f299113`): workflows `ci.yml` e `gitleaks.yml` rodam em PR, push na `main`, tags `v*` e `workflow_dispatch` — **não rodam mais no evento `release`**. Nas tags, confira se `desktop-rune` chegou a iniciar. Falta de runner macOS já causou cancelamentos após 15 min. Informe o teste como não executado e confira separadamente artefatos do Actions e anexos da release.
   - Bundles Bridge: fonte é `bridge/index.ts` (+ módulos irmãos); `bridge/bundle.js` e `internal/bridge/bundle.ts` são **bundles JS gerados** pelo esbuild (sem banner `@generated`; `bundle.ts` é JS, não fonte TS). Contrato canônico: ai-memory `gotchas/bridge-embedded-source-sync.md`. Se índice/staging alheio dessincronizar o check, validar os arquivos pretendidos num clone isolado sem tocar no índice do usuário.
   - `testlog.txt: file too large` (`EFBIG`) em `make validate-full`/`go test ./...` **não é cache**: `TestCopyFileNoFollow_IOCopyError_PreservesErr` (`cmd/aurelia`) baixa `RLIMIT_FSIZE` do processo inteiro para 0 e quebra o flush concorrente do `testlog.txt` do Go. Confirmar com re-run isolado `go test ./cmd/aurelia/ -short -count=1` e checar pacotes do diff com `-race`; reportar `validate-full` como falho com esse flake pré-existente documentado no PR — nunca afirmar que passou.
   - Crate standalone `desktop-rune/crates/aurelia-ipc` fica fora do workspace: testar cópia isolada (CI testa sem lock) para não recriar `Cargo.lock`/`target/` untracked no checkout. Mudanças em cliente exigem checar migração, caminhos com espaços e Rust aplicável.
3. **Versão e autorização**:
   - Apresentar bump de versão e `CHANGELOG.md` (inglês) antes dos commits de release — mostrar uma vez, por extenso.
   - Explicitar o que está autorizado (commits, `stable/*`, deploy NAS, merge em `main`, tag/push, instalação no Mac, mensagens live). **Autorização de lote cobre todos os passos internos listados**: depois de aprovado o objetivo, executar até o fim sem re-perguntar a cada check verde; parar só em gate externo não coberto.
   - Branch protection ou mudança de política/triggers de CI exigem aprovação própria e explícita de Igor; nunca usar aviso antigo como permissão para bypass.
4. **Promoção e merge**:
   - Branch protection em `main` exige **PR até para docs/OpenSpec** (conferido 2026-12-20; PRs #126, #131–#133). Não fazer commit direto na `main` — usar branch + PR e confirmar proteção vigente.
   - Antes do merge, revalidar head aprovado (`headRefOid`), base e required checks (`ci-required` + `scan`), distinguindo skips do seletor (Gate S) de falhas — seguir `_rules/verify-ci-before-merge.md`. Merge é por merge commit; nunca `--admin`.
   - PR de CI exige aprovação humana registrada para o SHA final exato.
5. **Deploy e live**:
   - Antes de `make deploy` autorizado: checar runs ativas no NAS e rollback disponível; confirmar a branch (o deploy instala o que estiver no checkout) e copiar `~/.aurelia/data/cron.db`, que o deploy não salva, para fora de `~/.aurelia` (em 24/12 um `rm` remoto apagou essa pasta e as cópias que estavam nela). Validar a integridade da cópia e comparar agendamentos e aprovações antes e depois, sem expor conteúdo. Preservar a configuração de segurança.
   - Se o bridge mudou, a primeira partida (e o rollback) roda `npm install` no NAS: precisa de internet e pode levar até 5 min. Scripts auxiliares, como `scripts/audit-summary.sh`, não vão no deploy; copiar à parte.
   - Depois: unit `aurelia.service` ativa (`NRestarts=0`), versão/binário deployed e journal comparados ao baseline pré-deploy; bridge carregado. Referenciar `~/Workspaces/aurelia/.env.nas` só como caminho (sem ler segredos).
   - Cliente Mac: confirmar `nas.sock` (`~/Library/Application Support/Aurelia/nas.sock`) e IPC real (modelos, histórico, status — listar sessões sozinho já escondeu erro de UID). Validação GUI via agent-desktop exige **tela do Mac desbloqueada** e app recompilado/reaberto (`make install-desktop-rune`).
   - Distinguir teste live de pós-reboot; para testes autorizados, confirmar o bot e usar a DM do Aurelia por padrão. O tópico `MVPAgents` atende outra aplicação. Só enviar em grupo com autorização para esse destino e após conferir grupo, tópico e bot.
   - **Só reiniciar** (ex.: MCP refeito): confirmar que não há resposta nem job em andamento (esperar até 2 min; se continuar, não reiniciar e avisar) e que `~/.aurelia/pi-agent/mcp.json` é JSON válido, sem imprimir o conteúdo. Depois `ssh <nas-user>@<nas-host> systemctl --user restart aurelia.service` e conferir unit, bridge e journal. O MCP pode conectar só no primeiro uso: a prova é Igor usá-lo no Telegram, com `/new` se a conversa aberta não vir as ferramentas.
6. **Fecho**:
   - Verificar separadamente `main` revisado, bump, changelog, alvo da tag anotada, refs remotas e versão no NAS; reportar divergência entre build publicado e deployed.
   - OpenSpec sync/archive quando incluído no lote aprovado e com aceitação completa: links do ROADMAP apontando para `archive/YYYY-MM-DD-.../`, `Purpose` das specs, `openspec validate --all --strict` e `--specs` verdes.
   - Confirmar runs da tag (`ci`/`gitleaks`, sem runs `release.published` duplicados). Limpeza de branches **só após merge comprovado** e para branches mergeadas; preservar branches com commits não mergeados e untracked alheios salvo OK explícito de Igor. Ao limpar untracked aprovados, confirmar `git status --short` vazio.
