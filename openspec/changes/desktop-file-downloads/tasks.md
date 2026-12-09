## 1. Deteção

- [x] 1.1 Criar teste do workspace temporário para sessão local em `internal/runtime/desktop_tmp_test.go` (create) — Done: diretório 0700 e idempotente; Telegram não o recebe — Verify: `go test ./internal/runtime -run TestDesktopTempDir -count=1` — Reqs: specs/desktop-file-downloads/spec.md Requirement: Generated files are detected per run
- [x] 1.2 Implementar `DesktopTempDir` em `internal/runtime/desktop_tmp.go` (create) e fallback em `internal/pipeline/prompt_builder.go` (edit) — Done: sessões locais sem projeto usam o temporário; Telegram mantém cwd vazio — Verify: `go test ./internal/pipeline ./internal/runtime -run 'TestEffectiveCwd|TestDesktopTempDir' -count=1` — Reqs: design Decision 1
- [x] 1.3 Alinhar `startRunLog` com `req.Options.Cwd` em `internal/pipeline/compaction_lifecycle.go` (edit) — Done: runlog.CWD igual ao cwd do bridge — Verify: `go test ./internal/pipeline -count=1` — Reqs: design Decision 2
- [x] 1.4 Criar `scanGeneratedFiles` em `internal/localrun/files.go` (create) com exclusões/limites e testes em `internal/localrun/files_test.go` (create) — Done: novos ficheiros aparecem, ruído e symlinks não — Verify: `go test ./internal/localrun -run TestScanGeneratedFiles -count=1` — Reqs: specs/desktop-file-downloads/spec.md Requirement: Generated files are detected per run
- [x] 1.5 Emitir `EventTypeFile` no `localrun.finalize` em `internal/localrun/manager.go` (edit) — Done: o evento aparece antes do `run_state` e é reproduzido no reattach — Verify: `go test ./internal/localrun -run TestManagerEmitsGeneratedFiles -count=1` — Reqs: design Decision 3

## 2. Download

- [x] 2.1 Adicionar `MsgTypeFileDownload`, eventos `file_start/chunk/end`, payloads e validação em `internal/ipc` (edit) — Done: tipos e limites validados — Verify: `go test ./internal/ipc -run TestFileDownloadTypes -count=1` — Reqs: design Decision 4
- [x] 2.2 Implementar `handleTUIFileDownload` em `cmd/aurelia/tui_file_handler.go` (create): valida raiz e streama 32 KB — Done: projeto/temporário aceites; fora da raiz/symlink/oversize recusados — Verify: `go test ./cmd/aurelia -run 'TestTUIFileDownload' -count=1` — Reqs: specs/desktop-file-downloads/spec.md Requirement: Downloads are root-validated and streamed
- [x] 2.3 Adicionar o caso `file_download` em `cmd/aurelia/tui_handler.go` (edit) — Done: o pedido chega ao handler e termina com `file_end` — Verify: `go test ./cmd/aurelia -run TestTUIFileDownload -count=1` — Reqs: design Decision 4
- [x] 2.4 Adicionar `file_download` ao cliente Rust e `download_file` ao Tauri em `desktop/crates/aurelia-ipc` e `desktop/src-tauri/src/commands.rs` (edit) — Done: o comando grava os bytes no destino e devolve o tamanho — Verify: `cargo test -p aurelia-ipc -p aurelia-desktop --lib` — Reqs: design Decision 5

## 3. UI

- [x] 3.1 Adicionar tipos `GeneratedFile`, `StreamPayload.file` e `ChatMessage.files` em `desktop/src/lib/types.ts` (edit) — Done: TS compila — Verify: `npm --prefix desktop run check` — Reqs: specs/desktop-file-downloads/spec.md Requirement: Desktop presents generated files for download
- [x] 3.2 Adicionar `api.downloadFile` com `save` em `desktop/src/lib/api.ts` e `desktop/src/App.svelte` (edit) — Done: diálogo Guardar como e download validado — Verify: `npm --prefix desktop run check` — Reqs: design Decision 5
- [x] 3.3 Renderizar cartões de ficheiro e botão Descarregar em `desktop/src/lib/components/Transcript.svelte` e CSS (edit) — Done: nome/tamanho/botão e estados de erro — Verify: `npm --prefix desktop run check` — Reqs: specs/desktop-file-downloads/spec.md Requirement: Desktop presents generated files for download

## 4. Intenção explícita

- [x] 4.1 Criar `wantsFileDelivery` e testes em `cmd/aurelia/file_intent.go` e `cmd/aurelia/file_intent_test.go` (create) — Done: criação de documento/ficheiro ou download/envio ativa; code work sem intenção não — Verify: `go test ./cmd/aurelia -run TestWantsFileDelivery -count=1` — Reqs: specs/desktop-file-downloads/spec.md Scenario: No card without file intent
- [x] 4.2 Passar `EmitFiles` ao `localrun.Manager` e só fazer scan quando verdadeiro em `cmd/aurelia/tui_handler.go` e `internal/localrun/manager.go` (edit) — Done: run sem intenção não emite eventos `file` — Verify: `go test ./internal/localrun -run TestManagerSkipsGeneratedFilesWithoutIntent -count=1` — Reqs: specs/desktop-file-downloads/spec.md Requirement: Desktop presents generated files for download
- [x] 4.3 Persistir eventos `file_generated` no runlog e expor `file_list` em `internal/localrun/manager.go` e `cmd/aurelia/tui_file_handler.go` (edit) — Done: metadados sobrevivem a reinício e são filtrados pela raiz atual — Verify: `go test ./cmd/aurelia -run TestTUIFileList -count=1` — Reqs: specs/desktop-file-downloads/spec.md Scenario: Card survives a session switch
- [x] 4.4 Carregar `list_files` ao abrir/trocar de sessão em `desktop/src/App.svelte` e `desktop/src/lib/api.ts` (edit) — Done: cartão reaparece após trocar de chat e voltar — Verify: `npm --prefix desktop run check` + teste manual — Reqs: specs/desktop-file-downloads/spec.md Scenario: Card survives a session switch

## 5. Validação

- [x] 4.1 Correr gates locais — Done: build, vet, testes short/race, cargo, svelte e OpenSpec passam — Verify: `go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/localrun ./cmd/aurelia -short; cargo test -p aurelia-ipc -p aurelia-desktop --lib; npm --prefix desktop run check; openspec validate desktop-file-downloads --strict` — Reqs: n/a
- [x] 4.2 Deploy no NAS e testar ficheiro com projeto e sem projeto — Done: cartão aparece, download grava no Mac, conteúdo confere; sem projeto usa temporário — Verify: `make deploy` + teste no Desktop — Reqs: n/a


**Release (2026-12-09):** v0.64.0, branch `stable/desktop-file-downloads`, deploy no NAS e PR #108. Merge para `main` pendente de aprovação.

**Correção 2026-12-09:** cartões passam a ser emitidos apenas com intenção explícita de criar documento/ficheiro ou pedir download/envio. Validado no NAS: `oi.py` criado num pedido de código não gerou cartão; `doc-intent.txt` num pedido explícito gerou cartão. Ficheiros de teste removidos.

**Persistência 2026-12-09:** eventos `file_generated` gravados no runlog e `file_list` carregado ao abrir sessão. Validado no Desktop: cartão `persist-file.txt` continuou visível depois de ir a Finanças e voltar a Geral.
**Estado 2026-12-09:** implementado e validado no NAS: ficheiro criado em projeto (evento `file` + download 30 bytes), ficheiro criado sem projeto em `~/.aurelia/tmp/desktop/-9000002`, rejeição de `/etc/passwd`, cartão no Desktop e download via Guardar como para o Mac. Ficheiros de teste removidos.
