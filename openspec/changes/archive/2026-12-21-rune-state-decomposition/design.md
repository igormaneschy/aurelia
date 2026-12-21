# Design

## Context

Ver proposal.md — Why. Na base atual `864a76f` (já pós-`continuity-correctness`/AUR-106/107), `State::apply_bridge` em `desktop-rune/src/main.rs` ocupa 503 linhas; a medição de 547 linhas com CCN 174 é histórica, da base v0.69.0 (`9c017f0`, 3810 linhas de produção no `main.rs`), e não descreve a base atual. `State` já guarda mapas por chat (transcript, compositor, fila, active items, live runs, progresso, falhas, lacunas, arquivos, continuidade, unread, runs terminais) e o `apply_bridge` faz match de `UiEvent` para sessões/histórico, streaming/fila/cancelamento, arquivos/comandos, projeto/continuidade, downloads e conexão. A reconexão já tem dono dedicado: `state_reconnect.rs` (183 linhas, com testes dedicados em `state_reconnect_tests.rs`) centraliza `invalidate_daemon_state`, `should_discard_history`, `accepts_epoch`, `apply_conn`, `stream_target` e `correlated_active_item`; a ação `reconnect` no `main.rs` é chamadora fino da UI desse dono. O worker `bridge.rs` e os enums `Job`/`UiEvent` são contratos estáveis; os testes existentes em `main.rs` e `state_reconnect_tests.rs` cobrem os fluxos. Ordem explícita: esta change executa depois de `continuity-correctness` (AUR-106); a base de contratos a preservar é a árvore atual `864a76f` (epoch/reconexão/cancelamento/falha), não a base `9c017f0` anterior. As métricas estruturais são medidas contra a base atual `864a76f` para transparência; os números históricos (547/174) ficam apenas como referência.

## Goals / Non-Goals

**Goals:** separar o estado e a aplicação de eventos em módulos coesos com despacho fino; manter exatamente os mesmos jobs/estado/notificações; reduzir `apply_bridge` e funções extraídas para limites mensuráveis.

**Non-Goals:** mudar protocolo IPC, UI/renderização, worker `bridge.rs`, formato de persistência, texto de notices ou adicionar funcionalidades.

## Decisions

- **Estrutura por responsabilidade, não por tipo de arquivo.** Extrair de `main.rs` módulos irmãos: `state.rs` (tipos `State` e subestados + inicialização/transições comuns), `sessions.rs` (lista/histórico/seleção/renomear/criar/apagar e continuidade), `queue.rs` (compositor/fila/active item/retomada), `events.rs` (despacho de `UiEvent` e aplicação de stream/erro, com conexão/epoch delegados a `state_reconnect.rs`) e `resources.rs` (arquivos/projeto/modelos/cron/downloads/comandos). Manter UI em `main.rs` ou módulos de view existentes; `main.rs` continua entrypoint e wiring, sem nova política de sessão.
- **Reconexão permanece dona em `state_reconnect.rs`.** A decomposição não move nem reimplementa lógica de reconexão: `invalidate_daemon_state`, `should_discard_history`, `accepts_epoch`, `apply_conn`, `stream_target` e `correlated_active_item` ficam exclusivamente em `state_reconnect.rs`, com testes em `state_reconnect_tests.rs`. A ação de UI `reconnect` permanece no `main.rs` como chamadora fina (marca `Conn::Connecting`/`reconnect_pending`, chama `invalidate_daemon_state` e despacha `Job::Boot`). `sessions.rs`, `queue.rs` e `events.rs` não podem duplicar epoch, invalidação de cache nem correlação de run/item: o `apply_bridge` delega a esse dono o guard de epoch (`accepts_epoch`) e o braço `Conn` (`apply_conn`).
- **`apply_bridge` vira despacho fino.** `State::apply_bridge` valida/incrementa epoch se aplicável e delega para funções de categoria ≤60 linhas/CCN 15 (por exemplo sessão, stream, fila, recursos, conexão). As funções extraídas recebem `&mut State` e retornam `Vec<Job>`, preservando a assinatura/observação dos testes; nenhum estado global novo.
- **Contratos preservados após AUR-106.** `Job`, `UiEvent`, campos persistidos, epoch/reconexão e comportamento de cancelamento/reanexo/notificação permanecem idênticos aos da base pós-`continuity-correctness`. Testes existentes não devem ser reescritos para acomodar mudança de comportamento; adicionar testes que assertam que cada categoria de evento produz os mesmos jobs/estado e que `apply_bridge` não contém lógica de domínio.
- **Fronteira de teste.** Testes de módulo podem chamar helpers puros de transição/estado; os testes de integração existentes em `main.rs` continuam a exercitar `State::apply_bridge` como contrato público interno. Verificação: `cargo test --locked --manifest-path desktop-rune/Cargo.toml`.

## Limites estruturais e invariantes

- Pós-mudança: `State::apply_bridge` ≤60 linhas e CCN ≤15; todas as funções de produção novas/extraídas ≤60 linhas e CCN ≤15; nenhum arquivo novo de produção >500 linhas; `main.rs` não cresce e a lógica removida não é duplicada. Exceções existentes (UI) são registradas, não ampliadas.
- `quality_diff.py 864a76f` sobre `desktop-rune/src` produção sem REVIEW novo (a medição em `9c017f0` — 547 linhas/CCN 174 — é referência histórica no proposal.md, não base de comparação); arquivos de teste e `target/` ficam separados do orçamento de produção. Checar também que não há duplicação de handlers/estado, incluindo a lógica de reconexão que permanece apenas em `state_reconnect.rs`.
- Invariantes: mesma saída de estado/jobs para cada `UiEvent`; rascunhos/filas por sessão preservados; cancelamento continua confirmado; notificações/unread e cartões de arquivo inalterados.

## Risks / Trade-offs

- **[Mover métodos para módulos exige visibilidade]** → usar `pub(crate)` mínimo e manter donos de dados em `State` ou subestruturas; evitar campos duplicados entre módulos.
- **[Qualidade do diff e renames]** → `quality_diff` trata renomes como novos; decompor funções grandes enquanto move, com testes de regressão, em vez de apenas copiar blocos.
- **[Escopo de UI]** → não tentar dividir `main.rs` inteiro; extrair apenas Estado/sessões/fila/eventos/recursos e deixar view/eventos de renderização no arquivo atual para limitar o risco.