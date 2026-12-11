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

### Requirement: Canonical Project ID Resolution
The system MUST resolve a repository's `project_id` deterministically via `openspec.ResolveProjectID(cfg, arch, repoID)` using the precedence order: `openspec/config.yaml` (`project_id`), then `openspec/architecture.yaml` (`project_id`), then `lower(split_part(repo_id, '/', 1))`, and finally `"default"`.

#### Scenario: Config project_id takes highest precedence
- **GIVEN** `openspec/config.yaml` sets `project_id: "Payments"` and `openspec/architecture.yaml` sets `project_id: "Platform"` for `repo_id: "acme/billing-api"`
- **WHEN** `openspec.ResolveProjectID(cfg, arch, repoID)` is called
- **THEN** it returns `"payments"`

#### Scenario: Architecture project_id is used when config omits it
- **GIVEN** `openspec/config.yaml` has no `project_id` and `openspec/architecture.yaml` sets `project_id: "CorePlatform"` for `repo_id: "acme/billing-api"`
- **WHEN** `openspec.ResolveProjectID(cfg, arch, repoID)` is called
- **THEN** it returns `"coreplatform"`

#### Scenario: Repo namespace fallback when configs omit project_id
- **GIVEN** neither `openspec/config.yaml` nor `openspec/architecture.yaml` sets `project_id` and `repo_id` is `"AlfaOrg/checkout-service"`
- **WHEN** `openspec.ResolveProjectID(cfg, arch, repoID)` is called
- **THEN** it returns `"alfaorg"`

#### Scenario: Default fallback when repo_id has no namespace
- **GIVEN** neither config sets `project_id` and `repo_id` is `"standalone-repo"` without a slash
- **WHEN** `openspec.ResolveProjectID(cfg, arch, repoID)` is called
- **THEN** it returns `"default"`

### Requirement: Repository Roles and Archive/Ignore Path Filtering
`openspec/config.yaml` MUST support `repo_role` with allowed values `service`, `architecture`, and `analytics` (defaulting to `service`), as well as configurable `archive_paths` and `ignore_paths` glob lists. Files matching `archive_paths` or `ignore_paths` MUST be excluded from C4/C3 extraction and active `ContextPack` retrieval. For `analytics` repositories, files under `<TICKET-KEY>/...` MUST be bound to `ticket_key` for Layer 3 task evidence, and files under `Inbox/` MUST be classified with `trust_level = external_evidence`.

#### Scenario: Archived notes are excluded from C4/C3 and active ContextPack
- **GIVEN** an `analytics` repository configures `archive_paths: ["notes/архив/**"]`
- **WHEN** C4/C3 extraction or active `ContextPack` indexing runs on `notes/архив/2025/old-spec.md`
- **THEN** the file is excluded from C4/C3 graphs and is not included in active `ContextPack` results

#### Scenario: Analytics ticket folder binds to Layer 3 task evidence
- **GIVEN** a repository with `repo_role: analytics` contains `PROJ-421/analysis.md`
- **WHEN** the repository is indexed
- **THEN** the material is associated with `ticket_key = "PROJ-421"`, assigned `trust_level = task_evidence`, and eligible for Layer 3 of `ContextPack`

#### Scenario: Analytics Inbox folder is classified as external evidence
- **GIVEN** a repository with `repo_role: analytics` contains `Inbox/vendor-notes.md`
- **WHEN** the repository is indexed
- **THEN** the material is assigned `trust_level = external_evidence`

### Requirement: Backward-Compatible Schema Migration and Trust Levels
A Goose SQL migration MUST add `project_id`, `repo_id`, and `trust_level` (constrained to `CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence'))`) across `repositories`, `materials`, `specs`, and `sources` as applicable, with deterministic SQL backfill for existing rows so no legacy data is lost or rejected.

#### Scenario: Existing rows are backfilled without data loss
- **GIVEN** a PostgreSQL 17 database containing pre-migration rows in `repositories`, `materials`, `specs`, and `sources`
- **WHEN** the Goose migration runs
- **THEN** every existing row receives a non-null `project_id` derived from its repository or `lower(split_part(repo_id, '/', 1))` (or `'default'`) and a valid `trust_level` in `('canonical', 'task_evidence', 'external_evidence')`

#### Scenario: Invalid trust_level is rejected by database constraint
- **GIVEN** the migration has been applied
- **WHEN** a caller attempts to insert a row into `materials` with `trust_level = 'untrusted'`
- **THEN** PostgreSQL rejects the statement with a check constraint violation

### Requirement: Unified OpenViking URIs and Provenance Normalization
All OpenViking resource URIs managed by the control plane MUST follow the unified project-scoped hierarchy:
- `viking://resources/projects/<project_id>/platform/...`
- `viking://resources/projects/<project_id>/repos/<repo_id>/specs/<slug>/...`
- `viking://resources/projects/<project_id>/repos/<repo_id>/docs/...`
- `viking://resources/projects/<project_id>/external/<source_kind>/...`

Provenance metadata MUST consistently populate `repo_id` alongside `provenance["repo"]`, and `extractRepoFromPath` MUST extract two-segment `org/repo` identifiers accurately.

#### Scenario: Spec upload uses unified project and org/repo URI
- **GIVEN** a spec with slug `"checkout-flow"` in repository `"acme/payments-api"` resolved to `project_id = "payments"`
- **WHEN** the control plane constructs its OpenViking URI
- **THEN** the URI starts with `viking://resources/projects/payments/repos/acme/payments-api/specs/checkout-flow/`

#### Scenario: extractRepoFromPath preserves org/repo
- **GIVEN** a unified URI `viking://resources/projects/payments/repos/acme/payments-api/docs/runbook.md`
- **WHEN** `extractRepoFromPath` parses the URI
- **THEN** it returns `"acme/payments-api"`

#### Scenario: Provenance repo and repo_id remain consistent
- **GIVEN** a material ingested from repository `"acme/payments-api"`
- **WHEN** provenance metadata is written and read back during retrieval
- **THEN** `repo_id` and `provenance["repo"]` both resolve to `"acme/payments-api"`

### Requirement: Four-Layer ContextPack Assembly with Quotas and Trust Priority
`ContextPack` assembly MUST partition its token budget into four layers with hard upper bounds: `L0 <= 15%`, `L1 <= 20%`, `L2 <= 45%`, and `L3 <= 20%`. `L0` MUST reserve space for `ArchitectureOverview`. `L1` graph traversal MUST use a `visited` set with `depth=1` strictly within the active `project_id`. `FindScoped` MUST restrict `TargetURIs` strictly to `viking://resources/projects/<project_id>/...`. `uShapePriority` MUST rank items by trust level `canonical > task_evidence > external_evidence`.

#### Scenario: Layer quotas and ArchitectureOverview reservation are enforced
- **GIVEN** a `ContextPack` request with a fixed token budget and abundant candidates in all four layers
- **WHEN** the pack is assembled
- **THEN** `L0` includes `ArchitectureOverview` within `<= 15%` of the budget, `L1 <= 20%`, `L2 <= 45%`, and `L3 <= 20%`

#### Scenario: L1 traversal prevents cycles and cross-project leakage
- **GIVEN** a graph with a cycle `A -> B -> A` in project `"alpha"` and an edge `A -> C` where `C` belongs to project `"beta"`
- **WHEN** `L1` expansion runs from `A` with `depth=1` in project `"alpha"`
- **THEN** each visited node is included at most once and node `C` from project `"beta"` is excluded

#### Scenario: FindScoped restricts TargetURIs to active project_id
- **GIVEN** an active `project_id` of `"payments"`
- **WHEN** `FindScoped` constructs `TargetURIs` for OpenViking search
- **THEN** every target URI is prefixed with `viking://resources/projects/payments/`

#### Scenario: uShapePriority orders canonical above task_evidence and external_evidence
- **GIVEN** candidate items with trust levels `external_evidence`, `task_evidence`, and `canonical`
- **WHEN** `uShapePriority` ranks the candidates
- **THEN** `canonical` items take priority over `task_evidence` items, which take priority over `external_evidence` items

### Requirement: Two-Level Project and Repo Web UI Scope
`repo_scope.go` MUST represent the active Web UI scope as `ActiveScope{Kind: all | project | repo}` parsed from the `ctx_repo` cookie, supporting `"project:<ns>"` for project scope and `"org/repo"` for repository scope. `SidebarRepoSwitcher` MUST group repositories by `project_id` and expose project-level selection entries.

#### Scenario: Project cookie value resolves to project scope
- **GIVEN** an HTTP request with cookie `ctx_repo=project:payments`
- **WHEN** `repo_scope.go` parses the active scope
- **THEN** it returns `ActiveScope` with `Kind = "project"` and `ProjectID = "payments"`

#### Scenario: Repo cookie value resolves to repo scope
- **GIVEN** an HTTP request with cookie `ctx_repo=acme/payments-api`
- **WHEN** `repo_scope.go` parses the active scope
- **THEN** it returns `ActiveScope` with `Kind = "repo"` and `RepoID = "acme/payments-api"`

#### Scenario: SidebarRepoSwitcher groups repositories by project_id
- **GIVEN** repositories belonging to projects `"payments"` and `"platform"`
- **WHEN** `SidebarRepoSwitcher` renders
- **THEN** repositories are grouped under their respective `project_id` headings with selectable `project:<project_id>` entries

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

### Requirement: TrustLevel classification on ContextPack materials
`contextpack.Assemble` SHALL populate `MaterialItem.TrustLevel` on every assembled material (`canonical` for specs and platform ADRs, `task_evidence` for repo docs, pinned items, and team decisions, `external_evidence` for external sources) so `trustLevelWeight` actively governs U-shaped ordering.

#### Scenario: Canonical specs outrank external evidence in U-shaped ordering
- **GIVEN** a ContextPack with a canonical spec material and an external evidence material
- **WHEN** `contextpack.Assemble` builds the response
- **THEN** the spec material has `TrustLevel == "canonical"` and the external material has `TrustLevel == "external_evidence"`
- **AND** canonical materials receive higher `uShapePriority` than external evidence

### Requirement: Strict project and unified repo scoping in ContextPack and HybridSearch
`contextpack.Assemble` and `contextpack.HybridSearch` SHALL filter active materials (FTS, team decisions, and relations) by `ProjectID` when provided, and SHALL extract repository identifiers using `openviking.ExtractRepoFromPath` supporting both unified (`viking://resources/projects/<project>/repos/<repo>/...`) and legacy (`viking://resources/repos/<repo>/...`) URIs.

#### Scenario: Cross-project materials are excluded when ProjectID is set
- **GIVEN** active materials belonging to `project-a` and `project-b`
- **WHEN** `contextpack.Assemble` or `contextpack.HybridSearch` is called with `ProjectID: "project-a"`
- **THEN** only `project-a` materials are returned in results, team decisions, and relations

### Requirement: Phase-adaptive ranking and layered budget enforcement in Assemble
`contextpack.Assemble` SHALL apply `FilterAndRankCandidates` (using `Phase` and `PathScopes`) to search candidates and `ApplyLayeredBudget` (reserving L0 C4 architecture overview before L1-L3 quotas) while preserving backward compatibility when `ProjectID` and `Phase` are empty.

#### Scenario: Layered budget reserves L0 architecture overview before L1-L3 materials
- **GIVEN** a request with `ProjectID` or `Phase` set and a store containing C4 architecture metadata and materials
- **WHEN** `contextpack.Assemble` runs within `MaxBytes`
- **THEN** `ArchitectureOverview` is reserved within the L0 quota before L1-L3 materials are selected
- **AND** phase and path scopes boost matching candidates during ranking

### Requirement: Relevant ADRs surfaced in ContextPack and synced from Git
`contextpack.Assemble` SHALL include relevant ADRs from `ADRStore.ListADRs` in `Response.ADRs` when `ProjectID` or `RepoName` is specified. `gitsource.Sync` SHALL parse ADR Markdown files using `internal/adrparser` and upsert them into `ADRStore` without affecting repositories that have no ADRs.

#### Scenario: Git sync parses and upserts ADR files into ADRStore
- **GIVEN** a Git repository containing `docs/adr/0001-use-postgres.md`
- **WHEN** `gitsource.Sync` runs against an `ADRStore`-capable repository
- **THEN** the ADR is parsed via `adrparser.ParseBytes` and upserted via `UpsertADR`
- **AND** `contextpack.Assemble` returns the ADR in `Response.ADRs`

### Requirement: MCP repo persistence and phase/project parameters
`sdd_propose_note` SHALL call `CreateProposalForRepo` to persist `repo_id` in `proposals.repo_name`. `decisionMatchesRepo` SHALL use `openviking.ExtractRepoFromPath`. `sdd_get_context_pack` SHALL accept `project_id`, `phase`, and `path_scopes`, and `sdd_search_context` SHALL accept `project_id`.

#### Scenario: sdd_propose_note persists repo_id on the created proposal
- **GIVEN** an authenticated MCP call to `sdd_propose_note` with `repo_id: "org/repo-a"`
- **WHEN** the proposal is created
- **THEN** the stored proposal has `RepoName == "org/repo-a"`

### Requirement: Modular ContextPack Assembly Pipeline

`internal/contextpack` SHALL decompose `Assemble` into focused stage helpers while preserving identical scoring, deduplication, budget enforcement, and U-shaped ordering.

#### Scenario: All existing ContextPack tests pass unchanged
- **GIVEN** the decomposed `pack.go` and `pack_stages.go` in `internal/contextpack/`
- **WHEN** `go test -race ./internal/contextpack/...` is executed
- **THEN** all unit, U-shaped packing, and BM25/OpenViking fallback tests pass with zero regressions.

### Requirement: Idempotent Directory Index Trigger on ResourceBusyError

`Client.EnsureDirectoryIndex` (`internal/openviking`) SHALL treat HTTP `409` (`ResourceBusyError` / `CONFLICT`) responses from `/api/v1/content/ensure_directory_index` as benign (`nil` error) while continuing to return errors on `5xx` or network failures.

#### Scenario: 409 ResourceBusyError returns nil
- **GIVEN** an OpenViking server returning HTTP `409` with `ResourceBusyError` for `/api/v1/content/ensure_directory_index`
- **WHEN** `Client.EnsureDirectoryIndex` is called
- **THEN** it returns `nil`.

#### Scenario: 500 Internal Server Error still fails
- **GIVEN** an OpenViking server returning HTTP `500` for `/api/v1/content/ensure_directory_index`
- **WHEN** `Client.EnsureDirectoryIndex` is called
- **THEN** it returns a non-nil error.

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

MCP tools `sdd_list_adrs` and `sdd_get_adr` (`internal/mcp/server.go`) MUST enforce project isolation, support the `repo_id` alias alongside `repo_name` (preferring explicit `repo_id`, then explicit `repo_name`), and preserve platform ADR accessibility for service-repo agents carrying `X-CTX-Repo-ID`:
- When `sdd_list_adrs` is called with an empty or whitespace-only `project_id`, the handler MUST reject the call with a clear validation error without querying `repo.ListADRs`.
- When `sdd_list_adrs` is called with `scope == "platform"` (`contracts.ADRScopePlatform`) and neither explicit `repo_id` nor `repo_name` is supplied, the handler MUST NOT apply the `X-CTX-Repo-ID` header/context filter (`ADRFilter.RepoName` MUST remain empty) so service-repo agents can list platform ADRs within their `project_id`. If explicit `repo_id` or `repo_name` IS supplied, the handler MUST filter by that explicit repository.
- When `sdd_list_adrs` is called with any other `scope` (empty or `"service"`), the handler MUST apply `effectiveRepoID(ctx, in.RepoID, in.RepoName)` (falling back to `X-CTX-Repo-ID`) alongside the trimmed `project_id`.
- When `sdd_get_adr` is called with a non-empty `id` (`repo.GetADR`):
  - If `project_id` is supplied and does not match `rec.ProjectID` (case-insensitive trimmed comparison), the handler MUST reject with `store.ErrNotFound` without disclosing cross-project ADR existence.
  - If `rec.Scope == contracts.ADRScopePlatform` and `strings.TrimSpace(rec.RepoName) == ""` and no explicit `repo_id` or `repo_name` argument was supplied, the handler MUST NOT reject the ADR solely because `X-CTX-Repo-ID` is set on the request (while still enforcing `project_id`).
  - Otherwise, if an explicit `repo_id`/`repo_name` or header-derived `X-CTX-Repo-ID` is present and does not match `rec.RepoName`, the handler MUST reject with `store.ErrNotFound`.
- When `sdd_get_adr` is called without `id` (lookup by `source_path`), the handler MUST require non-empty trimmed `project_id` and non-empty trimmed `source_path`, returning a validation error if either is missing, and MUST pass resolved `project_id` and `effectiveRepoID(ctx, in.RepoID, in.RepoName)` to `repo.GetADRBySource`.

#### Scenario: sdd_list_adrs rejects empty project_id
- **GIVEN** ADRs exist in `proj-a` and `proj-b`
- **WHEN** an MCP client calls `sdd_list_adrs` with an empty or whitespace-only `project_id`
- **THEN** the tool returns a validation error stating `project_id` is required and returns no ADRs from any project

#### Scenario: sdd_list_adrs allows service-repo agents to list platform ADRs under X-CTX-Repo-ID
- **GIVEN** a `scope=platform` ADR with empty `RepoName` in `proj-a`, a `scope=platform` ADR in `proj-b`, and a service-repo MCP request with `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_list_adrs` with `project_id: "proj-a"`, `scope: "platform"`, and no explicit `repo_name` or `repo_id`
- **THEN** the `proj-a` platform ADR is returned without being filtered out by `X-CTX-Repo-ID`
- **AND** the `proj-b` platform ADR is excluded

#### Scenario: sdd_list_adrs applies X-CTX-Repo-ID for service scope and honors repo_id alias
- **GIVEN** service ADRs exist for `org/repo-a` and `org/repo-b` in `proj-a` and the request carries `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_list_adrs` with `project_id: "proj-a"` and omitted `repo_name`/`repo_id`, and then calls `sdd_list_adrs` with `project_id: "proj-a"` and `repo_id: "org/repo-b"`
- **THEN** the first call returns only `org/repo-a` ADRs and the second call returns only `org/repo-b` ADRs

#### Scenario: sdd_get_adr by id allows platform ADR with empty RepoName under X-CTX-Repo-ID while enforcing project_id
- **GIVEN** a `scope=platform` ADR `adrPlatA` with empty `RepoName` in `proj-a`, a `scope=platform` ADR `adrPlatB` with empty `RepoName` in `proj-b`, and a request carrying `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_get_adr` with `id: adrPlatA.ID, project_id: "proj-a"` and then with `id: adrPlatB.ID, project_id: "proj-a"`
- **THEN** the first call succeeds and returns `adrPlatA`, while the second call is rejected with `store.ErrNotFound`

#### Scenario: sdd_get_adr by id rejects cross-repo service ADR and cross-project ADR
- **GIVEN** a service ADR `adrB` in `(proj-a, org/repo-b)` and an ADR `adrOtherProj` in `(proj-b, org/repo-a)`, and a request carrying `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_get_adr` with `id: adrB.ID, project_id: "proj-a"` or `id: adrOtherProj.ID, project_id: "proj-a"`
- **THEN** both calls return `store.ErrNotFound` without disclosing ADR content

#### Scenario: sdd_get_adr by source_path requires project_id and supports repo_id alias
- **GIVEN** an ADR at `(proj-a, org/repo-b, docs/adr/0001-b.md)` and a request carrying `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_get_adr` with `source_path: "docs/adr/0001-b.md"` and empty `project_id`, and then calls with `project_id: "proj-a"`, `repo_id: "org/repo-b"`, `source_path: "docs/adr/0001-b.md"`
- **THEN** the first call fails with a validation error requiring `project_id`, and the second call returns the `org/repo-b` ADR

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

### Requirement: MCP Limit Clamping, Empty-Slug Validation, and NewHandler Modularization

The MCP server (`internal/mcp/server.go`) MUST bound list limits, validate required spec slugs, and keep handler construction modular:
- When `sdd_list_adrs` or `sdd_list_decisions` is called, the handler MUST normalize `limit` so that values `<= 0` (omitted, zero, or negative) default to `20` and values `> 100` are clamped to `100`.
- When `sdd_get_spec` is called with an empty or whitespace-only `slug`, the handler MUST return a clear validation error without querying the store.
- `NewHandler` in `internal/mcp/server.go` MUST be decomposed into cohesive per-tool registration helpers so every non-test function in `internal/mcp/server.go` remains within the `120 LOC` erosion budget while preserving all registered MCP tool names and contracts.

#### Scenario: sdd_list_adrs and sdd_list_decisions clamp omitted, negative, and oversized limits
- **GIVEN** more than 105 ADRs in `proj-a` and more than 105 team decisions in the store
- **WHEN** a client calls `sdd_list_adrs` and `sdd_list_decisions` with `limit: 0`, `limit: -5`, and `limit: 500`
- **THEN** calls with `limit: 0` and `limit: -5` each return at most 20 items without error, and calls with `limit: 500` return at most 100 items

#### Scenario: sdd_get_spec rejects empty or whitespace-only slug
- **GIVEN** a running MCP handler backed by a store containing specs
- **WHEN** a client calls `sdd_get_spec` with `slug: ""` or `slug: "   "`
- **THEN** the tool returns a validation error indicating `slug` is required

#### Scenario: NewHandler decomposition satisfies 120 LOC non-test function budget
- **GIVEN** the refactored `internal/mcp/server.go` with per-tool registration helpers
- **WHEN** `ctx agent arch check --dir .` evaluates function line-count erosion budgets
- **THEN** `NewHandler` and every other non-test function in `internal/mcp/server.go` are at most 120 LOC and all existing MCP tools remain registered and functional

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
