# Design: Устранение N+1 и сохранение scope-фильтров на /architecture

## Архитектурные границы (C3)

Изменения локализованы в двух C3-компонентах согласно `openspec/architecture.yaml`:
- `store` (`internal/store`, `internal/store/queries`, `internal/store/dbgen`): добавление батч-запроса `ListAllRepoDependencies`.
- `api` (`internal/api`, `internal/api/views`): использование батч-запроса в `registerArchitecturePageRoutes`, скоупированный подсчет счетчиков и передача URL фильтров в `ArchitecturePage`.

Новые межкомпонентные зависимости не вводятся (`api -> store` уже разрешен). Граница OpenViking AGPL-3.0 не затрагивается.

## Слой хранилища (`internal/store`)

1. В `internal/store/queries/multirepo.sql` добавляется запрос:
   ```sql
   -- name: ListAllRepoDependencies :many
   SELECT consumer_repo_id, provider_repo_id, contract_slug, pinned_sha256, drifted, updated_at
   FROM repo_dependencies
   ORDER BY consumer_repo_id ASC, provider_repo_id ASC, contract_slug ASC;
   ```
2. `sqlc generate` обновляет `internal/store/dbgen/multirepo.sql.go`.
3. В интерфейс `Repository` (`internal/store/multirepo.go`) добавляется метод:
   ```go
   ListAllRepoDependencies(ctx context.Context) ([]RepoDependency, error)
   ```
4. `PGStore.ListAllRepoDependencies` вызывает `s.q.ListAllRepoDependencies(ctx)` и мапит строки в `[]RepoDependency`.
5. `MemoryStore.ListAllRepoDependencies` собирает все записи из `m.repoDeps`, копирует срез и сортирует детерминированно по `(ConsumerRepoID, ProviderRepoID, ContractSlug)`.

## Обработчик `GET /architecture` (`internal/api/architecture_page.go`)

### 1. Батч-загрузка зависимостей и fail-closed обработка ошибок
- Вместо цикла `for _, repo := range allRepos { deps.Repo.ListRepoDependencies(...) }` выполняется один вызов:
  ```go
  allDeps, err := deps.Repo.ListAllRepoDependencies(ctx)
  if err != nil {
      renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
      return
  }
  ```
- По результатам `allDeps` за один проход заполняются `allDepsByRepo[d.ConsumerRepoID]` и `usedByMap[d.ProviderRepoID]`.

### 2. Скоупированные счетчики
- Сначала вычисляется `scopedRepoIDs` (как сейчас: для `project:` через `repoResolver.repoMatchesProject`, для обычного `repo` — сам репозиторий, его провайдеры и его потребители).
- При обходе `allRepos`:
  - `repoOptions` по-прежнему формируется по всем `allRepos`.
  - Если `requestedRepo != "" && !scopedRepoIDs[repo.RepoID]`, репозиторий пропускается ДО инкремента `scopedTotalRepos`, `stackCounts`, `totalEdges` и `driftedEdges`.
  - Для ребер репозитория внутри скоупа: если `requestedRepo != ""`, в `totalEdges`, `driftedEdges` и `repoDrifted` учитываются только ребра, у которых оба конца принадлежат `scopedRepoIDs` (`scopedRepoIDs[d.ConsumerRepoID] && scopedRepoIDs[d.ProviderRepoID]`), что согласовано с `filteredEdges`.
  - `TotalRepos` в `ArchitecturePageData` устанавливается в `scopedTotalRepos` (при пустом `requestedRepo` это равно `len(allRepos)`).

### 3. Сохранение `repo` и `view` в ссылках фильтров
- Вводится единый хелпер `buildArchFilterURL(stack string, drifted bool) string`:
  - Формирует `url.Values{}`.
  - Если `requestedRepo != ""` -> `q.Set("repo", requestedRepo)`.
  - Если `requestedView != ""` -> `q.Set("view", requestedView)`.
  - Если `stack != ""` -> `q.Set("stack", stack)`.
  - Если `drifted` -> `q.Set("drifted", "1")`.
  - Возвращает `"/architecture"` при пустом `q`, иначе `"/architecture?" + q.Encode()`.
- В `views.ArchStackTab` добавляется поле `URL string`.
- В `views.ArchitecturePageData` добавляются поля `AllFilterURL string` и `DriftedFilterURL string`.
- В `internal/api/views/architecture.templ` (строки 135-147) ссылки используют `data.AllFilterURL`, `data.DriftedFilterURL` и `st.URL` (с безопасным fallback на `/architecture`, `/architecture?drifted=1`, `/architecture?stack=...`, если поле пустое).

## Безопасность и ошибки

- Все query-параметры кодируются через `url.Values.Encode()`, исключая XSS и инъекцию атрибутов.
- При ошибке `ListAllRepoDependencies` страница возвращает `500 Internal Server Error` через `renderErrorPage`, не отдавая частично собранный граф с пустыми зависимостями.
- Заголовки `Content-Security-Policy` и `Cache-Control: no-store` сохраняются без изменений.
