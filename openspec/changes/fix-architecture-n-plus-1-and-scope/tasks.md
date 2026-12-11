# Tasks: Устранение N+1 и сохранение scope-фильтров на /architecture

## 1. Слой хранилища: батч-запрос зависимостей
- [x] 1.1 Добавить SQL-запрос `ListAllRepoDependencies` в `internal/store/queries/multirepo.sql` и регенерировать `internal/store/dbgen/multirepo.sql.go` через `sqlc generate`.
- [x] 1.2 Добавить метод `ListAllRepoDependencies(ctx context.Context) ([]RepoDependency, error)` в интерфейс `Repository` (`internal/store/multirepo.go`), а также реализовать его в `PGStore` (`internal/store/multirepo_postgres.go`) и `MemoryStore` (`internal/store/multirepo_memory.go`).
- [x] 1.3 Добавить unit-тест для `MemoryStore.ListAllRepoDependencies` (детерминированная сортировка и пустой результат) и проверку в `internal/store` postgres-тестах.

## 2. Обработчик `/architecture` и шаблон `views/architecture.templ`
- [x] 2.1 В `internal/api/architecture_page.go` заменить цикл `ListRepoDependencies` на один вызов `ListAllRepoDependencies` с fail-closed обработкой ошибки (`500 Internal Server Error`).
- [x] 2.2 Перенести подсчет `TotalRepos`, `TotalEdges`, `DriftedEdges` и `stackCounts` после фильтрации по `scopedRepoIDs` (учитывая только ребра внутри скоупа при активном `repo`).
- [x] 2.3 Добавить `AllFilterURL`, `DriftedFilterURL` в `views.ArchitecturePageData` и `URL` в `views.ArchStackTab`; формировать их в `architecture_page.go` с сохранением `repo` и `view`; обновить `internal/api/views/architecture.templ` и регенерировать `internal/api/views/architecture_templ.go`.

## 3. Тесты и верификация
- [x] 3.1 Добавить герметичные тесты в `internal/api/architecture_page_test.go`, покрывающие все сценарии ниже (подсчет вызовов БД без N+1, сохранение `repo` и `view` в ссылках фильтров, скоупированные счетчики, fail-closed `500` при ошибке `ListAllRepoDependencies`).
- [x] 3.2 Выполнить `make check`, `ctx agent arch check --dir .` и `ctx agent spec validate --dir . --change fix-architecture-n-plus-1-and-scope`. При изменении `internal/store/` прогнать `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` на одноразовом контейнере PostgreSQL 17 и удалить контейнер.

## Scenario -> Test Mapping

| OpenSpec Scenario | Test Function / Verification |
|---|---|
| Загрузка зависимостей на `/architecture` выполняется одним батч-запросом без N+1 | `TestArchitecturePageUsesSingleBatchDependencyQuery` (`internal/api/architecture_page_test.go`) |
| Ошибка батч-загрузки зависимостей возвращает 500 Internal Server Error | `TestArchitecturePageBatchDependencyErrorReturns500` (`internal/api/architecture_page_test.go`) |
| Ссылки фильтров на `/architecture` сохраняют активные параметры `repo` и `view` | `TestArchitecturePageFilterLinksPreserveRepoAndView` (`internal/api/architecture_page_test.go`) |
| Счетчики вкладок и дрифта на `/architecture` согласованы с активным `scopedRepoIDs` | `TestArchitecturePageCountersMatchScopedRepos` (`internal/api/architecture_page_test.go`) |
