## Why

O menu tratava qualquer job inativo como "pausado". Jobs `once` já concluídos apareciam como pausados, mas não tinham próximo run e não ofereciam "Retomar"; o usuário não conseguia "despausar". Além disso, retomar um job recorrente sem `next_run_at` o ativava sem próxima execução.

## What Changes

- Jobs `once` inativos sem próximo run passam a ser exibidos como **encerrados**, sem botão de retomar; o detalhe explica que é preciso criar um novo `/cron once`.
- Retomar um job **recorrente** sem `next_run_at` recalcula o próximo run a partir da expressão cron/fuso antes de ativar.
- Retomar um job `once` **concluído** falha com mensagem clara e não o ativa.
- A legenda do menu inclui `⏹️ encerrado`.

## Capabilities

### New Capabilities

Nenhuma.

### Modified Capabilities

- `cron-telegram-management`: o detalhe e as ações distinguem `once` encerrado de job pausado; a legenda inclui encerrado.
- `cron-runtime-resilience`: retomar recorrente sem próximo run recalcula o agendamento; retomar `once` concluído falha fechado.

## Impact

`internal/cron/store_jobs.go`, `internal/telegram/cron_menu.go`, testes de cron/telegram e a documentação do menu. Sem migração de schema ou mudança no formato do `cron.db`.