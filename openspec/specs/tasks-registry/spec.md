# Спецификация: tasks-registry

## Requirements

### Requirement: Детерминированная генерация реестра задач из сценариев OpenSpec
Пакет `internal/openspec` SHALL генерировать детерминированный `TaskRegistry` (`tasks.json`) на основе всех файлов `specs/*/spec.md` в каталоге изменения.

#### Scenario: Генерация детерминированного реестра из спецификаций возможностей
- **GIVEN** каталог изменения OpenSpec, содержащий один или несколько файлов `specs/<capability>/spec.md` с заголовками `#### Scenario:`
- **WHEN** вызывается `GenerateTaskRegistryFromSpecs(changeDir)`
- **THEN** функция MUST вернуть `TaskRegistry` с полями `ChangeSlug`, детерминированным `SpecSHA256` и упорядоченным списком `Scenarios`, инициализированных в статусе `pending`
- **AND** повторные вызовы на неизмененных спецификациях MUST возвращать идентичные `SpecSHA256` и идентификаторы сценариев

#### Scenario: Отклонение каталога изменения без спецификаций возможностей
- **GIVEN** каталог изменения без файлов `specs/*/spec.md`
- **WHEN** вызывается `GenerateTaskRegistryFromSpecs(changeDir)`
- **THEN** функция MUST вернуть ненулевую ошибку

### Requirement: Атомарная верификация сценариев и append-only журнал прогресса
Пакет `internal/openspec` SHALL атомарно обновлять `tasks.json` и дописывать строку `ProgressEntry` в `progress.jsonl` при каждой фиксации верификации сценария.

#### Scenario: Фиксация неуспешных и успешных верификаций сценария
- **GIVEN** каталог изменения с существующим `tasks.json`, содержащим сценарий в статусе `pending`
- **WHEN** вызывается `RecordScenarioVerification` сначала с `passed=false`, а затем с `passed=true`
- **THEN** `tasks.json` MUST атомарно обновиться до `failing`, а затем до `passing` с заполнением `LastVerifiedAt` и `EvidenceHash`
- **AND** `progress.jsonl` MUST содержать две append-only строки JSON, фиксирующие переходы `pending -> failing` и `failing -> passing` с полями `Actor`, `SessionID` и `Timestamp`

#### Scenario: Отклонение неизвестного идентификатора сценария при верификации
- **GIVEN** каталог изменения с существующим `tasks.json`
- **WHEN** вызывается `RecordScenarioVerification` с `scenarioID`, отсутствующим в `tasks.json`
- **THEN** функция MUST вернуть ненулевую ошибку без изменения `tasks.json` и `progress.jsonl`
