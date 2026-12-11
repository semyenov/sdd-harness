# Design: Единые канонические URL и связность C2 -> C3 -> Specs

## Architecture

### 1. Границы C3 и владение данными

Изменения локализованы в двух C3-компонентах согласно `openspec/architecture.yaml` и самом манифесте:
- `openspec/architecture.yaml`: заполнение `container_id` (для одноконтейнерных C3-компонентов) и `specs[]` (канонические capability из `openspec/specs/`).
- `api` (`internal/api`, `internal/api/views`): канонический роутинг и резолвинг URL (`canonical_urls.go`, `server.go`), рендеринг спецификаций и ревизий (`specs_page.go`, `views/spec_detail.templ`), интерактивная C2 -> C3 фильтрация и канонические ссылки на архитектуре (`architecture_page.go`, `architecture_svg.go`, `views/architecture.templ`), классификация `spec_kind="contract"` при регистрации репозитория (`repos_api.go`).
- `contextpack` (`internal/contextpack/pack_arch_l1.go`): проброс `container_id` и `specs[]` в детерминированный текстовый L1-обзор `buildC4L1ArchitectureOverview`.

Новые межкомпонентные импорты не вводятся (`api -> store/contracts/views/web`, `contextpack -> store`). Пакеты `internal/store/*`, `internal/service/*`, `internal/openspec/*`, `internal/api/tasks.go` и `internal/api/decision_actions.go` не изменяются. Граница OpenViking AGPL-3.0 сохраняется без изменений.

### 2. Единая грамматика канонических URL и защита от коллизий

В `internal/api/canonical_urls.go` вводятся детерминированные правила формирования и разбора браузерных URL:

1. **Зарезервированные корневые сегменты (`reservedRootSegments`)**:
   - Глобальные Web UI разделы: `inbox`, `tasks`, `proposals`, `specs`, `agents`, `architecture`, `adrs`, `events`, `timeline`, `team`, `pages`, `reviews`, `review`, `handoffs`, `ui`, `login`, `logout`.
   - Системные пути, API, статика и дистрибуция: `api`, `mcp`, `health`, `schemas`, `openapi`, `docs`, `assets`, `static`, `downloads`, `install.sh`, `favicon.ico`, `robots.txt`, `metrics`.
   - Удаленные короткие префиксы: `t`, `s`, `p`, `r` (должны по-прежнему возвращать `404 Not Found`).
   - Функции `isReservedRootSegment(seg string) bool` и `CheckCanonicalRouteCollisions(repos []store.RepositoryRecord) []string` гарантируют, что проектное имя `<project>` никогда не перехватывает системные и глобальные маршруты.

2. **Вычисление сегментов `(project, repo)` для репозитория**:
   - Для `repo_id` вида `<org>/<name>` (например `semyenov/sdd-harness` или `acme/payments-core`):
     - `project` берется из `extractRepoProjectID(rec)` (если запись найдена в реестре, иначе `<org>`).
     - `repo` берется как короткое имя `<name>` после первого `/` (без повторения владельца Git).
   - Для односегментного `repo_id` (например `service-a`):
     - `project` берется из `extractRepoProjectID(rec)` (если не пусто, иначе `"default"`).
     - `repo` равен `repo_id`.
   - Для глобальных спецификаций без репозитория (`repo_name == ""`) каноническим адресом остается `/specs/<slug>`.
   - Если вычисленный `project` попадает в `reservedRootSegments`, генератор не строит конфликтующий корневой URL и безопасно откатывается к query-параметру `?repo=`.

3. **Канонические маршруты (регистрируются в `NewRouter` после всех глобальных маршрутов через `registerCanonicalURLRoutes(r, deps)`)**:
   - `GET /{project}/tasks/{key}`:
     - Отклоняет зарезервированный `project` статусом `404`.
     - Аутентификация выполняется строго ДО чтения задач из БД (`renderLoginPage` для неавторизованных).
     - Разрешает задачу в рамках проекта `project` по `key`: если `key` является UUID, читает `GetTask(ctx, key)` и проверяет принадлежность к `project` через `ListTaskRepositories`; иначе ищет задачу по `strings.EqualFold(t.TicketKey, key)` среди задач проекта `project`.
     - Если задача не найдена, не принадлежит `project` или недоступна актору, возвращает общий `404 Not Found` без раскрытия названия и репозитория.
     - Рендерит страницу треда (`views.ThreadPage` через `buildTaskThreadView`), не читая и не изменяя cookie `ctx_repo`.
   - `GET /{project}/architecture`:
     - Отклоняет зарезервированный `project` статусом `404`.
     - Аутентификация ДО чтения БД.
     - Проверяет наличие хотя бы одного зарегистрированного репозитория в `project` (иначе `404`).
     - Рендерит `ArchitecturePage` в скоупе `project:<project>`, игнорируя и не модифицируя `ctx_repo`.
   - `GET /{project}/{repo}/architecture`:
     - Отклоняет зарезервированный `project` статусом `404`.
     - Аутентификация ДО чтения БД.
     - Разрешает `(project, repo)` в канонический `repo_id` среди зарегистрированных репозиториев (иначе `404`).
     - Рендерит `ArchitecturePage` в скоупе данного `repo_id` с поддержкой `?view=c2|c3|landscape`, `?container=<id>`, `?stack=`, `?drifted=1`, игнорируя и не модифицируя `ctx_repo`.
   - `GET /{project}/{repo}/specs/{slug}` и `GET /{project}/{repo}/specs/{slug}/revisions/{rev}`:
     - Отклоняет зарезервированный `project` статусом `404`.
     - Аутентификация ДО чтения БД.
     - Валидирует `slug` (длина <= 128, без `/`, `\`, `..`) и `rev` (целое число >= 1, иначе `400 Bad Request`).
     - Разрешает `(project, repo)` в `repo_id`, читает спецификацию `GetSpecByRepoSlug(ctx, repoID, slug)` и проверяет доступность исходного материала (`Exposure == ExposureActive` и `Zone` в `{confirmed, team}`).
     - При запросе `/revisions/{rev}`: если `rev == spec.Revision`, рендерит спецификацию с явно зафиксированным контекстом ревизии (`CanonicalPath = /<project>/<repo>/specs/<slug>/revisions/<rev>`, бейдж ревизии и ссылка на актуальную версию); если `rev != spec.Revision`, завершается fail-closed со статусом `404 Not Found` без подмены содержимого другой ревизией и без раскрытия метаданных.
     - Игнорирует cookie `ctx_repo` и никогда не изменяет его.

4. **Обратная совместимость, редиректы и дисамбигуация старых адресов**:
   - `GET /specs/{slug}` (включая UUID в сегменте `{slug}` и опциональный `?repo=`):
     - Аутентификация строго ДО чтения БД.
     - Не использует cookie `ctx_repo` для выбора документа.
     - При явном `?repo=<r>`: ищет `(r, slug)` среди доступных спецификаций; если найден и имеет канонический адрес `/<project>/<repo>/specs/<slug>` — возвращает `302 Found` на канонический URL; иначе общий `404 Not Found`.
     - Без `?repo=`: фильтрует все спецификации по доступности материала (отозванные и карантинные исключаются ДО подсчета совпадений):
       1. Если `slug` совпадает с `item.ID` (старая UUID-ссылка) доступной спецификации — возвращает `302 Found` на ее канонический адрес (`/<project>/<repo>/specs/<item.Slug>` или `/specs/<item.Slug>` для глобальной).
       2. Ищет все доступные спецификации с `item.Slug == slug`:
          - 0 совпадений -> общий `404 Not Found` ("Спецификация не найдена или недоступна.") без раскрытия названия и репозитория.
          - 1 совпадение: если `RepoName == ""` (глобальный каталог) -> рендерит `200 OK` напрямую по `/specs/<slug>`; если `RepoName != ""` -> `302 Found` на `/<project>/<repo>/specs/<slug>`.
          - 2+ совпадений -> рендерит `200 OK` SSR-страницу выбора спецификации внутри `BaseLayout` (строгий CSP, `Cache-Control: no-store`, без inline `style=""`), показывающую ТОЛЬКО доступные пользователю документы с их репозиторием, заголовком, статусом, ревизией и каноническими ссылками.
   - `GET /tasks/{task_id}` (переопределяется в `registerCanonicalURLRoutes` оберткой над `handleGetTaskThreadHTML`):
     - Аутентификация ДО чтения БД (невалидный UUID -> `400 Bad Request`).
     - Если задача не найдена или недоступна -> общий `404 Not Found` без раскрытия названия и репозитория.
     - Если задача привязана к 1+ репозиториям одного проекта `<project>` (включая мульти-репозиторную задачу внутри одного проекта) -> возвращает `302 Found` на `/<project>/tasks/<key>` (где `<key>` — `TicketKey` или `ID`), сохраняя query-параметры (`?view=...`) и не меняя `ctx_repo`.
     - Если у задачи нет привязанных репозиториев (legacy/глобальная задача) или репозитории относятся к разным проектам без единого канонического префикса -> делегирует напрямую в `handleGetTaskThreadHTML` (`200 OK`).

### 3. Связность C2 -> C3 -> Specs -> Consumers

1. **`openspec/architecture.yaml`**:
   - Одноконтейнерные компоненты получают явный `container_id`:
     - `ctx-hub`: `api`, `mcp`, `service`, `jobs`, `notify`, `web`, `cmd-ctx-serve`.
     - `ctx`: `cmd-ctx`, `ctxclient`, `tui`, `embed`.
     - `ctx-daemon`: `harness`.
     - `ctx-hook`: `adapters`.
   - Общие кросс-контейнерные библиотеки (`contracts`, `store`, `security`, `openviking`, `contextpack`, `sources`, `adrparser`, `backup`, `openspec`, `ctxpaths`, `hookwire`, `hubclient`, `gitops`) остаются без `container_id` с явным YAML-комментарием `# shared library across multiple containers (container_id intentionally omitted)`.
   - Компоненты получают `specs[]` со списком релевантных канонических capability slug из `openspec/specs/`.

2. **`POST /api/v1/repos/register` (`internal/api/repos_api.go`)**:
   - Парсит `in.Body.ArchitectureJSON` в структуру с корневым `exposes[]` и `containers[].exposes[]`, собирая множество нормализованных `contractSlugs`.
   - При сохранении каждого элемента `in.Body.Specs` передает в `UpsertSpecForRepo` `specKind = "contract"`, если `slug` присутствует в `contractSlugs`, иначе `"internal"`.

3. **Проброс `container_id` и `specs[]` и интерактивный `/architecture`**:
   - `archComponentDTO` в `internal/api/architecture_svg.go` дополняется полями `ContainerID string` (`json:"container_id"`) и `Specs []string` (`json:"specs"`), а `archManifestDTO` — `Exposes []archExposeDTO` (`json:"exposes"`).
   - Для каждого C3-компонента без `container_id` вычисляется детерминированный отсортированный список использующих C2-контейнеров `UsedByContainers []string` через обратный транзитивный обход `allowed_imports` от всех компонентов с заданным `container_id`.
   - В `architecture_page.go` добавляется query-параметр `container=<container_id>`:
     - Клик по C2-контейнеру в `renderC2SVG` ведет на канонический URL репозитория с `?view=c3&container=<container_id>#c3-components`.
     - При активном `container` список `C3Components` и C3 SVG-диаграмма фильтруются по `comp.ContainerID == container`, а в заголовке секции C3 отображается активный фильтр контейнера и кнопка сброса «Все компоненты».
     - Для компонентов без `container_id` в `views/architecture.templ` явно выводится бейдж «принадлежность не объявлена» и список использующих C2-контейнеров (кликабельные ссылки фильтрации).
     - У каждого C3-компонента рендерятся ссылки на его `specs[]` в виде канонических URL `/<project>/<repo>/specs/<slug>`.
     - Все ссылки на контракты в `renderC2SVG` (`exposes[]`), `renderLandscapeSVG` (ребра зависимостей) и карточках репозиториев (`views/architecture.templ`) строятся через `CanonicalSpecURL` с сохранением репозитория-поставщика.

4. **Страница спецификации (`internal/api/specs_page.go`, `internal/api/views/spec_detail.templ`)**:
   - В `views.SpecDetailPageData` добавляются:
     - `SpecID string` (устойчивый ID спецификации, отображается в паспорте и `data-spec-id`),
     - `SpecKind string` (`contract` / `internal`),
     - `RepoArchURL string` (каноническая ссылка на архитектуру репозитория-владельца `/<project>/<repo>/architecture`),
     - `RequestedRevision int64` и `LatestCanonicalPath string` (для режима `/revisions/{rev}`),
     - `LinkedContainers []views.SpecArchLink` (C2-контейнеры владельца, публикующие спецификацию в `exposes[]` или владеющие связанными C3-компонентами),
     - `LinkedComponents []views.SpecArchComponentLink` (C3-компоненты владельца, в `specs[]` которых указан `spec.Slug`, с `ContainerID` и ссылкой на C3-диаграмму),
     - `ConsumerRepos []views.SpecConsumerRepo` (зависимые репозитории из `deps.Repo.ListRepoDependents(ctx, spec.RepoName)` с `ContractSlug == spec.Slug`, включая `ConsumerRepoID`, `PinnedShort`, `Drifted` и ссылку на архитектуру потребителя).
   - Видимый заголовок/паспорт явно показывает репозиторий-владелец, канонический путь для копирования (`data-copy-url`), привязанные C2/C3 элементы и потребителей контракта.

5. **ContextPack L1 (`internal/contextpack/pack_arch_l1.go`)**:
   - `archComponentL1DTO` дополняется `ContainerID string` (`json:"container_id"`) и `Specs []string` (`json:"specs"`).
   - В секции `C3 Components:` функции `buildC4L1ArchitectureOverview` для каждого компонента детерминированно добавляются `container=<id>` (если задан) и `specs=[<sorted_unique>]` (если не пуст).

### 4. Поведение при ошибках и неизвестных исходах

- Неавторизованный запрос к любому каноническому или legacy HTML-маршруту возвращает изолированную форму входа (`#login-form`, `Cache-Control: no-store`, строгий CSP) строго ДО чтения данных из хранилища.
- Несуществующий проект, репозиторий, `slug`, UUID, недоступный (отозванный/карантинный) материал спецификации или недоступная задача возвращают общий `404 Not Found` без раскрытия названия документа, `slug` или имени репозитория.
- Некорректный номер ревизии (`rev <= 0` или не число) возвращает `400 Bad Request`; недоступная ревизия (`rev != spec.Revision`) возвращает fail-closed `404 Not Found`.
- Ошибки хранилища на SSR-страницах возвращают `500 Internal Server Error` через `renderErrorPage` без утечки внутренних деталей.
- Все HTML-страницы сохраняют `Cache-Control: no-store`, строгий `Content-Security-Policy` и отсутствие inline `style=""`.

## Code Map

- `openspec/architecture.yaml` — заполнение `container_id` (для одноконтейнерных компонентов) и `specs[]`.
- `internal/api/canonical_urls.go` (новый) — таблица `reservedRootSegments`, `CheckCanonicalRouteCollisions`, генераторы канонических URL (`CanonicalSpecURL`, `CanonicalSpecRevisionURL`, `CanonicalProjectArchitectureURL`, `CanonicalRepoArchitectureURL`, `CanonicalProjectTaskURL`), обратный резолвер `(project, repo) -> repo_id`, регистрация маршрутов `registerCanonicalURLRoutes`, обработчики канонических маршрутов и legacy-редиректов задач.
- `internal/api/server.go` — подключение `registerCanonicalURLRoutes(r, deps)` после всех глобальных маршрутов.
- `internal/api/specs_page.go` — канонические ссылки в `/specs`, редирект и SSR-дисамбигуация `/specs/{slug}` и `/specs/{uuid}` без зависимости от `ctx_repo`, загрузка связанных C2/C3 компонентов и потребляющих репозиториев (`ListRepoDependents`), поддержка `/revisions/{rev}`.
- `internal/api/views/spec_detail.templ` и `internal/api/views/spec_detail_templ.go` — отображение репозитория-владельца, `SpecID`, канонического URL, ревизии, связанных C2/C3, потребляющих репозиториев и шаблона disambiguation-страницы.
- `internal/api/architecture_svg.go` — поля `ContainerID`/`Specs` в `archComponentDTO`, `Exposes` в `archManifestDTO`, кликабельные C2-контейнеры со ссылкой фильтрации C3 (`?view=c3&container=<id>#c3-components`), канонические URL контрактов в C2/Landscape SVG и фильтрация C3 SVG по `container`.
- `internal/api/architecture_page.go` — переиспользуемый хендлер `renderArchitecturePageWithScope`, поддержка `?container=`, вычисление `UsedByContainers` для компонентов без `container_id`, проброс `ContainerID`/`Specs` и канонических URL контрактов/спеков.
- `internal/api/views/architecture.templ` и `internal/api/views/architecture_templ.go` — фильтр активного C2-контейнера со сбросом, отображение `ContainerID` или «принадлежность не объявлена» + использующие контейнеры, канонические ссылки на `specs[]` и контракты.
- `internal/api/repos_api.go` — определение `spec_kind="contract"` из `exposes[]` манифеста и C2-контейнеров в `POST /api/v1/repos/register`.
- `internal/contextpack/pack_arch_l1.go` — проброс `container_id` и `specs[]` в `archComponentL1DTO` и `buildC4L1ArchitectureOverview`.
- Тесты: `internal/api/canonical_urls_test.go`, `internal/api/architecture_page_test.go`, `internal/api/architecture_svg_test.go`, `internal/api/c4_interactive_svg_test.go`, `internal/api/repos_api_test.go`, `internal/contextpack/pack_arch_l1_test.go` (или существующий `pack_test.go`).

## Spec Change Log

- **Задача 1.1 (`openspec/architecture.yaml`)**: запись в `openspec/architecture.yaml` защищена политикой `oversight_protected_path` (`AllowArchitectureEdit=false` в `internal/harness/oversight.go:88`). Изменение `openspec/architecture.yaml` ожидает операторского применения; готовый патч с `container_id` (для 13 одноконтейнерных компонентов, 13 общих библиотек без `container_id` с явной пометкой) и `specs[]` для всех 26 C3-компонентов передан в отчете координатору. Все Go/`templ`-компоненты и тесты с in-memory `ArchitectureJSON` реализованы и проверены.

## Review Triage Log

- **[Fixed / Blind Hunter Self-Review]** `internal/api/canonical_urls.go` (`handleGetCanonicalProjectTaskHTML`): поиск задачи по `ticket_key` переведен с `store.TaskFilter{Limit: 1000}` на `store.TaskFilter{Query: key, Limit: 200}`, чтобы фильтрация по ключу тикета выполнялась на уровне хранилища и не пропускала задачи при более чем 1000 записях в реестре.
- **[Fixed / Lint]** `internal/api/specs_page.go`: удалена устаревшая неиспользуемая функция `buildSpecDetailURL` после перевода ссылок на `CanonicalSpecURLForRepo` (`golangci-lint`: 0 замечаний).
- **[Verified / Security & Anti-Oracle]** Подтверждена аутентификация строго до чтения БД на всех канонических и legacy HTML-маршрутах, отсутствие мутации `ctx_repo` cookie при открытии прямых ссылок, исключение отозванных/карантинных спецификаций до подсчета совпадений на disambiguation-странице и отсутствие утечки заголовка/репозитория в ответах `404 Not Found`.
- **[Verified / CSP & Escaping]** Подтверждено отсутствие inline `style=""` и внешних `http://` ссылок на всех новых/обновленных SSR-страницах и SVG-диаграммах, строгое экранирование пользовательских текстов и query-параметров (`html.EscapeString`, `url.PathEscape`, `url.QueryEscape`, `templ` auto-escaping).
- **[Noted / Scope Boundary]** `internal/api/wave_graph_svg.go:309` имеет предсуществующее замечание `gosec G702` вне `owned_paths` данного изменения; на всех измененных и новых файлах `golangci-lint run --new-from-rev=HEAD` возвращает `0 issues`.

## Verification Strategy

1. Валидация OpenSpec и архитектурных границ:
   - `ctx agent spec validate --dir . --change canonical-urls-and-c2-c3-spec-links`
   - `ctx agent arch check --dir .`
2. Генерация и сборка `templ`:
   - `templ generate ./internal/api/views/...`
   - `go vet ./...`
3. Герметичные автоматизированные тесты с `-race`:
   - `go test -race ./internal/api -run "TestCanonical|TestLegacyShortRoutes|TestSpec|TestArchitecture|TestC4|TestRepoRegister"`
   - `go test -race ./internal/contextpack/...`
   - `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
4. Приемочные сценарии из `d09807e9` и `2fa3768c`:
   - Две спецификации с одинаковым `slug` в разных репозиториях и разным содержимым: разные канонические URL, открытие ссылки первой при активном cookie `ctx_repo` второго репозитория (и без перезаписи `ctx_repo`), открытие в чистой сессии после входа, проверка `SpecID` и закрепленной ревизии `/revisions/{rev}`.
   - Старая UUID-ссылка `/specs/{uuid}` -> `302 Found` на канонический URL после проверки доступа.
   - Неизвестный ID и недоступная (отозванная/карантинная) спецификация -> `404 Not Found` без утечки названия и репозитория.
   - Старая неоднозначная ссылка `/specs/{slug}` -> SSR-выбор только среди доступных документов.
   - Общая задача нескольких репозиториев одного проекта -> единый проектный адрес `/<project>/tasks/<key>`, редирект со старого `/tasks/{id}`.
   - Коллизии с системными путями (`/inbox`, `/api`, `/mcp`, `/downloads`, `/install.sh`, `/static`, `/login`, `/logout`, `/t/...`) не перехватываются.
   - `POST /api/v1/repos/register` проставляет `spec_kind="contract"` для `exposes[]` и `"internal"` для остальных.
   - `/architecture`: клик по C2-контейнеру фильтрует C3, ссылки на спеки/контракты канонические, компоненты без `container_id` показывают «принадлежность не объявлена» и список использующих контейнеров.
   - `/<project>/<repo>/specs/<slug>`: видны репозиторий-владелец, каноническая ссылка, связанные C2/C3 компоненты и потребляющие репозитории (`repo_dependencies`).
   - `contextpack.Assemble`: `ArchitectureOverview` включает `container=<id>` и `specs=[...]`.
