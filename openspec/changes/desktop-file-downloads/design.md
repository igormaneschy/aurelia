## Context

O pipeline resolve o cwd com `effectiveCwdForContext`; sem projeto devolve vazio
e desabilita ferramentas de ficheiro. O runlog guarda `CWD`, mas o
`startRunLog` usa `effectiveCwd` sem contexto de utilizador. O Desktop recebe
eventos pelo IPC e não tem canal de ficheiros.

## Goals / Non-Goals

**Goals:** ficheiros gerados visíveis e descarregáveis, workspace temporário
para sessões locais sem projeto, validação de raiz e streaming por chunks.

**Non-Goals:** alterar o Telegram, navegar no filesystem do NAS, download de
qualquer caminho arbitrário, sincronização bidireccional.

## Decisions

1. **Temp workspace:** `internal/runtime.DesktopTempDir(chatID)` cria
   `~/.aurelia/tmp/desktop/<chat_id>` com 0700. `effectiveCwdForContext`
   devolve-o apenas para `ipc.IsReservedTUIID(chatID)`. Isto ativa as
   ferramentas de ficheiro no desktop sem projeto, sem alterar Telegram.
2. **Run cwd:** `startRunLog` passa a usar `req.Options.Cwd`, que é o cwd
   efectivo do bridge (projeto ou temporário). Assim o scan e o download usam
   a mesma raiz.
3. **Deteção por scan:** no `localrun.finalize`, depois do run terminar, ler
   o runlog (`GetRun`) e percorrer o cwd com `WalkDir` até 3s/20 ficheiros.
   Incluir regulares com `mtime >= startedAt-2s`, tamanho <= 100 MB; excluir
   `.git`, `node_modules`, `vendor`, `dist`, `target`, `.venv`,
   `__pycache__` e `uploads`. Alternativa rejeitada: depender só da tool
   `write`; perderia ficheiros criados por `bash`.
4. **Protocolo:** `EventTypeFile` com `GeneratedFile{path,name,rel_path,size,
   mod_time,run_id}`; `MsgTypeFileDownload` com `path`; resposta
   `file_start`/`file_chunk` (base64 32 KB)/`file_end`. O handler valida
   `EvalSymlinks` + `filepath.Rel` contra a raiz e recusa symlinks/fora da raiz.
5. **Desktop:** `Transcript` renderiza cartões de ficheiro; `api.downloadFile`
   usa o diálogo `save` do Tauri e um comando Rust que streams para o destino.
   Limite de 100 MB por ficheiro.

## Risks / Trade-offs

- **[Scan lento em projetos grandes]** → profundidade limitada, 3s de orçamento,
  exclusões e cap de 20 ficheiros.
- **[Ficheiros criados por outros processos]** → janela de mtime; o utilizador
  vê o nome/tamanho antes de descarregar.
- **[Temp workspace acumula ficheiros]** → fica em `~/.aurelia/tmp/desktop`;
  limpeza/GC pode ser adicionada numa slice futura.
- **[Downloads grandes]** → streaming em chunks de 32 KB e limite de 100 MB.
- **[Segurança]** → raiz validada, sem symlinks, sem caminhos arbitrários.

## Migration Plan

1. Adicionar temp workspace e fallback no cwd efectivo.
2. Alinhar runlog com `req.Options.Cwd`.
3. Emitir eventos de ficheiro no `localrun`.
4. Adicionar protocolo/handler de download e comando Tauri.
5. Renderizar cartões e validar com um ficheiro criado no projeto e outro sem
   projeto.
6. Rollback: remover o scan/handler; o resto do desktop continua a funcionar.
