# Design: Изоляция мультирепозиторности в /specs, /architecture и contextpack

## 1. Универсальная модель определения принадлежности репозиторию

Изоляция строится исключительно на данных из БД и стандартных полях без привязки к именам конкретных проектов:

- Для `SpecRecord`: канонический ключ `(repo_name, slug)`. Пустой `repo_name == ""` означает legacy/корневой (не привязанный к конкретному репозиторию) скоуп.
- Для `RepositoryRecord`: идентификатор репозитория `repo_id` (нормализуется через `strings.TrimSpace`).
- Для `MaterialRecord`: принадлежность к репозиторию определяется универсальной функцией `materialRepoName(m store.MaterialRecord) string`:
  1. Если в `m.Provenance["repo_name"]` (или `m.Provenance["repo_id"]`) задана непустая строка, используется ее `strings.TrimSpace`.
  2. Иначе, если `m.VikingURI` имеет стандартный префикс `viking://resources/repos/<repo_name>/...`, извлекается сегмент `<repo_name>`.
  3. Иначе возвращается `""` (общий/нескоупированный материал).

### Правило фильтрации материалов при заданном `repoName != ""`

Материал `m` допускается в выборку для `repoName`, если выполняется одно из условий:
- `materialRepoName(m)` совпадает с `repoName` (с учетом `strings.EqualFold` или точного совпадения после `TrimSpace`);
- `materialRepoName(m) == ""` (общие командные решения `ZoneTeam` или глобальные материалы без привязки к чужому репозиторию).

Материалы, у которых `materialRepoName(m) != ""` и не совпадает с `repoName`, **строго исключаются** из:
- пула кандидатов FTS и семантического поиска (post-filtering в `contextpack.Assemble` и `contextpack.HybridSearch`);
- списка `teamDecisions`;
- 1-hop расширения графа `Relations` (за исключением явно закрепленных `PinnedURIs` / `taskPinnedMaterials`, которые пользователь или задача закрепили вручную).

При пустом `repoName == ""` фильтрация по репозиторию не применяется (полная обратная совместимость).

## 2. Изменения в слое хранения (`internal/store`)

В `SpecProposalStore` добавляется метод для получения всех спецификаций независимо от `repo_name`:
- `ListAllSpecs(ctx context.Context) ([]SpecRecord, error)` (реализуется в `MemoryStore` и `PGStore` через SQL-запрос без `WHERE repo_name = $1`, с сортировкой по `repo_name, slug`).
- Существующие `ListSpecs(ctx)` (делегирует в `ListSpecsByRepo(ctx, "")`), `ListSpecsByRepo(ctx, repoName)` и `GetSpecByRepoSlug(ctx, repoName, slug)` сохраняют свои контракты.

## 3. Веб-страницы `/specs` и `/specs/{slug}` (`internal/api/specs_page.go`, `internal/api/views/specs*.templ`)

### `GET /specs`
- Поддерживает новый query-параметр `repo` (`strings.TrimSpace(req.URL.Query().Get("repo"))`).
- Загружает список доступных репозиториев: объединение `deps.Repo.ListRepositories(ctx)` и уникальных непустых `RepoName` из `deps.Repo.ListAllSpecs(ctx)`, отсортированных лексикографически.
- Если `repo != ""`, выбирает спецификации через `deps.Repo.ListSpecsByRepo(ctx, repo)`.
- Если `repo == ""`, выбирает все спецификации через `deps.Repo.ListAllSpecs(ctx)`.
- Сохраняет `repo` во всех URL фильтров (`AllURL`, `ApprovedURL`, `DraftURL`, `SupersededURL`, `ClearSearchURL`) и скрытом `<input type="hidden" name="repo">` формы поиска.
- В `views.SpecsPageData` добавляются поля:
  - `RepoFilter string`
  - `Repos []views.SpecRepoTab` (`Name`, `Count`, `URL`)
  - `AllReposURL string`
- В `views.SpecOverviewItem` добавляется `RepoName string`. Если `s.RepoName != ""`:
  - на карточке отображается бейдж репозитория;
  - `URLPath` формируется как `"/specs/" + url.PathEscape(s.Slug) + "?repo=" + url.QueryEscape(s.RepoName)`.

### `GET /specs/{slug}`
- Поддерживает query-параметр `repo`.
- Если `repo != ""`, вызывает `deps.Repo.GetSpecByRepoSlug(ctx, repo, slug)`.
- Если `repo == ""`, вызывает `deps.Repo.GetSpecBySlug(ctx, slug)`. Если не найдено (`store.ErrNotFound`), ищет среди `ListAllSpecs` совпадение по `ID == slug` (редирект с сохранением `?repo=` если `item.RepoName != ""`) или единственное совпадение по `Slug == slug` (если ровно одно, использует его; если несколько в разных репозиториях — возвращает 404/уточнение, не смешивая чужой репозиторий).
- В `views.SpecDetailPageData` добавляется `RepoName string` и `BackToSpecsURL string` (`/specs` или `/specs?repo=...`).

## 4. Веб-страница `/architecture` (`internal/api/architecture_page.go`, `internal/api/views/architecture.templ`)

- Параметр `?repo=<repo_id>` становится полноценным фильтром скоупа на `/architecture`:
  - Добавляется навигационная панель/селектор репозиториев (`RepoFilter string`, `RepoOptions []views.ArchRepoOption`) со сбросом на "Все репозитории".
  - При заданном `repo != ""` в `filteredNodes` включается сам `requestedRepo` и (для `landscape`) его прямые зависимости/потребители, а для `c2`/`c3` фокус фиксируется строго на `requestedRepo`; в `cards` показывается карточка выбранного репозитория (или отфильтрованный набор).
  - Параметр `repo` сохраняется при переключении `view` (`c2`, `c3`, `landscape`), `stack` и `drifted`.
  - Ссылка "Все спецификации" в шапке `/architecture` ведет на `/specs?repo=<requestedRepo>` при активном `repo`, иначе на `/specs`.
  - На каждой карточке репозитория `ArchRepoCard` добавляются прямые ссылки: на фокус в `/architecture?repo=<repo_id>` и на спецификации `/specs?repo=<repo_id>`.

## 5. `contextpack` и точки входа (`internal/contextpack`, `cmd/ctx`, `internal/api`, `internal/mcp`)

### `contextpack.Request` и `contextpack.SearchOptions`
- В `contextpack.Request` добавляется поле `RepoName string` (`json:"repo_name,omitempty"`).
- В `contextpack.SearchOptions` добавляется поле `RepoName string`.

### Логика `contextpack.Assemble`
1. **Определение `repoName`**:
   - Берется `strings.TrimSpace(req.RepoName)`.
   - Если пусто и задан `req.TaskID`, берется `strings.TrimSpace(task.RepoName)` (если поле заполнено у задачи).
2. **Разрешение `SpecSlug`**:
   - При `repoName != ""` сначала вызывается `repo.GetSpecByRepoSlug(ctx, repoName, slug)`, и только при `store.ErrNotFound` выполняется fallback на `repo.GetSpecBySlug(ctx, slug)`.
3. **Изоляция `activeMats`**:
   - При `repoName != ""` материалы из других репозиториев отфильтровываются до построения `byURI`, `byID`, `byDir` и `teamDecisions` (при этом `taskPinnedMaterials` и явные `PinnedURIs` по-прежнему могут быть добавлены, если были закреплены явно).
4. **Скоупинг `buildC4L1ArchitectureOverview(ctx, repo, repoName)`**:
   - Если `repoName == ""`, сохраняется текущее поведение (обзор всех зарегистрированных репозиториев).
   - Если `repoName != ""`:
     - Включается полное C1/C2/C3 описание для `repoName`.
     - Для прямых 1-hop провайдеров (из `DependsOn`) и потребителей (кто зависит от `repoName`) добавляется только компактная L1-строка (`Repo: <id> (<kind>/<stack>)` + релевантные контракты), без их внутренних C2-контейнеров и C3-компонентов.
     - Несвязанные репозитории полностью исключаются из `ArchitectureOverview`.

### Логика `contextpack.HybridSearch`
- При `opts.RepoName != ""` выполняется тот же post-filtering активных материалов по `materialRepoName(m)`, исключая документы чужих репозиториев из FTS и семантических результатов.

### CLI, HTTP API и MCP
- `cmd/ctx/core_cmd.go`: в `PackCmd` добавляется флаг `Repo string` (`name:"repo" help:"Ограничить сборку контекста указанным репозиторием (repo_name)"`), передаваемый в `contextpack.Request.RepoName`.
- `internal/api/server.go`: `GET /api/v1/context/search` принимает query-параметр `repo_name` (алиас `repo`) и передает в `contextpack.SearchOptions.RepoName`; `POST /api/v1/context/pack` автоматически принимает `repo_name` через `contextpack.Request`.
- `internal/mcp/server.go`: `sdd_get_context_pack` принимает `repo_name` через `contextpack.Request`; `sdd_search_context` принимает `repo_name` и передает в `contextpack.SearchOptions.RepoName`.
- `internal/ctxclient/worktree.go`: при сборке контекстного пакета для задачи передает `RepoName: task.RepoName` (если задано).
