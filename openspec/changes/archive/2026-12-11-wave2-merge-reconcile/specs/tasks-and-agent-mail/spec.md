# Delta Specification: tasks-and-agent-mail

## ADDED Requirements

### Requirement: Совместимость миграций и контрактов Волны 2 с `sdd-101-unified-urls-wave1` и Волнами 1/3
Миграция Волны 2 `task_spec_links` и `admissions.task_id` MUST иметь уникальный префикс версии Goose `20261211130000_task_spec_links_and_admission_task_id.sql`, не пересекающийся с `20261211120000_sdd_101_unified_urls_wave1.sql`. Интерфейс `store.Repository` MUST объединять `TaskSpecLinkStore` и `URLAuditStore` (с compile-time проверками для `*PGStore` и `*MemoryStore`), `POST /api/v1/tasks` MUST передавать в `store.CreateTaskInput` одновременно `ID` (идемпотентность Волны 2), `ProjectKey` и `PrimaryRepoID` (`sdd-101-unified-urls-wave1`), а `internal/store/schema/schema.sql`, `api/openapi.json` и `internal/hubclient/client_gen.go` MUST содержать согласованное объединение всех таблиц и эндпоинтов `main` и Волны 2.

#### Scenario: Совместное применение миграций `sdd-101` и Волны 2 на PostgreSQL 17 без коллизий версий Goose
- **GIVEN** чистая изолированная схема PostgreSQL 17 с полным каталогом миграций `internal/store/migrations/`
- **WHEN** выполняется `store.RunMigrations` и прогоняются тесты `TestTaskSpecLinksAndAdmissionsPostgres`, `TestSchemaSQLMatchesMigrationsCatalog` и `TestSDD101`
- **THEN** миграции `20261211120000_sdd_101_unified_urls_wave1.sql` и `20261211130000_task_spec_links_and_admission_task_id.sql` применяются последовательно без ошибки дублирующейся версии Goose, `schema.sql` совпадает с живой схемой, а все тесты проходят

#### Scenario: Объединенный OpenAPI-экспорт и `POST /api/v1/tasks` сохраняют контракты `main` и Волны 2
- **GIVEN** ветка Волны 2 синхронизирована с `main` и выполнена перегенерация `make gen-hubclient`
- **WHEN** запускаются `TestExportOpenAPI30`, `TestTaskTraceabilityEndToEndWalkthroughAndRBAC` и тесты `sdd-101` в `./internal/api/...`
- **THEN** `api/openapi.json` совпадает с `ExportOpenAPI30`, а все эндпоинты Волны 2 и `sdd-101` проходят проверки без регрессий
