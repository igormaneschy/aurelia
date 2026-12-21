# Spec Delta

## MODIFIED Requirements

### Requirement: Go, bridge, Rune and IPC gates remain
`ci.yml` SHALL manter testes Go com coverage e build, testes `-race` incluindo `internal/bridge`, typecheck/build/test do bridge com verificação de sincronia do bundle, e testes do Rune e do cliente IPC. O job visível `desktop-rune`, único consumidor de runner macOS, SHALL executar somente quando selecionado e em evento de distribuição; pull requests e pushes de branch SHALL NOT alocar macOS. Nenhum gate SHALL usar `continue-on-error`.

#### Scenario: Go gate
- **WHEN** mudanças Go ou de dependências selecionam o gate
- **THEN** testes com coverage, `go test -race` incluindo `./internal/bridge`, relatório de coverage e build executam e qualquer falha reprova

#### Scenario: Bridge gate
- **WHEN** mudanças no bridge, bundle ou dependências selecionam o gate
- **THEN** typecheck, build, testes do bridge e verificação de sincronia do bundle executam e qualquer divergência reprova

#### Scenario: Rune and IPC gate
- **WHEN** mudanças no Rune, IPC ou dependências correspondentes selecionam o gate
- **THEN** os testes Rust do Rune e do crate IPC executam no job visível `desktop-rune` somente quando o job é selecionado e o evento é de distribuição (release, workflow_dispatch ou push em `refs/tags/v*`); em pull requests e pushes de branch o job é pulado sem alocar runner macOS; falha desse check visível reprova o próprio job, sem bloquear o `ci-required` (não obrigatório)
