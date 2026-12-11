# Возможность: typed-handoff

Типизированные полезные нагрузки межагентной передачи управления (handoff) в `internal/contracts` требуют проверяемых ссылок на доказательства и обеспечивают соблюдение ограничений на циклы и число переходов (hops) для предотвращения каскадных сбоев MAST.

## ADDED Requirements

### Requirement: Типизированная полезная нагрузка передачи управления требует проверяемых ссылок на доказательства

`ValidateTypedHandoff` MUST отклонять любую структуру `TypedHandoffPayload`, которая не содержит записей `Evidence` (`ErrMissingEvidence`) или содержит `EvidenceRef` с нераспознанным `Kind` (вне `commit`, `test_run`, `file_diff`, `spec_sha`), пустым `Ref` или некорректным дайджестом `SHA256` (`ErrInvalidEvidenceRef`).

#### Scenario: Передача управления с валидными доказательствами проходит валидацию
- **GIVEN** структура `TypedHandoffPayload` с непустыми `FromAddress`, `ToAddress`, `TaskID`, `Summary`, значением `HopCount` в пределах лимита, ациклической цепочкой `Chain` и хотя бы одной валидной ссылкой `EvidenceRef` (например, `Kind: "commit"`, `Ref: "a1b2c3d"`)
- **WHEN** вызывается `ValidateTypedHandoff(payload, 4)`
- **THEN** функция возвращает `nil`

#### Scenario: Передача управления без доказательств отклоняется
- **GIVEN** структура `TypedHandoffPayload` с пустым срезом `Evidence`
- **WHEN** вызывается `ValidateTypedHandoff(payload, 4)`
- **THEN** функция возвращает ошибку, оборачивающую `ErrMissingEvidence`

#### Scenario: Передача управления с недопустимым типом доказательства или некорректным SHA256 отклоняется
- **GIVEN** структура `TypedHandoffPayload`, содержащая `EvidenceRef` с неподдерживаемым `Kind` или `SHA256`, не являющимся 64-символьной шестнадцатеричной строкой
- **WHEN** вызывается `ValidateTypedHandoff(payload, 4)`
- **THEN** функция возвращает ошибку, оборачивающую `ErrInvalidEvidenceRef`

### Requirement: Антикаскадное обнаружение циклов и контроль лимита переходов

`ValidateTypedHandoff` MUST предотвращать пинг-понг циклы MAST и неограниченные каскады передачи управления, отклоняя полезные нагрузки, в которых `ToAddress` уже присутствует в `Chain` (без учета регистра) или равен `FromAddress` (`ErrHandoffCycle`), а также отклоняя полезные нагрузки, в которых `HopCount` или `len(Chain)` превышает `maxHops` (по умолчанию `4`, если `maxHops <= 0`) (`ErrHandoffMaxHopsExceeded`).

#### Scenario: Цикл в цепочке передачи управления отклоняется
- **GIVEN** структура `TypedHandoffPayload`, в которой `ToAddress` (`codex@wt-1`) уже присутствует в `Chain` (`["codex@wt-1", "agy@wt-2"]`)
- **WHEN** вызывается `ValidateTypedHandoff(payload, 4)`
- **THEN** функция возвращает ошибку, оборачивающую `ErrHandoffCycle`

#### Scenario: Передача управления самому себе отклоняется как цикл
- **GIVEN** структура `TypedHandoffPayload`, в которой `FromAddress` и `ToAddress` совпадают
- **WHEN** вызывается `ValidateTypedHandoff(payload, 4)`
- **THEN** функция возвращает ошибку, оборачивающую `ErrHandoffCycle`

#### Scenario: Передача управления, превышающая лимит переходов по умолчанию или явный лимит, отклоняется
- **GIVEN** структура `TypedHandoffPayload` с `HopCount: 5` и `maxHops: 0` (значение по умолчанию `4`)
- **WHEN** вызывается `ValidateTypedHandoff(payload, 0)`
- **THEN** функция возвращает ошибку, оборачивающую `ErrHandoffMaxHopsExceeded`
