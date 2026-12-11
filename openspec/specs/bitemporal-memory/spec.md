# Дельта-спецификация: битемпоральные метаданные памяти в OpenViking

## ADDED Requirements

### Requirement: Битемпоральная запись памяти и потокобезопасное хранилище
`internal/openviking` SHALL предоставлять тип `TemporalRecord` (`URI`, `Title`, `Summary`, `ValidFrom`, `ValidUntil`, `SupersededBy`) и потокобезопасное хранилище `TemporalStore`, поддерживающее методы `Upsert`, `Supersede` и `ActiveAt`.

#### Scenario: Upsert и точечная фильтрация по времени через ActiveAt
- **GIVEN** хранилище `TemporalStore`, заполненное через `Upsert` записями с различными метками времени `ValidFrom` и опциональными метками `ValidUntil`
- **WHEN** вызывается `ActiveAt(at)` для конкретного момента времени `at`
- **THEN** возвращаются только записи, удовлетворяющие условию `ValidFrom <= at` и (`ValidUntil == nil` или `at < *ValidUntil`), в детерминированном порядке по `URI`.

#### Scenario: Supersede закрывает интервал действия старой записи и связывает ее с заменой
- **GIVEN** хранилище `TemporalStore`, содержащее активную запись `oldURI`, действительную с `t0`
- **WHEN** вызывается `Supersede(oldURI, newURI, t1)`
- **THEN** у старой записи устанавливается `ValidUntil` равным `t1` и `SupersededBy` равным `newURI`, `ActiveAt(t)` включает `oldURI` при `t0 <= t < t1`, а `ActiveAt(t1)` исключает `oldURI`.

#### Scenario: Supersede отклоняет отсутствующие или невалидные URI
- **GIVEN** хранилище `TemporalStore` без `missingURI`
- **WHEN** вызывается `Supersede("missingURI", "newURI", t1)` либо `Supersede` с пустым `oldURI` или `newURI`
- **THEN** `Supersede` возвращает ненулевую ошибку без изменения существующих записей.

#### Scenario: Конкурентные чтения и записи остаются свободными от гонок данных
- **GIVEN** общее хранилище `TemporalStore`
- **WHEN** несколько горутин конкурентно вызывают `Upsert`, `Supersede` и `ActiveAt`
- **THEN** все операции завершаются без гонок данных и паник, а возвращенные записи изолированы от последующих изменений хранилища.
