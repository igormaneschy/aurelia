# Proposal

## Why

AUR-108 · antes de cada turno no Telegram com vínculo de projeto, `rememberContinuityBeforeTurn` chama `ReadHandoffConfirmation`, que abre e percorre o início do JSONL da sessão PI. O código já limita a janela a 64 entradas/1 MiB, mas não há medição agregada do custo real desse scan pré-turno. Otimizar antes de medir arriscaria introduzir cache/estado obsoleto sem necessidade.

## What Changes

- Medir o scan pré-turno com uma amostra agregada e sem conteúdo: duração, bytes lidos, entradas, truncamentos e taxa de evidência/unknown.
- Usar apenas metadados numéricos/agregados; nenhum caminho de sessão, prompt ou corpo de handoff entra no relatório.
- Só propor otimização (ex.: reduzir leitura/cache) se a evidência mostrar custo relevante; caso contrário registrar o resultado e manter o comportamento atual.
- Preservar os limites atuais de 64 entradas/1 MiB, a leitura somente leitura e a distinção confirmed/none/unknown.

## Capabilities

### New Capabilities

### Modified Capabilities

- `ai-memory-context`: evidência de custo do scan pré-turno antes de qualquer otimização.

## Impact

Instrumentação/consulta somente leitura do scan em `internal/memorycontext/continuity.go`/`internal/telegram/continuity_notice.go` e documentação operacional; nenhum cache ou mudança de comportamento de continuidade nesta change.