# Delta: c4-architecture-and-multirepo

## ADDED Requirements

### Requirement: Заполнение связей container_id и specs в openspec/architecture.yaml
Манифест `openspec/architecture.yaml` репозитория `semyenov/sdd-harness` MUST указывать `container_id` для каждого C3-компонента, принадлежащего одному C2-контейнеру (`ctx-hub`, `ctx`, `ctx-daemon`, `ctx-hook`), оставлять общие кросс-контейнерные библиотеки без `container_id` с явной пометкой в манифесте и задавать `specs[]` со ссылками на существующие канонические capability-спецификации в `openspec/specs/`.

#### Scenario: Манифест openspec/architecture.yaml с container_id и specs проходит архитектурную проверку
- **GIVEN** обновленный `openspec/architecture.yaml` с заполненными `container_id` для одноконтейнерных C3-компонентов, пустым `container_id` для общих библиотек и заполненными `specs[]`
- **WHEN** выполняется `ctx agent arch check --dir .`
- **THEN** `manifest_valid` равно `true`, `c3_status` равно `passed`, все `container_id` ссылаются на объявленные контейнеры, а все `specs[]` нормализуются без ошибок валидации.

### Requirement: Классификация публичных контрактов spec_kind="contract" при регистрации репозитория
Эндпоинт `POST /api/v1/repos/register` (`internal/api/repos_api.go`) MUST извлекать все slug публичных контрактов из `exposes[]` на уровне корня `architecture_json` и `containers[].exposes[]` и передавать `spec_kind = "contract"` в `UpsertSpecForRepo` для синхронизируемых спецификаций, чей `slug` объявлен в `exposes[]`, и `spec_kind = "internal"` для всех остальных спецификаций.

#### Scenario: Синхронизируемые спецификации из exposes[] сохраняются с spec_kind="contract"
- **GIVEN** авторизованный участник с ролью `member` и валидный сканер секретов
- **WHEN** клиент отправляет `POST /api/v1/repos/register` с `architecture_json`, объявляющим `exposes: [{"slug": "root-api", "kind": "api"}]` и контейнер с `exposes: [{"slug": "action-pages", "kind": "contract"}]`, а в `specs[]` передает `root-api`, `action-pages` и `internal-guide`
- **THEN** сервер возвращает `200 OK`
- **AND** в хранилище спецификации `root-api` и `action-pages` имеют `SpecKind == "contract"`, а `internal-guide` имеет `SpecKind == "internal"`.

#### Scenario: Манифест без exposes[] сохраняет обратную совместимость и помечает спецификации как internal
- **GIVEN** авторизованный участник отправляет `POST /api/v1/repos/register` без `exposes[]` в `architecture_json` и со спецификацией `domain-rules`
- **WHEN** обработчик сохраняет спецификацию
- **THEN** спецификация сохраняется со статусом `200 OK` и `SpecKind == "internal"`.

### Requirement: Проброс container_id и specs[] в L1 ArchitectureOverview пакета contextpack
Функция `buildC4L1ArchitectureOverview` в `internal/contextpack/pack_arch_l1.go` MUST разбирать поля `container_id` и `specs` из `ArchitectureJSON` (`archComponentL1DTO`) и детерминированно включать `container=<container_id>` (когда `container_id` задан) и `specs=[<sorted_unique_specs>]` (когда `specs` не пуст) в строки секции `C3 Components:` поля `Response.ArchitectureOverview`.

#### Scenario: ContextPack ArchitectureOverview включает container_id и specs для C3-компонентов
- **GIVEN** зарегистрированный репозиторий с `ArchitectureJSON`, содержащим C3-компонент `api` с `container_id: "ctx-hub"` и `specs: ["web-ui-and-design-system", "action-pages"]`, а также общую библиотеку `store` без `container_id` и с `specs: ["team-hub-and-auth"]`
- **WHEN** вызывается `contextpack.Assemble` для этого репозитория
- **THEN** `Response.ArchitectureOverview` в секции `C3 Components:` содержит `container=ctx-hub` и отсортированный список `specs=[action-pages, web-ui-and-design-system]` для компонента `api`
- **AND** для компонента `store` не выводит пустой атрибут `container=` и выводит `specs=[team-hub-and-auth]`.

## MODIFIED Requirements

### Requirement: Интерактивный SSR-портал /architecture с SVG-диаграммами, фильтрами и экспортом Mermaid
Веб-страница `GET /architecture` (а также канонические проектный маршрут `GET /<project>/architecture` и репозиторный маршрут `GET /<project>/<repo>/architecture`) MUST требовать аутентификации (отдавая `#login-form` неавторизованным запросам), возвращать строгий `Content-Security-Policy` и `Cache-Control: no-store`, не содержать inline-атрибутов `style=""` и поддерживать HTMX-фильтрацию внутри `#architecture-region` по стеку (`?stack=`), наличию дрифта (`?drifted=1`), фокусному репозиторию (`?repo=`), C2-контейнеру (`?container=`) и виду диаграммы (`?view=c2|c3|landscape`). Для загрузки межсервисных зависимостей обработчик MUST выполнять один батч-запрос `ListAllRepoDependencies` вместо цикла `ListRepoDependencies` по каждому репозиторию, а при ошибке батч-запроса MUST завершаться fail-closed со статусом `500 Internal Server Error`. Ссылки вкладок фильтров (`Все`, `Устаревшие контракты`, стеки) MUST сохранять активные параметры скоупа и режима диаграммы, а счетчики вкладок и ребер MUST вычисляться строго в пределах активного `scopedRepoIDs`.

Серверный рендерер `renderArchitectureSVG` и шаблон `views/architecture.templ` MUST:
- делать клик по C2-контейнеру на диаграмме C1/C2 переходом к отфильтрованному C3-представлению (`?view=c3&container=<container_id>#c3-components`) с сохранением канонического адреса репозитория;
- при активном фильтре `container=<container_id>` отображать в C3-диаграмме и списке `#c3-components` только компоненты с `ContainerID == container_id` и предоставлять явную ссылку сброса фильтра контейнера;
- для каждого C3-компонента без `container_id` явно отображать пометку «принадлежность не объявлена» и детерминированный список использующих C2-контейнеров, вычисленный по графу `allowed_imports`;
- формировать все ссылки на контракты и спецификации (в C2 SVG `exposes[]`, в ребрах Landscape SVG, в карточках C3-компонентов `specs[]` и в карточках зависимостей репозиториев) исключительно как канонические URL `/<project>/<repo>/specs/<slug>` без потери репозитория;
- строго экранировать все пользовательские тексты и URL (`html.EscapeString`, `url.PathEscape`, `url.QueryEscape`).

#### Scenario: Клик по C2-контейнеру фильтрует C3-компоненты и все ссылки контрактов используют канонические URL
- **GIVEN** зарегистрирован репозиторий `acme/payments-core` с двумя C2-контейнерами (`payments-api`, публикующим `payments-contract`, и `payments-worker`) и C3-компонентами `api` (`container_id: payments-api`, `specs: [payments-contract]`) и `worker` (`container_id: payments-worker`)
- **WHEN** авторизованный пользователь открывает `GET /acme/payments-core/architecture?view=c2`
- **THEN** ссылка контейнера `payments-api` в C2 SVG ведет на `/acme/payments-core/architecture?container=payments-api&view=c3#c3-components` (или эквивалентный порядок query-параметров), а бейдж контракта `payments-contract` ведет на `/acme/payments-core/specs/payments-contract`
- **WHEN** пользователь переходит по ссылке контейнера `payments-api` (`view=c3&container=payments-api`)
- **THEN** C3-представление отображает компонент `api` со ссылкой на `/acme/payments-core/specs/payments-contract`, скрывает компонент `worker` и показывает кнопку сброса фильтра контейнера.

#### Scenario: Компонент без container_id показывает пометку «принадлежность не объявлена» и использующие контейнеры
- **GIVEN** зарегистрирован репозиторий `acme/payments-core` с контейнерами `payments-api` (компонент `api`, `allowed_imports: [shared-store]`) и `payments-worker` (компонент `worker`, `allowed_imports: [shared-store]`), и общим компонентом `shared-store` с пустым `container_id`
- **WHEN** авторизованный пользователь открывает `GET /acme/payments-core/architecture`
- **THEN** карточка компонента `shared-store` явно содержит пометку «принадлежность не объявлена» и список использующих контейнеров `payments-api` и `payments-worker`.

#### Scenario: Ошибка батч-загрузки зависимостей на каноническом /<project>/<repo>/architecture возвращает 500
- **GIVEN** хранилище возвращает ошибку при вызове `ListAllRepoDependencies`
- **WHEN** авторизованный пользователь запрашивает `GET /acme/payments-core/architecture`
- **THEN** обработчик завершается fail-closed со статусом `500 Internal Server Error` без рендера частично собранной страницы.
