## ADDED Requirements

### Requirement: Runlog retention is enforced periodically

O daemon SHALL aplicar o prune de retenção do runlog no arranque e depois
periodicamente, enquanto a retenção estiver configurada. Runs `running` e runs
dentro da janela de retenção SHALL ser preservados. Retenção 0 SHALL desativar
o prune automático.

#### Scenario: Long-running daemon prunes old terminal runs

- **WHEN** o daemon está em execução há mais de um intervalo de prune e existem
  runs terminais fora da janela de retenção
- **THEN** esses runs e os respetivos eventos são removidos sem reiniciar o
  daemon

#### Scenario: Running and recent runs are preserved

- **WHEN** o prune corre e existe um run `running` antigo ou um run terminal
  dentro da janela
- **THEN** ambos permanecem no runlog

#### Scenario: Retention disabled

- **WHEN** a retenção está configurada como 0
- **THEN** nenhum prune automático é agendado
