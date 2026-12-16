# Proposal

## Why

AUR-102 (P1) · achado estático sobre `internal/cron/runtime.go`: `loadGlobalMemory` lê `MEMORY.md` e todos os `.md` do diretório de memória e injeta-os no system prompt dos jobs de cron. Isso contraria `ai-memory-context`, que define ai-memory como a única fonte durável de memória e proíbe ler `MEMORY.md` como memória paralela. Persona, `OWNER_PLAYBOOK.md`/`LESSONS_LEARNED.md` intencionais e os arquivos no disco devem ser preservados; apenas a injeção de memória durável no prompt do cron deve sair.

## What Changes

- Remover a injeção de `MEMORY.md` e de arquivos `.md` duráveis do prompt montado pelo runtime de cron.
- Manter a persona e o playbook canónicos fornecidos pelo `PersonaBuilder`, e manter os arquivos existentes no diretório sem apagamento ou migração nesta change.
- Remover o carregador e os parâmetros/helpers mortos necessários, atualizando chamadores e testes.
- Adicionar testes de regressão que criem `MEMORY.md`/`.md` no diretório de memória e provem que não entram no prompt, enquanto a persona/playbook intencional continua entrando.

## Capabilities

### New Capabilities

### Modified Capabilities

- `ai-memory-context`: o prompt de cron não lê memória durável legada; ai-memory permanece a fonte durável única.

## Impact

`internal/cron/runtime.go`, `internal/cron/runtime_test.go`, chamadas em `cmd/aurelia/app.go` e testes de cron que constroem o runtime. Nenhuma migração de arquivos ou alteração de scheduler/execução.