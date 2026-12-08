# Capability: fix-schema-sqlc-multirepo-integrity

## ADDED Requirements

### Requirement: Согласованность каталога `schema.sql` с миграциями `goose`
When в `internal/store/migrations/` добавляются или изменяются таблицы, колонки или ограничения, каталог `internal/store/schema/schema.sql` SHALL содержать полный набор актуальных таблиц, колонок, `CHECK`-ограничений и вычисляемых колонок, совпадающий с результатом применения всех миграций `goose`.

#### Scenario: Fitness-тест подтверждает синхронность `schema.sql` с миграциями `goose`
- **GIVEN** актуальные файлы `internal/store/migrations/*.sql` и `internal/store/schema/schema.sql`
- **WHEN** выполняется автоматический fitness-тест согласованности схемы в `internal/store`
- **THEN** каждая таблица из миграций `goose` присутствует в `schema.sql`, а при наличии PostgreSQL список таблиц `information_schema.tables` (кроме `goose_db_version` и `river_*`) совпадает с `schema.sql`

### Requirement: Уникальность `materials (source_id, external_key)` при `source_id IS NULL`
When в таблицу `materials` добавляется материал без внешнего источника (`source_id IS NULL`), PostgreSQL SHALL обеспечивать уникальность пары `(source_id, external_key)` с семантикой `NULLS NOT DISTINCT`, не допуская дубликатов по `external_key`.

#### Scenario: Повторная вставка локального материала с тем же `external_key` отклоняется БД
- **GIVEN** в таблице `materials` существует запись с `source_id IS NULL` и `external_key = "proposal:dup-check"`
- **WHEN** выполняется прямой `INSERT` второй записи в `materials` с `source_id IS NULL` и `external_key = "proposal:dup-check"`
- **THEN** PostgreSQL отклоняет вставку с нарушением ограничения уникальности (`23505`)
