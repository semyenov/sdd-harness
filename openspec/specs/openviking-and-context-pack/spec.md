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
