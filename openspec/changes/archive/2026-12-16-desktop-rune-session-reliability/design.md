# Design

## Context

O daemon já limita a uma execução por chat. O worker Rust adia consultas enquanto aguarda stream_turn.

## Goals / Non-Goals

**Goals:** Separar estado por chat e execução.

**Non-Goals:** mudar o protocolo para clientes legados ou implementar notificações nesta change.

## Decisions

Separar compositor e fila do estado visual em main.rs. Capturar itens por ID no envio e avançar só ao concluir o item ativo. Processar streams por sessão com concorrência limitada e consultas independentes. Correlacionar chat, run_id e sequência; usar run_list e run_attach após reconexão, atualizando o histórico em caso de lacuna. Aguardar estado terminal após run_cancel.

## Risks / Trade-offs

Eventos atrasados podem atingir a sessão errada. Descartar eventos de outra geração e preservar edições recentes. Exercitar o worker com IPC simulado e incluir testes Rune e IPC em CI macOS.
