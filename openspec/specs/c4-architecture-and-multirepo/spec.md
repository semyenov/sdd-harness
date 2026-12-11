# Спецификация: c4-architecture-and-multirepo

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
- для каждого C3-компонента без `container_id` явно отображать пометку "принадлежность не объявлена" и детерминированный список использующих C2-контейнеров, вычисленный по графу `allowed_imports`;
- формировать все ссылки на контракты и спецификации (в C2 SVG `exposes[]`, в ребрах Landscape SVG, в карточках C3-компонентов `specs[]` и в карточках зависимостей репозиториев) исключительно как канонические URL `/<project>/<repo>/specs/<slug>` без потери репозитория;
- строго экранировать все пользовательские тексты и URL (`html.EscapeString`, `url.PathEscape`, `url.QueryEscape`).

#### Scenario: Клик по C2-контейнеру фильтрует C3-компоненты и все ссылки контрактов используют канонические URL
- **GIVEN** зарегистрирован репозиторий `acme/payments-core` с двумя C2-контейнерами (`payments-api`, публикующим `payments-contract`, и `payments-worker`) и C3-компонентами `api` (`container_id: payments-api`, `specs: [payments-contract]`) и `worker` (`container_id: payments-worker`)
- **WHEN** авторизованный пользователь открывает `GET /acme/payments-core/architecture?view=c2`
- **THEN** ссылка контейнера `payments-api` в C2 SVG ведет на `/acme/payments-core/architecture?container=payments-api&view=c3#c3-components` (или эквивалентный порядок query-параметров), а бейдж контракта `payments-contract` ведет на `/acme/payments-core/specs/payments-contract`
- **WHEN** пользователь переходит по ссылке контейнера `payments-api` (`view=c3&container=payments-api`)
- **THEN** C3-представление отображает компонент `api` со ссылкой на `/acme/payments-core/specs/payments-contract`, скрывает компонент `worker` и показывает кнопку сброса фильтра контейнера.

#### Scenario: Компонент без container_id показывает пометку "принадлежность не объявлена" и использующие контейнеры
- **GIVEN** зарегистрирован репозиторий `acme/payments-core` с контейнерами `payments-api` (компонент `api`, `allowed_imports: [shared-store]`) и `payments-worker` (компонент `worker`, `allowed_imports: [shared-store]`), и общим компонентом `shared-store` с пустым `container_id`
- **WHEN** авторизованный пользователь открывает `GET /acme/payments-core/architecture`
- **THEN** карточка компонента `shared-store` явно содержит пометку "принадлежность не объявлена" и список использующих контейнеров `payments-api` и `payments-worker`.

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

### Requirement: Проектная модель данных ADR и идемпотентный ключ синхронизации

Система SHALL хранить ADR в отдельной таблице `adrs`, а их направленные связи -- в таблице `adr_links` в PostgreSQL 17, с обязательным непустым полем `project_id` в обеих таблицах `repositories` и `adrs`.

- Таблица `adrs` SHALL включать: `project_id TEXT NOT NULL CHECK (project_id <> '')`, `scope` (`service` или `platform`), `repo_name`, `source_path`, опциональный `ticket_key`, `title`, `status` (`draft`, `proposed`, `accepted`, `amended`, `superseded`, `deprecated`, `rejected`), `body_md`, `affects_c4` (JSONB), `evidence_refs` (JSONB), `diagram_refs` (JSONB), `parse_warnings` (JSONB), `source_material_id`, `current_sha256`, `approved_sha256` и `revision`.
- Таблица `adrs` SHALL обеспечивать ограничение `UNIQUE (project_id, repo_name, source_path)` в качестве идемпотентного ключа upsert для `repo_sync`.
- Таблица `adr_links` SHALL хранить `(from_adr_id, to_adr_id, kind)`, где `kind IN ('supersedes', 'parent', 'relates_to')` и `from_adr_id <> to_adr_id`.

#### Scenario: Платформенные ADR изолируются по project_id
- **GIVEN** существует ADR со `scope=platform` в `project-a` и другой ADR со `scope=platform` в `project-b`
- **WHEN** клиент запрашивает ADR для `project_id=project-a`
- **THEN** возвращается только платформенный ADR из `project-a`, а платформенный ADR из `project-b` исключается

#### Scenario: Пустой project_id отклоняется
- **GIVEN** выполняется попытка вставить ADR или репозиторий с пустым `project_id`
- **WHEN** выполняется вставка в базу данных
- **THEN** база данных отклоняет запись с нарушением check-ограничения

#### Scenario: Синхронизация репозитория идемпотентно выполняет upsert по project_id, repo_name и source_path
- **GIVEN** ADR синхронизирован из `(project_id='project-a', repo_name='service-one', source_path='docs/adr/0001-pg17.md')` с `revision=1` и `approved_sha256='abc'`
- **WHEN** `repo_sync` запускается повторно с идентичным содержимым
- **THEN** дубликат строки не создается и `revision` остается равным `1`
- **WHEN** `repo_sync` запускается повторно с измененным содержимым (`current_sha256='def'`)
- **THEN** существующая строка обновляется, `revision` увеличивается до `2`, а `approved_sha256` остается `'abc'`

#### Scenario: Связи ADR проверяют допустимые типы и запрещают самоссылки
- **GIVEN** два ADR `A` и `B` в одном проекте
- **WHEN** создается связь `(A, B, 'supersedes')`
- **THEN** связь сохраняется и возвращается вместе с `A` и `B`
- **WHEN** предпринимается попытка создать самоссылку `(A, A, 'relates_to')` или связь неизвестного типа
- **THEN** база данных отклоняет запись

### Requirement: Универсальный парсер brownfield ADR

Система SHALL предоставлять чистый Go-пакет `internal/adrparser` без захардкоженных имен репозиториев, имен проектов или допущений о `repo_role`, который обнаруживает и разбирает существующие (brownfield) Markdown-файлы ADR по универсальным настраиваемым правилам (например, через `openspec/config.yaml`).

- Обнаружение SHALL рекурсивно сопоставлять настраиваемые glob-шаблоны со значениями по умолчанию `**/adr/**/*.md` и `**/ADR/**/*.md` и SHALL извлекать опциональный `ticket_key` для локальных путей задач вида `<TICKET-KEY>/ADR/*.md`.
- Парсинг SHALL выполняться каскадом из 3 уровней: YAML frontmatter в формате MADR -> метаданные ключ-значение в Markdown (с удалением встроенного HTML и нормализацией русских и английских названий статусов к каноническим статусам) -> резервный разбор только по заголовку H1.
- Когда и имя файла, и заголовок H1 содержат номер ADR, но они различаются, парсер SHALL записывать предупреждение о расхождении номеров в `parse_warnings`.
- Парсер SHALL извлекать относительные ссылки на `.puml` и `.mmd` в `diagram_refs`, а внешние ссылки (чат, электронная почта, Jira, Confluence) -- в `evidence_refs`.

#### Scenario: Парсинг ADR с YAML frontmatter в формате MADR
- **GIVEN** Markdown-файл с валидным YAML frontmatter в формате MADR, указывающим `status: accepted`, `affects_c4` и относительные ссылки на диаграммы `.mmd`
- **WHEN** `internal/adrparser` разбирает файл
- **THEN** он извлекает канонический `status=accepted`, `affects_c4` и `diagram_refs` без предупреждений о резервном разборе

#### Scenario: Парсинг Markdown-ADR с метаданными ключ-значение, HTML-тегами и русским статусом
- **GIVEN** Markdown-файл без YAML frontmatter, содержащий `| Статус | <span class="badge">Принято</span> |` и ссылку на Jira
- **WHEN** `internal/adrparser` разбирает файл
- **THEN** он удаляет HTML-теги, нормализует `Принято` в `accepted` и записывает ссылку Jira в `evidence_refs`

#### Scenario: Парсинг ADR только по заголовку H1 при расхождении номера в имени файла и H1
- **GIVEN** файл с именем `PROJ-123/ADR/0005-cache.md`, содержащий только `# ADR-0007: Redis Cache` без блока метаданных
- **WHEN** `internal/adrparser` разбирает файл
- **THEN** парсер извлекает `ticket_key='PROJ-123'`, `title='ADR-0007: Redis Cache'`, выставляет по умолчанию `status='draft'` и записывает предупреждение о расхождении номеров (`5` и `7`) в `parse_warnings`

### Requirement: Huma v2 REST API для ADR

Система SHALL предоставлять REST-эндпоинты Huma v2 по пути `/api/v1/adrs` с валидацией по схеме OpenAPI 3.1 и строгим ограничением скоупа по `project_id`.

#### Scenario: Получение списка и фильтрация ADR через REST API
- **GIVEN** ADR существуют в нескольких проектах, областях видимости и статусах
- **WHEN** клиент отправляет `GET /api/v1/adrs?project_id=project-a&status=accepted`
- **THEN** API возвращает HTTP 200 только с ADR в статусе `accepted`, принадлежащими `project-a`

#### Scenario: Получение деталей ADR со связями и утверждение текущего SHA-256
- **GIVEN** ADR с исходящей связью `supersedes` и неутвержденным `current_sha256`
- **WHEN** клиент отправляет `GET /api/v1/adrs/{id}`
- **THEN** ответ включает метаданные ADR, `parse_warnings`, `diagram_refs`, `evidence_refs` и связанные ADR
- **WHEN** клиент отправляет `POST /api/v1/adrs/{id}/approve`
- **THEN** полю `approved_sha256` присваивается значение `current_sha256`

### Requirement: SSR-веб-интерфейс для ADR и интеграция с /architecture

Система SHALL рендерить SSR-страницы на чистом Go по маршрутам `/adrs` и `/adrs/{id}`, предоставлять клавиатурное сочетание `g d` и отображать бейджи активных ADR на `/architecture`.

#### Scenario: Просмотр списка ADR и открытие детальной карточки
- **GIVEN** ADR существуют в базе данных
- **WHEN** пользователь запрашивает `GET /adrs`
- **THEN** сервер возвращает HTTP 200 с фильтруемым списком ADR и регистрирует клавиатурное сочетание навигации `g d`
- **WHEN** пользователь запрашивает `GET /adrs/{id}`
- **THEN** сервер возвращает HTTP 200 с отображением тела ADR, статуса, связей, `diagram_refs`, `evidence_refs` и `parse_warnings`

#### Scenario: Бейджи активных ADR отображаются на /architecture
- **GIVEN** ADR в статусе `accepted`, в `affects_c4` которого указан C4-контейнер `billing-api`
- **WHEN** пользователь просматривает `/architecture`
- **THEN** элемент `billing-api` отображает бейдж активного ADR со ссылкой на `/adrs/{id}`

### Requirement: MCP-инструменты чтения ADR и белый список политики harness

Система SHALL предоставлять MCP-инструменты `sdd_list_adrs` и `sdd_get_adr`, добавлять оба инструмента в белый список read-only операций в `internal/harness/policy.go` и сохранять `sdd_list_decisions` как legacy-инструмент.

#### Scenario: Агент запрашивает ADR через read-only MCP-инструменты
- **GIVEN** агент, работающий под политикой harness, вызывает `sdd_list_adrs` или `sdd_get_adr`
- **WHEN** `internal/harness/policy.go` оценивает вызов инструмента
- **THEN** оба инструмента разрешаются как операции только для чтения и возвращают данные ADR в скоупе проекта
- **AND** `sdd_list_decisions` остается зарегистрированным и доступным для обратной совместимости

### Requirement: Политика полного покрытия пакетов без сиротских пакетов

`CheckArchitecture` SHALL проверять, что каждый Go-пакет под `cmd/` и `internal/` принадлежит ровно одному C3-компоненту в `openspec/architecture.yaml`, с учетом настроенного режима `fitness.orphan_mode` (`error`, `warning` или `off`, по умолчанию `error`).

#### Scenario: Сиротский пакет по умолчанию фиксируется как нарушение
- **GIVEN** Go-репозиторий с пакетом `internal/orphan`, не покрытым ни одним C3-компонентом в `openspec/architecture.yaml`
- **AND** параметр `fitness.orphan_mode` не задан
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `C3Status` равен `failed`, а `Violations` содержит запись `uncovered_package` для `internal/orphan`

#### Scenario: Сиротский пакет фиксируется как предупреждение при соответствующей настройке
- **GIVEN** Go-репозиторий с пакетом `internal/orphan`, не покрытым ни одним C3-компонентом в `openspec/architecture.yaml`
- **AND** `fitness.orphan_mode` установлен в `warning`
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `C3Status` равен `passed`
- **AND** `Warnings` содержит запись `uncovered_package` для `internal/orphan`

### Requirement: Бюджет строк Go-файлов по AST для читаемости агентами

`CheckArchitecture` SHALL детерминированно подсчитывать количество строк `.go`-файлов под `cmd/` и `internal/` с помощью `go/parser` и `go/token` и выдавать предупреждение `file_line_budget`, если файл превышает `fitness.max_file_lines` (по умолчанию `1200`).

#### Scenario: Слишком большой Go-файл вызывает предупреждение file_line_budget
- **GIVEN** Go-репозиторий с файлом `.go` под `internal/`, число строк которого по AST превышает `fitness.max_file_lines`
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `Legibility.OversizedFiles` включает этот файл с его точным количеством строк
- **AND** `Warnings` содержит предупреждение `file_line_budget` со ссылкой на путь к файлу
- **AND** `C3Status` остается `passed` при отсутствии нарушений импортов C3

### Requirement: Контроль компактности AGENTS.md

`CheckArchitecture` SHALL проверять `AGENTS.md` в корне репозитория и выдавать предупреждения, если количество строк превышает `fitness.agents_md_max_lines` (по умолчанию `150`) или оценочное количество токенов превышает `fitness.agents_md_max_tokens` (по умолчанию `1500`).

#### Scenario: Компактный AGENTS.md проходит проверку без предупреждений
- **GIVEN** репозиторий с `AGENTS.md`, содержащим не более 150 строк и не более 1500 оценочных токенов
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `AgentsMD.Present` равно `true`, а `AgentsMD.WithinBudget` равно `true`
- **AND** `Warnings` не содержит записей `agents_md_line_budget` или `agents_md_token_budget`

#### Scenario: Слишком объемный AGENTS.md вызывает предупреждения о бюджете строк и токенов
- **GIVEN** репозиторий с `AGENTS.md`, превышающим настроенные бюджеты по строкам и токенам
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `AgentsMD.Present` равно `true`, а `AgentsMD.WithinBudget` равно `false`
- **AND** `Warnings` содержит предупреждения `agents_md_line_budget` и `agents_md_token_budget`

### Requirement: Совместимость при пустом AllowedWritePaths

Система MUST не блокировать операции записи по правилу write-scope, если `AllowedWritePaths` не задан (пуст) и `FreezeContracts` равен `false`.

#### Scenario: Запись разрешена при пустом AllowedWritePaths
- **GIVEN** `PolicyEngine` в фазе `implement` с пустым `AllowedWritePaths` и `FreezeContracts: false`
- **WHEN** агент вызывает `write_file` для `internal/harness/example.go`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionAllow`

### Requirement: Ограничение записи разрешёнными префиксами

Когда `AllowedWritePaths` задан, система MUST разрешать запись и удаление только для файлов внутри указанных префиксов (с учётом границ сегментов пути) и блокировать остальные пути с `DecisionDeny`, статусом `c3_write_scope_violation` и понятной причиной на русском.

#### Scenario: Запись внутри разрешённого префикса разрешена
- **GIVEN** `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness/"]`
- **WHEN** агент вызывает `edit_file` для `internal/harness/c3_write_scope.go`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionAllow`

#### Scenario: Запись или удаление за пределами разрешённых префиксов запрещены
- **GIVEN** `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness"]`
- **WHEN** агент вызывает `write_file` для `internal/store/db.go` или `delete_file` для `internal/harness2/other.go`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со статусом `c3_write_scope_violation` и причиной на русском языке

### Requirement: Заморозка контрактов в openspec/specs

Когда `FreezeContracts: true`, система MUST блокировать любую запись или удаление файлов внутри `openspec/specs/` со статусом `c3_write_scope_violation` и причиной на русском языке, даже если путь попадает в `AllowedWritePaths` или `AllowedWritePaths` пуст.

#### Scenario: Запись в openspec/specs заблокирована при FreezeContracts
- **GIVEN** `PolicyEngine` в фазе `spec` с `FreezeContracts: true` и `AllowedWritePaths: ["openspec/"]`
- **WHEN** агент вызывает `write_file` для `openspec/specs/auth/spec.md`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со статусом `c3_write_scope_violation` и причиной на русском языке

### Requirement: Чтение вне AllowedWritePaths остаётся разрешённым

Ограничение `AllowedWritePaths` и `FreezeContracts` MUST применяться только к операциям записи/удаления и не блокировать чтение файлов за пределами `AllowedWritePaths`.

#### Scenario: Чтение файла вне AllowedWritePaths разрешено
- **GIVEN** `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness/"]` и `FreezeContracts: true`
- **WHEN** агент вызывает `read_file` для `internal/store/db.go` или `openspec/specs/auth/spec.md`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionAllow`

### Requirement: Детерминированный экспорт в Structurizr DSL
Система SHALL экспортировать валидный `ArchitectureManifest` в детерминированную строку workspace формата Structurizr DSL, охватывающую внешних акторов и внешние системы C1, контейнеры C2, компоненты C3, связи `allowed_imports` и `depends_on`, а также представления `systemContext`/`container`/`component`.

#### Scenario: Экспорт манифеста в Structurizr DSL
- **WHEN** вызывается `ExportArchitectureStructurizr` с валидным `ArchitectureManifest`, содержащим акторов/системы C1, контейнеры C2 и компоненты C3
- **THEN** возвращается валидный workspace Structurizr DSL, содержащий блоки `workspace`, `model`, `person`, `softwareSystem`, `container`, `component`, стрелки связей (`->`) и `views`

#### Scenario: Экспорт в Structurizr DSL детерминирован независимо от порядка входных данных
- **WHEN** `ExportArchitectureStructurizr` вызывается дважды для эквивалентных манифестов, у которых срезы `external_actors`, `external_systems`, `containers`, `components` и `allowed_imports` расположены в разном порядке
- **THEN** оба вызова возвращают побайтово идентичный вывод

#### Scenario: Пустой (nil) манифест возвращает ошибку
- **WHEN** `ExportArchitectureStructurizr` вызывается с `nil`-манифестом
- **THEN** функция возвращает непустую ошибку

### Requirement: Детерминированный экспорт в Mermaid C4
Система SHALL экспортировать валидный `ArchitectureManifest` в детерминированную строку диаграммы Mermaid `C4Container`, охватывающую внешних акторов C1, внешние системы C1, контейнеры C2 внутри `System_Boundary` и ребра `Rel`.

#### Scenario: Экспорт манифеста в Mermaid C4
- **WHEN** вызывается `ExportArchitectureMermaid` с валидным `ArchitectureManifest`
- **THEN** возвращается диаграмма Mermaid `C4Container`, содержащая директивы `Person`, `System_Ext`, `System_Boundary`, `Container` и `Rel` с корректно экранированными подписями

#### Scenario: Экспорт в Mermaid C4 детерминирован независимо от порядка входных данных
- **WHEN** `ExportArchitectureMermaid` вызывается дважды для эквивалентных манифестов с переставленным порядком срезов
- **THEN** оба вызова возвращают побайтово идентичный вывод

#### Scenario: Неподдерживаемый формат экспорта отклоняется
- **WHEN** `ExportArchitecture` вызывается с неподдерживаемым форматом, например `graphviz`
- **THEN** функция возвращает непустую ошибку с указанием неподдерживаемого формата

### Requirement: Детекция архитектурного дрифта C1/C2
Система SHALL обнаруживать дрифт C1/C2 между файловой системой репозитория и `openspec/architecture.yaml`, проверяя фактические точки входа `cmd/*` с `package main` и объявленные slug контрактов `exposes`.

#### Scenario: Чистый репозиторий проходит проверку дрифта C1/C2
- **WHEN** каждая директория `cmd/<name>`, содержащая `package main`, покрыта контейнером C2 или пакетом компонента C3 в `openspec/architecture.yaml`, и для каждого объявленного `slug` существует файл `openspec/specs/<slug>/spec.md`
- **THEN** `CheckC4Drift` возвращает `status: "passed"` с нулевым количеством ошибок

#### Scenario: Необъявленная точка входа cmd вызывает ошибку дрифта
- **WHEN** репозиторий содержит файл `cmd/new-tool/main.go` с `package main`, не сопоставленный ни с одним контейнером C2 или компонентом C3 в `openspec/architecture.yaml`
- **THEN** `CheckC4Drift` возвращает `status: "drift_detected"` с находкой `rule: "undeclared_entrypoint"`, `severity: "error"` и `subject: "cmd/new-tool"`

#### Scenario: Отсутствующая спецификация объявленного контракта вызывает ошибку дрифта
- **WHEN** `openspec/architecture.yaml` объявляет публичный контракт `slug: "billing-api"` (на уровне репозитория или контейнера), а файл `openspec/specs/billing-api/spec.md` отсутствует
- **THEN** `CheckC4Drift` возвращает `status: "drift_detected"` с находкой `rule: "missing_exposed_spec"`, `severity: "error"` и `subject: "billing-api"`

#### Scenario: Отсутствующее имя системы C1 выдает предупреждение без блокировки
- **WHEN** `openspec/architecture.yaml` объявляет контейнеры, но оставляет `c1.system` пустым, а все точки входа и спецификации контрактов валидны
- **THEN** `CheckC4Drift` возвращает `status: "warning"` с находкой `rule: "missing_c1_system"` и `severity: "warning"`

### Requirement: CLI-команда экспорта и отчет о дрифте на CHECKPOINT 2
CLI `ctx` SHALL предоставлять команду `ctx arch export --format structurizr|mermaid [--dir .] [--out <file>]` и SHALL отображать находки дрифта C1/C2 в `arch check`, чтобы CHECKPOINT 2 блокировал неустраненный дрифт C1/C2.

#### Scenario: Экспорт в stdout через CLI
- **WHEN** пользователь запускает `ctx arch export --format mermaid --dir <repo>`
- **THEN** команда записывает детерминированную диаграмму Mermaid C4 в stdout и завершается с кодом 0

#### Scenario: Экспорт в файл через флаг --out
- **WHEN** пользователь запускает `ctx arch export --format structurizr --dir <repo> --out <path>/arch.dsl`
- **THEN** команда при необходимости создает родительские директории, записывает Structurizr DSL в `<path>/arch.dsl` и завершается с кодом 0

#### Scenario: Проверка дрифта завершается ошибкой при дрифте C1/C2 уровня error
- **WHEN** `arch check` запускается для репозитория с находкой `undeclared_entrypoint` или `missing_exposed_spec`
- **THEN** вывод содержит отчет о находках дрифта C1/C2, а команда завершается с ненулевым кодом возврата

### Requirement: Сохранение импортов для файлов без символов при сборе через Tree-sitter

`treeSitterCollector` SHALL сохранять извлеченные импорты для поддерживаемых не-Go исходных файлов даже тогда, когда файл не объявляет публичных символов (`len(syms) == 0`), чтобы файлы точек входа и связующего кода участвовали в анализе границ импортов C3.

#### Scenario: Файл только с импортами сохраняется для проверки границ C3
- **GIVEN** репозиторий на TypeScript или Python, содержащий файл без экспортируемых публичных символов, который импортирует код из запрещенного C3-компонента
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** импорты файла извлекаются и проверяются по правилам `openspec/architecture.yaml`
- **AND** `Violations` содержит запись `forbidden_import` для этого пакета

### Requirement: Многоязыковая проверка границ импортов C3

`CheckArchitecture` SHALL обеспечивать соблюдение границ импортов C3-компонентов (`allowed_imports`) для репозиториев со `stack`, установленным в `jvm`, `ts`, `python` или `rust`, используя парсинг на чистом Go через `gotreesitter` и специфичное для языка разрешение внутрирепозиторных импортов, возвращая `c3_status: passed` или `c3_status: failed` вместо `skipped_non_go`.

#### Scenario: Обнаружение запрещенного межкомпонентного импорта в JVM (Java и Kotlin)
- **GIVEN** репозиторий со `stack: jvm` и C3-компонентами `api` (`src/main/java/com/acme/api/...`, `allowed_imports: [domain]`), `domain` (`src/main/java/com/acme/domain/...`) и `storage` (`src/main/java/com/acme/storage/...`)
- **AND** файл Java или Kotlin в `src/main/java/com/acme/api` импортирует класс или пакет из `com.acme.storage`
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `C3Status` равен `failed`
- **AND** `Violations` содержит запись `forbidden_import` от `src/main/java/com/acme/api` к `src/main/java/com/acme/storage`

#### Scenario: Проверка границ относительных импортов в TypeScript/JavaScript
- **GIVEN** репозиторий со `stack: ts` и C3-компонентами `ui` (`src/ui/...`, `allowed_imports: [shared]`), `shared` (`src/shared/...`) и `server` (`src/server/...`)
- **AND** файл в `src/ui` импортирует `../server/db` и одновременно импортирует внешний пакет `react`
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `C3Status` равен `failed`
- **AND** `Violations` содержит запись `forbidden_import` от `src/ui` к `src/server`
- **AND** внешний импорт `react` не вызывает нарушения

#### Scenario: Проверка границ относительных и абсолютных импортов в Python
- **GIVEN** репозиторий со `stack: python` и C3-компонентами `web` (`app/web/...`, `allowed_imports: [core]`), `core` (`app/core/...`) и `db` (`app/db/...`)
- **AND** файл в `app/web` содержит `from app.db import repo` или `from ..db import repo` и одновременно импортирует стандартный модуль `os`
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `C3Status` равен `failed`
- **AND** `Violations` содержит запись `forbidden_import` от `app/web` к `app/db`
- **AND** импорт `os` из стандартной библиотеки не вызывает нарушения

#### Scenario: Проверка границ импортов crate и относительных импортов в Rust
- **GIVEN** репозиторий со `stack: rust` и C3-компонентами `api` (`src/api/...`, `allowed_imports: [domain]`), `domain` (`src/domain/...`) и `store` (`src/store/...`)
- **AND** файл в `src/api` содержит `use crate::store::Repo;` или `use super::store::Repo;`
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `C3Status` равен `failed`
- **AND** `Violations` содержит запись `forbidden_import` от `src/api` к `src/store`

#### Scenario: Разрешенные межкомпонентные импорты проходят проверку C3
- **GIVEN** репозиторий со `stack` из множества `jvm`, `ts`, `python` или `rust`, где все внутрирепозиторные импорты остаются в пределах `allowed_imports` каждого компонента
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `C3Status` равен `passed`
- **AND** `Violations` пуст
- **AND** `CheckedPackages` отражает количество просканированных языковых пакетов

### Requirement: Многоязыковое обнаружение сиротских и пересекающихся компонентов

`CheckArchitecture` SHALL применять правила `uncovered_package` и `overlapping_component` для репозиториев со стеками `jvm`, `ts`, `python` и `rust` в соответствии с `fitness.orphan_mode` (`error`, `warning` или `off`, по умолчанию `error`).

#### Scenario: Непокрытый пакет в не-Go репозитории отражается согласно orphan_mode
- **GIVEN** репозиторий со стеком `ts` и директорией исходников `src/orphan`, не покрытой ни одним C3-компонентом в `openspec/architecture.yaml`
- **WHEN** `CheckArchitecture` запускается с `orphan_mode` по умолчанию (`error`)
- **THEN** `C3Status` равен `failed`, а `Violations` содержит запись `uncovered_package` для `src/orphan`
- **WHEN** `CheckArchitecture` запускается с `fitness.orphan_mode: warning`
- **THEN** `C3Status` равен `passed`, а `Warnings` содержит запись `uncovered_package` для `src/orphan`

#### Scenario: Пересекающиеся C3-компоненты в не-Go репозитории обнаруживаются
- **GIVEN** репозиторий со стеком `python`, где директория `app/shared` попадает под два C3-компонента в `openspec/architecture.yaml`
- **WHEN** `CheckArchitecture` запускается с `orphan_mode` по умолчанию
- **THEN** `C3Status` равен `failed`
- **AND** `Violations` содержит запись `overlapping_component` для `app/shared`

### Requirement: Многоязыковый бюджет строк файлов и резервный режим для некодовых стеков

`CheckArchitecture` SHALL подсчитывать строки нетестовых исходных файлов для репозиториев `jvm`, `ts`, `python` и `rust` относительно `fitness.max_file_lines` (по умолчанию `1200`), выдавая предупреждения `file_line_budget` без перевода `C3Status` в ошибку, и SHALL по-прежнему возвращать `c3_status: skipped_non_go` для некодовых стеков (`infra`, `docs`).

#### Scenario: Слишком большой не-Go исходный файл вызывает предупреждение file_line_budget
- **GIVEN** репозиторий со стеком `ts` или `jvm`, содержащий исходный файл, превышающий `fitness.max_file_lines`, при отсутствии нарушений импортов C3
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `Legibility.OversizedFiles` включает этот файл с его количеством строк
- **AND** `Warnings` содержит предупреждение `file_line_budget` со ссылкой на путь к файлу
- **AND** `C3Status` равен `passed`

#### Scenario: Некодовые стеки продолжают возвращать skipped_non_go
- **GIVEN** репозиторий со `stack: docs` или `stack: infra` в `openspec/architecture.yaml`
- **WHEN** для репозитория запускается `CheckArchitecture`
- **THEN** `C3Status` равен `skipped_non_go`

### Requirement: Связка C3Component с C2Container и спецификациями OpenSpec

Структура `C3Component` в `openspec/architecture.yaml` MUST поддерживать опциональные поля `container_id` (строка) и `specs` (список slug спецификаций OpenSpec). При валидации манифеста система MUST проверять, что непустой `container_id` ссылается на объявленный `C2Container.ID` того же манифеста, а `specs` нормализуются (обрезка пробелов, дедупликация) и не содержат пробелов или `..`.

#### Scenario: Валидный манифест с container_id и specs проходит валидацию
- **GIVEN** манифест `openspec/architecture.yaml` с контейнером `id: ctx-cli` и компонентом `id: harness` с `container_id: ctx-cli` и `specs: [c3-write-scope]`
- **WHEN** вызывается `openspec.ParseArchitecture`
- **THEN** манифест успешно парсится и валидируется без ошибок, а `C3Component.ContainerID` и `C3Component.Specs` сохраняются

#### Scenario: Несуществующий container_id отклоняется при валидации
- **GIVEN** манифест `openspec/architecture.yaml` с компонентом `id: harness`, у которого `container_id: missing-container`
- **WHEN** вызывается `openspec.ValidateArchitecture`
- **THEN** возвращается ошибка валидации, указывающая на неизвестный `container_id`

#### Scenario: Обратная совместимость для манифестов без container_id и specs
- **GIVEN** существующий манифест `openspec/architecture.yaml`, в котором у `C3Component` не заданы `container_id` и `specs`
- **WHEN** вызывается `openspec.ParseArchitecture`
- **THEN** валидация завершается успешно

### Requirement: Поддержка стека rust в ArchitectureManifest

`validStacks` в `internal/openspec/architecture.go` MUST включать значение `rust`, а `detectRepoStack` MUST определять стек `rust` при наличии файла `Cargo.toml` в корне репозитория.

#### Scenario: Манифест со стеком rust проходит валидацию
- **GIVEN** манифест `openspec/architecture.yaml` с `stack: rust` (или контейнер C2 с `stack: rust`)
- **WHEN** вызывается `openspec.ParseArchitecture`
- **THEN** валидация завершается успешно

#### Scenario: Автодетекция стека rust по Cargo.toml
- **GIVEN** директория репозитория с файлом `Cargo.toml` и без `go.mod`
- **WHEN** вызывается `GenerateArchitectureManifest`
- **THEN** сгенерированный манифест получает `Stack: "rust"`

### Requirement: Поддержка шаблонов /... в C3 write-scope

`normalizeScopePath` и `checkC3WriteScope` в `internal/harness/c3_write_scope.go` MUST поддерживать Go-шаблоны пакетов с суффиксом `/...` (например, `internal/harness/...`, `./internal/harness/...`) и шаблон `...`, трактуя `dir/...` как префикс `dir`, разрешающий запись в саму директорию и все ее поддиректории, но не в соседние директории с общим текстовым префиксом.

#### Scenario: Шаблон с /... разрешает запись в поддиректории и блокирует соседние пакеты
- **GIVEN** `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness/..."]`
- **WHEN** агент вызывает `write_file` для `internal/harness/sub/file.go` и `write_file` для `internal/harness2/file.go`
- **THEN** запись в `internal/harness/sub/file.go` получает `DecisionAllow`, а запись в `internal/harness2/file.go` получает `DecisionDeny` со статусом `c3_write_scope_violation`

### Requirement: Автоматическое заполнение AllowedWritePaths из C3Component.Packages

`internal/harness` MUST предоставлять резолв `AllowedWritePaths` из `openspec/architecture.yaml` на основе `C3Component.Packages` для компонентов, сопоставленных по `PinnedSpecPath` (через `C3Component.Specs`) или явному списку ID компонентов. `PolicyEngine.Evaluate` в фазе `implement` MUST автоматически применять вычисленный C3 write-scope, если `AllowedWritePaths` не задан явно, и сохранять приоритет явно переданного `AllowedWritePaths`.

#### Scenario: Автоматический C3 write-scope по PinnedSpecPath в фазе implement
- **GIVEN** worktree с `openspec/architecture.yaml`, где компонент `harness` имеет `specs: ["c3-write-scope"]` и `packages: ["internal/harness/..."]`
- **WHEN** `PolicyEngine.Evaluate` вызывается в фазе `implement` с `PinnedSpecPath: "openspec/specs/c3-write-scope/spec.md"` и пустым `AllowedWritePaths`
- **THEN** запись в `internal/harness/policy.go` получает `DecisionAllow`, а запись в `internal/store/db.go` получает `DecisionDeny` со статусом `c3_write_scope_violation`

#### Scenario: Явный AllowedWritePaths имеет приоритет над автоматическим резолвом
- **GIVEN** worktree с `openspec/architecture.yaml`, где компонент `harness` покрывает `internal/harness/...`, и `ToolCheckInput` с явным `AllowedWritePaths: ["internal/contextpack/..."]`
- **WHEN** агент вызывает `write_file` для `internal/contextpack/pack.go` и `internal/harness/policy.go`
- **THEN** запись в `internal/contextpack/pack.go` разрешена, а в `internal/harness/policy.go` заблокирована со статусом `c3_write_scope_violation`

#### Scenario: Обратная совместимость при отсутствии openspec/architecture.yaml
- **GIVEN** worktree без файла `openspec/architecture.yaml` и `ToolCheckInput` с пустым `AllowedWritePaths` и `FreezeContracts: false`
- **WHEN** агент вызывает `write_file` для `internal/store/db.go` в фазе `implement`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionAllow`

### Requirement: Включение контекста C1 и описаний C2/C3 в ContextPack ArchitectureOverview

Функция `buildC4L1ArchitectureOverview` в `internal/contextpack/pack.go` MUST включать в `Response.ArchitectureOverview` детерминированную секцию `C1 Context` (`system`, `external_actors`, `external_systems`) при наличии хотя бы одного заполненного поля `c1` в `ArchitectureJSON`, а также включать `description` для C2-контейнеров и C3-компонентов при его наличии.

#### Scenario: Вывод C1 Context и описаний C2/C3 в ArchitectureOverview
- **GIVEN** репозиторий в store с `ArchitectureJSON`, содержащим `c1` (`system`, `external_actors`, `external_systems`), C2-контейнер с `description` и C3-компонент с `description`
- **WHEN** вызывается `contextpack.Assemble` для этого репозитория
- **THEN** `Response.ArchitectureOverview` содержит строку `C1 Context:` с отсортированными `actors` и `external_systems`, а также описания C2-контейнера и C3-компонента

#### Scenario: Пустой C1 не добавляет лишнюю секцию
- **GIVEN** репозиторий в store с `ArchitectureJSON`, в котором блок `c1` пуст
- **WHEN** вызывается `contextpack.Assemble`
- **THEN** `Response.ArchitectureOverview` не содержит строку `C1 Context:`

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

### Requirement: Реестры зарезервированных сегментов без коллизий и валидация slug
Листовой пакет `internal/contracts` MUST определять неизменяемые реестры зарезервированных сегментов и строгие валидаторы для иерархических URL-сегментов проектов и репозиториев, чтобы имена проектов и репозиториев никогда не могли перекрывать системные маршруты платформы:
- **Зарезервированные сегменты проектов уровня 1 (ровно 33 имени в нижнем регистре):** `api`, `mcp`, `assets`, `inbox`, `tasks`, `specs`, `adrs`, `architecture`, `proposals`, `pages`, `reviews`, `review`, `agents`, `leases`, `handoffs`, `events`, `timeline`, `team`, `ui`, `docs`, `schemas`, `downloads`, `health`, `projects`, `login`, `logout`, `static`, `search`, `settings`, `install.sh`, `install.ps1`, `openapi.json`, `openapi.yaml`.
- **Зарезервированные сегменты репозиториев уровня 2 (ровно 16 имен в нижнем регистре):** `tasks`, `specs`, `adrs`, `architecture`, `proposals`, `pages`, `reviews`, `review`, `agents`, `leases`, `handoffs`, `events`, `timeline`, `search`, `settings`, `overview`.
- `ValidateProjectSegment` и `ValidateRepoSlug` MUST требовать ASCII-slug в нижнем регистре, соответствующий `^[a-z0-9][a-z0-9._-]{0,63}$`, MUST отклонять пустые строки, заглавные символы, `/`, `\`, `..`, `%` и пробельные символы, а также MUST отклонять совпадения с соответствующим реестром зарезервированных сегментов с типизированными ошибками (`ErrReservedProjectSegment`, `ErrReservedRepoSegment`, оборачивающими `ErrInvalidURLSegment`).
- `DeriveRepoSlug` SHALL выводить slug репозитория по умолчанию как последний сегмент пути `repo_id` после `/` в нижнем регистре без молчаливого переписывания коллизий.

#### Scenario: Валидные project_id и repo_slug проходят проверку, а slug по умолчанию выводится корректно
- **GIVEN** идентификатор проекта `payments-core` и идентификатор репозитория `Acme/Billing.API`
- **WHEN** система выполняет `ValidateProjectSegment("payments-core")`, `DeriveRepoSlug("Acme/Billing.API")` и `ValidateRepoSlug` для выведенного значения
- **THEN** `ValidateProjectSegment` завершается успешно, `DeriveRepoSlug` возвращает `"billing.api"`, а `ValidateRepoSlug("billing.api")` завершается успешно.

#### Scenario: Зарезервированные сегменты проекта уровня 1 и репозитория уровня 2 отклоняются
- **GIVEN** кандидаты сегментов проекта `api`, `inbox`, `install.sh`, `openapi.json` и кандидаты slug репозитория `tasks`, `specs`, `architecture`, `overview`
- **WHEN** система выполняет `ValidateProjectSegment` для каждого кандидата сегмента проекта и `ValidateRepoSlug` для каждого кандидата slug репозитория
- **THEN** каждый кандидат уровня 1 отклоняется с `ErrReservedProjectSegment` (совпадающим с `ErrInvalidURLSegment`), каждый кандидат уровня 2 отклоняется с `ErrReservedRepoSegment` (совпадающим с `ErrInvalidURLSegment`), тогда как `ValidateRepoSlug("api")` проходит успешно, поскольку `api` зарезервирован только на уровне 1.

#### Scenario: Некорректные сегменты с обходом каталогов, слешами, URL-кодированием, пробелами или заглавными буквами отклоняются
- **GIVEN** кандидаты сегментов `foo..bar`, `org/repo`, `bad%2fname`, `has space`, `UpperCase`, `.leading-dot` и строка длиной 65 символов
- **WHEN** система выполняет `ValidateProjectSegment` и `ValidateRepoSlug` для каждого кандидата
- **THEN** каждый кандидат отклоняется с ошибкой `ErrInvalidURLSegment`.

### Requirement: Персистентность project_id и repo_slug репозитория, уникальность и запросы поиска
Схема PostgreSQL 17 (`repositories`), запросы `sqlc` (`internal/store/queries/multirepo.sql`), `PGStore` и `MemoryStore` MUST сохранять и возвращать оба поля `project_id` и `repo_slug` в `RepositoryRecord`:
- Таблица `repositories` MUST включать столбец `repo_slug TEXT NOT NULL CHECK (repo_slug <> '')` и обеспечивать `UNIQUE (project_id, repo_slug)` через индекс `uq_repositories_project_slug`.
- `UpsertRepository`, `GetRepository`, `ResolveRepositoryByRemote` и `ListRepositories` MUST читать и записывать оба поля `project_id` и `repo_slug` с помощью сгенерированных `sqlc` запросов `dbgen` в `multirepo_postgres.go`.
- `RepositoryRegistryStore` MUST предоставлять `GetRepositoryByProjectSlug(ctx, projectID, repoSlug)` и `ListRepositoriesByProject(ctx, projectID)` с идентичным поведением в `PGStore` и `MemoryStore`.
- Когда `repo_slug` не задан при вызове `UpsertRepository`, хранилище MUST выводить его через `DeriveRepoSlug(repo_id)` и валидировать оба значения `project_id` и `repo_slug`.
- Если выведенный или явно переданный `repo_slug` совпадает с зарезервированным сегментом уровня 2 или уже занят другим `repo_id` в том же `project_id`, `UpsertRepository` MUST NOT создавать молчаливую коллизию или добавлять суффикс автоматически; операция MUST детерминированно отклонять запись (`ErrReservedRepoSegment` / `ErrInvalidURLSegment` или `ErrConflict`).

#### Scenario: UpsertRepository сохраняет project_id и выведенный repo_slug и поддерживает проектный поиск
- **GIVEN** пустой реестр репозиториев в `PGStore` и `MemoryStore`
- **WHEN** вызывающая сторона выполняет `UpsertRepository` с `repo_id = "org-a/ledger"`, `project_id = "payments"` и пустым `repo_slug`
- **THEN** сохраненная запись возвращает `project_id == "payments"` и `repo_slug == "ledger"` во всех методах `UpsertRepository`, `GetRepository`, `ResolveRepositoryByRemote`, `ListRepositories`, `GetRepositoryByProjectSlug("payments", "ledger")` и `ListRepositoriesByProject("payments")`.

#### Scenario: Дубликат repo_slug в одном проекте детерминированно отклоняется, а явное переопределение проходит успешно
- **GIVEN** репозиторий `org-a/api` уже зарегистрирован в `project_id = "payments"` с `repo_slug = "api"`
- **WHEN** вызывающая сторона пытается зарегистрировать `org-b/api` в `project_id = "payments"` без явного `repo_slug` (или с `repo_slug = "api"`)
- **THEN** `UpsertRepository` отклоняет запись с ошибкой `ErrConflict` и оставляет `org-a/api` без изменений
- **WHEN** вызывающая сторона регистрирует `org-b/api` в `project_id = "payments"` с явным `repo_slug = "partner-api"`
- **THEN** регистрация проходит успешно, а `GetRepositoryByProjectSlug("payments", "partner-api")` возвращает `org-b/api`.

#### Scenario: Выведенный repo_slug, совпадающий с зарезервированным сегментом уровня 2, отклоняется без явного переопределения
- **GIVEN** репозиторий с `repo_id = "org-a/tasks"` и `project_id = "payments"`
- **WHEN** вызывающая сторона вызывает `UpsertRepository` с пустым `repo_slug`
- **THEN** `UpsertRepository` отклоняет запись с ошибкой `ErrReservedRepoSegment`
- **WHEN** вызывающая сторона повторяет вызов с явным `repo_slug = "tasks-svc"`
- **THEN** регистрация проходит успешно с `repo_slug == "tasks-svc"`.

#### Scenario: Одинаковый repo_slug допускается в разных проектах
- **GIVEN** `org-a/api` зарегистрирован в `project_id = "proj-a"` с `repo_slug = "api"`
- **WHEN** `org-b/api` регистрируется в `project_id = "proj-b"` с `repo_slug = "api"`
- **THEN** оба репозитория сохраняются без конфликта, а `GetRepositoryByProjectSlug` разрешает каждый из них в рамках его собственного проекта.

### Requirement: Неизменяемые снимки spec_revisions и проектно-репозиторный скоупинг specs
Схема PostgreSQL 17, запросы `sqlc` (`internal/store/queries/specs.sql`), `PGStore` и `MemoryStore` MUST вести неизменяемые исторические снимки в `spec_revisions` и сохранять `project_id` и `repo_id` в `specs`:
- Таблица `spec_revisions` MUST хранить `(id, spec_id REFERENCES specs(id) ON DELETE CASCADE, revision BIGINT NOT NULL CHECK (revision >= 1), status TEXT NOT NULL, content_sha256 TEXT NOT NULL, material_version_id TEXT, body_markdown TEXT NOT NULL, approved_at TIMESTAMPTZ, approved_by TEXT, created_at TIMESTAMPTZ)` с ограничением `UNIQUE (spec_id, revision)`.
- Миграция Goose MUST идемпотентно заполнять начальный снимок `spec_revisions` для каждой ранее существовавшей строки в `specs`.
- `UpsertSpecForRepo` (при вставке и при обновлении содержимого/метаданных) и `ApproveSpecForRepo` MUST атомарно записывать новую неизменяемую строку `spec_revisions`, соответствующую обновленному `specs.revision`, внутри той же транзакции БД (и под блокировкой в `MemoryStore`).
- `SpecRecord` и `queries/specs.sql` MUST читать и записывать `project_id` и `repo_id` (выводимый из `repositories.project_id`, если репозиторий зарегистрирован, иначе из ведущего namespace `repo_id`, иначе `"default"`).
- `SpecProposalStore` MUST предоставлять `GetSpecRevision(ctx, specID, revision)` и `ListSpecRevisions(ctx, specID)`, возвращающие точные замороженные снимки ревизий с полным паритетом между `PGStore` и `MemoryStore`.

#### Scenario: Создание, обновление и утверждение спецификации записывают неизменяемые снимки spec_revisions
- **GIVEN** зарегистрированный репозиторий `acme/payments` в `project_id = "core"` и активный администратор `admin-1`
- **WHEN** спецификация `checkout` создается с телом `"v1"` (ревизия 1), обновляется до `"v2"` (ревизия 2), утверждается актором `admin-1` (ревизия 3), а затем обновляется до `"v3"` (ревизия 4)
- **THEN** `ListSpecRevisions` возвращает ревизии `4, 3, 2, 1` в порядке убывания, `GetSpecRevision(specID, 1)` возвращает `"v1"` со статусом `draft`, `GetSpecRevision(specID, 3)` возвращает `"v2"` со статусом `approved`, `approved_by == "admin-1"` и непустым `approved_at`, а ревизия 3 остается неизменной после записи ревизии 4.

#### Scenario: Спецификации сохраняют и возвращают project_id и repo_id из реестра репозиториев
- **GIVEN** репозиторий `org-a/ledger` зарегистрирован с явным `project_id = "finance"`
- **WHEN** `UpsertSpecForRepo` сохраняет спецификацию `ledger-api` для `repo_name = "org-a/ledger"`
- **THEN** `GetSpecByRepoSlug`, `ListSpecsByRepo` и `ListAllSpecs` возвращают `SpecRecord` с `RepoID == "org-a/ledger"` и `ProjectID == "finance"`.

#### Scenario: Миграция заполняет spec_revisions для ранее существовавших спецификаций без потери данных
- **GIVEN** база данных PostgreSQL 17, содержащая ранее существовавшую утвержденную строку `specs` с `revision = 2`, связанную с версией материала с телом `"approved body"`, до запуска миграции Wave 1
- **WHEN** применяется миграция Goose `20261211120000_sdd_101_unified_urls_wave1`
- **THEN** таблица `spec_revisions` содержит заполненную строку для `(spec_id, revision = 2)` со `status == "approved"`, совпадающими `content_sha256`, `material_version_id` и `body_markdown == "approved body"`.

### Requirement: Наследование project_key у задач и регистронезависимая уникальность ticket_key
`contracts.Task`, `CreateTask`, `SetTaskRepositories`, `LookupProjectTask`, `ResolveProjectTask` и `GetTaskByProjectTicket` MUST обеспечивать согласованный проектный скоупинг и регистронезависимую уникальность тикетов в `PGStore` и `MemoryStore`:
- `CreateTask` MUST заполнять `tasks.project_key` из явного `CreateTaskInput.ProjectKey` (в нижнем регистре) или, если оно пусто, из `CreateTaskInput.PrimaryRepoID -> repositories.project_id`, а также MUST валидировать любое непустое `project_key` через `ValidateProjectSegment`.
- `SetTaskRepositories` MUST заполнять `tasks.project_key` из `project_id` репозитория с ролью `primary`, если `project_key` задачи пуст.
- Уникальный индекс `uq_tasks_project_ticket_key` MUST обеспечивать `UNIQUE (LOWER(project_key), LOWER(ticket_key)) WHERE ticket_key <> ''`, а `MemoryStore` MUST обеспечивать идентичную регистронезависимую уникальность.
- `TaskMailStore` MUST предоставлять `GetTaskByProjectTicket(ctx, projectKey, ticketKey)`, выполняющий регистронезависимый поиск по обоим полям `project_key` и `ticket_key`.

#### Scenario: CreateTask наследует project_key из явного параметра или основного репозитория
- **GIVEN** репозиторий `acme/ledger` зарегистрирован с `project_id = "finance"`
- **WHEN** создается задача с `PrimaryRepoID = "acme/ledger"` и пустым `ProjectKey`, а также другая задача с явным `ProjectKey = "Payments"`
- **THEN** первая задача сохраняется с `ProjectKey == "finance"`, вторая задача сохраняется с `ProjectKey == "payments"`, а `GetTask` и `ListTasks` возвращают заполненное поле `ProjectKey`.

#### Scenario: Регистронезависимая коллизия ticket_key в пределах одного project_key отклоняется
- **GIVEN** уже существует задача с `project_key = "finance"` и `ticket_key = "SDD-101"`
- **WHEN** вызывающая сторона вызывает `CreateTask` с `project_key = "finance"` и `ticket_key = "sdd-101"`
- **THEN** и `PGStore`, и `MemoryStore` отклоняют создание с ошибкой `ErrConflict`, и дубликат строки задачи не создается.

#### Scenario: Одинаковый ticket_key допускается в разных проектах и находится без учета регистра
- **GIVEN** задача T1 существует в `project_key = "proj-a"` с `ticket_key = "SDD-101"`
- **WHEN** создается задача T2 в `project_key = "proj-b"` с `ticket_key = "SDD-101"`, и вызываются `GetTaskByProjectTicket("PROJ-A", "sdd-101")` и `GetTaskByProjectTicket("proj-b", "SDD-101")`
- **THEN** создание задачи T2 проходит успешно, а `GetTaskByProjectTicket` возвращает T1 для `proj-a` и T2 для `proj-b`.

### Requirement: Предмиграционный аудит URL-коллизий по repositories, tasks, specs и adrs
Система MUST предоставлять детерминированный аудит коллизий перед переключением маршрутов без утечки PII (`contracts.AuditURLCollisions` и `Repository.AuditURLCollisions(ctx)`), проверяющий `repositories`, `tasks`, `specs` и `adrs`:
- Аудит MUST обнаруживать и сообщать: зарезервированные на уровне 1 или некорректные `project_id`/`project_key`, зарезервированные на уровне 2 или некорректные `repo_slug`, дубликаты `(project_id, repo_slug)` среди разных `repo_id`, регистронезависимые дубликаты `(LOWER(project_key), LOWER(ticket_key))`, некорректные значения `slug` спецификаций, отсутствующий `project_key` у привязанных к репозиторию задач и сиротские ссылки на репозитории в repo-scoped `specs` или service-scoped `adrs`.
- Находки MUST быть детерминированно отсортированы и MUST NOT включать сырые PII, учетные данные или текст тела документов.

#### Scenario: Предмиграционный аудит коллизий выявляет все блокирующие коллизии по repositories, tasks, specs и adrs
- **GIVEN** набор данных, содержащий репозиторий с `project_id = "inbox"`, два репозитория `org-a/api` и `org-b/api` с общим `(project_id = "pay", repo_slug = "api")`, репозиторий `org-c/tasks` с коллизией на зарезервированном сегменте уровня 2, две задачи в `pay` с `ticket_key = "SDD-1"` и `"sdd-1"`, спецификацию со `slug = "bad..slug"` и сервисный ADR со ссылкой на незарегистрированный репозиторий
- **WHEN** для набора данных запускается `AuditURLCollisions`
- **THEN** `report.HasBlocking` равно `true`, `report.Findings` содержит детерминированные структурированные находки для каждого кода коллизии (`reserved_project_segment`, `duplicate_project_repo_slug`, `reserved_repo_slug`, `duplicate_project_ticket_key_ci`, `invalid_spec_slug`, `orphan_repo_reference`), и ни одна находка не содержит текста тела документов или учетных данных.

#### Scenario: Чистый набор данных проходит предмиграционный аудит коллизий без блокирующих находок
- **GIVEN** набор данных, в котором все репозитории, задачи, спецификации и ADR имеют валидные незарезервированные сегменты проекта и репозитория, уникальные `(project_id, repo_slug)`, уникальные без учета регистра `(project_key, ticket_key)`, валидные slug спецификаций и корректные ссылки на репозитории
- **WHEN** для набора данных запускается `AuditURLCollisions`
- **THEN** `report.HasBlocking` равно `false`, а `report.Findings` пуст.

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

### Requirement: Валидация UUID ADR и запрет межпроектных связей в PGStore

`PGStore` (`internal/store/adrs_postgres.go`) MUST совпадать по поведению с `MemoryStore` (`internal/store/adrs_memory.go`) в части валидации UUID ADR, проверки существования записей и изоляции межпроектных связей:
- При вызове `PGStore.CreateADRLink` метод MUST проверять, что оба идентификатора `fromID` и `toID` являются валидными UUID (возвращая `store.ErrNotFound`, если любой из них некорректен), проверять существование обеих записей ADR в таблице `adrs` (возвращая `store.ErrNotFound`, если хотя бы одна отсутствует или возникает нарушение внешнего ключа `23503`), и проверять `from.ProjectID == to.ProjectID`, отклоняя межпроектные связи ошибкой `"cannot link ADRs across different projects"` без вставки в `adr_links`.
- При вызове `PGStore.GetADR`, `PGStore.ApproveADR` или `PGStore.SupersedeADR` с некорректным UUID метод MUST возвращать `store.ErrNotFound` вместо утечки сырой ошибки `pgconn.PgError` (`22P02`), при этом `SupersedeADR` MUST по-прежнему отклонять замену записи самой на себя (`oldID == newID`) с ошибкой до поиска по UUID.

#### Scenario: PGStore.CreateADRLink отклоняет межпроектные связи аналогично MemoryStore
- **GIVEN** ADR `adrA` в `project-a` и ADR `adrB` в `project-b`, сохраненные в `PGStore` (PostgreSQL 17) и `MemoryStore`
- **WHEN** для обоих хранилищ вызывается `CreateADRLink(ctx, adrA.ID, adrB.ID, contracts.ADRLinkRelatesTo)`
- **THEN** оба хранилища отклоняют связь с ошибкой, содержащей `"cannot link ADRs across different projects"`, и не вставляют строку в `adr_links`

#### Scenario: PGStore.CreateADRLink возвращает ErrNotFound для отсутствующего ADR или некорректного UUID
- **GIVEN** существующий ADR `adrA` в `project-a`, сохраненный в `PGStore`
- **WHEN** `CreateADRLink` вызывается с несуществующим целевым UUID или с некорректным UUID, например `"not-a-uuid"`
- **THEN** `CreateADRLink` возвращает ошибку, удовлетворяющую `errors.Is(err, store.ErrNotFound)`, и не допускает утечки сырой `pgconn.PgError`

#### Scenario: PGStore.GetADR, ApproveADR и SupersedeADR возвращают ErrNotFound для некорректных UUID
- **GIVEN** инициализированный `PGStore` (PostgreSQL 17)
- **WHEN** вызываются `GetADR(ctx, "bad-uuid")`, `ApproveADR(ctx, "bad-uuid")`, `SupersedeADR(ctx, "bad-uuid", validUUID, ts)` и `SupersedeADR(ctx, validUUID, "bad-uuid", ts)`
- **THEN** каждый вызов возвращает `errors.Is(err, store.ErrNotFound)` без утечки сырой ошибки PostgreSQL `22P02`

### Requirement: Экранирование спецсимволов ILIKE и паритет поиска по TicketKey в PGStore.ListADRs

Когда `filter.Query` не пуст, `PGStore.ListADRs` (`internal/store/adrs_postgres.go`) MUST экранировать метасимволы SQL LIKE (`\`, `%`, `_`) через `escapeLikePattern` с `ESCAPE '\'` в каждом предикате `ILIKE` и MUST искать по `COALESCE(ticket_key, '')` наряду с `title`, `body_md` и `source_path`, чтобы поведение поиска совпадало с `MemoryStore.ListADRs`.

#### Scenario: PGStore.ListADRs обрабатывает % и _ в запросе как буквальные символы
- **GIVEN** два ADR в `project-a`: один с заголовком `"100% coverage for a_b"` и другой с заголовком `"1000 coverage for axb"`
- **WHEN** `PGStore.ListADRs` вызывается с `Query: "100%"` и отдельно с `Query: "a_b"`
- **THEN** каждый запрос возвращает только ADR, содержащий буквальную подстроку `"100%"` или `"a_b"`, и исключает `"1000 coverage for axb"`

#### Scenario: PGStore.ListADRs находит ADR по ticket_key с паритетом относительно MemoryStore
- **GIVEN** ADR в `project-a` с `TicketKey: "SDD-777"`, заголовок, тело и путь к файлу которого не содержат `"SDD-777"`, сохраненный в `PGStore` и `MemoryStore`
- **WHEN** `ListADRs` вызывается с `ProjectID: "project-a"` и `Query: "sdd-777"` для обоих хранилищ
- **THEN** и `PGStore`, и `MemoryStore` возвращают ADR, совпавший по `ticket_key`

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

### Requirement: Усиленный парсер ADR -- frontmatter, отслеживание блоков кода, number_drift, фильтрация ссылок и мемоизированные glob-шаблоны
`internal/adrparser/parser.go` MUST обеспечивать следующие детерминированные гарантии при разборе brownfield ADR:
- Разбор YAML frontmatter MUST сканировать документ построчно с требованием точной закрывающей строки `---`, MUST трактовать пустой frontmatter (`---\n---`) как валидный пустой блок метаданных без поглощения текста Markdown и MUST NOT закрывать frontmatter на строках, не являющихся точным разделителем (например, `---foo` или `----`).
- Функции `parseKeyValueMetadata` и `extractLinks` MUST отслеживать блоки кода CommonMark (в обратных кавычках и тильдах, включая вложенные более длинные блоки) и игнорировать строки внутри блоков кода.
- Функция `parseKeyValueMetadata` MUST сохранять первое встреченное значение метаданных Tier 2 для `Status`, `Scope` и `TicketKey`, чтобы последующие таблицы или списки в теле документа не перезаписывали метаданные заголовка.
- Регулярное выражение `reH1Num` MUST сопоставлять только ведущий номер ADR (`^(?:adr[-_\s#]*)?0*([0-9]+)\b`) или явный токен `ADR` (`\badr[-_\s#]+0*([0-9]+)\b`), чтобы случайные числа в заголовках H1 (например, `# Use PostgreSQL 17`) не вызывали ложных предупреждений `number_drift`.
- Функция `classifyEvidenceURL` MUST требовать явную внешнюю схему URL (`http://`, `https://` или `mailto:`), чтобы относительные ссылки на документацию (например, `./docs/email-notifications.md` или `./teams/core.md`) никогда не классифицировались как внешние `evidence_refs`.
- Функция `matchSegments` MUST мемоизировать рекурсию с помощью DP-кэша `[2]int` по ключу `(patIdx, nameIdx)`, чтобы шаблоны обнаружения с множеством `**` выполнялись за полиномиальное время.

#### Scenario: Построчный YAML frontmatter обрабатывает пустые блоки и игнорирует строки-неразделители
- **GIVEN** ADR, начинающийся с пустого frontmatter `---\n---\n# ADR-0001: Empty FM\n`, и второй ADR, содержащий строку значения YAML `---foo` до истинной закрывающей строки `---`
- **WHEN** `ParseBytes` разбирает оба документа
- **THEN** документ с пустым frontmatter разбирается без предупреждения `malformed_frontmatter` и сохраняет `# ADR-0001: Empty FM` в качестве заголовка H1
- **AND** второй документ не завершает frontmatter преждевременно на `---foo` и разбирает все поля frontmatter вплоть до точной закрывающей строки `---`

#### Scenario: Блоки кода пропускаются при извлечении метаданных Tier 2 и ссылок
- **GIVEN** ADR без frontmatter, содержащий блок кода с `- Status: rejected`, `[Fake Jira](https://jira.example.local/browse/FAKE-1)` и `[Fake Diagram](./fake.mmd)` наряду с реальными метаданными заголовка `| Status | Accepted |`
- **WHEN** `ParseBytes` разбирает документ
- **THEN** `Status` равен `accepted`, `EvidenceRefs` не содержит `FAKE-1`, а `DiagramRefs` не содержит `./fake.mmd`

#### Scenario: Таблицы и списки в теле документа не перезаписывают первые метаданные Tier 2
- **GIVEN** ADR без frontmatter, таблица метаданных заголовка которого задает `Status: Accepted`, `Scope: platform` и `Ticket: CORE-10`, а далее в теле следует сравнительная таблица со значениями `| Status | Rejected |`, `| Scope | service |` и `| Ticket | OTHER-99 |`
- **WHEN** `ParseBytes` разбирает документ
- **THEN** `Status` остается `accepted`, `Scope` остается `platform`, а `TicketKey` остается `"CORE-10"`

#### Scenario: Случайные числа в заголовках H1 не вызывают ложных предупреждений number_drift
- **GIVEN** файл `docs/adr/0001-use-pg17.md` с заголовком H1 `# Use PostgreSQL 17` и второй файл `docs/adr/0005-cache.md` с заголовком H1 `# ADR-0007: Redis Cache`
- **WHEN** `ParseBytes` разбирает оба файла
- **THEN** `0001-use-pg17.md` не порождает предупреждений `number_drift` и устанавливает `ADRNumber` в `1`
- **AND** `0005-cache.md` продолжает выдавать предупреждение `number_drift` (`5` против `7`)

#### Scenario: Относительные ссылки на документацию исключаются из внешних evidence_refs
- **GIVEN** тело ADR с относительными ссылками `[Email Guide](./docs/email-notifications.md)`, `[Core Team](./teams/core.md)` и `[Confluence Setup](../confluence/guide.md)` наряду с внешними ссылками `[Mail](mailto:adr-notice)` и `[Ticket](https://jira.example.local/browse/ARCH-7)`
- **WHEN** `ParseBytes` разбирает документ
- **THEN** `EvidenceRefs` содержит только ссылки `mailto:` (`email`) и `https://` (`jira`) и исключает все относительные ссылки на документацию

#### Scenario: Шаблоны обнаружения ADR с множеством двойных звездочек выполняются за полиномиальное время через DP-мемоизацию
- **GIVEN** шаблон обнаружения `"**/**/**/**/**/**/**/**/adr/**/*.md"` и глубокий несовпадающий путь из 30 сегментов
- **WHEN** `matchGlob` сопоставляет шаблон с путем
- **THEN** возвращается `false` за полиномиальное время без экспоненциального перебора
