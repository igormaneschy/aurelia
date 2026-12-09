## ADDED Requirements

### Requirement: Bounded concurrent job execution

O scheduler SHALL processar até dois jobs devidos em paralelo, mantendo o lock
por `jobID` e a agregação de erros do lote. O scheduler SHALL NOT iniciar um
terceiro job enquanto os dois slots estiverem ocupados.

#### Scenario: Two jobs overlap

- **WHEN** dois jobs estão devidos e o primeiro demora
- **THEN** o segundo começa antes de o primeiro terminar

#### Scenario: Third job waits for a slot

- **WHEN** três jobs estão devidos e dois slots estão ocupados
- **THEN** o terceiro só começa depois de um dos dois terminar

#### Scenario: One job fails to persist

- **WHEN** um job em execução falha a persistência enquanto outro está no seu slot
- **THEN** o outro continua, o erro é agregado no fim e o lote não aborta

#### Scenario: Same job is not duplicated

- **WHEN** o mesmo `jobID` aparece duas vezes no lote
- **THEN** apenas uma execução corre e a segunda é ignorada pelo lock
