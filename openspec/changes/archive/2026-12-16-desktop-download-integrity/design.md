# Design

## Context

O protocolo já envia início, sequência e tamanho final; o worker grava diretamente no caminho escolhido.

## Goals / Non-Goals

**Goals:** Publicação atômica no Mac.

**Non-Goals:** mudar a detecção de arquivos no NAS.

## Decisions

Extrair o gravador do worker. Manter um temporário exclusivo no mesmo diretório para permitir substituição atômica. Aceitar um início, sequência desde 1, bytes dentro do limite e fim com tamanho igual ao anunciado e escrito. Fechar após flush bem-sucedido. Confirmar destino antes da substituição; se mudou, pedir nova confirmação.

## Risks / Trade-offs

Falhas de disco e cancelamento exigem limpeza em todas as saídas. O proprietário do temporário só remove o que criou.
