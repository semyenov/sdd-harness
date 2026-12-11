# Capability: openviking-and-context-pack

Интеграция с внешним движком иерархического контекста OpenViking (`viking://`), устойчивый Go SDK-адаптер, синхронизация ACL, наблюдаемость и консистентность, гибридный поиск, сборка Context Pack, Streamable HTTP MCP-сервер (`/mcp`) и жизненный цикл командных скиллов.

## Requirements

### Requirement: Граница OpenViking AGPL-3.0 и серверная изоляция записи
OpenViking MUST разворачиваться как немодифицированный внешний контейнер (граница лицензии AGPL-3.0), доступный для `ctx-serve` исключительно по HTTP/SDK и MCP. Агенты и клиентские утилиты MUST NOT выполнять прямую запись в `viking://resources/`: любая публикация в общий командный контекст MUST проходить через governance-слой `control-plane` (маскирование PII, fail-closed сканирование секретов, утверждение по SHA-256 или синхронизация доверенных источников). Адаптер `internal/openviking` MUST валидировать каждый URI ресурса строго внутри `viking://resources/` (отклоняя сторонние корни, сегменты `.`/`..`, percent-encoded обходы и управляющие символы). Пользовательские запросы через `WithActorIdentity` MUST принудительно понижать заголовок `X-OpenViking-Role` до `user`, а системное повышение до `admin` (`WithSystemPublisher`) MUST применяться только сервером для верифицированных операций человека-`admin` и фоновых воркеров публикации.

#### Scenario: Отклонение URI вне viking://resources/ и попыток path traversal
- **GIVEN** клиент `internal/openviking` с настроенным адресом сервера OpenViking
- **WHEN** вызывается операция чтения, записи, удаления или проверки консистентности с URI `viking://agent/memory/x` или `viking://resources/specs/%2e%2e/secret.md`
- **THEN** клиент возвращает `ErrInvalidURI` (или `ErrForbiddenURI`) до выполнения HTTP-запроса
- **AND** на сервер OpenViking не отправляется ни одного сетевого запроса

#### Scenario: Понижение роли пользовательского контекста до user
- **GIVEN** входящий HTTP-запрос аутентифицированного пользователя или агента к `ctx-serve`
- **WHEN** middleware прикрепляет идентичность через `openviking.WithActorIdentity` и клиент выполняет чтение или поиск через `identityRoundTripper`
- **THEN** запрос к OpenViking содержит `X-OpenViking-User: <actor_id>` и `X-OpenViking-Role: user` независимо от переданной роли
- **AND** заголовок `X-OpenViking-Role: admin` выставляется только при явном использовании `WithSystemPublisher`

### Requirement: Транспорт Go SDK, circuit breaker gobreaker и устойчивость к 409 path_busy
Пакет `internal/openviking` SHALL использовать официальный Go SDK (`github.com/volcengine/OpenViking/sdk/go`) с разделением таймаутов (`HealthTimeout`, `ReadTimeout`, `WriteTimeout`, `WaitTimeout`), пробросом санитизированного `X-Request-ID` и защитой через `gobreaker.TwoStepCircuitBreaker` (single-probe half-open, порог 3 последовательных сбоя и cooldown 15 с по умолчанию). Только сбои самого OpenViking (`5xx`, `429`, сетевые ошибки и таймауты) MUST засчитываться как отказы circuit breaker, тогда как клиентские `4xx` и `context.Canceled` MUST NOT размыкать контур. Все мутирующие операции (`PutResource`, `BatchPutResources`, `Rm`, `Link`, `Unlink`, `Reindex`, `EnsureDirectoryIndex`, `PutSkill`, `UpdateSkill`, `DeleteSkill`) MUST повторять ответы HTTP `409` (`path_busy`/`CONFLICT`) с экспоненциальной задержкой и джиттером (`backoff/v5`). Все возвращаемые ошибки MUST санитизироваться до типизированных ошибок (`ErrInvalidURI`, `ErrPathBusy`, `ErrNotFound`, `ErrUnavailable`) без утечки токенов и сырых текстов.

#### Scenario: Размыкание circuit breaker при последовательных 5xx сбоях
- **GIVEN** адаптер `openviking.Client` с порогом circuit breaker `3`
- **WHEN** OpenViking возвращает HTTP `503` на три последовательных вызова `Find` или `Abstract`
- **THEN** четвертый вызов немедленно завершается ошибкой `ErrUnavailable` (`circuit open`) без сетевого обращения до истечения cooldown
- **AND** одиночная ошибка HTTP `404` или отмена контекста `context.Canceled` не увеличивает счетчик отказов breaker

#### Scenario: Повтор мутирующей записи при 409 path_busy
- **GIVEN** OpenViking возвращает HTTP `409` с кодом `path_busy` на первые две попытки записи
- **WHEN** вызывается `PutResource` для валидного URI под `viking://resources/`
- **THEN** клиент выполняет повторные попытки с экспоненциальной паузой и успешно завершает публикацию на третьей попытке

### Requirement: Иерархический контекст L0/L1/L2, связи Relations, пакетная публикация и обзоры каталогов
Адаптер `internal/openviking` SHALL поддерживать чтение уровней L0/L1/L2 (`TieredReader`: `Abstract`, `Overview`, `Read`), управление графом связей (`RelationManager`: `Relations`, `Link`, `Unlink`) и навигацию с пагинацией (`Browser`, `PagedBrowser`: `Stat`, `Ls`, `Tree`, `LsPage`, `TreePage`, `Grep`, `Glob`, `GrepMulti`, `GlobMulti`). Для синхронизации источников `BatchPublisher.BatchPutResources` SHALL выполнять fail-closed предвалидацию всех URI до отправки первого запроса, разбивать операции на чанки (до 50 элементов и 1 MiB) и вызывать `BatchWrite` с `DeferProcessing: true`, после чего `SyncWaiter.WaitProcessed` ожидает дренажа фоновых очередей. `PublishDirectoryOverviews` SHALL поддерживать детерминированные L0/L1 индексы каталогов (`.abstract.md`/`.overview.md`), используя `DirectoryIndexer.EnsureDirectoryIndex` при его наличии, чтобы не перезаписывать существующие VLM-сводки.

#### Scenario: Fail-closed предвалидация и чанкование BatchPutResources
- **GIVEN** пакет из нескольких ресурсов для `BatchPutResources`, один из которых содержит некорректный URI вне `viking://resources/`
- **WHEN** вызывается `BatchPutResources`
- **THEN** операция завершается ошибкой `ErrInvalidURI` до отправки первого чанка `BatchWrite`
- **AND** при валидном наборе свыше 50 документов или 1 MiB публикация автоматически разбивается на последовательные чанки

#### Scenario: Сохранение VLM-саммари каталогов через EnsureDirectoryIndex
- **GIVEN** публикатор OpenViking, реализующий `DirectoryIndexer`
- **WHEN** вызывается `PublishDirectoryOverviews` после синхронизации ресурсов в `viking://resources/specs/`
- **THEN** для каждого затронутого каталога вызывается `EnsureDirectoryIndex` с детерминированным fallback-abstract
- **AND** прямая перезапись `.abstract.md` и `.overview.md` не выполняется

### Requirement: Синхронизация ACL, отзыв публикаций, реконсиляция проекций и бэкапы .ovpack
`ctx-serve` SHALL предоставлять управление ACL и снапшотами OpenViking через `ACLAdmin` (`SyncActor`, `GetACL`, `GrantACL`, `RevokeACL`) и `PackManager` (`BackupOVPack`, `RestoreOVPack`) по маршрутам `/api/v1/openviking/acl*` и `/api/v1/openviking/backup|restore`, а также через операторские команды `ctx ov-admin` (строго вне `ctx agent`). Мутирующие операции ACL и бэкапов MUST требовать активного человека-`admin` (отклоняя `agent`-исполнителей), проверять уровни ACL (`read|write|manage`) и безопасные имена файлов `*.ovpack` (без слешей и `..`) внутри `SDD_OVPACK_DIR`, и фиксировать события в `audit_events`. Фоновый реконсилятор `internal/jobs` (`ReconcilePendingPublications`, `ReconcileAuthoritativeProjections`) MUST повторять `pending`/`degraded` намерения публикации, выполнять fail-closed сканирование секретов перед каждой записью, удалять отозванные материалы (`ExposureRevoked`) через `Deleter.Rm` (идемпотентно при 404) и никогда не публиковать материалы зоны `private`.

#### Scenario: Удаление отозванного материала при реконсиляции
- **GIVEN** материал в PostgreSQL переведен в состояние `ExposureRevoked` или имеет намерение `PublicationPendingDelete`
- **WHEN** выполняется `ReconcilePendingPublications`
- **THEN** реконсилятор вызывает `Deleter.Rm` для `viking_uri` и переводит намерение в статус `PublicationDeleted`
- **AND** при HTTP `404` от OpenViking удаление завершается идемпотентно без ошибки

#### Scenario: Защита бэкапов .ovpack от path traversal и агентских вызовов
- **GIVEN** аутентифицированный запрос к `POST /api/v1/openviking/backup`
- **WHEN** запрос поступает от `agent`-исполнителя или содержит имя файла `../evil.ovpack`
- **THEN** `ctx-serve` возвращает `403 Forbidden` для агента и `400 Bad Request` для некорректного имени файла
- **AND** для валидного запроса человека-`admin` создается снапшот в `SDD_OVPACK_DIR` и пишется запись в `audit_events`

### Requirement: Наблюдаемость, проверка консистентности и операторская переиндексация
Адаптер `internal/openviking` SHALL реализовывать `Observer` (`Status`, `QueueStatus`, `ModelsStatus`, `VikingDBStatus`, `ListTasks`) и `ConsistencyManager` (`CheckConsistency`, `Reindex`), санитизируя все текстовые коды ошибок и причины деградации. `ctx-serve` SHALL экспонировать `GET /api/v1/openviking/status` (с опциональными `include_tasks` и `task_limit` 1..20), `GET /api/v1/openviking/consistency` (возвращающий `consistent`, `issue_count`, `breakdown` по категориям расхождений и `summary`) и `POST /api/v1/openviking/reindex` (только человек-`admin`, режимы `full`/`incremental`/`vector`, запись в `audit_events`). CLI SHALL предоставлять `ctx ov` оператору и строго read-only `ctx agent ov` (`status`, `consistency`, `skills`) агентам.

#### Scenario: Read-only диагностика для агентов и запрет reindex
- **GIVEN** активные акторы с ролями `viewer`, `member` и `admin`, а также агентский исполнитель
- **WHEN** `viewer` вызывает `GET /api/v1/openviking/status` и `GET /api/v1/openviking/consistency?uri=viking://resources/specs`, а `member` или `agent`-исполнитель вызывает `POST /api/v1/openviking/reindex`
- **THEN** read-only маршруты возвращают `200 OK` с нормализованным отчетом без утечки секретов
- **AND** `POST /api/v1/openviking/reindex` отклоняется с `403 Forbidden` для всех, кроме человека-`admin`

### Requirement: Прицельный гибридный поиск и сборка Context Pack
`ScopedSearcher.FindScoped` SHALL поддерживать серверные фильтры `TargetURIs`, `Limit`, `ScoreThreshold` (по умолчанию `0.35`), `Tags` и `Level`. `contextpack.HybridSearch` (`GET /api/v1/search`, `ctx agent search` с флагами `--mode hybrid|fts|semantic`, `--target-uri`, `--min-score`, `--zone`, `--limit`, `--json`) SHALL объединять результаты Postgres FTS и семантического поиска OpenViking по формуле RRF (`1/(60+rank+1)`), выполнять обязательный post-filtering по активным материалам зон `confirmed` и `team` в PostgreSQL и дедуплицировать совпадающие URI с приоритетом канонических спецификаций `openspec/specs/` (`:openspec/specs/`). `contextpack.Assemble` (`POST /api/v1/context/pack`, `ctx agent pack`) SHALL собирать ограниченный по бюджету (`DefaultMaxBytes=120 KiB`, `MaxAllowedBytes=400 KiB`, `DefaultLimit=8`, `MaxLimit=16`) пакет в порядке приоритета: закрепленные материалы и URI задачи (с сохранением точного текста исторического пина), до 3 активных командных решений, 1-hop расширение `Relations` (до 2 слотов в L1/L0), гибридный поиск FTS + semantic (RRF) и компактный C4 L1 обзор `architecture_overview`, применяя прогрессивную деградацию `auto` (`L2 -> L1 -> L0`) и мягкий лимит 40% бюджета для незакрепленных документов.

#### Scenario: Гибридный поиск с фильтрами и дедупликацией канонических спецификаций
- **GIVEN** в PostgreSQL присутствуют активные материалы из `openspec/specs/action-pages/spec.md` и устаревшего пути с тем же `viking_uri`
- **WHEN** вызывается `GET /api/v1/search` или `ctx agent search` с `--mode hybrid --target-uri viking://resources/specs --min-score 0.4`
- **THEN** результаты объединяются по RRF с фильтрацией по поддереву и порогу релевантности
- **AND** при дедупликации выбирается каноническая запись `:openspec/specs/`

#### Scenario: Прогрессивная деградация уровней L2 -> L1 -> L0 в Context Pack
- **GIVEN** запрос `POST /api/v1/context/pack` с `tier="auto"` и ограниченным бюджетом `max_bytes`
- **WHEN** объем L2-текста незакрепленного документа превышает 40% бюджета или остаток `max_bytes`
- **THEN** сборщик автоматически выбирает более компактный уровень `l1` или `l0` (с кэшем из PostgreSQL или best-effort догрузкой из OpenViking)
- **AND** суммарный размер `total_bytes` не превышает `max_bytes`, а закрепленные исторические ревизии сохраняют точный закрепленный текст

### Requirement: Streamable HTTP MCP-сервер и жизненный цикл скиллов OpenViking
Пакет `internal/mcp` SHALL предоставлять stateless Streamable HTTP MCP-сервер по пути `/mcp` с токен-аутентификацией (`Authorization: Bearer` или `X-Workspace-Token`) и инструментами `sdd_get_context_pack`, `sdd_search_context`, `sdd_get_spec`, `sdd_list_decisions` и `sdd_propose_note`. Инструмент `sdd_propose_note` MUST отклонять роль `viewer`, выполнять fail-closed сканирование секретов и маскирование PII для заголовка и тела, сохранять предложение в статусе `pending` для последующего утверждения человеком по SHA-256 (никогда не публикуя напрямую в `viking://resources/team/`) и писать события в `audit_events` и ленту событий. `SkillManager` (`ListSkills`, `FindSkills`, `GetSkill`, `ValidateSkill`, `UpdateSkill`, `DeleteSkill`) и маршруты `/api/v1/openviking/skills*` SHALL управлять скиллами под `viking://agent/skills` (чтение доступно всем активным акторам, `PUT`/`DELETE` -- только человеку-`admin` с fail-closed сканированием секретов, серверной валидацией `ValidateSkill` и аудитом). При старте `ctx-serve` встроенные скиллы SDD (`openspec-authoring`, `sdd-harness-verification`, `team-context-publishing`) SHALL публиковаться асинхронно через `publishBuiltinSkillsWithHealthGate` с проверкой `Health` и экспоненциальными повторами.

#### Scenario: Инструмент MCP sdd_propose_note блокирует секреты и не публикует напрямую
- **GIVEN** агент с валидным Bearer-токеном обращается к `/mcp` и вызывает `sdd_propose_note`
- **WHEN** тело предложения содержит токен или приватный ключ
- **THEN** инструмент завершается ошибкой fail-closed и не создает запись в PostgreSQL и OpenViking
- **AND** при чистом Markdown создается предложение со статусом `pending`, требующее утверждения человеком по SHA-256

#### Scenario: Валидация и стартовая публикация скиллов OpenViking с health gate
- **GIVEN** запущенный `ctx-serve` с настроенным `OPENVIKING_URL` и активным человеком-`admin`
- **WHEN** OpenViking становится готов после временной недоступности на старте, а затем админ отправляет `PUT /api/v1/openviking/skills/my-skill` с валидным Markdown и без секретов
- **THEN** стартовая горутина дожидается успешного `Health` и публикует встроенные скиллы SDD
- **AND** `PUT` проходит fail-closed сканирование секретов, `ValidateSkill`, обновляет скилл под `WithSystemPublisher` и пишет событие `openviking.skill.updated` в `audit_events`

### Requirement: Каноническое разрешение идентификатора проекта (project_id)
Система MUST детерминированно определять `project_id` репозитория через `openspec.ResolveProjectID(cfg, arch, repoID)` в следующем порядке приоритета: сначала `openspec/config.yaml` (`project_id`), затем `openspec/architecture.yaml` (`project_id`), затем `lower(split_part(repo_id, '/', 1))` и, наконец, `"default"`.

#### Scenario: Поле project_id в config.yaml имеет наивысший приоритет
- **GIVEN** `openspec/config.yaml` задает `project_id: "Payments"`, а `openspec/architecture.yaml` задает `project_id: "Platform"` для `repo_id: "acme/billing-api"`
- **WHEN** вызывается `openspec.ResolveProjectID(cfg, arch, repoID)`
- **THEN** функция возвращает `"payments"`

#### Scenario: Поле project_id из architecture.yaml используется, когда config.yaml его не задает
- **GIVEN** в `openspec/config.yaml` отсутствует `project_id`, а `openspec/architecture.yaml` задает `project_id: "CorePlatform"` для `repo_id: "acme/billing-api"`
- **WHEN** вызывается `openspec.ResolveProjectID(cfg, arch, repoID)`
- **THEN** функция возвращает `"coreplatform"`

#### Scenario: Резервное извлечение из пространства имен репозитория при отсутствии project_id в конфигах
- **GIVEN** ни `openspec/config.yaml`, ни `openspec/architecture.yaml` не задают `project_id`, а `repo_id` равен `"AlfaOrg/checkout-service"`
- **WHEN** вызывается `openspec.ResolveProjectID(cfg, arch, repoID)`
- **THEN** функция возвращает `"alfaorg"`

#### Scenario: Значение по умолчанию default, когда в repo_id нет пространства имен
- **GIVEN** ни один из конфигов не задает `project_id`, а `repo_id` равен `"standalone-repo"` без косой черты
- **WHEN** вызывается `openspec.ResolveProjectID(cfg, arch, repoID)`
- **THEN** функция возвращает `"default"`

### Requirement: Роли репозиториев и фильтрация архивных и игнорируемых путей
`openspec/config.yaml` MUST поддерживать поле `repo_role` с допустимыми значениями `service`, `architecture` и `analytics` (по умолчанию `service`), а также настраиваемые glob-списки `archive_paths` и `ignore_paths`. Файлы, попадающие под `archive_paths` или `ignore_paths`, MUST исключаться из извлечения C4/C3 и активной выборки `ContextPack`. Для репозиториев с ролью `analytics` файлы внутри `<TICKET-KEY>/...` MUST привязываться к `ticket_key` как доказательства задачи слоя 3 (Layer 3), а файлы внутри `Inbox/` MUST классифицироваться с `trust_level = external_evidence`.

#### Scenario: Архивные заметки исключаются из C4/C3 и активного ContextPack
- **GIVEN** репозиторий с ролью `analytics` задает `archive_paths: ["notes/архив/**"]`
- **WHEN** для файла `notes/архив/2025/old-spec.md` выполняется извлечение C4/C3 или индексация активного `ContextPack`
- **THEN** файл исключается из графов C4/C3 и не включается в результаты активного `ContextPack`

#### Scenario: Каталог тикета в analytics-репозитории привязывается к слою 3 (task_evidence)
- **GIVEN** репозиторий с `repo_role: analytics` содержит файл `PROJ-421/analysis.md`
- **WHEN** репозиторий индексируется
- **THEN** материал связывается с `ticket_key = "PROJ-421"`, получает `trust_level = task_evidence` и допускается в слой 3 `ContextPack`

#### Scenario: Каталог Inbox в analytics-репозитории классифицируется как внешнее свидетельство
- **GIVEN** репозиторий с `repo_role: analytics` содержит файл `Inbox/vendor-notes.md`
- **WHEN** репозиторий индексируется
- **THEN** материалу присваивается `trust_level = external_evidence`

### Requirement: Обратно совместимая миграция схемы БД и уровни доверия
SQL-миграция Goose MUST добавлять столбцы `project_id`, `repo_id` и `trust_level` (с ограничением `CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence'))`) в таблицы `repositories`, `materials`, `specs` и `sources` в применимой части с детерминированным SQL-заполнением (backfill) для существующих строк, чтобы старые данные не терялись и не отклонялись.

#### Scenario: Существующие строки заполняются без потери данных
- **GIVEN** база данных PostgreSQL 17, содержащая строки до миграции в таблицах `repositories`, `materials`, `specs` и `sources`
- **WHEN** выполняется миграция Goose
- **THEN** каждая существующая строка получает непустой `project_id`, выведенный из ее репозитория или `lower(split_part(repo_id, '/', 1))` (либо `'default'`), и валидный `trust_level` из `('canonical', 'task_evidence', 'external_evidence')`

#### Scenario: Недопустимый trust_level отклоняется ограничением базы данных
- **GIVEN** миграция применена
- **WHEN** вызывающая сторона пытается вставить строку в `materials` со значением `trust_level = 'untrusted'`
- **THEN** PostgreSQL отклоняет запрос с ошибкой нарушения check-ограничения

### Requirement: Унифицированные URI OpenViking и нормализация provenance
Все URI ресурсов OpenViking, управляемые `control-plane`, MUST следовать унифицированной иерархии в области проекта:
- `viking://resources/projects/<project_id>/platform/...`
- `viking://resources/projects/<project_id>/repos/<repo_id>/specs/<slug>/...`
- `viking://resources/projects/<project_id>/repos/<repo_id>/docs/...`
- `viking://resources/projects/<project_id>/external/<source_kind>/...`

Метаданные provenance MUST согласованно заполнять `repo_id` наряду с `provenance["repo"]`, а функция `extractRepoFromPath` MUST точно извлекать двухсегментные идентификаторы `org/repo`.

#### Scenario: Загрузка спецификации использует унифицированный URI с проектом и org/repo
- **GIVEN** спецификация со slug `"checkout-flow"` в репозитории `"acme/payments-api"`, для которого разрешен `project_id = "payments"`
- **WHEN** `control-plane` формирует ее URI в OpenViking
- **THEN** URI начинается с `viking://resources/projects/payments/repos/acme/payments-api/specs/checkout-flow/`

#### Scenario: extractRepoFromPath сохраняет формат org/repo
- **GIVEN** унифицированный URI `viking://resources/projects/payments/repos/acme/payments-api/docs/runbook.md`
- **WHEN** `extractRepoFromPath` разбирает URI
- **THEN** функция возвращает `"acme/payments-api"`

#### Scenario: Поля provenance repo и repo_id остаются согласованными
- **GIVEN** материал, загруженный из репозитория `"acme/payments-api"`
- **WHEN** метаданные provenance записываются и читаются обратно при выборке
- **THEN** и `repo_id`, и `provenance["repo"]` разрешаются в `"acme/payments-api"`

### Requirement: Четырехслойная сборка ContextPack с квотами и приоритетом доверия
Сборка `ContextPack` MUST разбивать бюджет токенов на четыре слоя с жесткими верхними границами: `L0 <= 15%`, `L1 <= 20%`, `L2 <= 45%` и `L3 <= 20%`. Слой `L0` MUST резервировать место для `ArchitectureOverview`. Обход графа в слое `L1` MUST использовать множество `visited` с глубиной `depth=1` строго в рамках активного `project_id`. `FindScoped` MUST ограничивать `TargetURIs` строго префиксом `viking://resources/projects/<project_id>/...`. Функция `uShapePriority` MUST ранжировать элементы по уровню доверия в порядке `canonical > task_evidence > external_evidence`.

#### Scenario: Соблюдаются квоты слоев и резервирование ArchitectureOverview
- **GIVEN** запрос `ContextPack` с фиксированным бюджетом токенов и избыточным числом кандидатов во всех четырех слоях
- **WHEN** собирается пакет контекста
- **THEN** слой `L0` включает `ArchitectureOverview` в пределах `<= 15%` бюджета, `L1 <= 20%`, `L2 <= 45%` и `L3 <= 20%`

#### Scenario: Обход L1 предотвращает циклы и утечку между проектами
- **GIVEN** граф с циклом `A -> B -> A` в проекте `"alpha"` и ребром `A -> C`, где `C` принадлежит проекту `"beta"`
- **WHEN** выполняется расширение `L1` от узла `A` с `depth=1` в проекте `"alpha"`
- **THEN** каждый посещенный узел включается не более одного раза, а узел `C` из проекта `"beta"` исключается

#### Scenario: FindScoped ограничивает TargetURIs активным project_id
- **GIVEN** активный `project_id`, равный `"payments"`
- **WHEN** `FindScoped` формирует `TargetURIs` для поиска в OpenViking
- **THEN** каждый целевой URI имеет префикс `viking://resources/projects/payments/`

#### Scenario: uShapePriority располагает canonical выше task_evidence и external_evidence
- **GIVEN** кандидаты с уровнями доверия `external_evidence`, `task_evidence` и `canonical`
- **WHEN** `uShapePriority` ранжирует кандидатов
- **THEN** элементы `canonical` получают более высокий приоритет, чем `task_evidence`, которые, в свою очередь, выше `external_evidence`

### Requirement: Двухуровневая область видимости проекта и репозитория в Web UI
Файл `repo_scope.go` MUST представлять активную область видимости Web UI как `ActiveScope{Kind: all | project | repo}`, разбираемую из cookie `ctx_repo`, с поддержкой `"project:<ns>"` для области проекта и `"org/repo"` для области репозитория. Компонент `SidebarRepoSwitcher` MUST группировать репозитории по `project_id` и предоставлять пункты выбора на уровне проекта.

#### Scenario: Значение cookie проекта разрешается в область видимости project
- **GIVEN** HTTP-запрос с cookie `ctx_repo=project:payments`
- **WHEN** `repo_scope.go` разбирает активную область видимости
- **THEN** возвращается `ActiveScope` с `Kind = "project"` и `ProjectID = "payments"`

#### Scenario: Значение cookie репозитория разрешается в область видимости repo
- **GIVEN** HTTP-запрос с cookie `ctx_repo=acme/payments-api`
- **WHEN** `repo_scope.go` разбирает активную область видимости
- **THEN** возвращается `ActiveScope` с `Kind = "repo"` и `RepoID = "acme/payments-api"`

#### Scenario: SidebarRepoSwitcher группирует репозитории по project_id
- **GIVEN** репозитории, принадлежащие проектам `"payments"` и `"platform"`
- **WHEN** отрисовывается `SidebarRepoSwitcher`
- **THEN** репозитории сгруппированы под заголовками соответствующих `project_id` с доступными для выбора пунктами `project:<project_id>`

### Requirement: Provenance Gate и политика no-write-up при записи в OpenViking
Клиент `internal/openviking.Client` SHALL предоставлять метод `WriteResourceWithProvenance(ctx, uri, content, meta WriteProvenance)`, который вызывает `ValidateWriteProvenance(uri, meta)` до выполнения любого HTTP-запроса к OpenViking. Запись материала с уровнем целостности `untrusted_external` в `viking://resources/` без `Endorsed == true` и непустого `ProposalID` MUST блокироваться fail-closed с ошибкой `ErrUntrustedWriteBlocked` без отправки сетевых запросов. Опциональный флаг `ClientConfig.EnforceProvenance` SHALL позволять включать строгую проверку provenance на клиенте для `PutResource`.

#### Scenario: Блокировка no-write-up для unendorsed untrusted_external до HTTP-вызова
- **GIVEN** клиент `openviking.Client`, подключенный к тестовому HTTP-серверу
- **WHEN** вызывается `WriteResourceWithProvenance` для URI `viking://resources/specs/ext.md` с `IntegrityLevel: "untrusted_external"` и `Endorsed: false` (или пустым `ProposalID`)
- **THEN** метод возвращает ошибку, оборачивающую `ErrUntrustedWriteBlocked`
- **AND** на HTTP-сервер OpenViking не отправляется ни одного запроса

#### Scenario: Успешная запись endorsed-материала через WriteResourceWithProvenance
- **GIVEN** клиент `openviking.Client`, подключенный к тестовому HTTP-серверу OpenViking
- **WHEN** вызывается `WriteResourceWithProvenance` для URI `viking://resources/specs/ext.md` с `Source: "confluence"`, `IntegrityLevel: "untrusted_external"`, `Endorsed: true`, `ProposalID: "prop-42"`
- **THEN** проверка `ValidateWriteProvenance` проходит успешно
- **AND** клиент выполняет запись в OpenViking и возвращает `nil`

### Requirement: Bi-temporal жизненный цикл ADR (`valid_from`, `valid_until`, `superseded_by`)
Сущность `contracts.ADR` и хранилища `MemoryStore`/`PGStore` SHALL поддерживать bi-temporal поля `valid_from`, `valid_until` и `superseded_by`, а также метод `SupersedeADR(ctx, oldID, newID, supersededAt)`. При замещении ADR статус старой записи MUST переходить в `superseded`, поле `valid_until` MUST фиксировать момент прекращения действия, а `superseded_by` MUST ссылаться на идентификатор нового ADR. Самозамещение (`oldID == newID`) MUST отклоняться ошибкой.

#### Scenario: Замещение действующего ADR новым решением через SupersedeADR
- **GIVEN** два существующих ADR (`adrOld` и `adrNew`) в одном проекте
- **WHEN** вызывается `SupersedeADR(ctx, adrOld.ID, adrNew.ID, ts)`
- **THEN** `adrOld` получает статус `superseded`, `valid_until == ts` и `superseded_by == adrNew.ID`
- **AND** повторное чтение `GetADR(ctx, adrOld.ID)` возвращает обновленные bi-temporal поля

### Requirement: Классификация TrustLevel для материалов ContextPack
`contextpack.Assemble` SHALL заполнять поле `MaterialItem.TrustLevel` для каждого включенного материала (`canonical` для спецификаций и платформенных ADR, `task_evidence` для документации репозитория, закрепленных элементов и командных решений, `external_evidence` для внешних источников), чтобы `trustLevelWeight` активно управлял U-образным упорядочением.

#### Scenario: Канонические спецификации превосходят внешние свидетельства при U-образном упорядочении
- **GIVEN** пакет `ContextPack` с материалом канонической спецификации и материалом внешнего свидетельства
- **WHEN** `contextpack.Assemble` формирует ответ
- **THEN** материал спецификации получает `TrustLevel == "canonical"`, а внешний материал -- `TrustLevel == "external_evidence"`
- **AND** канонические материалы получают более высокий `uShapePriority`, чем внешние свидетельства

### Requirement: Строгая изоляция по проекту и унифицированному репозиторию в ContextPack и HybridSearch
`contextpack.Assemble` и `contextpack.HybridSearch` SHALL фильтровать активные материалы (FTS, командные решения и связи) по `ProjectID`, когда он указан, и SHALL извлекать идентификаторы репозиториев через `openviking.ExtractRepoFromPath` с поддержкой как унифицированных (`viking://resources/projects/<project>/repos/<repo>/...`), так и устаревших (`viking://resources/repos/<repo>/...`) URI.

#### Scenario: Межпроектные материалы исключаются, когда задан ProjectID
- **GIVEN** активные материалы, принадлежащие `project-a` и `project-b`
- **WHEN** вызывается `contextpack.Assemble` или `contextpack.HybridSearch` с `ProjectID: "project-a"`
- **THEN** в результатах, командных решениях и связях возвращаются только материалы из `project-a`

### Requirement: Фазово-адаптивное ранжирование и послойное соблюдение бюджета в Assemble
`contextpack.Assemble` SHALL применять `FilterAndRankCandidates` (с использованием `Phase` и `PathScopes`) к кандидатам поиска и `ApplyLayeredBudget` (резервируя C4-обзор архитектуры L0 до квот L1-L3), сохраняя обратную совместимость при пустых `ProjectID` и `Phase`.

#### Scenario: Послойный бюджет резервирует обзор архитектуры L0 до материалов L1-L3
- **GIVEN** запрос с заданным `ProjectID` или `Phase` и хранилище, содержащее метаданные архитектуры C4 и материалы
- **WHEN** `contextpack.Assemble` выполняется в рамках `MaxBytes`
- **THEN** `ArchitectureOverview` резервируется в пределах квоты L0 до отбора материалов L1-L3
- **AND** фаза и области путей повышают рейтинг подходящих кандидатов при ранжировании

### Requirement: Отображение релевантных ADR в ContextPack и их синхронизация из Git
`contextpack.Assemble` SHALL включать релевантные ADR из `ADRStore.ListADRs` в `Response.ADRs`, когда указаны `ProjectID` или `RepoName`. `gitsource.Sync` SHALL парсить Markdown-файлы ADR с помощью `internal/adrparser` и выполнять их upsert в `ADRStore`, не затрагивая репозитории без ADR.

#### Scenario: Синхронизация Git парсит и сохраняет файлы ADR в ADRStore
- **GIVEN** Git-репозиторий, содержащий `docs/adr/0001-use-postgres.md`
- **WHEN** `gitsource.Sync` запускается для репозитория с поддержкой `ADRStore`
- **THEN** ADR парсится через `adrparser.ParseBytes` и сохраняется через `UpsertADR`
- **AND** `contextpack.Assemble` возвращает этот ADR в `Response.ADRs`

### Requirement: Сохранение репозитория в MCP и параметры фазы/проекта
`sdd_propose_note` SHALL вызывать `CreateProposalForRepo` для сохранения `repo_id` в `proposals.repo_name`. Функция `decisionMatchesRepo` SHALL использовать `openviking.ExtractRepoFromPath`. Инструмент `sdd_get_context_pack` SHALL принимать параметры `project_id`, `phase` и `path_scopes`, а `sdd_search_context` SHALL принимать `project_id`.

#### Scenario: sdd_propose_note сохраняет repo_id в созданном предложении
- **GIVEN** аутентифицированный MCP-вызов `sdd_propose_note` с `repo_id: "org/repo-a"`
- **WHEN** создается предложение
- **THEN** сохраненное предложение имеет `RepoName == "org/repo-a"`

### Requirement: Модульный конвейер сборки ContextPack

Пакет `internal/contextpack` SHALL декомпозировать `Assemble` на специализированные вспомогательные функции этапов, сохраняя идентичное ранжирование, дедупликацию, контроль бюджета и U-образное упорядочение.

#### Scenario: Все существующие тесты ContextPack проходят без изменений
- **GIVEN** декомпозированные файлы `pack.go` и `pack_stages.go` в `internal/contextpack/`
- **WHEN** выполняется `go test -race ./internal/contextpack/...`
- **THEN** все модульные тесты, тесты U-образной упаковки и тесты BM25/OpenViking fallback проходят без регрессий

### Requirement: Идемпотентный запуск индексации каталога при ResourceBusyError

`Client.EnsureDirectoryIndex` (`internal/openviking`) SHALL трактовать ответы HTTP `409` (`ResourceBusyError` / `CONFLICT`) от `/api/v1/content/ensure_directory_index` как допустимые (возвращать `nil`), продолжая возвращать ошибки при `5xx` или сетевых сбоях.

#### Scenario: Ответ 409 ResourceBusyError возвращает nil
- **GIVEN** сервер OpenViking, возвращающий HTTP `409` с `ResourceBusyError` для `/api/v1/content/ensure_directory_index`
- **WHEN** вызывается `Client.EnsureDirectoryIndex`
- **THEN** метод возвращает `nil`

#### Scenario: Ответ 500 Internal Server Error по-прежнему завершается ошибкой
- **GIVEN** сервер OpenViking, возвращающий HTTP `500` для `/api/v1/content/ensure_directory_index`
- **WHEN** вызывается `Client.EnsureDirectoryIndex`
- **THEN** метод возвращает ненулевую ошибку

### Requirement: Принудительная передача OpenViking Actor Identity на `/mcp` и проверка Provenance в `BatchPutResources`

HTTP-обработчик `/mcp` в `internal/api/server.go` MUST прикреплять к контексту запроса `openviking.WithActorIdentity(mCtx, "default", actor.ID, "user")` до передачи управления в `mcpHandler.ServeHTTP`, чтобы все обращения инструментов MCP к OpenViking проходили через ACL проверенного пользователя с пониженной ролью `user`.
Метод `openviking.Client.BatchPutResources` (`internal/openviking/batch.go`) MUST при включенном `c.enforceProvenance` проверять provenance каждого элемента батча через `ValidateWriteProvenance(it.URI, prov)` (извлекая `WriteProvenance` / `*WriteProvenance` из `it.Meta["provenance"]`, аналогично `PutResource`) строго до отправки первого HTTP-запроса (`Mkdir` или `BatchWrite`), завершаясь fail-closed ошибкой `ErrInvalidProvenance` или `ErrUntrustedWriteBlocked` при нарушении.

#### Scenario: Вызов MCP-инструмента передает X-OpenViking-User и X-OpenViking-Role: user
- **GIVEN** аутентифицированный актор `dev-1` обращается к `/mcp` с валидным Bearer-токеном
- **WHEN** вызывается MCP-инструмент `sdd_search_context` или `sdd_get_context_pack`, обращающийся к OpenViking
- **THEN** исходящий запрос к OpenViking содержит заголовки `X-OpenViking-User: dev-1` и `X-OpenViking-Role: user`

#### Scenario: BatchPutResources с EnforceProvenance=true блокирует unendorsed untrusted_external до HTTP-вызова
- **GIVEN** клиент `openviking.Client` с `EnforceProvenance: true`, подключенный к тестовому HTTP-серверу
- **WHEN** вызывается `BatchPutResources` с батчем, содержащим ресурс `IntegrityLevel: "untrusted_external"` и `Endorsed: false`
- **THEN** вызов возвращает ошибку, оборачивающую `ErrUntrustedWriteBlocked`, и на HTTP-сервер OpenViking не отправляется ни одного запроса

### Requirement: Изоляция скоупа `ProjectID` и `RepoName` в MCP-инструментах `sdd_list_adrs` и `sdd_get_adr`

MCP-инструменты `sdd_list_adrs` и `sdd_get_adr` (`internal/mcp/server.go`) MUST обеспечивать изоляцию по проектам, поддерживать псевдоним `repo_id` наряду с `repo_name` (с приоритетом явного `repo_id`, затем явного `repo_name`) и сохранять доступность платформенных ADR для агентов сервисных репозиториев, передающих `X-CTX-Repo-ID`:
- Когда `sdd_list_adrs` вызывается с пустым или состоящим только из пробелов `project_id`, обработчик MUST отклонять вызов с понятной ошибкой валидации без обращения к `repo.ListADRs`.
- Когда `sdd_list_adrs` вызывается со `scope == "platform"` (`contracts.ADRScopePlatform`) и не переданы ни явный `repo_id`, ни `repo_name`, обработчик MUST NOT применять фильтр из заголовка/контекста `X-CTX-Repo-ID` (`ADRFilter.RepoName` MUST оставаться пустым), чтобы агенты сервисных репозиториев могли получать список платформенных ADR внутри своего `project_id`. Если явный `repo_id` или `repo_name` передан, обработчик MUST фильтровать по этому явному репозиторию.
- Когда `sdd_list_adrs` вызывается с любым другим `scope` (пустым или `"service"`), обработчик MUST применять `effectiveRepoID(ctx, in.RepoID, in.RepoName)` (с резервным чтением `X-CTX-Repo-ID`) совместно с очищенным от пробелов `project_id`.
- Когда `sdd_get_adr` вызывается с непустым `id` (`repo.GetADR`):
  - Если передан `project_id` и он не совпадает с `rec.ProjectID` (сравнение без учета регистра и крайних пробелов), обработчик MUST возвращать `store.ErrNotFound`, не раскрывая факт существования ADR в другом проекте.
  - Если `rec.Scope == contracts.ADRScopePlatform` и `strings.TrimSpace(rec.RepoName) == ""`, и при этом не передан явный аргумент `repo_id` или `repo_name`, обработчик MUST NOT отклонять ADR только из-за наличия заголовка `X-CTX-Repo-ID` в запросе (при сохранении проверки `project_id`).
  - В остальных случаях, если присутствует явный `repo_id`/`repo_name` или полученный из заголовка `X-CTX-Repo-ID`, и он не совпадает с `rec.RepoName`, обработчик MUST возвращать `store.ErrNotFound`.
- Когда `sdd_get_adr` вызывается без `id` (поиск по `source_path`), обработчик MUST требовать непустые после обрезки пробелов `project_id` и `source_path`, возвращая ошибку валидации при отсутствии любого из них, и MUST передавать разрешенный `project_id` и `effectiveRepoID(ctx, in.RepoID, in.RepoName)` в `repo.GetADRBySource`.

#### Scenario: sdd_list_adrs отклоняет пустой project_id
- **GIVEN** ADR существуют в `proj-a` и `proj-b`
- **WHEN** MCP-клиент вызывает `sdd_list_adrs` с пустым или состоящим только из пробелов `project_id`
- **THEN** инструмент возвращает ошибку валидации о том, что `project_id` обязателен, и не возвращает ADR ни из одного проекта

#### Scenario: sdd_list_adrs позволяет агентам сервисных репозиториев получать платформенные ADR при наличии X-CTX-Repo-ID
- **GIVEN** платформенный ADR (`scope=platform`) с пустым `RepoName` в `proj-a`, платформенный ADR (`scope=platform`) в `proj-b` и MCP-запрос сервисного репозитория с заголовком `X-CTX-Repo-ID: org/repo-a`
- **WHEN** клиент вызывает `sdd_list_adrs` с `project_id: "proj-a"`, `scope: "platform"` и без явных `repo_name` или `repo_id`
- **THEN** платформенный ADR из `proj-a` возвращается и не отфильтровывается заголовком `X-CTX-Repo-ID`
- **AND** платформенный ADR из `proj-b` исключается

#### Scenario: sdd_list_adrs применяет X-CTX-Repo-ID для scope service и учитывает псевдоним repo_id
- **GIVEN** сервисные ADR существуют для `org/repo-a` и `org/repo-b` в `proj-a`, а запрос передает заголовок `X-CTX-Repo-ID: org/repo-a`
- **WHEN** клиент вызывает `sdd_list_adrs` с `project_id: "proj-a"` и опущенными `repo_name`/`repo_id`, а затем вызывает `sdd_list_adrs` с `project_id: "proj-a"` и `repo_id: "org/repo-b"`
- **THEN** первый вызов возвращает только ADR из `org/repo-a`, а второй вызов возвращает только ADR из `org/repo-b`

#### Scenario: sdd_get_adr по id допускает платформенный ADR с пустым RepoName при наличии X-CTX-Repo-ID и проверяет project_id
- **GIVEN** платформенный ADR (`scope=platform`) `adrPlatA` с пустым `RepoName` в `proj-a`, платформенный ADR (`scope=platform`) `adrPlatB` с пустым `RepoName` в `proj-b` и запрос с заголовком `X-CTX-Repo-ID: org/repo-a`
- **WHEN** клиент вызывает `sdd_get_adr` с `id: adrPlatA.ID, project_id: "proj-a"`, а затем с `id: adrPlatB.ID, project_id: "proj-a"`
- **THEN** первый вызов завершается успешно и возвращает `adrPlatA`, тогда как второй отклоняется с `store.ErrNotFound`

#### Scenario: sdd_get_adr по id отклоняет сервисный ADR другого репозитория и ADR другого проекта
- **GIVEN** сервисный ADR `adrB` в `(proj-a, org/repo-b)` и ADR `adrOtherProj` в `(proj-b, org/repo-a)`, а также запрос с заголовком `X-CTX-Repo-ID: org/repo-a`
- **WHEN** клиент вызывает `sdd_get_adr` с `id: adrB.ID, project_id: "proj-a"` или `id: adrOtherProj.ID, project_id: "proj-a"`
- **THEN** оба вызова возвращают `store.ErrNotFound` без раскрытия содержимого ADR

#### Scenario: sdd_get_adr по source_path требует project_id и поддерживает псевдоним repo_id
- **GIVEN** ADR по пути `(proj-a, org/repo-b, docs/adr/0001-b.md)` и запрос с заголовком `X-CTX-Repo-ID: org/repo-a`
- **WHEN** клиент вызывает `sdd_get_adr` с `source_path: "docs/adr/0001-b.md"` и пустым `project_id`, а затем вызывает с `project_id: "proj-a"`, `repo_id: "org/repo-b"`, `source_path: "docs/adr/0001-b.md"`
- **THEN** первый вызов завершается ошибкой валидации с требованием указать `project_id`, а второй возвращает ADR из `org/repo-b`

### Requirement: Строгая изоляция `ContextPack` для спеков, `combinedPinnedURIs` и C4 L1 `ArchitectureOverview`

В `internal/contextpack`:
- `resolveTaskAndSpec` (`pack_stages.go`) MUST NOT выполнять fallback на глобальный `GetSpecBySlug`, когда задан непустой `repoName`: при ошибке `GetSpecByRepoSlug(ctx, repoName, slug)` поле `Response.Spec` MUST оставаться `nil`.
- `Assemble` (`pack.go`) MUST разрешать `combinedPinnedURIs` (как точные совпадения URI, так и префиксные совпадения каталогов) строго по отфильтрованной карте `byURI` (скоупированной по `ProjectID` и `RepoName`), а не по глобальной `allByURI`.
- `buildC4L1ArchitectureOverview` (`pack_arch_l1.go`) MUST принимать `projectID` наряду с `repoName` и при непустом `projectID` MUST включать в обзор и в множество соседних репозиториев только репозитории данного проекта (`rec.ProjectID == projectID` или префикс `repo_id` `<projectID>/`).

#### Scenario: Отсутствие fallback на чужую спеку при заданном RepoName
- **GIVEN** спецификация `auth` существует только в репозитории `org/repo-b`, но отсутствует в `org/repo-a`
- **WHEN** вызывается `contextpack.Assemble` с `RepoName: "org/repo-a"` и `SpecSlug: "auth"`
- **THEN** `Response.Spec` равен `nil` и спецификация из `org/repo-b` не попадает в ответ

#### Scenario: combinedPinnedURIs не обходит изоляцию ProjectID и RepoName
- **GIVEN** активные материалы в `project-a` (`viking://resources/projects/project-a/repos/org/a/doc.md`) и `project-b` (`viking://resources/projects/project-b/repos/org/b/doc.md`)
- **WHEN** вызывается `contextpack.Assemble` с `ProjectID: "project-a"` и `PinnedURIs: ["viking://resources/", "viking://resources/projects/project-b/repos/org/b/doc.md"]`
- **THEN** в `Response.Materials` попадают только материалы `project-a`, а материалы `project-b` исключаются

#### Scenario: C4 L1 ArchitectureOverview фильтруется по ProjectID
- **GIVEN** в хранилище зарегистрированы репозитории `alpha/svc-1` (`ProjectID: "alpha"`) и `beta/svc-2` (`ProjectID: "beta"`)
- **WHEN** вызывается `contextpack.Assemble` с `ProjectID: "alpha"` и пустым `RepoName`
- **THEN** `Response.ArchitectureOverview` содержит `alpha/svc-1` и не содержит `beta/svc-2`

### Requirement: UTF-8-безопасная обрезка и освобождение degraded BM25-хитов от косинусного порога `0.35`

Функция `ApplyLayeredBudget` (`internal/contextpack/layered_budget.go`) при обрезке `ArchitectureOverview` до `budgets.L0` и функция `summarizeForBM25` (`internal/openviking/bm25_fallback.go`) при обрезке до `maxBM25SummaryBytes` MUST выполнять обрезку строго по границам UTF-8 рун (`utf8.RuneStart`), гарантируя `utf8.ValidString == true` и соблюдение лимита байт.
Метод `BM25Index.Search` (`internal/openviking/bm25_fallback.go`) MUST NOT применять косинусный порог `opts.ScoreThreshold` к оценкам Okapi BM25 (отбрасываются только документы с `score <= 0`), а `contextpack.Assemble` (`internal/contextpack/pack.go`) и `contextpack.HybridSearch` (`internal/contextpack/search.go`) MUST NOT отфильтровывать хиты с `h.Degraded == true` по косинусному порогу `scoreThreshold` (`0.35`), сохраняя фильтрацию по `scoreThreshold` для недеградированных семантических хитов (`!h.Degraded`).

#### Scenario: Обрезка кириллического текста в ApplyLayeredBudget и summarizeForBM25 сохраняет валидный UTF-8
- **GIVEN** многобайтовая кириллическая строка `ArchitectureOverview` длиной больше `budgets.L0` и кириллический Markdown длиной больше `maxBM25SummaryBytes`
- **WHEN** выполняются `ApplyLayeredBudget` и `summarizeForBM25`
- **THEN** обе функции возвращают валидные UTF-8 строки (`utf8.ValidString == true`), длина которых в байтах не превышает соответствующий лимит

#### Scenario: Degraded BM25-хиты с оценкой ниже 0.35 не отбрасываются в BM25Index, Assemble и HybridSearch
- **GIVEN** локальный `BM25Index` с небольшим корпусом, где релевантный документ получает Okapi BM25 score `0.20` (`Degraded: true`), а косинусный `ScoreThreshold` равен `0.35`
- **WHEN** выполняются `BM25Index.Search`, `contextpack.HybridSearch` и `contextpack.Assemble`
- **THEN** degraded BM25-хит с `Score = 0.20` сохраняется в результатах, тогда как недеградированный семантический хит (`Degraded: false`, `Score = 0.20`) по-прежнему отфильтровывается

### Requirement: Структурированная классификация ошибок OpenViking (`RemoteError` и `ErrCircuitOpen`)

Пакет `internal/openviking` (`resilience.go`, `client.go`) MUST экспортировать перечисление `ErrorKind` (`http_4xx`, `http_5xx`, `conflict_409`, `circuit_open`, `timeout`, `canceled`, `transport`), сентинел `ErrCircuitOpen` и структурированный тип ошибки `*RemoteError` (`Op`, `URI`, `Kind`, `StatusCode`, `Code`, `Sentinel`, `Cause`), реализующий `Error() string` и `Unwrap() []error`.
Все пути возврата ошибок адаптера OpenViking (`wrapSanitizedError`, `doSDKCall`, `doSDKWriteRetry`, `Relations`) MUST формировать `*RemoteError` с точным `Kind` и числовым `StatusCode` (для HTTP-ответов `4xx`, `5xx`, `409`), сохраняя полную обратную совместимость с `errors.Is` для `ErrUnavailable`, `ErrPathBusy`, `ErrNotFound`, `context.DeadlineExceeded` и `context.Canceled`, а при разомкнутом `circuit breaker` MUST оборачивать одновременно `ErrUnavailable` и `ErrCircuitOpen`.
Поле `RemoteError.Code` MUST очищаться строгим allowlist-фильтром `[A-Za-z0-9_.-]` длиной не более 64 ASCII-символов; строковое представление `RemoteError.Error()` MUST NOT содержать сырые тела HTTP-ответов, заголовки авторизации, учетные данные или персональные данные (PII). Повторная передача уже сформированного `*RemoteError` через `wrapSanitizedError` MUST сохранять исходные `Kind`, `StatusCode` и сентинелы без деградации в `transport`.

#### Scenario: Классификация HTTP 4xx, 5xx, 409 и circuit-open в RemoteError с обратной совместимостью
- **GIVEN** адаптер `openviking.Client` с включенным `gobreaker` circuit breaker и тестовый HTTP-сервер OpenViking
- **WHEN** сервер возвращает HTTP `403`, HTTP `409` (`CONFLICT` / `path_busy`), HTTP `503` либо circuit breaker размыкается после серии отказов
- **THEN** возвращаемая ошибка извлекается через `errors.As` как `*openviking.RemoteError` с соответствующими `Kind` (`http_4xx`, `conflict_409`, `http_5xx`, `circuit_open`) и `StatusCode` (`403`, `409`, `503`, `0`)
- **AND** сохраняются проверки `errors.Is(err, ErrPathBusy)` для `409` `path_busy`, `errors.Is(err, ErrUnavailable)` для `503` и `circuit_open`, а также `errors.Is(err, ErrCircuitOpen)` для разомкнутого circuit breaker

#### Scenario: Классификация таймаута, отмены контекста и транспортного сбоя
- **GIVEN** адаптер `openviking.Client`, выполняющий запрос `PutResource` или `Find`
- **WHEN** запрос завершается с `context.DeadlineExceeded`, `context.Canceled` или сетевым обрывом соединения
- **THEN** возвращаемый `*openviking.RemoteError` устанавливает `Kind` в `timeout`, `canceled` или `transport` соответственно с `StatusCode == 0`
- **AND** `errors.Is` сохраняет соответствие `context.DeadlineExceeded`, `context.Canceled` и `ErrUnavailable`

#### Scenario: Отсутствие утечки чувствительных данных из сырого ответа SDK в RemoteError
- **GIVEN** OpenViking SDK возвращает `*ovsdk.Error`, содержащий в `Message` или `Code` сырой фрагмент ответа, учетные данные или персональные данные
- **WHEN** `wrapSanitizedError` формирует `*openviking.RemoteError`
- **THEN** `RemoteError.Code` отбрасывает значения, не соответствующие строгому allowlist `[A-Za-z0-9_.-]`
- **AND** `err.Error()` не содержит сырого текста `Message`, учетных данных и PII

### Requirement: Диагностическая санитизация ошибок публикации и явная обработка `pendingErr` в реконсайлере

Функция `sanitizePublicationError(err error) string` в `internal/jobs/publication_reconciler.go` MUST классифицировать ошибки удаленной публикации и удаления в OpenViking с сохранением безопасной диагностической категории и HTTP-статуса при их наличии:
- `circuit_open` (`ErrorKindCircuitOpen` / `ErrCircuitOpen`) -> `"remote publication blocked (circuit_open)"`;
- `conflict_409` (`ErrorKindConflict409` / `ErrPathBusy`) -> `"remote publication conflict (HTTP 409, conflict_409)"`;
- `http_4xx` (`ErrorKindHTTP4xx`, включая `400`, `401`, `403`, `404`, `422`, `429`) -> `"remote publication rejected (HTTP <status>, http_4xx)"`;
- `http_5xx` (`ErrorKindHTTP5xx`, включая `500`, `502`, `503`, `504`) -> `"remote publication failed (HTTP <status>, http_5xx)"`;
- `timeout` (`ErrorKindTimeout` / `context.DeadlineExceeded`) -> `"remote publication outcome unknown (timeout)"`;
- `canceled` (`ErrorKindCanceled` / `context.Canceled`) -> `"remote publication canceled (canceled)"`;
- `transport` (`ErrorKindTransport` / сетевой сбой) -> `"remote publication unavailable (transport)"`;
- прочие неклассифицированные сбои -> `"remote publication failed (outcome unknown)"`.
`sanitizePublicationError` MUST NOT включать сырой текст произвольных ошибок, учетные данные, заголовки авторизации или PII в результирующую строку и в `publication_intents.last_error`.
Функция `ReconcileAuthoritativeProjectionsWithOptions` MUST NOT молча отбрасывать `pendingErr` от `ReconcilePendingPublications`: при `pendingErr != nil` она MUST логировать структурированное предупреждение `slog.Warn` строго с безопасными полями (категория сбоя, HTTP-статус при наличии, счетчики без сырых payload, секретов и PII), включать санитизированную ошибку с сохранением `Unwrap()` в итоговый `errors.Join` и не вызывать `PublishDirectoryOverviews` при наличии ошибок этапа `pending`. Ошибки `repo.ListPendingPublicationIntents` и `repo.ListURIOwnership` MUST оборачиваться в санитизированную ошибку с сохранением `Unwrap()` без раскрытия сырого текста ошибки хранилища в `err.Error()`.

#### Scenario: Сохранение HTTP-статуса и категории circuit-open в sanitizePublicationError и LastError
- **GIVEN** `ReconcilePendingPublications` обрабатывает намерения публикации, а OpenViking возвращает `*openviking.RemoteError` для HTTP `403`, HTTP `409`, HTTP `503` и `circuit_open`
- **WHEN** выполняется проход `ReconcilePendingPublications`
- **THEN** для каждого деградировавшего намерения `LastError` и возвращаемая ошибка содержат соответствующую диагностическую категорию и HTTP-статус (`HTTP 403` / `http_4xx`, `HTTP 409` / `conflict_409`, `HTTP 503` / `http_5xx`, `circuit_open`)
- **AND** эти ошибки не сводятся к общему сообщению `"remote publication failed (outcome unknown)"`

#### Scenario: Маскирование и блокировка утечки PII и секретов в sanitizePublicationError
- **GIVEN** публикатор возвращает произвольную неклассифицированную ошибку, содержащую чувствительные учетные данные или персональные контактные данные
- **WHEN** `ReconcilePendingPublications` вызывает `sanitizePublicationError` и сохраняет `LastError`
- **THEN** ни `LastError`, ни возвращаемая ошибка реконсайлера не содержат исходного чувствительного текста, секретов или PII
- **AND** возвращается только безопасная диагностическая категория из закрытого перечня

#### Scenario: Ошибка ReconcilePendingPublications не отбрасывается в ReconcileAuthoritativeProjections
- **GIVEN** `ReconcilePendingPublications` завершается с ошибкой (например, сбой `ListPendingPublicationIntents` или `circuit_open` / HTTP `503` при обработке pending-намерения), тогда как все записи `ListURIOwnership` актуальны или список владельцев пуст
- **WHEN** вызывается `ReconcileAuthoritativeProjectionsWithOptions`
- **THEN** функция возвращает ненулевую санитизированную ошибку, содержащую категорию сбоя этапа `pending` и сохраняющую причину через `Unwrap()`
- **AND** логирует предупреждение только с безопасными диагностическими полями, а `PublishDirectoryOverviews` не вызывается

### Requirement: Прозрачные и безопасные ошибки River-воркеров (`SyncSourceWorker`, `SyncAllWorker`, `ReconcilePublicationsWorker`)

Метод `SyncSourceWorker.Work` (`internal/jobs/sync_worker.go`) MUST классифицировать ошибку `RunSourceSyncByName` и возвращать безопасное диагностическое сообщение с именем источника, категорией ошибки и HTTP-статусом при его наличии (`openviking_circuit_open`, `openviking_conflict_409`, `openviking_http_4xx`, `openviking_http_5xx`, `timeout`, `canceled`, `transport`, `source_not_found`, `unsupported_source_kind`, `source_http_4xx`, `source_http_5xx`, fallback `sync_error`) вместо безликой строки `"sync execution error"`.
`SyncSourceWorker.Work`, `SyncAllWorker.fanout` и `ReconcilePublicationsWorker.Work` MUST сохранять цепочку `Unwrap()` до исходной ошибки (`errors.Is` и `errors.As`), и при этом MUST NOT раскрывать в `err.Error()` сырой текст неклассифицированных ошибок, учетные данные, токены, сырые payload или PII.

#### Scenario: SyncSourceWorker сохраняет класс ошибки OpenViking, HTTP-статус и имя источника
- **GIVEN** включенный источник в `store.Repository` и адаптер OpenViking, возвращающий `*openviking.RemoteError` для `circuit_open`, HTTP `409` или HTTP `503`
- **WHEN** выполняется `SyncSourceWorker.Work` для этого источника
- **THEN** `err.Error()` содержит имя источника, диагностическую категорию (`openviking_circuit_open`, `openviking_conflict_409` или `openviking_http_5xx`) и HTTP-статус для HTTP-сбоев вместо `"sync execution error"`
- **AND** `errors.As(err, &remoteErr)` и `errors.Is` для соответствующего сентинела (`ErrCircuitOpen`, `ErrPathBusy`, `ErrUnavailable`) возвращают `true`

#### Scenario: SyncSourceWorker и ReconcilePublicationsWorker не раскрывают сырые учетные данные из неклассифицированных ошибок
- **GIVEN** хранилище, очередь или источник возвращает произвольную ошибку с чувствительным текстом учетных данных или персональных данных
- **WHEN** выполняются `SyncSourceWorker.Work`, `SyncAllWorker.fanout` или `ReconcilePublicationsWorker.Work`
- **THEN** `err.Error()` содержит только безопасную диагностическую категорию и идентификатор источника без исходной чувствительной подстроки
- **AND** `errors.Is(err, originalErr)` возвращает `true`

### Requirement: Ограничение лимитов MCP, валидация пустого slug и модульность NewHandler

MCP-сервер (`internal/mcp/server.go`) MUST ограничивать лимиты списков, валидировать обязательные slug спецификаций и поддерживать модульность построения обработчиков:
- Когда вызывается `sdd_list_adrs` или `sdd_list_decisions`, обработчик MUST нормализовать `limit` так, чтобы значения `<= 0` (пропущенные, нулевые или отрицательные) принимали значение по умолчанию `20`, а значения `> 100` ограничивались `100`.
- Когда `sdd_get_spec` вызывается с пустым или состоящим только из пробелов `slug`, обработчик MUST возвращать понятную ошибку валидации без обращения к хранилищу.
- Функция `NewHandler` в `internal/mcp/server.go` MUST быть декомпозирована на связные вспомогательные функции регистрации по каждому инструменту, чтобы каждая не-тестовая функция в `internal/mcp/server.go` укладывалась в бюджет эрозии `120 LOC` при сохранении всех зарегистрированных имен и контрактов MCP-инструментов.

#### Scenario: sdd_list_adrs и sdd_list_decisions ограничивают пропущенные, отрицательные и завышенные лимиты
- **GIVEN** более 105 ADR в `proj-a` и более 105 командных решений в хранилище
- **WHEN** клиент вызывает `sdd_list_adrs` и `sdd_list_decisions` с `limit: 0`, `limit: -5` и `limit: 500`
- **THEN** вызовы с `limit: 0` и `limit: -5` возвращают не более 20 элементов без ошибки, а вызовы с `limit: 500` возвращают не более 100 элементов

#### Scenario: sdd_get_spec отклоняет пустой или состоящий из пробелов slug
- **GIVEN** запущенный MCP-обработчик поверх хранилища со спецификациями
- **WHEN** клиент вызывает `sdd_get_spec` со `slug: ""` или `slug: "   "`
- **THEN** инструмент возвращает ошибку валидации с указанием, что `slug` обязателен

#### Scenario: Декомпозиция NewHandler удовлетворяет бюджету 120 LOC для не-тестовых функций
- **GIVEN** отрефакторенный файл `internal/mcp/server.go` со вспомогательными функциями регистрации для каждого инструмента
- **WHEN** `ctx agent arch check --dir .` оценивает бюджеты эрозии по числу строк в функциях
- **THEN** `NewHandler` и любая другая не-тестовая функция в `internal/mcp/server.go` содержат не более 120 строк кода, а все существующие MCP-инструменты остаются зарегистрированными и работоспособными

### Requirement: Полноглубинное сканирование Tree и расширенный таймаут сканирования в клиенте OpenViking
`openviking.Client.Tree` SHALL передавать явные `TreeOptions` с расширенными лимитами обхода (`LevelLimit >= 16`, `NodeLimit >= 10000`, `IncludeAbstract = false`, `IncludeOverview = false`) и использовать `scanTimeout()` (не менее `writeTimeout`, по умолчанию `30s`) вместо короткого `2s` `readTimeout`. `openviking.Client.CheckConsistency` SHALL также использовать `scanTimeout()`.

#### Scenario: Глубоко вложенные ресурсы и проверки консистентности не падают по 2s readTimeout или лимиту глубины 3
- **GIVEN** клиент OpenViking с таймаутами по умолчанию (`readTimeout = 2s`, `writeTimeout = 30s`) и ресурсы, вложенные на 5-6 уровней под `viking://resources/`
- **WHEN** вызывается `Client.Tree` или `Client.CheckConsistency`
- **THEN** `Client.Tree` запрашивает глубокий обход (`level_limit >= 16`, `node_limit >= 10000`), а оба метода `Tree` и `CheckConsistency` используют `scanTimeout()` вместо падения на `2s`

### Requirement: Защита от усеченного дерева (Truncated-Tree Guard) в OpenViking Watchdog
`Watchdog.findMissingMaterials` SHALL нормализовать URI ресурсов (обрезая завершающие слэши) и MUST NOT запускать слепую массовую перепубликацию всех материалов, если `Browser.Tree` возвращает только записи каталогов (`dirCount > 0`) при нуле листовых файлов. В этом случае `findMissingMaterials` SHALL попытаться вызвать `Browser.Glob` и выполнить зондирование через `Browser.Stat`; если проверенный материал уже существует в OpenViking, хотя листовые записи не были перечислены, `findMissingMaterials` MUST вернуть ошибку инспекции вместо пометки всех материалов как отсутствующих.

#### Scenario: Усеченное дерево только из каталогов не вызывает массовую перепубликацию при наличии ресурсов
- **GIVEN** 3 активных материала в PostgreSQL, которые уже существуют в OpenViking (`Stat` успешен), при этом `Browser.Tree` возвращает только записи каталогов (0 листовых файлов), а `Browser.Glob` возвращает пустой список
- **WHEN** выполняется `Watchdog.RunOnce`
- **THEN** `Watchdog` фиксирует ошибку инспекции `degraded` и публикует `0` ресурсов вместо массовой перепубликации всех материалов

#### Scenario: Действительно пустой OpenViking продолжает нормально восстанавливаться
- **GIVEN** активные материалы в PostgreSQL, для которых `Browser.Tree` возвращает пусто (или только пустые каталоги), `Browser.Glob` возвращает пусто, а `Browser.Stat` возвращает `ErrNotFound`
- **WHEN** выполняется `Watchdog.RunOnce`
- **THEN** `Watchdog` корректно определяет материалы как отсутствующие и перепубликует их в штатном режиме

### Requirement: Progressive monotonic tier degradation in four-layer ContextPack budgets
When an item's `BodyText` exceeds the remaining quota of its layer in `ApplyLayeredBudget` / `fillLayer` (`internal/contextpack/layered_budget.go`), the system SHALL attempt monotonic progressive degradation before skipping:
- If `BodyText` is non-empty and `len(BodyText) <= remaining`, keep the item unchanged.
- Otherwise, if the item's `Tier` is NOT `"l0"` (case-insensitive) and `Overview` is non-empty with `len(Overview) <= remaining`, replace `BodyText` with `Overview`, set `Tier = "l1"`, and set `Truncated = false`.
- Otherwise, if `Abstract` is non-empty and `len(Abstract) <= remaining`, replace `BodyText` with `Abstract`, set `Tier = "l0"`, and set `Truncated = false`.
- Otherwise, if `remaining >= 128`, truncate the most compact eligible representation via UTF-8 safe `truncateUTF8` (`Abstract` with `Tier = "l0"`, else `Overview` with `Tier = "l1"` only when initial `Tier` is not `"l0"`, else `BodyText` keeping `Tier` or defaulting empty `Tier` to `"l2"`) and set `Truncated = true`.
- Otherwise (`remaining < 128` or no non-empty text), omit the item.

`fillLayer` MUST NEVER upgrade an `"l0"` item to `"l1"`. After `ApplyLayeredBudget`, `Assemble` (`internal/contextpack/pack.go`) MUST recompute `Response.TotalBytes` and `Response.TierCounts` from the post-degradation materials.

#### Scenario: Oversized L2 material degrades cleanly to L1 Overview within layer quota
- **GIVEN** an L2 material whose `BodyText` exceeds the remaining layer budget while its `Overview` fits within the remaining budget
- **WHEN** `ApplyLayeredBudget` packs the layer
- **THEN** the item is included with `BodyText == Overview`, `Tier == "l1"`, `Truncated == false`, and layer usage equals `len(Overview)`

#### Scenario: Material exceeding L1 Overview degrades to L0 Abstract or UTF-8 truncated body when remaining is at least 128 bytes
- **GIVEN** an L2 material whose `BodyText` and `Overview` both exceed the remaining layer budget
- **WHEN** `ApplyLayeredBudget` runs with a fitting `Abstract`, and then with multi-byte UTF-8 text exceeding a remaining budget `>= 128` bytes
- **THEN** the first item degrades cleanly to `Tier == "l0"` with `BodyText == Abstract` and `Truncated == false`
- **AND** the second item is truncated to valid UTF-8 (`utf8.ValidString == true`) within the remaining byte limit with `Truncated == true`

#### Scenario: L0 material never upgrades to L1 Overview during layered budget degradation
- **GIVEN** an item with `Tier == "l0"` whose `Overview` is shorter than `Abstract` or whose `Abstract` is empty while `BodyText` exceeds the remaining budget `>= 128` bytes
- **WHEN** `ApplyLayeredBudget` fits the item into the layer
- **THEN** the item retains `Tier == "l0"` (using `Abstract` or UTF-8 truncated `BodyText`) and NEVER upgrades to `Tier == "l1"`

#### Scenario: Oversized material is skipped when remaining layer budget is below 128 bytes
- **GIVEN** a material whose `BodyText`, `Overview`, and `Abstract` all exceed the remaining layer budget, and remaining budget is less than 128 bytes
- **WHEN** `ApplyLayeredBudget` packs the layer
- **THEN** the item is omitted and layer usage remains unchanged

### Requirement: Hybrid retrieval reason and per-channel canonical URI RRF deduplication
When `Assemble` (`internal/contextpack/pack.go`) emits ranked retrieval materials, it MUST set `MaterialItem.Reason` to `"hybrid"` whenever a candidate matched both Postgres FTS and OpenViking semantic retrieval (`hasFTS && hasSem`), `"semantic"` when matched only semantically, and `"fts"` when matched only by FTS.

In both `Assemble` (`internal/contextpack/pack.go`) and `HybridSearch` (`internal/contextpack/search.go`), FTS hits and semantic hits (including `.abstract.md` and `.overview.md` directory sidecars resolved via `byDir`) MUST be deduplicated per canonical `VikingURI` per retrieval channel before RRF accumulation (`1/(60+rank+1)`), so each canonical `VikingURI` receives at most one FTS contribution and at most one semantic contribution from its earliest rank in that channel.

#### Scenario: Assemble assigns hybrid reason when a material hits both FTS and semantic channels
- **GIVEN** a material indexed in PostgreSQL that matches both FTS for the query and a semantic hit from OpenViking
- **WHEN** `contextpack.Assemble` runs for that query
- **THEN** the returned `MaterialItem` has `Reason == "hybrid"`

#### Scenario: Duplicate semantic direct and sidecar hits do not double-boost RRF score
- **GIVEN** OpenViking semantic results returning both a document's direct `VikingURI` and a `.abstract.md` or `.overview.md` sidecar resolving to that same document
- **WHEN** `contextpack.Assemble` and `contextpack.HybridSearch` compute RRF scores
- **THEN** the canonical document receives only a single semantic RRF increment from its earliest rank rather than summing duplicate channel hits

### Requirement: Hardened ProjectScopedTargetURIs validation and unified post-retrieval filtering
`ProjectScopedTargetURIs` (`internal/contextpack/layered_budget.go`) MUST sanitize `projectID` by rejecting multi-segment values containing `/` and values containing ASCII control characters (`< 0x20` or `0x7f`) or invalid URIs, falling back to `openviking.ProjectPrefixURI("default")`. For every requested target URI, `ProjectScopedTargetURIs` MUST reject empty strings, ASCII control characters (without trimming tabs or newlines), `//`-suffixed URIs, any URI failing `openviking.ValidateResourceURI` (including `..`, `.`, `%2e%2e`, backslashes, and non-resource roots), and any URI outside the active project prefix; if no requested URI passes validation, it MUST return `[]string{prefix}`.

Both `Assemble` (`internal/contextpack/pack.go`) and `HybridSearch` (`internal/contextpack/search.go`) MUST pass that exact validated/fallback target URI slice to BOTH `ScopedSearcher.FindScoped` AND post-retrieval `matchesTargetURIs` filtering.

#### Scenario: ProjectScopedTargetURIs rejects traversal, control characters, malformed URIs, and multi-segment projectIDs
- **GIVEN** `projectID = "payments"` with requested URIs mixing traversal (`../`, `%2e%2e`), backslashes, double slashes, ASCII control characters (`\x07`, `\t`, `\x7f`), out-of-scope URIs, and one valid project URI, plus malformed `projectID` values (`"../evil"`, `"payments/other"`, `"pay\tments"`)
- **WHEN** `ProjectScopedTargetURIs` evaluates each input
- **THEN** only the validated in-project URI survives in the mixed list, an all-invalid list falls back to `["viking://resources/projects/payments/"]`, and invalid `projectID` values fall back to `["viking://resources/projects/default/"]`

#### Scenario: Assemble and HybridSearch apply unified fallback target URIs to both FindScoped and post-retrieval filtering
- **GIVEN** materials in `proj-safe` and `proj-other`, and a request for `ProjectID: "proj-safe"` whose only requested target URI is a traversal URI `viking://resources/projects/proj-safe/../proj-other/repos/org/api/docs/secret.md`
- **WHEN** `contextpack.Assemble` and `contextpack.HybridSearch` execute
- **THEN** `ScopedSearcher.FindScoped` receives `["viking://resources/projects/proj-safe/"]`
- **AND** post-retrieval `matchesTargetURIs` uses the same fallback prefix so the valid `proj-safe` material is returned while `proj-other` is excluded

### Requirement: ADR relevance selection parity and strict byte budget accounting
`Assemble` (`internal/contextpack/pack.go`) MUST preserve `selectRelevantADRs` prioritization (`TicketKey` -> `C4Ref`/`C4Refs` + spec/repo structured and bare fallback -> query-filtered project/repo -> unscoped project/repo fallback), including resolving missing `TicketKey` and `ProjectID` via `repo.GetTask` when `TaskID` is provided.

`Assemble` MUST account for every returned ADR's byte size (`len(adr.Title) + len(adr.BodyMD)`) against `remaining = maxBytes - Response.TotalBytes` and add those bytes to `Response.TotalBytes`:
- If `len(adr.Title) + len(adr.BodyMD) <= remaining`, include the ADR in full.
- Else if `len(adr.Title) <= remaining` and `remaining - len(adr.Title) >= 128`, truncate `adr.BodyMD` via UTF-8 safe `truncateUTF8(adr.BodyMD, remaining - len(adr.Title))` and include it.
- Otherwise, omit the ADR so `Response.TotalBytes <= maxBytes` always holds and `Response.TotalBytes` equals the exact sum of `ArchitectureOverview`, `Materials`, and `ADRs`.

#### Scenario: Assemble preserves TicketKey, C4Ref, and GetTask fallback ADR matching under project isolation
- **GIVEN** a task with `TicketKey` and `ProjectKey`, accepted ADRs matched by `TicketKey`, structured `C4Ref`, and bare legacy spec slug in the same project, plus a cross-project ADR with the same `TicketKey` and `C4Ref`
- **WHEN** `contextpack.Assemble` runs with `TaskID`, `ProjectID`, `RepoName`, `SpecSlug`, and `C4Ref`
- **THEN** all three same-project ADRs are returned in `Response.ADRs` and the cross-project ADR is excluded

#### Scenario: Assemble accounts for ADR bytes and truncates or omits oversized ADR bodies within maxBytes
- **GIVEN** a project repository with materials and multiple ADRs whose combined multi-byte UTF-8 `BodyMD` exceeds `MaxBytes`
- **WHEN** `contextpack.Assemble` runs with a medium `MaxBytes` and then with a tight `MaxBytes` leaving less than `len(Title) + 128` bytes
- **THEN** `Response.TotalBytes <= MaxBytes` always holds and equals `len(ArchitectureOverview) + sum(len(m.BodyText)) + sum(len(a.Title) + len(a.BodyMD))`
- **AND** truncated ADR bodies are valid UTF-8, while ADRs that cannot fit `len(Title) + 128` bytes are omitted

### Requirement: Strict project-isolated C4 L1 ArchitectureOverview reservation in L0
When `projectID` is non-empty, `buildC4L1ArchitectureOverview` / `repoMatchesProject` (`internal/contextpack/pack_arch_l1.go`) MUST include a repository only if `rec.ProjectID` equals `projectID` (case-insensitively) when `rec.ProjectID` is non-empty, or if `rec.ProjectID` is empty and `rec.RepoID` starts with `<projectID>/` (case-insensitively). `repoMatchesProject` MUST NOT bypass `ProjectID` isolation solely because `repoName` matches `rec.RepoID`. When a matching project-scoped repository exists, `Assemble` MUST reserve its C4 L1 `ArchitectureOverview` within the L0 budget quota.

#### Scenario: Project-scoped repository reserves C4 L1 ArchitectureOverview in L0
- **GIVEN** a repository `org/payments` registered with `ProjectID: "proj-pay"` along with an ADR and materials in `proj-pay`
- **WHEN** `contextpack.Assemble` runs with `ProjectID: "proj-pay"`, `RepoName: "org/payments"`, `Phase: "implement"`, and `PathScopes`
- **THEN** `Response.ArchitectureOverview` is reserved in L0 and contains `org/payments`

#### Scenario: Cross-project repository is excluded from C4 L1 ArchitectureOverview even when RepoName matches
- **GIVEN** a repository `org/payments` whose stored `ProjectID` is `"org"` (derived or explicit) rather than `"proj-pay"`
- **WHEN** `contextpack.Assemble` runs with `ProjectID: "proj-pay"` and `RepoName: "org/payments"`
- **THEN** `Response.ArchitectureOverview` does NOT include `org/payments`
