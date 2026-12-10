# Delta Spec: openviking-and-context-pack

## ADDED Requirements

### Requirement: Provenance Gate и политика no-write-up при записи в OpenViking
Клиент `internal/openviking.Client` SHALL предоставлять метод `WriteResourceWithProvenance(ctx, uri, content, meta WriteProvenance)`, который вызывает `ValidateWriteProvenance(uri, meta)` до выполнения любого HTTP-запроса к OpenViking. Запись материала с уровнем целостности `untrusted_external` в `viking://resources/` без `Endorsed == true` и непустого `ProposalID` MUST блокироваться fail-closed с ошибкой `ErrUntrustedWriteBlocked` без отправки сетевых запросов. Опциональный флаг `ClientConfig.EnforceProvenance` SHALL позволять включать строгую проверку provenance на клиенте для `PutResource`.

#### Scenario: Блокировка no-write-up для unendorsed untrusted_external до HTTP-вызова
- **GIVEN** клиент `openviking.Client`, подключенный к тестовому HTTP-серверу
- **WHEN** вызывается `WriteResourceWithProvenance` для URI `viking://resources/specs/ext.md` с `IntegrityLevel: "untrusted_external"` и `Endorsed: false` (или пустым `ProposalID`)
- **THEN** метод возвращает ошибку, оборачивающую `ErrUntrustedWriteBlocked`
- **AND** на HTTP-сервер OpenViking не отправляется ни одного запроса

#### Scenario: Успешная запись endorsed-материала через WriteResourceWithProvenance
- **GIVEN** клиент `openviking.Client`, подключенный к тестовому HTTP-серверу OpenViking
- **WHEN** вызывается `WriteResourceWithProvenance` для URI `viking://resources/specs/ext.md` с `Source: "confluence"`, `IntegrityLevel: "untrusted_external"`, `Endorsed: true`, `ProposalID: "prop-42"`
- **THEN** проверка `ValidateWriteProvenance` проходит успешно
- **AND** клиент выполняет запись в OpenViking и возвращает `nil`

### Requirement: Bi-temporal жизненный цикл ADR (`valid_from`, `valid_until`, `superseded_by`)
Сущность `contracts.ADR` и хранилища `MemoryStore`/`PGStore` SHALL поддерживать bi-temporal поля `valid_from`, `valid_until` и `superseded_by`, а также метод `SupersedeADR(ctx, oldID, newID, supersededAt)`. При замещении ADR статус старой записи MUST переходить в `superseded`, поле `valid_until` MUST фиксировать момент прекращения действия, а `superseded_by` MUST ссылаться на идентификатор нового ADR. Самозамещение (`oldID == newID`) MUST отклоняться ошибкой.

#### Scenario: Замещение действующего ADR новым решением через SupersedeADR
- **GIVEN** два существующих ADR (`adrOld` и `adrNew`) в одном проекте
- **WHEN** вызывается `SupersedeADR(ctx, adrOld.ID, adrNew.ID, ts)`
- **THEN** `adrOld` получает статус `superseded`, `valid_until == ts` и `superseded_by == adrNew.ID`
- **AND** повторное чтение `GetADR(ctx, adrOld.ID)` возвращает обновленные bi-temporal поля
