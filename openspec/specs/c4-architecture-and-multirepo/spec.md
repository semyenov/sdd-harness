# Capability: c4-architecture-and-multirepo

Декларативная исполняемая C4-архитектура репозиториев (`openspec/architecture.yaml`) объединяет описание системного контекста C1, контейнеров и контрактов C2, границ пакетов C3, автоматических фитнес-функций, мульти-репозиторного реестра зависимостей с контролем дрифта и интерактивного портала `/architecture`. Спецификация определяет единый контракт между CLI (`ctx agent arch`, `ctx repo`), локальным демоном, REST API `ctx-serve` и SSR-диаграммами.

## Requirements

### Requirement: Декларативный C4-манифест openspec/architecture.yaml и детерминированные сводки L0/L1
Каждый репозиторий с включенной C4-архитектурой SHALL описывать свою структуру в файле `openspec/architecture.yaml` (`schema_version: v1`), содержащем каноническую идентичность (`repo_id`, `display_name`, `kind` из допустимого множества `service`/`library`/`schemas`/`web`/`dag`/`infra`/`docs`/`platform`/`cli`, `stack` из `go`/`jvm`/`ts`/`python`/`infra`/`docs`, `default_branch`, нормализованные `remote_urls`), системный контекст C1 (`c1.system`, `external_actors`, `external_systems`), контейнеры C2 (`containers[]` с `id`, `kind`, `stack`, `description`, `maintainers`, `exposes[]`, `depends_on[]`), компоненты C3 (`components[]` с `id`, `description`, `packages[]` с поддержкой шаблонов `/...`, `allowed_imports[]`, `stdlib_only`) и корневые `exposes[]`/`depends_on[]`. Функции `ParseArchitecture` и `ValidateArchitecture` MUST нормализовать `repo_id`, `kind`, `stack` и `remote_urls` (приводя SSH/HTTPS/SCP URL к виду `org/repo`), отклонять неподдерживаемые `schema_version`/`kind`/`stack`, пустые `packages`, а также дубликаты `container.id`, `component.id` и `(provider_repo_id, contract_slug)`. Функция `CanonicalArchitectureSHA256` MUST вычислять детерминированный SHA-256 от отсортированного JSON-представления манифеста, а `RenderC4L0Summary` и `RenderC4L1Overview` SHALL формировать детерминированные компактные текстовые сводки (L0 для C1/C2 и брифинга, L1 с контрактами и C3-границами).

#### Scenario: Валидный C4-манифест нормализуется, дает детерминированный SHA-256 и сводки L0/L1
- **GIVEN** файл `openspec/architecture.yaml` с `schema_version: v1`, `repo_id`, `remote_urls` в форматах SSH и HTTPS, описанием `c1`, `containers` и `components`
- **WHEN** система выполняет `ParseArchitecture`, `CanonicalArchitectureSHA256`, `RenderC4L0Summary` и `RenderC4L1Overview`
- **THEN** `remote_urls` нормализуются к дедуплицированному виду `org/repo`, SHA-256 остается идентичным при перестановке порядка контейнеров или компонентов, а сводки L0 и L1 содержат отсортированные C1/C2 и C3 сведения.

#### Scenario: Некорректный C4-манифест с дубликатом компонента или неизвестным стеком отклоняется
- **GIVEN** YAML-манифест с двумя компонентами C3 с одинаковым `id` или неподдерживаемым значением `stack`
- **WHEN** система вызывает `ParseArchitecture`
- **THEN** валидатор возвращает структурированную ошибку и не допускает манифест к проверке C3 и синхронизации.

### Requirement: Инициализация манифеста и исполняемые C3 фитнес-функции границ пакетов
Команда `ctx agent arch init` SHALL генерировать стартовый `openspec/architecture.yaml` на основе структуры репозитория (с поддержкой `--dir`, `--json` и запретом перезаписи существующего файла без `--force`). Команда `ctx agent arch check` (с флагами `--dir` и `--json`) MUST запускать `openspec.CheckArchitecture` и раздельно сообщать статус валидности манифеста (`manifest_valid`, `architecture_sha256`) и результат проверки границ C3 (`c3_status`: `passed`, `failed`, `skipped_non_go`, `missing`). Для репозиториев со `stack: go` проверка MUST анализировать все пакеты через `go list -json ./...` и фиксировать нарушения правил: `uncovered_package` (пакет не покрыт ни одним C3-компонентом), `overlapping_component` (пакет попадает более чем в один компонент), `forbidden_import` (прямой импорт пакета другого компонента, не указанного в `allowed_imports`) и `stdlib_only` (транзитивная зависимость компонента с `stdlib_only: true` от не-стандартного пакета вне разрешенных импортов, проверяемая через `go list -deps -json`). Для не-Go репозиториев проверка MUST валидировать манифест и завершаться со статусом `skipped_non_go`.

#### Scenario: C3 фитнес-функция выявляет запрещенный импорт и нарушение stdlib_only в Go-репозитории
- **GIVEN** Go-репозиторий с `openspec/architecture.yaml`, где компонент `hookwire` помечен `stdlib_only: true`, а компонент `store` не имеет права импортировать `api`
- **WHEN** в коде появляется импорт из `api` в пакете `store` или внешняя зависимость в `hookwire`, и запускается `ctx agent arch check --json`
- **THEN** команда завершается с ненулевым кодом выхода, `manifest_valid` равно `true`, `c3_status` равно `failed`, а массив `violations` содержит записи с правилами `forbidden_import` и `stdlib_only`.

#### Scenario: Не-Go репозиторий проходит проверку манифеста без ложного отказа C3
- **GIVEN** репозиторий с валидным `openspec/architecture.yaml` со `stack: python`
- **WHEN** разработчик запускает `ctx agent arch check --json`
- **THEN** команда завершается успешно (код выхода `0`), возвращая `manifest_valid: true` и `c3_status: "skipped_non_go"`.

### Requirement: Принудительные C3-гейты в ctx check, финализации и stop-gate демона
При наличии файла `openspec/architecture.yaml` в корне репозитория или worktree проверка `openspec.CheckArchitecture` MUST автоматически исполняться как обязательный архитектурный гейт в `ctx check` (шаг `arch-c3`), при финализации изменения (`checkFinishArchitectureGate` в `ctx finish`) и в stop-gate локального демона `ctx daemon` (`runArchFitnessCheck`, шаг `arch_fitness`). При невалидном манифесте или статусе `c3_status == failed` соответствующий гейт MUST блокировать завершение с отчетом по нарушенным правилам, тогда как отсутствие `openspec/architecture.yaml` SHALL пропускать гейт без ошибки для репозиториев без C4-манифеста. В ограниченном окружении демона без бинарника `go` в `PATH` одиночная ошибка `go_list_error` SHOULD не вызывать бесконечную блокировку stop-gate.

#### Scenario: Нарушение границ C3 блокирует ctx check и stop-gate демона
- **GIVEN** Go-worktree с `openspec/architecture.yaml`, содержащий новый пакет, не описанный ни в одном C3-компоненте
- **WHEN** запускается `ctx check` или срабатывает stop-gate локального демона `ctx daemon`
- **THEN** проверка фиксирует нарушение `uncovered_package` и переводит результат гейта (`arch-c3` / `arch_fitness`) в `passed: false`, блокируя завершение до актуализации манифеста или кода.

### Requirement: Мульти-репозиторный реестр, синхронизация CLI и API графа зависимостей
CLI-команды `ctx repo sync`, `ctx repo list` и `ctx repo graph` (с поддержкой `--json` и `--mermaid`) совместно с Huma v2 API (`POST /api/v1/repos/register`, `GET /api/v1/repos`, `GET /api/v1/architecture/graph`) MUST обеспечивать централизованный учет репозиториев и их контрактных связей. Эндпоинт `POST /api/v1/repos/register` MUST отклонять роль `viewer` статусом `403`, проверять текстовые поля сканером секретов, сохранять снимок `RepositoryRecord` (включая `architecture_json` и `architecture_sha256`), при отсутствии поставщика автоматически создавать placeholder-запись для сохранения целостности внешних ключей и атомарно заменять список зависимостей потребителя (`ReplaceRepoDependencies`). Эндпоинты `GET /api/v1/repos` и `GET /api/v1/architecture/graph` MUST требовать аутентификацию (`401` без валидных учетных данных) и возвращать узлы, отсортированные ребра зависимостей, счетчики дрифта (`drifted_count`) и детерминированный Mermaid-код `flowchart LR`.

#### Scenario: Регистрация репозитория через ctx repo sync и запрет для роли viewer
- **GIVEN** запущенный `ctx-serve`, репозиторий с `openspec/architecture.yaml` и два актора с ролями `member` и `viewer`
- **WHEN** `member` выполняет `ctx repo sync` (вызывая `POST /api/v1/repos/register`), а `viewer` отправляет `POST /api/v1/repos/register`
- **THEN** запрос `member` сохраняет репозиторий и его зависимости (создавая при необходимости placeholder поставщика) и возвращает статус `200`, а запрос `viewer` отклоняется со статусом `403 Forbidden`.

#### Scenario: Получение объединенного графа и Mermaid-диаграммы через GET /api/v1/architecture/graph
- **GIVEN** два зарегистрированных репозитория, связанных зависимостью по контракту `payments-api` с флагом `drifted: true`
- **WHEN** авторизованный клиент вызывает `GET /api/v1/architecture/graph` или `ctx repo graph --mermaid`
- **THEN** ответ содержит оба узла в `nodes`, ребро в `edges`, `drifted_count: 1` и Mermaid-диаграмму `flowchart LR` с пунктирной связью `DRIFT: payments-api`.

### Requirement: Пининг контрактов по SHA-256, детекция CONTRACT DRIFT и анализ Blast Radius
Каждая зависимость в `RepoDependency` SHALL хранить пару `(provider_repo_id, contract_slug)` и опциональный `pinned_sha256`. При регистрации потребителя (`POST /api/v1/repos/register`) и при обновлении утвержденной ревизии контракта поставщика (`MarkContractDrift` в хранилище и воркере синхронизации) система MUST сравнивать `pinned_sha256` с `approved_sha256` контракта поставщика и помечать несовпадающие ребра флагом `drifted = true`. При создании чекпоинта OpenSpec (`ctx agent checkpoint create`), если имя изменения или любая delta-спецификация `specs/<cap>/spec.md` совпадает с публичным контрактом из `exposes` текущего `openspec/architecture.yaml`, клиент MUST запрашивать `GET /api/v1/architecture/graph` и добавлять в тело чекпоинта секцию `## Blast Radius (C2)` с отсортированным списком зависимых репозиториев-потребителей, их `pinned_sha256` и меткой `[DRIFT]`.

#### Scenario: Изменение утвержденного контракта поставщика помечает зависимость потребителя как drifted
- **GIVEN** репозиторий-потребитель `acme/checkout-web`, закрепивший контракт `payments-contract` поставщика `acme/payments-core` на `pinned_sha256 = "sha-v1"`
- **WHEN** у поставщика утверждается новая ревизия контракта с `approved_sha256 = "sha-v2"` и вызывается `MarkContractDrift`
- **THEN** зависимость `acme/checkout-web -> acme/payments-core (payments-contract)` переходит в состояние `drifted = true` и учитывается в `drifted_count`.

#### Scenario: Чекпоинт по изменению публичного контракта автоматически включает секцию Blast Radius (C2)
- **GIVEN** репозиторий поставщика с `exposes: [{slug: payments-contract}]`, зарегистрированный зависимый потребитель `acme/checkout-web` в `GET /api/v1/architecture/graph` и активное изменение, содержащее `specs/payments-contract/spec.md`
- **WHEN** агент формирует чекпоинт для этого изменения
- **THEN** сформированный Markdown-документ чекпоинта содержит раздел `## Blast Radius (C2)` со ссылкой на затронутый контракт `payments-contract` и потребителя `acme/checkout-web` с его `pinned_sha256`.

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

### Requirement: Персистентность repo_name, backfill-миграция и составные индексы для proposals и action_pages
Хранилища `PGStore` и `MemoryStore` MUST сохранять и возвращать поле `repo_name` для записей `proposals` и `action_pages`. Миграция PostgreSQL MUST идемпотентно заполнять пустые значения `repo_name` из связанных `specs` и `task_repositories`, а также создавать составные индексы `(repo_name, status, created_at DESC)` на таблицах `proposals` и `action_pages`.

#### Scenario: Сохранение и чтение repo_name в proposals и action_pages
- **GIVEN** в реестре зарегистрирован репозиторий `service-a`
- **WHEN** создается proposal с `repo_name = "service-a"` и action page с `repo_name = "service-a"`
- **THEN** `GetProposal` и `ListProposalsFiltered` возвращают `RepoName == "service-a"`
- **AND** `GetActionPage` и `ListActionPages` возвращают `RepoName == "service-a"`

#### Scenario: Backfill-миграция заполняет пустые repo_name из specs и task_repositories
- **GIVEN** в PostgreSQL существуют legacy-записи `proposals` с `repo_name = ''`, привязанные к спецификации репозитория `service-a` или к задаче с `task_repositories.repo_id = 'service-b'`, а также `action_pages` с `repo_name = ''`, привязанные к задаче репозитория `service-b`
- **WHEN** применяется Goose-миграция `multirepo_entity_scoping`
- **THEN** у proposal со ссылкой на спецификацию `repo_name` становится `'service-a'`
- **AND** у proposal и action page со ссылкой только на задачу `repo_name` становится `'service-b'`
- **AND** составные индексы `idx_proposals_repo_status_created` и `idx_action_pages_repo_status_created` присутствуют в схеме PostgreSQL

### Requirement: Фильтрация списков tasks, proposals и action_pages по ?repo=
Фильтры хранилища (`TaskFilter.RepoID`, `ProposalFilter.RepoName`, `ActionPageFilter.RepoName`) и HTTP-эндпоинты `GET /api/v1/tasks`, `GET /api/v1/proposals`, `GET /api/v1/pages` MUST поддерживать query-параметр `?repo=<repo_id>` с фильтрацией на уровне SQL/хранилища.

#### Scenario: Фильтрация GET /api/v1/tasks?repo=<repo_id> через task_repositories
- **GIVEN** в хранилище есть задача T1, привязанная к `service-a`, и задача T2, привязанная к `service-b`
- **WHEN** клиент запрашивает `GET /api/v1/tasks?repo=service-a`
- **THEN** ответ `200 OK` содержит задачу T1 и не содержит задачу T2

#### Scenario: Фильтрация GET /api/v1/proposals?repo=<repo_id> и GET /api/v1/pages?repo=<repo_id>
- **GIVEN** в хранилище есть proposals и action pages для `service-a` и `service-b`
- **WHEN** клиент запрашивает `GET /api/v1/proposals?repo=service-a` и `GET /api/v1/pages?repo=service-a`
- **THEN** оба ответа `200 OK` возвращают только записи с `repo_name == "service-a"`

#### Scenario: Обратная совместимость при отсутствии ?repo=
- **GIVEN** в хранилище есть сущности для нескольких репозиториев и legacy-сущности с пустым `repo_name`
- **WHEN** клиент запрашивает `GET /api/v1/tasks`, `GET /api/v1/proposals` или `GET /api/v1/pages` без параметра `repo`
- **THEN** фильтрация по репозиторию не применяется и возвращаются все доступные записи согласно остальным фильтрам

### Requirement: Валидация и наследование репозитория при создании tasks, proposals и action_pages
Эндпоинты `POST /api/v1/tasks`, `POST /api/v1/proposals` и `POST /api/v1/pages` MUST принимать явный `repo_id` (а `POST /api/v1/tasks` также `repo_ids`), проверять существование каждого `repo_id` в реестре `repositories`, автоматически наследовать репозиторий из связанных `spec_id`/`task_id` при отсутствии явного указания и возвращать `422 Unprocessable Entity` при неизвестном `repo_id` или конфликте репозиториев.

#### Scenario: Создание задачи с явными repo_id и repo_ids
- **GIVEN** в реестре зарегистрированы репозитории `service-a` и `service-b`
- **WHEN** клиент отправляет `POST /api/v1/tasks` с `repo_id: "service-a"` и `repo_ids: ["service-a", "service-b"]`
- **THEN** задача создается со статусом `200 OK`
- **AND** в `task_repositories` сохраняется `service-a` с ролью `primary` и `service-b` с ролью `affected`

#### Scenario: Наследование repo_name при создании proposal и action page из task_id или spec_id
- **GIVEN** в реестре зарегистрирован `service-a`, существует спецификация S1 для `service-a` и задача T1, привязанная к `service-a`
- **WHEN** клиент отправляет `POST /api/v1/proposals` с `spec_id: S1` без `repo_id` и `POST /api/v1/pages` с `task_id: T1` без `repo_id`
- **THEN** созданный proposal получает `repo_name == "service-a"`
- **AND** созданная action page получает `repo_name == "service-a"`

#### Scenario: Отклонение с 422 при неизвестном repo_id
- **GIVEN** репозиторий `unknown-repo` отсутствует в таблице `repositories`
- **WHEN** клиент отправляет `POST /api/v1/tasks`, `POST /api/v1/proposals` или `POST /api/v1/pages` с `repo_id: "unknown-repo"`
- **THEN** API возвращает `422 Unprocessable Entity` и сущность не создается

#### Scenario: Отклонение с 422 при конфликте репозиториев между repo_id и spec_id/task_id
- **GIVEN** в реестре зарегистрированы `service-a` и `service-b`, задача T1 привязана только к `service-a`, а спецификация S1 принадлежит `service-a`
- **WHEN** клиент отправляет `POST /api/v1/tasks` с `spec_id: S1` и `repo_id: "service-b"`, либо `POST /api/v1/proposals` с `task_uuid: T1` и `repo_id: "service-b"`, либо `POST /api/v1/pages` с `task_id: T1` и `repo_id: "service-b"`
- **THEN** API возвращает `422 Unprocessable Entity` с описанием конфликта репозиториев

### Requirement: Паритет MemoryStore и PGStore (PostgreSQL 17)
Поведение `MemoryStore` и `PGStore` MUST быть идентичным для всех операций сохранения, чтения и фильтрации `tasks`, `proposals` и `action_pages` по репозиторию и должно проверяться общим набором тестов паритета на PostgreSQL 17.

#### Scenario: Одинаковые результаты фильтрации в MemoryStore и PGStore
- **GIVEN** в `MemoryStore` и `PGStore` (PostgreSQL 17) загружен одинаковый набор репозиториев, задач, предложений и страниц действий
- **WHEN** выполняются `ListTasks(TaskFilter{RepoID: "service-a"})`, `ListProposalsFiltered(ProposalFilter{RepoName: "service-a"})` и `ListActionPages(ActionPageFilter{RepoName: "service-a"})`
- **THEN** оба хранилища возвращают совпадающие множества идентификаторов и заполненные поля `RepoName`

### Requirement: Project-Scoped ADR Data Model and Idempotent Sync Key

The system SHALL store ADRs in a dedicated `adrs` table and their directed relationships in an `adr_links` table in PostgreSQL 17, with mandatory non-empty `project_id` on both `repositories` and `adrs`.

- `adrs` SHALL include: `project_id TEXT NOT NULL CHECK (project_id <> '')`, `scope` (`service` or `platform`), `repo_name`, `source_path`, optional `ticket_key`, `title`, `status` (`draft`, `proposed`, `accepted`, `amended`, `superseded`, `deprecated`, `rejected`), `body_md`, `affects_c4` (JSONB), `evidence_refs` (JSONB), `diagram_refs` (JSONB), `parse_warnings` (JSONB), `source_material_id`, `current_sha256`, `approved_sha256`, and `revision`.
- `adrs` SHALL enforce `UNIQUE (project_id, repo_name, source_path)` as the idempotent upsert key for `repo_sync`.
- `adr_links` SHALL store `(from_adr_id, to_adr_id, kind)` where `kind IN ('supersedes', 'parent', 'relates_to')` and `from_adr_id <> to_adr_id`.

#### Scenario: Platform-scoped ADRs are isolated by project_id
- **GIVEN** a `scope=platform` ADR exists in `project-a` and another `scope=platform` ADR exists in `project-b`
- **WHEN** a client queries ADRs for `project_id=project-a`
- **THEN** only the `project-a` platform ADR is returned and the `project-b` platform ADR is excluded

#### Scenario: Empty project_id is rejected
- **GIVEN** an attempt to insert an ADR or repository with an empty `project_id`
- **WHEN** the database insert is executed
- **THEN** the database rejects the write with a check constraint violation

#### Scenario: Repo sync upserts idempotently on project_id, repo_name, and source_path
- **GIVEN** an ADR synced from `(project_id='project-a', repo_name='service-one', source_path='docs/adr/0001-pg17.md')` with `revision=1` and `approved_sha256='abc'`
- **WHEN** `repo_sync` runs again with identical content
- **THEN** no duplicate row is created and `revision` remains `1`
- **WHEN** `repo_sync` runs again with modified content (`current_sha256='def'`)
- **THEN** the existing row is updated, `revision` increments to `2`, and `approved_sha256` remains `'abc'`

#### Scenario: ADR links enforce allowed kinds and prevent self-links
- **GIVEN** two ADRs `A` and `B` in the same project
- **WHEN** a link `(A, B, 'supersedes')` is created
- **THEN** the link is persisted and returned with `A` and `B`
- **WHEN** a self-link `(A, A, 'relates_to')` or unknown kind is attempted
- **THEN** the database rejects the write

### Requirement: Universal Brownfield ADR Parser

The system SHALL provide a pure-Go `internal/adrparser` package without hardcoded repository names, project names, or `repo_role` assumptions that discovers and parses brownfield ADR Markdown files using universal, configurable rules (for example, via `openspec/config.yaml`).

- Discovery SHALL recursively match configurable glob patterns defaulting to `**/adr/**/*.md` and `**/ADR/**/*.md`, and SHALL extract optional `ticket_key` for task-local paths such as `<TICKET-KEY>/ADR/*.md`.
- Parsing SHALL execute a 3-tier cascade: MADR YAML frontmatter -> Markdown key-value metadata (stripping inline HTML and normalizing Russian and English status names to canonical statuses) -> H1-only fallback.
- When both filename and H1 heading contain an ADR number and they differ, the parser SHALL record a number drift warning in `parse_warnings`.
- The parser SHALL extract relative `.puml` and `.mmd` references into `diagram_refs` and external references (chat, email, Jira, Confluence) into `evidence_refs`.

#### Scenario: Parse MADR YAML frontmatter ADR
- **GIVEN** a Markdown file with valid MADR YAML frontmatter specifying `status: accepted`, `affects_c4`, and relative `.mmd` diagram links
- **WHEN** `internal/adrparser` parses the file
- **THEN** it extracts canonical `status=accepted`, `affects_c4`, and `diagram_refs` with no fallback warnings

#### Scenario: Parse Markdown key-value ADR with HTML tags and Russian status
- **GIVEN** a Markdown file without YAML frontmatter containing `| Статус | <span class="badge">Принято</span> |` and a Jira link
- **WHEN** `internal/adrparser` parses the file
- **THEN** it strips HTML tags, normalizes `Принято` to `accepted`, and records the Jira link in `evidence_refs`

#### Scenario: Parse H1-only ADR with filename vs H1 number drift
- **GIVEN** a file named `PROJ-123/ADR/0005-cache.md` containing only `# ADR-0007: Redis Cache` and no metadata block
- **WHEN** `internal/adrparser` parses the file
- **THEN** it extracts `ticket_key='PROJ-123'`, `title='ADR-0007: Redis Cache'`, defaults `status='draft'`, and records a number drift warning (`5` vs `7`) in `parse_warnings`

### Requirement: Huma v2 REST API for ADRs

The system SHALL expose Huma v2 REST endpoints under `/api/v1/adrs` with OpenAPI 3.1 schema validation and strict `project_id` scoping.

#### Scenario: List and filter ADRs via REST API
- **GIVEN** ADRs exist across multiple projects, scopes, and statuses
- **WHEN** a client sends `GET /api/v1/adrs?project_id=project-a&status=accepted`
- **THEN** the API returns HTTP 200 with only `accepted` ADRs belonging to `project-a`

#### Scenario: Retrieve ADR details with links and approve current SHA-256
- **GIVEN** an ADR with outgoing `supersedes` link and unapproved `current_sha256`
- **WHEN** a client sends `GET /api/v1/adrs/{id}`
- **THEN** the response includes the ADR metadata, `parse_warnings`, `diagram_refs`, `evidence_refs`, and linked ADRs
- **WHEN** a client sends `POST /api/v1/adrs/{id}/approve`
- **THEN** `approved_sha256` is set to `current_sha256`

### Requirement: SSR Web UI for ADRs and Architecture Integration

The system SHALL render pure-Go SSR pages at `/adrs` and `/adrs/{id}`, provide the `g d` keyboard shortcut, and display active ADR badges on `/architecture`.

#### Scenario: Browse ADRs and open detail view
- **GIVEN** ADRs exist in the database
- **WHEN** a user requests `GET /adrs`
- **THEN** the server returns HTTP 200 with a filterable ADR list and registers the `g d` navigation shortcut
- **WHEN** a user requests `GET /adrs/{id}`
- **THEN** the server returns HTTP 200 displaying the ADR body, status, links, `diagram_refs`, `evidence_refs`, and `parse_warnings`

#### Scenario: Active ADR badges appear on /architecture
- **GIVEN** an `accepted` ADR whose `affects_c4` references C4 container `billing-api`
- **WHEN** a user views `/architecture`
- **THEN** the `billing-api` element displays an active ADR badge linking to `/adrs/{id}`

### Requirement: MCP Read Tools and Harness Policy Whitelist

The system SHALL expose `sdd_list_adrs` and `sdd_get_adr` MCP tools, whitelist both as read-only tools in `internal/harness/policy.go`, and retain `sdd_list_decisions` as a legacy tool.

#### Scenario: Agent queries ADRs via MCP read-only tools
- **GIVEN** an agent running under harness policy calls `sdd_list_adrs` or `sdd_get_adr`
- **WHEN** `internal/harness/policy.go` evaluates the tool call
- **THEN** both tools are permitted as read-only operations and return project-scoped ADR data
- **AND** `sdd_list_decisions` remains registered and callable for backward compatibility

### Requirement: No-orphan package coverage policy

`CheckArchitecture` SHALL verify that every Go package under `cmd/` and `internal/` belongs to ровно одному C3-компоненту в `openspec/architecture.yaml`, respecting the configured `fitness.orphan_mode` (`error`, `warning`, or `off`, defaulting to `error`).

#### Scenario: Orphan package reported as violation by default
- GIVEN a Go repository with a package `internal/orphan` not matched by any C3 component in `openspec/architecture.yaml`
- AND `fitness.orphan_mode` is not set
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed` and `Violations` contains an `uncovered_package` entry for `internal/orphan`

#### Scenario: Orphan package reported as warning when configured
- GIVEN a Go repository with a package `internal/orphan` not matched by any C3 component in `openspec/architecture.yaml`
- AND `fitness.orphan_mode` is set to `warning`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `passed`
- AND `Warnings` contains an `uncovered_package` entry for `internal/orphan`

### Requirement: Agent Legibility Go AST file line budget

`CheckArchitecture` SHALL deterministically count lines of `.go` files under `cmd/` and `internal/` using `go/parser` and `go/token`, and emit a `file_line_budget` warning when a file exceeds `fitness.max_file_lines` (default `1200`).

#### Scenario: Oversized Go file emits file_line_budget warning
- GIVEN a Go repository with a `.go` file under `internal/` whose AST line count exceeds `fitness.max_file_lines`
- WHEN `CheckArchitecture` runs on the repository
- THEN `Legibility.OversizedFiles` includes that file with its exact line count
- AND `Warnings` contains a `file_line_budget` warning referencing the file path
- AND `C3Status` remains `passed` when there are no C3 import violations

### Requirement: AGENTS.md diet lint

`CheckArchitecture` SHALL inspect `AGENTS.md` in the repository root and emit warnings when its line count exceeds `fitness.agents_md_max_lines` (default `150`) or its estimated token count exceeds `fitness.agents_md_max_tokens` (default `1500`).

#### Scenario: Compact AGENTS.md passes diet lint without warnings
- GIVEN a repository with `AGENTS.md` containing at most 150 lines and at most 1500 estimated tokens
- WHEN `CheckArchitecture` runs on the repository
- THEN `AgentsMD.Present` is `true` and `AgentsMD.WithinBudget` is `true`
- AND `Warnings` contains no `agents_md_line_budget` or `agents_md_token_budget` entries

#### Scenario: Oversized AGENTS.md emits line and token budget warnings
- GIVEN a repository with `AGENTS.md` exceeding the configured line and token budgets
- WHEN `CheckArchitecture` runs on the repository
- THEN `AgentsMD.Present` is `true` and `AgentsMD.WithinBudget` is `false`
- AND `Warnings` contains `agents_md_line_budget` and `agents_md_token_budget` warnings

### Requirement: Совместимость при пустом AllowedWritePaths

Система MUST не блокировать операции записи по правилу write-scope, если `AllowedWritePaths` не задан (пуст) и `FreezeContracts` равен `false`.

#### Scenario: Запись разрешена при пустом AllowedWritePaths
- GIVEN `PolicyEngine` в фазе `implement` с пустым `AllowedWritePaths` и `FreezeContracts: false`
- WHEN агент вызывает `write_file` для `internal/harness/example.go`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionAllow`

### Requirement: Ограничение записи разрешёнными префиксами

Когда `AllowedWritePaths` задан, система MUST разрешать запись и удаление только для файлов внутри указанных префиксов (с учётом границ сегментов пути) и блокировать остальные пути с `DecisionDeny`, статусом `c3_write_scope_violation` и понятной причиной на русском.

#### Scenario: Запись внутри разрешённого префикса разрешена
- GIVEN `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness/"]`
- WHEN агент вызывает `edit_file` для `internal/harness/c3_write_scope.go`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionAllow`

#### Scenario: Запись или удаление за пределами разрешённых префиксов запрещены
- GIVEN `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness"]`
- WHEN агент вызывает `write_file` для `internal/store/db.go` или `delete_file` для `internal/harness2/other.go`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionDeny` со статусом `c3_write_scope_violation` и причиной на русском языке

### Requirement: Заморозка контрактов в openspec/specs

Когда `FreezeContracts: true`, система MUST блокировать любую запись или удаление файлов внутри `openspec/specs/` со статусом `c3_write_scope_violation` и причиной на русском языке, даже если путь попадает в `AllowedWritePaths` или `AllowedWritePaths` пуст.

#### Scenario: Запись в openspec/specs заблокирована при FreezeContracts
- GIVEN `PolicyEngine` в фазе `spec` с `FreezeContracts: true` и `AllowedWritePaths: ["openspec/"]`
- WHEN агент вызывает `write_file` для `openspec/specs/auth/spec.md`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionDeny` со статусом `c3_write_scope_violation` и причиной на русском языке

### Requirement: Чтение вне AllowedWritePaths остаётся разрешённым

Ограничение `AllowedWritePaths` и `FreezeContracts` MUST применяться только к операциям записи/удаления и не блокировать чтение файлов за пределами `AllowedWritePaths`.

#### Scenario: Чтение файла вне AllowedWritePaths разрешено
- GIVEN `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness/"]` и `FreezeContracts: true`
- WHEN агент вызывает `read_file` для `internal/store/db.go` или `openspec/specs/auth/spec.md`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionAllow`

### Requirement: Deterministic Structurizr DSL Export
The system SHALL export a valid `ArchitectureManifest` into a deterministic Structurizr DSL workspace string covering C1 external actors and external systems, C2 containers, C3 components, `allowed_imports` and `depends_on` relationships, and `systemContext`/`container`/`component` views.

#### Scenario: Export manifest to Structurizr DSL
- **WHEN** `ExportArchitectureStructurizr` is called with a valid `ArchitectureManifest` containing C1 actors/systems, C2 containers, and C3 components
- **THEN** it returns a valid Structurizr DSL workspace containing `workspace`, `model`, `person`, `softwareSystem`, `container`, `component`, relationship arrows (`->`), and `views` blocks

#### Scenario: Structurizr DSL export is deterministic regardless of input ordering
- **WHEN** `ExportArchitectureStructurizr` is called twice on equivalent manifests whose `external_actors`, `external_systems`, `containers`, `components`, and `allowed_imports` slices are in different orders
- **THEN** both calls produce byte-for-byte identical output

#### Scenario: Nil manifest returns an error
- **WHEN** `ExportArchitectureStructurizr` is called with a `nil` manifest
- **THEN** it returns a non-nil error

### Requirement: Deterministic Mermaid C4 Export
The system SHALL export a valid `ArchitectureManifest` into a deterministic Mermaid `C4Container` diagram string covering C1 external actors, C1 external systems, C2 containers inside a `System_Boundary`, and `Rel` edges.

#### Scenario: Export manifest to Mermaid C4
- **WHEN** `ExportArchitectureMermaid` is called with a valid `ArchitectureManifest`
- **THEN** it returns a Mermaid `C4Container` diagram containing `Person`, `System_Ext`, `System_Boundary`, `Container`, and `Rel` directives with properly escaped labels

#### Scenario: Mermaid C4 export is deterministic regardless of input ordering
- **WHEN** `ExportArchitectureMermaid` is called twice on equivalent manifests with reordered slices
- **THEN** both calls produce byte-for-byte identical output

#### Scenario: Unsupported export format is rejected
- **WHEN** `ExportArchitecture` is called with an unsupported format such as `graphviz`
- **THEN** it returns a non-nil error naming the unsupported format

### Requirement: C1/C2 Architecture Drift Detection
The system SHALL detect C1/C2 drift between the repository filesystem and `openspec/architecture.yaml` by verifying actual `cmd/*` `package main` entrypoints and declared `exposes` contract slugs.

#### Scenario: Clean repository passes C1/C2 drift check
- **WHEN** every `cmd/<name>` directory containing `package main` is covered by a C2 container or C3 component package in `openspec/architecture.yaml` and every exposed `slug` has an existing `openspec/specs/<slug>/spec.md`
- **THEN** `CheckC4Drift` returns `status: "passed"` with zero error findings

#### Scenario: Undeclared cmd entrypoint triggers drift error
- **WHEN** the repository contains a `cmd/new-tool/main.go` with `package main` that is not mapped to any C2 container or C3 component in `openspec/architecture.yaml`
- **THEN** `CheckC4Drift` returns `status: "drift_detected"` with a finding having `rule: "undeclared_entrypoint"`, `severity: "error"`, and `subject: "cmd/new-tool"`

#### Scenario: Missing exposed contract spec triggers drift error
- **WHEN** `openspec/architecture.yaml` declares an exposed contract `slug: "billing-api"` (at repo or container level) and `openspec/specs/billing-api/spec.md` does not exist
- **THEN** `CheckC4Drift` returns `status: "drift_detected"` with a finding having `rule: "missing_exposed_spec"`, `severity: "error"`, and `subject: "billing-api"`

#### Scenario: Missing C1 system name emits warning without blocking
- **WHEN** `openspec/architecture.yaml` declares containers but leaves `c1.system` empty, and all entrypoints and exposed specs are valid
- **THEN** `CheckC4Drift` returns `status: "warning"` with a finding having `rule: "missing_c1_system"` and `severity: "warning"`

### Requirement: CLI Export Command and CHECKPOINT 2 Drift Reporting
The `ctx` CLI SHALL provide `ctx arch export --format structurizr|mermaid [--dir .] [--out <file>]` and SHALL surface C1/C2 drift findings in `arch check` so CHECKPOINT 2 blocks unaddressed C1/C2 drift.

#### Scenario: Export to stdout via CLI
- **WHEN** a user runs `ctx arch export --format mermaid --dir <repo>`
- **THEN** the command writes the deterministic Mermaid C4 diagram to stdout and exits with code 0

#### Scenario: Export to file via --out flag
- **WHEN** a user runs `ctx arch export --format structurizr --dir <repo> --out <path>/arch.dsl`
- **THEN** the command creates parent directories if needed, writes the Structurizr DSL to `<path>/arch.dsl`, and exits with code 0

#### Scenario: Drift check fails on error-severity C1/C2 drift
- **WHEN** `arch check` runs on a repository with an `undeclared_entrypoint` or `missing_exposed_spec` finding
- **THEN** the output reports the C1/C2 drift findings and exits with a non-zero status code

### Requirement: Preserve imports for symbol-less files in Tree-sitter collection

`treeSitterCollector` SHALL retain extracted imports for supported non-Go source files even when the file declares zero public symbols (`len(syms) == 0`), so that entrypoint and glue files participate in C3 import boundary analysis.

#### Scenario: Import-only file is retained for C3 boundary checking
- GIVEN a TypeScript or Python repository containing a file with zero exported public symbols that imports from a forbidden C3 component
- WHEN `CheckArchitecture` runs on the repository
- THEN the file's imports are extracted and evaluated against `openspec/architecture.yaml`
- AND `Violations` contains a `forbidden_import` entry for that package

### Requirement: Multi-language C3 import boundary enforcement

`CheckArchitecture` SHALL enforce C3 component import boundaries (`allowed_imports`) for repositories with `stack` set to `jvm`, `ts`, `python`, or `rust` using pure-Go `gotreesitter` parsing and language-specific intra-repository import resolution, returning `c3_status: passed` or `c3_status: failed` instead of `skipped_non_go`.

#### Scenario: JVM (Java and Kotlin) forbidden cross-component import is detected
- GIVEN a repository with `stack: jvm` and C3 components `api` (`src/main/java/com/acme/api/...`, `allowed_imports: [domain]`), `domain` (`src/main/java/com/acme/domain/...`), and `storage` (`src/main/java/com/acme/storage/...`)
- AND a Java or Kotlin file in `src/main/java/com/acme/api` imports a class or package from `com.acme.storage`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed`
- AND `Violations` contains a `forbidden_import` entry from `src/main/java/com/acme/api` to `src/main/java/com/acme/storage`

#### Scenario: TypeScript/JavaScript relative import boundary check
- GIVEN a repository with `stack: ts` and C3 components `ui` (`src/ui/...`, `allowed_imports: [shared]`), `shared` (`src/shared/...`), and `server` (`src/server/...`)
- AND a file in `src/ui` imports `../server/db` while also importing an external package `react`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed`
- AND `Violations` contains a `forbidden_import` entry from `src/ui` to `src/server`
- AND the external `react` import does not produce a violation

#### Scenario: Python relative and absolute import boundary check
- GIVEN a repository with `stack: python` and C3 components `web` (`app/web/...`, `allowed_imports: [core]`), `core` (`app/core/...`), and `db` (`app/db/...`)
- AND a file in `app/web` imports `from app.db import repo` or `from ..db import repo` while also importing stdlib `os`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed`
- AND `Violations` contains a `forbidden_import` entry from `app/web` to `app/db`
- AND stdlib `os` does not produce a violation

#### Scenario: Rust crate and relative import boundary check
- GIVEN a repository with `stack: rust` and C3 components `api` (`src/api/...`, `allowed_imports: [domain]`), `domain` (`src/domain/...`), and `store` (`src/store/...`)
- AND a file in `src/api` contains `use crate::store::Repo;` or `use super::store::Repo;`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed`
- AND `Violations` contains a `forbidden_import` entry from `src/api` to `src/store`

#### Scenario: Allowed cross-component imports pass C3 check
- GIVEN a repository with `stack` in `jvm`, `ts`, `python`, or `rust` where all intra-repository imports stay within each component's `allowed_imports`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `passed`
- AND `Violations` is empty
- AND `CheckedPackages` reflects the number of scanned language packages

### Requirement: Multi-language orphan and overlapping component detection

`CheckArchitecture` SHALL enforce `uncovered_package` and `overlapping_component` rules for `jvm`, `ts`, `python`, and `rust` repositories according to `fitness.orphan_mode` (`error`, `warning`, or `off`, defaulting to `error`).

#### Scenario: Uncovered package in non-Go repository reported according to orphan_mode
- GIVEN a `ts` repository with a source directory `src/orphan` not matched by any C3 component in `openspec/architecture.yaml`
- WHEN `CheckArchitecture` runs with default `orphan_mode` (`error`)
- THEN `C3Status` is `failed` and `Violations` contains an `uncovered_package` entry for `src/orphan`
- WHEN `CheckArchitecture` runs with `fitness.orphan_mode: warning`
- THEN `C3Status` is `passed` and `Warnings` contains an `uncovered_package` entry for `src/orphan`

#### Scenario: Overlapping C3 components in non-Go repository are detected
- GIVEN a `python` repository where directory `app/shared` matches two C3 components in `openspec/architecture.yaml`
- WHEN `CheckArchitecture` runs with default `orphan_mode`
- THEN `C3Status` is `failed`
- AND `Violations` contains an `overlapping_component` entry for `app/shared`

### Requirement: Multi-language file line budget and non-code stack fallback

`CheckArchitecture` SHALL count lines of non-test source files for `jvm`, `ts`, `python`, and `rust` repositories against `fitness.max_file_lines` (default `1200`), emitting `file_line_budget` warnings without failing `C3Status`, and SHALL continue to return `c3_status: skipped_non_go` for non-code stacks (`infra`, `docs`).

#### Scenario: Oversized non-Go source file emits file_line_budget warning
- GIVEN a `ts` or `jvm` repository with a source file exceeding `fitness.max_file_lines` and no C3 import violations
- WHEN `CheckArchitecture` runs on the repository
- THEN `Legibility.OversizedFiles` includes that file with its line count
- AND `Warnings` contains a `file_line_budget` warning referencing the file path
- AND `C3Status` is `passed`

#### Scenario: Non-code stacks remain skipped_non_go
- GIVEN a repository with `stack: docs` or `stack: infra` in `openspec/architecture.yaml`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `skipped_non_go`

### Requirement: Связка C3Component с C2Container и спецификациями OpenSpec

Структура `C3Component` в `openspec/architecture.yaml` MUST поддерживать опциональные поля `container_id` (строка) и `specs` (список slug спецификаций OpenSpec). При валидации манифеста система MUST проверять, что непустой `container_id` ссылается на объявленный `C2Container.ID` того же манифеста, а `specs` нормализуются (обрезка пробелов, дедупликация) и не содержат пробелов или `..`.

#### Scenario: Валидный манифест с container_id и specs проходит валидацию
- GIVEN манифест `openspec/architecture.yaml` с контейнером `id: ctx-cli` и компонентом `id: harness` с `container_id: ctx-cli` и `specs: [c3-write-scope]`
- WHEN вызывается `openspec.ParseArchitecture`
- THEN манифест успешно парсится и валидируется без ошибок, а `C3Component.ContainerID` и `C3Component.Specs` сохраняются

#### Scenario: Несуществующий container_id отклоняется при валидации
- GIVEN манифест `openspec/architecture.yaml` с компонентом `id: harness`, у которого `container_id: missing-container`
- WHEN вызывается `openspec.ValidateArchitecture`
- THEN возвращается ошибка валидации, указывающая на неизвестный `container_id`

#### Scenario: Обратная совместимость для манифестов без container_id и specs
- GIVEN существующий манифест `openspec/architecture.yaml`, в котором у `C3Component` не заданы `container_id` и `specs`
- WHEN вызывается `openspec.ParseArchitecture`
- THEN валидация завершается успешно

### Requirement: Поддержка стека rust в ArchitectureManifest

`validStacks` в `internal/openspec/architecture.go` MUST включать значение `rust`, а `detectRepoStack` MUST определять стек `rust` при наличии файла `Cargo.toml` в корне репозитория.

#### Scenario: Манифест со стеком rust проходит валидацию
- GIVEN манифест `openspec/architecture.yaml` с `stack: rust` (или контейнер C2 с `stack: rust`)
- WHEN вызывается `openspec.ParseArchitecture`
- THEN валидация завершается успешно

#### Scenario: Автодетекция стека rust по Cargo.toml
- GIVEN директория репозитория с файлом `Cargo.toml` и без `go.mod`
- WHEN вызывается `GenerateArchitectureManifest`
- THEN сгенерированный манифест получает `Stack: "rust"`

### Requirement: Поддержка шаблонов /... в C3 write-scope

`normalizeScopePath` и `checkC3WriteScope` в `internal/harness/c3_write_scope.go` MUST поддерживать Go-шаблоны пакетов с суффиксом `/...` (например, `internal/harness/...`, `./internal/harness/...`) и шаблон `...`, трактуя `dir/...` как префикс `dir`, разрешающий запись в саму директорию и все ее поддиректории, но не в соседние директории с общим текстовым префиксом.

#### Scenario: Шаблон с /... разрешает запись в поддиректории и блокирует соседние пакеты
- GIVEN `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness/..."]`
- WHEN агент вызывает `write_file` для `internal/harness/sub/file.go` и `write_file` для `internal/harness2/file.go`
- THEN запись в `internal/harness/sub/file.go` получает `DecisionAllow`, а запись в `internal/harness2/file.go` получает `DecisionDeny` со статусом `c3_write_scope_violation`

### Requirement: Автоматическое заполнение AllowedWritePaths из C3Component.Packages

`internal/harness` MUST предоставлять резолв `AllowedWritePaths` из `openspec/architecture.yaml` на основе `C3Component.Packages` для компонентов, сопоставленных по `PinnedSpecPath` (через `C3Component.Specs`) или явному списку ID компонентов. `PolicyEngine.Evaluate` в фазе `implement` MUST автоматически применять вычисленный C3 write-scope, если `AllowedWritePaths` не задан явно, и сохранять приоритет явно переданного `AllowedWritePaths`.

#### Scenario: Автоматический C3 write-scope по PinnedSpecPath в фазе implement
- GIVEN worktree с `openspec/architecture.yaml`, где компонент `harness` имеет `specs: ["c3-write-scope"]` и `packages: ["internal/harness/..."]`
- WHEN `PolicyEngine.Evaluate` вызывается в фазе `implement` с `PinnedSpecPath: "openspec/specs/c3-write-scope/spec.md"` и пустым `AllowedWritePaths`
- THEN запись в `internal/harness/policy.go` получает `DecisionAllow`, а запись в `internal/store/db.go` получает `DecisionDeny` со статусом `c3_write_scope_violation`

#### Scenario: Явный AllowedWritePaths имеет приоритет над автоматическим резолвом
- GIVEN worktree с `openspec/architecture.yaml`, где компонент `harness` покрывает `internal/harness/...`, и `ToolCheckInput` с явным `AllowedWritePaths: ["internal/contextpack/..."]`
- WHEN агент вызывает `write_file` для `internal/contextpack/pack.go` и `internal/harness/policy.go`
- THEN запись в `internal/contextpack/pack.go` разрешена, а в `internal/harness/policy.go` заблокирована со статусом `c3_write_scope_violation`

#### Scenario: Обратная совместимость при отсутствии openspec/architecture.yaml
- GIVEN worktree без файла `openspec/architecture.yaml` и `ToolCheckInput` с пустым `AllowedWritePaths` и `FreezeContracts: false`
- WHEN агент вызывает `write_file` для `internal/store/db.go` в фазе `implement`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionAllow`

### Requirement: Включение контекста C1 и описаний C2/C3 в ContextPack ArchitectureOverview

Функция `buildC4L1ArchitectureOverview` в `internal/contextpack/pack.go` MUST включать в `Response.ArchitectureOverview` детерминированную секцию `C1 Context` (`system`, `external_actors`, `external_systems`) при наличии хотя бы одного заполненного поля `c1` в `ArchitectureJSON`, а также включать `description` для C2-контейнеров и C3-компонентов при его наличии.

#### Scenario: Вывод C1 Context и описаний C2/C3 в ArchitectureOverview
- GIVEN репозиторий в store с `ArchitectureJSON`, содержащим `c1` (`system`, `external_actors`, `external_systems`), C2-контейнер с `description` и C3-компонент с `description`
- WHEN вызывается `contextpack.Assemble` для этого репозитория
- THEN `Response.ArchitectureOverview` содержит строку `C1 Context:` с отсортированными `actors` и `external_systems`, а также описания C2-контейнера и C3-компонента

#### Scenario: Пустой C1 не добавляет лишнюю секцию
- GIVEN репозиторий в store с `ArchitectureJSON`, в котором блок `c1` пуст
- WHEN вызывается `contextpack.Assemble`
- THEN `Response.ArchitectureOverview` не содержит строку `C1 Context:`

### Requirement: Изоляция и фильтрация спецификаций по репозиторию на /specs и /specs/{slug}
Веб-интерфейс `/specs` MUST поддерживать отображение спецификаций всех репозиториев и фильтрацию по query-параметру `repo`, а `/specs/{slug}` MUST разрешать спецификацию по паре `(repo_name, slug)` при наличии `repo`.

#### Scenario: Фильтрация списка спецификаций по ?repo=<repo_name>
- **GIVEN** в хранилище есть спецификации для репозиториев `service-a` и `service-b`
- **WHEN** авторизованный пользователь запрашивает `GET /specs?repo=service-a`
- **THEN** страница возвращает только спецификации с `repo_name == "service-a"`
- **AND** ссылки вкладок статусов (`all`, `approved`, `draft`, `superseded`) и форма поиска сохраняют параметр `repo=service-a`
- **AND** ссылка на каждую спецификацию содержит `?repo=service-a`

#### Scenario: Отображение всех спецификаций без фильтра repo
- **GIVEN** в хранилище есть спецификации для нескольких репозиториев и legacy-спецификации с пустым `repo_name`
- **WHEN** авторизованный пользователь запрашивает `GET /specs` без параметра `repo`
- **THEN** страница отображает спецификации всех репозиториев и элементы фильтрации по доступным репозиториям
- **AND** на карточках спецификаций с непустым `repo_name` отображается имя репозитория

#### Scenario: Разрешение коллизии одинаковых slug в разных репозиториях на /specs/{slug}
- **GIVEN** в хранилище есть спецификация `auth` в репозитории `service-a` и спецификация `auth` в репозитории `service-b` с разным содержимым
- **WHEN** авторизованный пользователь запрашивает `GET /specs/auth?repo=service-b`
- **THEN** страница отображает содержимое спецификации `auth` именно из репозитория `service-b`
- **AND** ссылка возврата к списку спецификаций ведет на `/specs?repo=service-b`

### Requirement: Скоупинг и навигация по репозиторию на /architecture
Веб-страница `/architecture` MUST поддерживать изоляцию и фокусировку представления по query-параметру `repo` с сохранением выбранного репозитория в навигационных ссылках.

#### Scenario: Скоупинг /architecture по ?repo=<repo_id>
- **GIVEN** в реестре зарегистрированы репозитории `service-a`, `service-b` (зависимость `service-a`) и несвязанный `service-c`
- **WHEN** авторизованный пользователь запрашивает `GET /architecture?repo=service-a`
- **THEN** фокус диаграммы и карточек устанавливается на `service-a`, а несвязанный `service-c` не смешивается с выбранным скоупом
- **AND** ссылки переключения уровней диаграммы (`c2`, `c3`, `landscape`) сохраняют параметр `repo=service-a`
- **AND** ссылка перехода к спецификациям ведет на `/specs?repo=service-a`

### Requirement: Изоляция материалов и спецификаций по repo_name в contextpack
`contextpack.Assemble` и `contextpack.HybridSearch` MUST поддерживать параметр `repo_name` и при его указании строго исключать материалы других репозиториев из результатов поиска, командных решений и 1-hop связей.

#### Scenario: Исключение материалов чужих репозиториев при сборке ContextPack
- **GIVEN** в хранилище есть активный материал репозитория `service-a` (`viking://resources/repos/service-a/docs/api.md`) и активный материал репозитория `service-b` (`viking://resources/repos/service-b/docs/api.md`), оба релевантные запросу `api`
- **WHEN** вызывается `contextpack.Assemble` с `Query: "api"` и `RepoName: "service-a"`
- **THEN** в `Response.Materials` попадает материал `service-a`
- **AND** материал `service-b` отсутствует в `Response.Materials`

#### Scenario: Разрешение repo-scoped спецификации в ContextPack
- **GIVEN** в хранилище есть спецификации со slug `billing` в `service-a` и `service-b`
- **WHEN** вызывается `contextpack.Assemble` с `SpecSlug: "billing"` и `RepoName: "service-b"`
- **THEN** поле `Response.Spec` содержит спецификацию `billing` из репозитория `service-b`

#### Scenario: Обратная совместимость при пустом repo_name
- **GIVEN** в хранилище есть активные материалы нескольких репозиториев
- **WHEN** вызывается `contextpack.Assemble` с пустым `RepoName: ""` и без `TaskID`
- **THEN** фильтрация по репозиторию не применяется и возвращаются релевантные материалы согласно стандартному ранжированию

### Requirement: Скоупинг C4-обзора архитектуры в contextpack по repo_name
Функция формирования `ArchitectureOverview` в `contextpack.Assemble` MUST ограничивать детальное C2/C3-описание указанным `repo_name`, не включая внутренности несвязанных репозиториев.

#### Scenario: C4-обзор включает детали только целевого репозитория и 1-hop зависимости
- **GIVEN** зарегистрированы репозитории `service-a` (зависит от `service-b`), `service-b` и несвязанный `service-c`, каждый с C2-контейнерами и C3-компонентами
- **WHEN** вызывается `contextpack.Assemble` с `RepoName: "service-a"`
- **THEN** `Response.ArchitectureOverview` содержит C2-контейнеры и C3-компоненты `service-a`
- **AND** `Response.ArchitectureOverview` содержит только краткую L1-связь на `service-b` без его C3-компонентов
- **AND** `Response.ArchitectureOverview` не упоминает несвязанный репозиторий `service-c`

### Requirement: Поддержка флага --repo в CLI ctx pack и параметрах API/MCP
CLI `ctx pack`, HTTP API (`/api/v1/context/pack`, `/api/v1/context/search`) и MCP-инструменты (`sdd_get_context_pack`, `sdd_search_context`) MUST принимать параметр репозитория и передавать его в `contextpack`.

#### Scenario: Передача --repo в CLI ctx pack
- **GIVEN** пользователь запускает `ctx pack "auth flow" --repo service-a`
- **WHEN** CLI формирует запрос к `BuildContextPack`
- **THEN** поле `RepoName` в `contextpack.Request` равно `"service-a"`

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

### Requirement: Zero-Collision Reserved Segment Registries and Slug Validation
The leaf package `internal/contracts` MUST define immutable reserved segment registries and strict validators for hierarchical project and repository URL segments so project and repository names can never shadow platform routes:
- **Level-1 reserved project segments (33 exact lowercase names):** `api`, `mcp`, `assets`, `inbox`, `tasks`, `specs`, `adrs`, `architecture`, `proposals`, `pages`, `reviews`, `review`, `agents`, `leases`, `handoffs`, `events`, `timeline`, `team`, `ui`, `docs`, `schemas`, `downloads`, `health`, `projects`, `login`, `logout`, `static`, `search`, `settings`, `install.sh`, `install.ps1`, `openapi.json`, `openapi.yaml`.
- **Level-2 reserved repository segments (16 exact lowercase names):** `tasks`, `specs`, `adrs`, `architecture`, `proposals`, `pages`, `reviews`, `review`, `agents`, `leases`, `handoffs`, `events`, `timeline`, `search`, `settings`, `overview`.
- `ValidateProjectSegment` and `ValidateRepoSlug` MUST require lowercase ASCII slugs matching `^[a-z0-9][a-z0-9._-]{0,63}$`, MUST reject empty strings, uppercase characters, `/`, `\`, `..`, `%`, and whitespace, and MUST reject membership in the corresponding reserved segment registry with typed errors (`ErrReservedProjectSegment`, `ErrReservedRepoSegment`, wrapping `ErrInvalidURLSegment`).
- `DeriveRepoSlug` SHALL derive the default repository slug as the lowercased last path segment of `repo_id` after `/` without silently rewriting collisions.

#### Scenario: Valid project_id and repo_slug pass validation and derive default slug
- **GIVEN** a project identifier `payments-core` and a repository identifier `Acme/Billing.API`
- **WHEN** the system executes `ValidateProjectSegment("payments-core")`, `DeriveRepoSlug("Acme/Billing.API")`, and `ValidateRepoSlug` on the derived value
- **THEN** `ValidateProjectSegment` succeeds, `DeriveRepoSlug` returns `"billing.api"`, and `ValidateRepoSlug("billing.api")` succeeds.

#### Scenario: Reserved Level-1 project segment and Level-2 repo segment are rejected
- **GIVEN** candidate project segments `api`, `inbox`, `install.sh`, `openapi.json` and candidate repository slugs `tasks`, `specs`, `architecture`, `overview`
- **WHEN** the system executes `ValidateProjectSegment` on each candidate project segment and `ValidateRepoSlug` on each candidate repository slug
- **THEN** every Level-1 candidate fails with `ErrReservedProjectSegment` (matching `ErrInvalidURLSegment`), every Level-2 candidate fails with `ErrReservedRepoSegment` (matching `ErrInvalidURLSegment`), while `ValidateRepoSlug("api")` succeeds because `api` is reserved only at Level 1.

#### Scenario: Malformed segments with traversal, slashes, encoding, whitespace, or uppercase are rejected
- **GIVEN** candidate segments `foo..bar`, `org/repo`, `bad%2fname`, `has space`, `UpperCase`, `.leading-dot`, and a 65-character string
- **WHEN** the system executes `ValidateProjectSegment` and `ValidateRepoSlug` on each candidate
- **THEN** every candidate is rejected with `ErrInvalidURLSegment`.

### Requirement: Repository project_id and repo_slug Persistence, Uniqueness, and Lookup Queries
The PostgreSQL 17 schema (`repositories`), `sqlc` queries (`internal/store/queries/multirepo.sql`), `PGStore`, and `MemoryStore` MUST persist and return both `project_id` and `repo_slug` on `RepositoryRecord`:
- The `repositories` table MUST include `repo_slug TEXT NOT NULL CHECK (repo_slug <> '')` and enforce `UNIQUE (project_id, repo_slug)` via index `uq_repositories_project_slug`.
- `UpsertRepository`, `GetRepository`, `ResolveRepositoryByRemote`, and `ListRepositories` MUST read and write both `project_id` and `repo_slug` using `sqlc`-generated `dbgen` queries in `multirepo_postgres.go`.
- `RepositoryRegistryStore` MUST expose `GetRepositoryByProjectSlug(ctx, projectID, repoSlug)` and `ListRepositoriesByProject(ctx, projectID)` with identical behavior in `PGStore` and `MemoryStore`.
- When `repo_slug` is omitted on `UpsertRepository`, the store MUST derive it via `DeriveRepoSlug(repo_id)` and validate both `project_id` and `repo_slug`.
- If a derived or explicit `repo_slug` collides with a Level-2 reserved segment or is already occupied by a different `repo_id` in the same `project_id`, `UpsertRepository` MUST NOT create a silent collision or auto-suffix; it MUST reject the write deterministically (`ErrReservedRepoSegment` / `ErrInvalidURLSegment` or `ErrConflict`).

#### Scenario: UpsertRepository persists project_id and derived repo_slug and supports project lookups
- **GIVEN** an empty repository registry in `PGStore` and `MemoryStore`
- **WHEN** the caller executes `UpsertRepository` with `repo_id = "org-a/ledger"`, `project_id = "payments"`, and empty `repo_slug`
- **THEN** the stored record returns `project_id == "payments"` and `repo_slug == "ledger"` across `UpsertRepository`, `GetRepository`, `ResolveRepositoryByRemote`, `ListRepositories`, `GetRepositoryByProjectSlug("payments", "ledger")`, and `ListRepositoriesByProject("payments")`.

#### Scenario: Duplicate repo_slug within same project fails deterministically while explicit override succeeds
- **GIVEN** repository `org-a/api` is already registered in `project_id = "payments"` with `repo_slug = "api"`
- **WHEN** the caller attempts to register `org-b/api` in `project_id = "payments"` without an explicit `repo_slug` (or with `repo_slug = "api"`)
- **THEN** `UpsertRepository` rejects the write with `ErrConflict` and leaves `org-a/api` unchanged
- **WHEN** the caller registers `org-b/api` in `project_id = "payments"` with explicit `repo_slug = "partner-api"`
- **THEN** registration succeeds and `GetRepositoryByProjectSlug("payments", "partner-api")` returns `org-b/api`.

#### Scenario: Derived repo_slug matching Level-2 reserved segment is rejected unless explicit slug is supplied
- **GIVEN** a repository with `repo_id = "org-a/tasks"` and `project_id = "payments"`
- **WHEN** the caller invokes `UpsertRepository` with empty `repo_slug`
- **THEN** `UpsertRepository` rejects the write with `ErrReservedRepoSegment`
- **WHEN** the caller retries with explicit `repo_slug = "tasks-svc"`
- **THEN** registration succeeds with `repo_slug == "tasks-svc"`.

#### Scenario: Same repo_slug is permitted across distinct projects
- **GIVEN** `org-a/api` is registered in `project_id = "proj-a"` with `repo_slug = "api"`
- **WHEN** `org-b/api` is registered in `project_id = "proj-b"` with `repo_slug = "api"`
- **THEN** both repositories are stored without conflict and `GetRepositoryByProjectSlug` resolves each within its own project.

### Requirement: Immutable spec_revisions Snapshots and specs Project/Repository Scoping
The PostgreSQL 17 schema, `sqlc` queries (`internal/store/queries/specs.sql`), `PGStore`, and `MemoryStore` MUST maintain immutable historical snapshots in `spec_revisions` and persist `project_id` and `repo_id` on `specs`:
- Table `spec_revisions` MUST store `(id, spec_id REFERENCES specs(id) ON DELETE CASCADE, revision BIGINT NOT NULL CHECK (revision >= 1), status TEXT NOT NULL, content_sha256 TEXT NOT NULL, material_version_id TEXT, body_markdown TEXT NOT NULL, approved_at TIMESTAMPTZ, approved_by TEXT, created_at TIMESTAMPTZ)` with `UNIQUE (spec_id, revision)`.
- Goose migration MUST idempotently backfill an initial `spec_revisions` snapshot for every pre-existing row in `specs`.
- `UpsertSpecForRepo` (on insert and on content/metadata update) and `ApproveSpecForRepo` MUST atomically record a new immutable `spec_revisions` row matching the updated `specs.revision` inside the same database transaction (and under lock in `MemoryStore`).
- `SpecRecord` and `queries/specs.sql` MUST read and write `project_id` and `repo_id` (derived from `repositories.project_id` when the repository is registered, else leading `repo_id` namespace, else `"default"`).
- `SpecProposalStore` MUST expose `GetSpecRevision(ctx, specID, revision)` and `ListSpecRevisions(ctx, specID)` returning exact frozen revision snapshots with identical parity in `PGStore` and `MemoryStore`.

#### Scenario: Spec create, update, and approve record immutable spec_revisions snapshots
- **GIVEN** a registered repository `acme/payments` in `project_id = "core"` and an active admin actor `admin-1`
- **WHEN** a specification `checkout` is created with body `"v1"` (revision 1), updated to `"v2"` (revision 2), approved by `admin-1` (revision 3), and later updated to `"v3"` (revision 4)
- **THEN** `ListSpecRevisions` returns revisions `4, 3, 2, 1` in descending order, `GetSpecRevision(specID, 1)` returns `"v1"` with status `draft`, `GetSpecRevision(specID, 3)` returns `"v2"` with status `approved`, `approved_by == "admin-1"`, and non-nil `approved_at`, and revision 3 remains unmodified after revision 4 is written.

#### Scenario: Specs persist and return project_id and repo_id from repository registry
- **GIVEN** repository `org-a/ledger` is registered with explicit `project_id = "finance"`
- **WHEN** `UpsertSpecForRepo` saves specification `ledger-api` for `repo_name = "org-a/ledger"`
- **THEN** `GetSpecByRepoSlug`, `ListSpecsByRepo`, and `ListAllSpecs` return `SpecRecord` with `RepoID == "org-a/ledger"` and `ProjectID == "finance"`.

#### Scenario: Migration backfills spec_revisions for pre-existing specs without losing data
- **GIVEN** a PostgreSQL 17 database containing a pre-existing approved `specs` row at `revision = 2` linked to a material version with body `"approved body"` before the Wave 1 migration runs
- **WHEN** Goose migration `20261211120000_sdd_101_unified_urls_wave1` is applied
- **THEN** `spec_revisions` contains a backfilled row for `(spec_id, revision = 2)` with `status == "approved"`, matching `content_sha256`, `material_version_id`, and `body_markdown == "approved body"`.

### Requirement: Task project_key Inheritance and Case-Insensitive ticket_key Uniqueness
`contracts.Task`, `CreateTask`, `SetTaskRepositories`, `LookupProjectTask`, `ResolveProjectTask`, and `GetTaskByProjectTicket` MUST maintain consistent project scoping and case-insensitive ticket uniqueness across `PGStore` and `MemoryStore`:
- `CreateTask` MUST populate `tasks.project_key` from explicit `CreateTaskInput.ProjectKey` (lowercased) or, when empty, from `CreateTaskInput.PrimaryRepoID -> repositories.project_id`, and MUST validate any non-empty `project_key` with `ValidateProjectSegment`.
- `SetTaskRepositories` MUST backfill `tasks.project_key` from the `primary` repository's `project_id` when the task's `project_key` is empty.
- Uniqueness index `uq_tasks_project_ticket_key` MUST enforce `UNIQUE (LOWER(project_key), LOWER(ticket_key)) WHERE ticket_key <> ''`, and `MemoryStore` MUST enforce identical case-insensitive uniqueness.
- `TaskMailStore` MUST expose `GetTaskByProjectTicket(ctx, projectKey, ticketKey)` performing case-insensitive resolution on both `project_key` and `ticket_key`.

#### Scenario: CreateTask inherits project_key from explicit input or primary repository
- **GIVEN** repository `acme/ledger` is registered with `project_id = "finance"`
- **WHEN** a task is created with `PrimaryRepoID = "acme/ledger"` and empty `ProjectKey`, and another task is created with explicit `ProjectKey = "Payments"`
- **THEN** the first task is stored with `ProjectKey == "finance"`, the second task is stored with `ProjectKey == "payments"`, and `GetTask` and `ListTasks` return the populated `ProjectKey`.

#### Scenario: Case-insensitive ticket_key collision within same project_key is rejected
- **GIVEN** a task already exists with `project_key = "finance"` and `ticket_key = "SDD-101"`
- **WHEN** a caller invokes `CreateTask` with `project_key = "finance"` and `ticket_key = "sdd-101"`
- **THEN** both `PGStore` and `MemoryStore` reject the creation with `ErrConflict` and no duplicate task row is created.

#### Scenario: Identical ticket_key is permitted in different projects and resolvable case-insensitively
- **GIVEN** task T1 exists in `project_key = "proj-a"` with `ticket_key = "SDD-101"`
- **WHEN** task T2 is created in `project_key = "proj-b"` with `ticket_key = "SDD-101"`, and callers invoke `GetTaskByProjectTicket("PROJ-A", "sdd-101")` and `GetTaskByProjectTicket("proj-b", "SDD-101")`
- **THEN** task T2 creation succeeds and `GetTaskByProjectTicket` returns T1 for `proj-a` and T2 for `proj-b`.

### Requirement: Pre-Migration URL Collision Audit Across repositories, tasks, specs, and adrs
The system MUST provide a deterministic, PII-free pre-migration collision audit (`contracts.AuditURLCollisions` and `Repository.AuditURLCollisions(ctx)`) inspecting `repositories`, `tasks`, `specs`, and `adrs` before route cutover:
- The audit MUST detect and report: Level-1 reserved or invalid `project_id`/`project_key`, Level-2 reserved or invalid `repo_slug`, duplicate `(project_id, repo_slug)` across distinct `repo_id`s, case-insensitive duplicate `(LOWER(project_key), LOWER(ticket_key))`, invalid spec `slug` values, missing task `project_key` on repo-bound tasks, and orphan repository references in repo-scoped `specs` or service-scoped `adrs`.
- Findings MUST be deterministically sorted and MUST NOT include raw PII, credentials, or document body content.

#### Scenario: Pre-migration collision audit reports all blocking collisions across repositories, tasks, specs, and adrs
- **GIVEN** a dataset containing a repository with `project_id = "inbox"`, two repositories `org-a/api` and `org-b/api` sharing `(project_id = "pay", repo_slug = "api")`, a repository `org-c/tasks` colliding with a Level-2 reserved segment, two tasks in `pay` with `ticket_key = "SDD-1"` and `"sdd-1"`, a spec with `slug = "bad..slug"`, and a service ADR referencing an unregistered repository
- **WHEN** `AuditURLCollisions` runs on the dataset
- **THEN** `report.HasBlocking` is `true`, `report.Findings` includes deterministic structured findings for every collision code (`reserved_project_segment`, `duplicate_project_repo_slug`, `reserved_repo_slug`, `duplicate_project_ticket_key_ci`, `invalid_spec_slug`, `orphan_repo_reference`), and no finding contains document body text or credentials.

#### Scenario: Clean dataset passes pre-migration collision audit with zero blocking findings
- **GIVEN** a dataset where all repositories, tasks, specs, and ADRs have valid non-reserved project and repository segments, unique `(project_id, repo_slug)`, unique case-insensitive `(project_key, ticket_key)`, valid spec slugs, and valid repository references
- **WHEN** `AuditURLCollisions` runs on the dataset
- **THEN** `report.HasBlocking` is `false` and `report.Findings` is empty.

### Requirement: Сквозная трассировка C1-C4 с разделением четырех типов свидетельств на ребрах
Система MUST предоставлять pure-Go трассировщик C1-C4 (`internal/openspec/c4_trace.go`), строящий детерминированный граф вертикальных переходов (C1 система -> C2 контейнер -> C3 компонент -> C4 файл, строка и Go-символ в конкретной Git-ревизии) и горизонтальных взаимодействий с глаголом и направлением. Каждое ребро графа MUST явно указывать источник, Git-ревизию и строго один из четырех типов свидетельства (`EdgeEvidenceKind`): `manifest_declaration` (декларация в `openspec/architecture.yaml@<rev>`), `allowed_import` (разрешенный импорт C3 -> C3 из `allowed_imports`, помеченный отдельно как статическое разрешение, не доказывающее вызов при конкретном запросе), `code_symbol` (факт из Go AST через `go/parser` + `go/ast` поверх `git show <rev>:<path>` или рабочей копии с точными `file`, `line`, `symbol` и `git_rev`) и `di_wiring` (явная привязка реализации интерфейса в точке сборки при запуске). Для первого выпуска трассировщик SHALL ограничиваться режимом чтения одного Go-сценария (`stack: go`), не добавляя многоязыковый граф вызовов и отдельный блокирующий C4-гейт.

#### Scenario: Сквозной путь для GET /specs/{slug} от C1 до handleGetSpecHTML в выбранной Git-ревизии
- **GIVEN** Go-репозиторий `semyenov/sdd-harness` с валидным `openspec/architecture.yaml` (`c1.system: CTX`, контейнер `ctx-hub`, компонент `api`) и коммитом `<rev>`, в котором маршрут `GET /specs/{slug}` зарегистрирован и вызывает `handleGetSpecHTML` в `internal/api/specs_page.go`
- **WHEN** система выполняет трассировку C1-C4 для маршрута `GET /specs/{slug}` в ревизии `<rev>`
- **THEN** результат содержит статус `ok`, канонический SHA коммита `<rev>` и вертикально-горизонтальный путь `CTX (C1)` -> `ctx-hub (C2)` -> `api (C3)` -> `handleGetSpecHTML` с точным `file:line@<rev>`
- **AND** каждое ребро пути имеет непустой глагол, направление и корректный тип свидетельства (`manifest_declaration` или `code_symbol`)

#### Scenario: Разделение трех свидетельств вызова GetSpecByRepoSlug и отдельной подписи allowed_import
- **GIVEN** Go-репозиторий в ревизии `<rev>`, где `handleGetSpecHTML` вызывает `deps.Repo.GetSpecByRepoSlug`, интерфейс `store.SpecProposalStore` (в составе `store.Repository`) объявляет `GetSpecByRepoSlug`, `cmd/ctx-serve/main.go` инициализирует `pgStore := store.NewPGStore(...)` и передает `Repo: pgStore` в `api.Dependencies`, метод `(*PGStore).GetSpecByRepoSlug` реализован в `internal/store/multirepo_postgres.go`, а компонент `api` имеет `allowed_imports: [store]`
- **WHEN** система выполняет трассировку C1-C4 для `GET /specs/{slug}` или символа `handleGetSpecHTML` в ревизии `<rev>`
- **THEN** от вызова `GetSpecByRepoSlug` формируются три раздельных свидетельства: (1) `code_symbol` на метод интерфейса `GetSpecByRepoSlug` в `internal/store/interface.go:<line>@<rev>`, (2) `di_wiring` на привязку `pgStore` к `api.Dependencies.Repo` в `cmd/ctx-serve/main.go:<line>@<rev>` и (3) `code_symbol` на реализацию `(*PGStore).GetSpecByRepoSlug` в `internal/store/multirepo_postgres.go:<line>@<rev>`
- **AND** связь `api -> store` из `openspec/architecture.yaml@<rev>` выводится отдельным ребром с типом `allowed_import` и явной подписью, отделяющей ее от доказательства вызова

#### Scenario: Ограничение первого выпуска стеком Go без блокирующего C4-гейта
- **GIVEN** репозиторий с `openspec/architecture.yaml` со `stack: python`
- **WHEN** система вызывает трассировщик C1-C4 для этого репозитория
- **THEN** трассировщик возвращает структурированную диагностику `non_go_stack_unsupported` без домысливания узлов C4
- **AND** существующая проверка `openspec.CheckArchitecture` не добавляет блокирующего C4-гейта трассировки

### Requirement: Обратный переход из кода C4 к компоненту C3, контейнеру C2 и репозиторию
Система MUST предоставлять функцию обратного резолва (`ReverseResolveC4`), которая по координате исходного кода (`file` с опциональным `line`) или имени Go-символа (`symbol`) в заданной Git-ревизии возвращает канонический `repo_id`, узел C4 (`file`, `line`, `symbol`), владеющий C3-компонент, статус объявления принадлежности к C2-контейнеру, контекст C1 и список связанных спецификаций `C3Component.Specs`.

#### Scenario: Обратный переход от handleGetSpecHTML и PGStore.GetSpecByRepoSlug
- **GIVEN** Go-репозиторий `semyenov/sdd-harness` в ревизии `<rev>` с компонентами `api` (`internal/api`) и `store` (`internal/store`)
- **WHEN** система выполняет обратный резолв для символа `handleGetSpecHTML` (или `internal/api/specs_page.go:<line>`) и отдельно для `PGStore.GetSpecByRepoSlug` (или `internal/store/multirepo_postgres.go:<line>`) в ревизии `<rev>`
- **THEN** для `handleGetSpecHTML` возвращаются `repo_id: "semyenov/sdd-harness"`, C3-компонент `api`, точные координаты символа в `<rev>` и его `specs[]`
- **AND** для `PGStore.GetSpecByRepoSlug` возвращаются `repo_id: "semyenov/sdd-harness"`, C3-компонент `store`, точные координаты метода в `<rev>` и его `specs[]`

### Requirement: Явное отражение незаданного container_id, общих библиотек и честная диагностика пробелов
Если у C3-компонента в `openspec/architecture.yaml` поле `container_id` не задано, трассировщик MUST устанавливать `ownership_declared: false` с явной пометкой об отсутствии объявленной принадлежности (`принадлежность не объявлена`) и перечислять использующие его C2-контейнеры в `used_by_containers` с указанием основания связи (импорт из точки входа контейнера или декларация), не подменяя использование единоличным владением. При недоступной Git-ревизии, отсутствующем маршруте/символе или некорректном имени ссылки/пути трассировщик MUST возвращать структурированную диагностику (`git_rev_unavailable`, `route_not_found`, `symbol_not_found`, `file_not_found`, `di_wiring_not_found`) и не фабриковать вымышленные ребра.

#### Scenario: Общая библиотека без container_id показывает отсутствие объявленной принадлежности и список использующих контейнеров
- **GIVEN** Go-репозиторий, где контейнеры `ctx-hub` (`cmd/ctx-serve`) и `ctx` (`cmd/ctx`) оба импортируют общий C3-компонент `store` без заданного `container_id`
- **WHEN** система выполняет трассировку или обратный резолв для компонента `store`
- **THEN** у узла `store` установлено `ownership_declared: false` и диагностическое пояснение об отсутствии объявленной принадлежности
- **AND** `used_by_containers` содержит оба контейнера `ctx` и `ctx-hub` с указанием основания каждой связи по коду

#### Scenario: Недоступная Git-ревизия и отсутствующий символ возвращают честную диагностику без домыслов
- **GIVEN** Go-репозиторий с валидным `openspec/architecture.yaml`
- **WHEN** система запрашивает трассировку для несуществующей Git-ревизии `deadbeef0000` или для отсутствующего маршрута `GET /nonexistent`
- **THEN** для несуществующей ревизии возвращается статус `rev_unavailable` с диагностикой `git_rev_unavailable` и пустым списком ребер C4
- **AND** для отсутствующего маршрута возвращается статус `not_found` с диагностикой `route_not_found` без подмены синтетическим обработчиком

#### Scenario: Небезопасная Git-ссылка или обход каталогов отклоняются fail-closed
- **GIVEN** запрос трассировки с `rev: "--exec=id"` или обратный резолв с `file: "../etc/passwd"`
- **WHEN** трассировщик валидирует входные параметры до вызова нативного `git`
- **THEN** запрос отклоняется с ошибкой валидации без запуска внешних процессов и без чтения файлов за пределами корня репозитория

### Requirement: Точная проверка дрейфа спецификаций по привязке C3Component.Packages к C3Component.Specs
Функция `DetectSpecDriftWithManifest` в `internal/openspec/spec_drift.go` MUST сопоставлять измененные production-файлы (под `cmd/` и `internal/`, исключая `*_test.go`) с компонентами C3 из `ArchitectureManifest` по `C3Component.Packages`. Если у затронутого компонента C3 задан непустой список `Specs`, изменение production-кода SHALL считаться покрытым только при наличии сопутствующего изменения хотя бы одной из указанных спецификаций (`openspec/specs/<slug>/...` или `openspec/changes/<change>/specs/<slug>/spec.md`); изменение посторонней спецификации MUST оставлять файл в `OrphanCodeFiles` и фиксировать `ComponentDrift`. При пустом `Specs` у компонента или отсутствии манифеста система MUST сохранять обратную совместимость с существующим поведением `DetectSpecDrift`.

#### Scenario: Изменение посторонней спецификации не закрывает дрейф C3-компонента с заданными specs
- **GIVEN** `ArchitectureManifest`, где компонент `api` покрывает `internal/api` и привязан к `specs: ["c4-architecture-and-multirepo"]`, и список измененных файлов `["internal/api/routes_c4_trace.go", "openspec/specs/action-pages/spec.md"]`
- **WHEN** вызывается `DetectSpecDriftWithManifest`
- **THEN** отчет возвращает `Status: "orphan_changes"`, включает `internal/api/routes_c4_trace.go` в `OrphanCodeFiles` и указывает ожидаемый slug `c4-architecture-and-multirepo` в `ComponentDrift`

#### Scenario: Изменение связанной спецификации закрывает дрейф, а пустой specs сохраняет обратную совместимость
- **GIVEN** `ArchitectureManifest`, где компонент `api` имеет `specs: ["c4-architecture-and-multirepo"]`, а компонент `openspec` имеет пустой `specs: []`
- **WHEN** вызывается `DetectSpecDriftWithManifest` с `["internal/api/routes_c4_trace.go", "openspec/changes/demo/specs/c4-architecture-and-multirepo/spec.md"]` и отдельно с `["internal/openspec/c4_trace.go", "openspec/specs/action-pages/spec.md"]`
- **THEN** оба вызова возвращают `Status: "clean"` и пустой список `OrphanCodeFiles`

### Requirement: HTTP API трассировки C1-C4, обратного перехода и HTMX-фрагмента
Сервер `ctx-serve` MUST предоставлять аутентифицированные Huma v2 read-only эндпоинты `GET /api/v1/architecture/trace` (параметры `repo`, `route`, `symbol`, `rev`), `GET /api/v1/architecture/reverse` (параметры `repo`, `file`, `line`, `symbol`, `rev`) и `GET /api/v1/architecture/trace/fragment` (pure-Go HTMX HTML-фрагмент с `Content-Type: text/html; charset=utf-8`, `Cache-Control: no-store`, строгим экранированием `html.EscapeString` и без inline-атрибутов `style=""`). Запросы без валидных учетных данных MUST отклоняться со статусом `401 Unauthorized`, запросы без целевого параметра или с небезопасными `rev`/`file` MUST отклоняться со статусом `422 Unprocessable Entity`, а при недоступной ревизии или отсутствующем символе эндпоинты MUST возвращать структурированную диагностику без фабрикации связей.

#### Scenario: Авторизованные запросы GET /api/v1/architecture/trace, /reverse и /trace/fragment возвращают узлы, основания и безопасный HTML
- **GIVEN** запущенный Huma-роутер `ctx-serve` с зарегистрированным локальным Git-источником Go-репозитория и авторизованным актором (включая роль `viewer`)
- **WHEN** клиент отправляет `GET /api/v1/architecture/trace?repo=<id>&route=GET+/specs/{slug}&rev=HEAD`, `GET /api/v1/architecture/reverse?repo=<id>&symbol=handleGetSpecHTML&rev=HEAD` и `GET /api/v1/architecture/trace/fragment?repo=<id>&route=GET+/specs/{slug}&rev=HEAD`
- **THEN** `/trace` возвращает `200 OK` с узлами C1-C4 и типизированными ребрами с 4 видами `EdgeEvidenceKind`, `/reverse` возвращает `200 OK` с C3-компонентом и `repo_id`, а `/trace/fragment` возвращает `200 OK` с `Content-Type: text/html; charset=utf-8`, `Cache-Control: no-store`, экранированным HTML и без `style=`

#### Scenario: Неавторизованные и некорректные запросы к API трассировки отклоняются
- **GIVEN** запущенный Huma-роутер `ctx-serve`
- **WHEN** неавторизованный клиент запрашивает `GET /api/v1/architecture/trace?route=GET+/specs/{slug}`, а авторизованный клиент запрашивает `GET /api/v1/architecture/trace` без `route` и `symbol` или `GET /api/v1/architecture/reverse?file=../secret.go`
- **THEN** неавторизованный запрос получает `401 Unauthorized`, а некорректные запросы получают `422 Unprocessable Entity`

### Requirement: PGStore ADR UUID Validation and Cross-Project Link Enforcement

`PGStore` (`internal/store/adrs_postgres.go`) MUST match `MemoryStore` (`internal/store/adrs_memory.go`) for ADR UUID validation, existence checks, and cross-project link isolation:
- When `PGStore.CreateADRLink` is called, it MUST validate that both `fromID` and `toID` are valid UUIDs (returning `store.ErrNotFound` if either is malformed), verify that both source and target ADR records exist in `adrs` (returning `store.ErrNotFound` if either is missing or triggers FK violation `23503`), and verify that `from.ProjectID == to.ProjectID`, rejecting cross-project links with `"cannot link ADRs across different projects"` without inserting into `adr_links`.
- When `PGStore.GetADR`, `PGStore.ApproveADR`, or `PGStore.SupersedeADR` is called with a malformed UUID, it MUST return `store.ErrNotFound` instead of leaking a raw `pgconn.PgError` (`22P02`), while `SupersedeADR` MUST continue rejecting self-superseding (`oldID == newID`) with an error before UUID lookup.

#### Scenario: PGStore.CreateADRLink rejects cross-project links matching MemoryStore
- **GIVEN** ADR `adrA` in `project-a` and ADR `adrB` in `project-b` stored in both `PGStore` (PostgreSQL 17) and `MemoryStore`
- **WHEN** `CreateADRLink(ctx, adrA.ID, adrB.ID, contracts.ADRLinkRelatesTo)` is called on both stores
- **THEN** both stores reject the link with an error matching `"cannot link ADRs across different projects"` and persist no row in `adr_links`

#### Scenario: PGStore.CreateADRLink returns ErrNotFound for missing ADR or malformed UUID
- **GIVEN** an existing ADR `adrA` in `project-a` stored in `PGStore`
- **WHEN** `CreateADRLink` is called with a nonexistent target UUID or with a malformed UUID such as `"not-a-uuid"`
- **THEN** `CreateADRLink` returns an error matching `errors.Is(err, store.ErrNotFound)` and does not leak a raw `pgconn.PgError`

#### Scenario: PGStore.GetADR, ApproveADR, and SupersedeADR return ErrNotFound for malformed UUIDs
- **GIVEN** an initialized `PGStore` (PostgreSQL 17)
- **WHEN** `GetADR(ctx, "bad-uuid")`, `ApproveADR(ctx, "bad-uuid")`, `SupersedeADR(ctx, "bad-uuid", validUUID, ts)`, and `SupersedeADR(ctx, validUUID, "bad-uuid", ts)` are called
- **THEN** every call returns `errors.Is(err, store.ErrNotFound)` without leaking a raw PostgreSQL `22P02` error

### Requirement: PGStore ListADRs ILIKE Wildcard Escaping and TicketKey Search Parity

When `filter.Query` is non-empty, `PGStore.ListADRs` (`internal/store/adrs_postgres.go`) MUST escape SQL LIKE metacharacters (`\`, `%`, `_`) via `escapeLikePattern` with `ESCAPE '\'` on every `ILIKE` predicate and MUST search `COALESCE(ticket_key, '')` alongside `title`, `body_md`, and `source_path` so its search behavior matches `MemoryStore.ListADRs`.

#### Scenario: PGStore.ListADRs treats % and _ in query as literal characters
- **GIVEN** two ADRs in `project-a`: one titled `"100% coverage for a_b"` and another titled `"1000 coverage for axb"`
- **WHEN** `PGStore.ListADRs` is called with `Query: "100%"` and separately with `Query: "a_b"`
- **THEN** each query returns only the ADR containing the literal `"100%"` or `"a_b"` substring and excludes `"1000 coverage for axb"`

#### Scenario: PGStore.ListADRs matches ADRs by ticket_key with MemoryStore parity
- **GIVEN** an ADR in `project-a` with `TicketKey: "SDD-777"` whose title, body, and source path do not contain `"SDD-777"`, stored in both `PGStore` and `MemoryStore`
- **WHEN** `ListADRs` is called with `ProjectID: "project-a"` and `Query: "sdd-777"` on both stores
- **THEN** both `PGStore` and `MemoryStore` return the ADR matching `ticket_key`

### Requirement: Стандартизованный парсинг и резолв `adrs.affects_c4` и `adrs.ticket_key` с обратной совместимостью

Резолвер `internal/api/adr_refs.go` MUST поддерживать канонический структурированный формат ссылок `adrs.affects_c4` и детерминированно преобразовывать их в безопасные относительные канонические URL CTX Hub:
- `repo:<repo_id>` -> канонический URL архитектуры репозитория (`/<project>/<repo>/architecture` или `/architecture?repo=...`);
- `c2:<repo_id>:<container_id>` -> URL C3-представления с фильтром по контейнеру (`/<project>/<repo>/architecture?view=c3&container=<container_id>#c3-components`);
- `c3:<repo_id>:<component_id>` -> URL C3-представления компонента (`/<project>/<repo>/architecture?view=c3#c3-components`, с `&container=<cid>` при объявленном `container_id`);
- `spec:<repo_id>:<slug>` -> канонический URL спецификации (`/<project>/<repo>/specs/<slug>` или `/specs/<slug>` при пустом `<repo_id>`).

Для обратной совместимости с существующими ADR резолвер MUST поддерживать голые идентификаторы без префикса, детерминированно сопоставляя их в контексте репозитория и проекта ADR с зарегистрированными репозиториями, C2-контейнерами, C3-компонентами и спецификациями, а при отсутствии однозначного совпадения возвращать `Resolved = false` без генерации фиктивной ссылки. Любые небезопасные значения (содержащие `://`, `javascript:`, `data:`, `..`, `\`, ведущий `//` или управляющие символы) MUST отклоняться fail-closed (`Resolved = false`, пустой URL). Резолв `adrs.ticket_key` MUST искать задачу без учета регистра в пределах проекта (`GetTaskByProjectTicket` с резервным поиском по `ListTasks`) и возвращать канонический URL задачи (`/<project>/tasks/<key>` или `/tasks/{id}`).

#### Scenario: Структурированные префиксы, голые ID и fail-closed защита от небезопасных ссылок `affects_c4`
- **GIVEN** репозиторий `acme/payments` (`project_id = "acme"`, `repo_slug = "payments"`) с C2-контейнером `payments-api`, C3-компонентом `api` (`container_id = "payments-api"`), спецификацией `payments-contract` и задачей `SDD-90`
- **WHEN** `ResolveADRC4Ref` вызывается для `repo:acme/payments`, `c2:acme/payments:payments-api`, `c3:acme/payments:api`, `spec:acme/payments:payments-contract`, голого `payments-api`, голого `payments-contract`, а также небезопасных строк `spec:acme/payments:../../etc` и `javascript:alert(1)`
- **THEN** структурированные и совместимые голые ссылки разрешаются в канонические относительные URL `/acme/payments/architecture...` и `/acme/payments/specs/payments-contract`
- **AND** небезопасные строки возвращают `Resolved = false` и пустой URL
- **AND** `ResolveADRTicketURL` для `SDD-90` (включая `sdd-90`) возвращает канонический URL задачи `/acme/tasks/SDD-90` (или `/tasks/{id}` при отсутствии проектной привязки).

### Requirement: Подбор релевантных ADR по `C4Ref` и `TicketKey` в `ContextPack`

Сборщик контекста `internal/contextpack/pack.go` (`contextpack.Request` и `contextpack.Assemble`) MUST поддерживать передачу `TicketKey`, `C4Ref` и `C4Refs` при подборе ADR из `store.ADRStore`, а также автоматически выводить `TicketKey` из разрешенной задачи (`TaskID`) и `C4Refs` из разрешенной спецификации (`spec:<repo>:<slug>` и голый `<slug>`) и репозитория (`repo:<repo>`). При отборе ADR система MUST:
- сохранять строгую изоляцию по `ProjectID` / `RepoName` и соблюдать лимит выборки (`Limit = 5`);
- приоритизировать точные совпадения по `TicketKey` и `C4Ref` (поддерживая как канонические префиксные, так и голые legacy-ссылки), дедуплицировать результаты по `ADR.ID` и дополнять свободные слоты результатами по `Query` и резервной выборкой репозитория.

#### Scenario: `contextpack.Assemble` подбирает релевантные ADR по `TicketKey` и `C4Ref` в рамках проекта
- **GIVEN** в проекте `acme` сохранены `ADR-1` (`ticket_key = "SDD-55"`), `ADR-2` (`affects_c4 = ["c3:acme/payments:api"]`), `ADR-3` (`affects_c4 = ["payments-contract"]`) и посторонний `ADR-other` в проекте `beta` с тем же `ticket_key = "SDD-55"`
- **WHEN** вызывается `contextpack.Assemble` для проекта `acme`, репозитория `acme/payments` с `TicketKey = "SDD-55"`, `C4Ref = "c3:acme/payments:api"` и `SpecSlug = "payments-contract"`
- **THEN** `Response.ADRs` содержит дедуплицированные `ADR-1`, `ADR-2` и `ADR-3` в детерминированном порядке
- **AND** `ADR-other` из проекта `beta` исключен из ответа.

### Requirement: Hardened ADR Parser Frontmatter, Fence Tracking, Number Drift, Evidence Filtering, and Memoized Globs
`internal/adrparser/parser.go` MUST harden brownfield ADR parsing with the following deterministic guarantees:
- YAML frontmatter parsing MUST scan line-by-line requiring an exact `---` closing delimiter line, MUST treat empty frontmatter (`---\n---`) as a valid empty metadata block without swallowing Markdown prose, and MUST NOT close frontmatter on non-delimiter lines such as `---foo` or `----`.
- `parseKeyValueMetadata` and `extractLinks` MUST track CommonMark fenced code blocks (backtick and tilde fences, including nested longer fences) and ignore lines inside fences.
- `parseKeyValueMetadata` MUST preserve the first-seen Tier 2 metadata value for `Status`, `Scope`, and `TicketKey` so later tables or bullet lists in the document body cannot overwrite header metadata.
- `reH1Num` MUST match only a leading ADR number (`^(?:adr[-_\s#]*)?0*([0-9]+)\b`) or an explicit `ADR` token (`\badr[-_\s#]+0*([0-9]+)\b`) so incidental numbers in H1 headings (such as `# Use PostgreSQL 17`) do not trigger false `number_drift` warnings.
- `classifyEvidenceURL` MUST require an explicit external URL scheme (`http://`, `https://`, or `mailto:`) so relative documentation links (such as `./docs/email-notifications.md` or `./teams/core.md`) are never classified as external `evidence_refs`.
- `matchSegments` MUST memoize recursion with a `[2]int` DP cache keyed by `(patIdx, nameIdx)` so multi-`**` discovery globs run in polynomial time.

#### Scenario: Line-by-line YAML frontmatter handles empty blocks and ignores non-delimiter lines
- **GIVEN** an ADR starting with empty frontmatter `---\n---\n# ADR-0001: Empty FM\n` and another ADR containing a YAML value line `---foo` before the true closing `---` line
- **WHEN** `ParseBytes` parses both documents
- **THEN** the empty frontmatter document succeeds with no `malformed_frontmatter` warning and preserves `# ADR-0001: Empty FM` as the H1 title
- **AND** the second document does not prematurely terminate frontmatter at `---foo` and parses all frontmatter fields up to the exact `---` closing line

#### Scenario: Fenced code blocks are skipped for Tier 2 metadata and link extraction
- **GIVEN** an ADR without frontmatter containing a fenced code block with `- Status: rejected`, `[Fake Jira](https://jira.example.local/browse/FAKE-1)`, and `[Fake Diagram](./fake.mmd)` alongside real header metadata `| Status | Accepted |`
- **WHEN** `ParseBytes` parses the document
- **THEN** `Status` is `accepted`, `EvidenceRefs` does not contain `FAKE-1`, and `DiagramRefs` does not contain `./fake.mmd`

#### Scenario: Body tables and bullets do not overwrite first-seen Tier 2 metadata
- **GIVEN** an ADR without frontmatter whose header metadata table sets `Status: Accepted`, `Scope: platform`, and `Ticket: CORE-10`, followed later in the body by a comparison table containing `| Status | Rejected |`, `| Scope | service |`, and `| Ticket | OTHER-99 |`
- **WHEN** `ParseBytes` parses the document
- **THEN** `Status` remains `accepted`, `Scope` remains `platform`, and `TicketKey` remains `"CORE-10"`

#### Scenario: Incidental numbers in H1 headings do not trigger false number_drift warnings
- **GIVEN** a file named `docs/adr/0001-use-pg17.md` with H1 heading `# Use PostgreSQL 17` and another file named `docs/adr/0005-cache.md` with H1 heading `# ADR-0007: Redis Cache`
- **WHEN** `ParseBytes` parses both files
- **THEN** `0001-use-pg17.md` produces zero `number_drift` warnings and sets `ADRNumber` to `1`
- **AND** `0005-cache.md` continues to emit a `number_drift` warning (`5` vs `7`)

#### Scenario: Relative documentation links are excluded from external evidence_refs
- **GIVEN** an ADR body referencing relative links `[Email Guide](./docs/email-notifications.md)`, `[Core Team](./teams/core.md)`, and `[Confluence Setup](../confluence/guide.md)` alongside external links `[Mail](mailto:adr-notice)` and `[Ticket](https://jira.example.local/browse/ARCH-7)`
- **WHEN** `ParseBytes` parses the document
- **THEN** `EvidenceRefs` contains only the `mailto:` (`email`) and `https://` (`jira`) links and excludes all relative documentation links

#### Scenario: Multi-double-star ADR discovery globs run in polynomial time via DP memoization
- **GIVEN** a discovery pattern `"**/**/**/**/**/**/**/**/adr/**/*.md"` and a deep non-matching path of 30 segments
- **WHEN** `matchGlob` evaluates the pattern against the path
- **THEN** it returns `false` in polynomial time without exponential backtracking
