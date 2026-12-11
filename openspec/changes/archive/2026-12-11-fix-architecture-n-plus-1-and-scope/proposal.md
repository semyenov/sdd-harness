# Proposal: Устранение N+1 и сохранение scope-фильтров на /architecture

## Why

На странице `GET /architecture` (`internal/api/architecture_page.go:43-160`, `internal/api/views/architecture.templ:135-147`) выявлены три взаимосвязанные проблемы производительности и UX-фильтрации (утвержденное предложение `b5904dce-c6ff-4a79-aaa6-196ead10465f`):

1. **N+1 SQL-запросов к БД**: обработчик вызывает `deps.Repo.ListRepoDependencies(ctx, repo.RepoID)` в цикле по всем репозиториям из `allRepos`, создавая `1 + N` обращений к PostgreSQL на каждый рендер страницы.
2. **Потеря контекста `repo` и `view` в ссылках фильтров**: вкладки `Все`, `Устаревшие контракты` и стеки (`?stack=...`) в `views/architecture.templ` формируют жестко заданные URL (`/architecture`, `/architecture?drifted=1`, `/architecture?stack=...`), сбрасывая активный scope (`repo`) и режим просмотра (`view`).
3. **Несогласованные глобальные счетчики**: `TotalRepos`, `TotalEdges`, `DriftedEdges` и `stackCounts` вычисляются по всем репозиториям до применения `scopedRepoIDs`, из-за чего в скоупированном режиме (`?repo=<repo>` или `?repo=project:<name>`) бейджи вкладок не соответствуют отображаемому подмножеству сервисов.

## What Changes

- **Батч-загрузка зависимостей в `internal/store/`**: добавляется метод `ListAllRepoDependencies(ctx context.Context) ([]RepoDependency, error)` в интерфейс `Repository`, SQL-запрос в `internal/store/queries/multirepo.sql` (с регенерацией `sqlc`), а также реализации в `PGStore` и `MemoryStore`.
- **Устранение N+1 в `GET /architecture`**: обработчик `internal/api/architecture_page.go` вызывает `ListAllRepoDependencies` один раз вместо цикла `ListRepoDependencies`, группируя зависимости по `ConsumerRepoID` и `ProviderRepoID` в памяти. При ошибке батч-запроса обработчик fail-closed возвращает `500 Internal Server Error` вместо молчаливого игнорирования ошибки.
- **Сохранение `repo` и `view` в ссылках фильтров**: в `ArchitecturePageData` добавляются предсобранные URL (`AllFilterURL`, `DriftedFilterURL`, а также `URL` в `ArchStackTab`), которые строятся в обработчике с сохранением активных параметров `repo` и `view` (если они заданы), и используются в `internal/api/views/architecture.templ`.
- **Скоупированные счетчики**: при активном `requestedRepo` (`scopedRepoIDs`) счетчики `TotalRepos`, `TotalEdges`, `DriftedEdges` и `stackCounts` вычисляются строго по репозиториям и ребрам внутри `scopedRepoIDs`, согласованно с отображаемыми карточками и графом.

## Boundaries & Constraints

- Чистый Go 1.26+, единый `go.mod`, без Node.js/Python/TypeScript; шаблоны компилируются через `templ`.
- Сохраняются все существующие инварианты `GET /architecture`: аутентификация (`#login-form` для неавторизованных), строгий `Content-Security-Policy`, `Cache-Control: no-store`, отсутствие inline `style=""`, строгое экранирование URL/HTML.
- Изменения в `internal/store/` затрагивают только `multirepo` и не требуют новых миграций схемы БД (используется существующая таблица `repo_dependencies`).
- Обратная совместимость `ListRepoDependencies(ctx, consumerRepoID)` сохраняется для остальных вызывающих сторон.

## Non-Goals

- Изменение визуального дизайна SVG-диаграмм C1/C2/C3/landscape или алгоритма раскладки.
- Пагинация или серверный поиск на `/architecture`.
- Изменение логики вычисления `scopedRepoIDs` для `project:` и repo-scope.
