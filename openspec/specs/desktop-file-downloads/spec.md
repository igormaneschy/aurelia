# desktop-file-downloads Specification

## Purpose

Permite ao utilizador descarregar no Mac ficheiros que o agente criou no daemon,
seja no cwd do projeto ou num workspace temporário da sessão local.

## Requirements

### Requirement: Generated files are detected per run

O daemon SHALL registar, no fim de cada run local, os ficheiros regulares
novos/alterados desde o início do run no cwd efectivo. Sessões locais sem
projeto SHALL usar um workspace temporário por sessão. O scan SHALL excluir
symlinks, diretórios de sistema (`.git`, `node_modules`, `uploads` de entrada,
etc.) e SHALL limitar quantidade e tamanho.

#### Scenario: File created in a project

- **WHEN** o agente cria `relatorio.md` no cwd do projeto durante o run
- **THEN** o run emite um evento de ficheiro com nome, caminho relativo e tamanho

#### Scenario: File created without a project

- **WHEN** a sessão local não tem projeto e o agente cria um ficheiro
- **THEN** o ficheiro é criado no workspace temporário da sessão
- **AND** o evento de ficheiro aponta para esse workspace

#### Scenario: Noisy files are ignored

- **WHEN** o run altera ficheiros em `.git` ou `node_modules`
- **THEN** esses ficheiros não aparecem como descarregáveis

### Requirement: Desktop presents generated files for download

O Desktop SHALL mostrar os ficheiros gerados na conversa com nome, tamanho e uma
acção de download apenas quando o pedido do utilizador implicar criação de um
ficheiro/documento ou download/envio explícito. O evento SHALL ser reproduzido
em reattach e o cartão SHALL não duplicar ficheiros já apresentados. Os
metadados SHALL ser persistidos no runlog e reconstruídos via `file_list` ao
abrir/trocar de sessão.

#### Scenario: File card appears

- **WHEN** o run termina com um ficheiro gerado
- **THEN** o Desktop mostra um cartão de ficheiro com botão Descarregar

#### Scenario: Reattach replays the file

- **WHEN** o cliente reata a um run que já terminou
- **THEN** o cartão de ficheiro é reconstruído a partir dos eventos guardados

#### Scenario: No card without file intent

- **WHEN** o run cria ou altera ficheiros mas o pedido do utilizador não pediu
  criação de documento nem download/envio
- **THEN** o Desktop não mostra cartão de ficheiro

#### Scenario: Card survives a session switch

- **WHEN** o utilizador troca de chat e volta à sessão onde o ficheiro foi criado
- **THEN** o cartão de ficheiro continua visível e descarregável

### Requirement: Downloads are root-validated and streamed

O download SHALL validar que o caminho resolvido está dentro do cwd do projeto
ou do workspace temporário da sessão. O daemon SHALL enviar os bytes em chunks
e o Desktop SHALL gravar apenas no destino escolhido pelo utilizador.

#### Scenario: Download a generated file

- **WHEN** o utilizador clica em Descarregar
- **THEN** o Desktop pede um destino e grava os bytes recebidos
- **AND** confirma o caminho e o tamanho

#### Scenario: Path outside the allowed root is rejected

- **WHEN** o pedido de download aponta para fora do projeto/temporário
- **THEN** o daemon recusa com erro accionável
- **AND** não envia bytes

#### Scenario: Oversized file is rejected

- **WHEN** o ficheiro excede o limite configurado
- **THEN** o download é recusado sem criar ficheiro parcial no destino

### Requirement: Telegram behavior is unchanged

A deteção e o download SHALL ser exclusivos das sessões locais do Desktop; o
Telegram SHALL manter o comportamento actual.

#### Scenario: Telegram run does not create temp workspace

- **WHEN** uma mensagem do Telegram corre sem projeto
- **THEN** continua sem ferramentas de ficheiro e sem workspace temporário

### Requirement: Atomic download completion

O Desktop SHALL preservar o destino até validar e concluir a transferência. Uma falha SHALL remover apenas os temporários desta operação.

#### Scenario: Recusa antes de iniciar
- **WHEN** o daemon recusa o download antes do primeiro bloco
- **THEN** um arquivo anterior permanece idêntico e o erro é visível

#### Scenario: Transferência incompleta
- **WHEN** há desconexão, bloco repetido ou fora de ordem, fim sem início, tamanho divergente ou falha de escrita
- **THEN** nenhum arquivo parcial é publicado e o destino anterior permanece intacto

#### Scenario: Substituição confirmada
- **WHEN** o usuário confirma a substituição e todos os bytes são validados
- **THEN** o arquivo completo substitui o anterior e o cliente exibe caminho e tamanho

#### Scenario: Seleção cancelada
- **WHEN** o usuário cancela a escolha do destino
- **THEN** nenhum arquivo é criado ou alterado
