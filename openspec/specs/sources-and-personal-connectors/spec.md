# Capability: sources-and-personal-connectors

Индексаторы командных источников знаний (Git-репозитории и Confluence Data Center), фоновое планирование синхронизации в River, защищенный локальный архив личных источников (`~/.ctx/sources`), read-only коннекторы Exchange OWA и А-Чат (Express), а также строгая граница изоляции между личными данными и общим командным контекстом.

## Requirements

### Requirement: Индексатор Git-репозиториев и обнаружение OpenSpec
Пакет `internal/sources/git` SHALL синхронизировать Markdown-файлы, соответствующие настроенному `allowlist` (по умолчанию `AGENTS.md`, `README.md`, `docs/`, `openspec/`, `specs/`), на точном `commit_sha` целевой ветки с использованием нативного бинарника `git` через `os/exec` с явными срезами аргументов (без shell-интерполяции). Индексатор MUST определять канонические базовые спецификации `openspec/specs/<capability>/spec.md` (`detectBaselineSpecSlug`), а активные (неархивные) дельты `openspec/changes/<change>/specs/<capability>/spec.md` учитывать только при отсутствии базовой спецификации для `<capability>`, полностью игнорируя `openspec/changes/archive/`. Перед сохранением каждый документ MUST проходить fail-closed сканирование секретов и маскирование PII; чистые материалы атомарно фиксируются в PostgreSQL (`CommitSourceVersion`), публикуются в `viking://resources/specs/<slug>/<file>` или `viking://resources/git/<repo>/<rel>` пакетами с обзорами каталогов, а устаревшие открытые Action Pages `spec_approve` закрываются при выходе новой ревизии спецификации.

#### Scenario: Приоритет базовой спецификации openspec/specs/ и игнорирование архива
- **GIVEN** Git-источник содержит `openspec/specs/action-pages/spec.md`, активное изменение `openspec/changes/feat-x/specs/action-pages/spec.md` и архив `openspec/changes/archive/2026-04-01-old/specs/legacy/spec.md`
- **WHEN** выполняется `gitsource.Sync` на целевом коммите
- **THEN** каноническая запись `openspec/specs/action-pages/spec.md` регистрируется как спецификация `action-pages` по URI `viking://resources/specs/action-pages/spec.md`
- **AND** архивные файлы не регистрируются как активные спецификации

#### Scenario: Fail-closed блокировка секрета при синхронизации Git-источника
- **GIVEN** в разрешенном каталоге `docs/` Git-репозитория присутствует Markdown-файл с секретным ключом и соседний чистый файл
- **WHEN** выполняется `gitsource.Sync`
- **THEN** файл с секретом отклоняется без сохранения в PostgreSQL и без публикации в OpenViking, а в `audit_events` пишется событие `source.ingest` с `decision="deny"` и `RuleID`
- **AND** чистый файл синхронизируется штатно

### Requirement: Индексатор Confluence Data Center с PAT/Basic и кастомным CA
Пакет `internal/sources/confluence` SHALL загружать настроенные страницы (`page_ids`) и пространства (`space_keys`) через REST API v1 Confluence Data Center (`/rest/api/content`), поддерживая аутентификацию `pat` (`Authorization: Bearer`, по умолчанию) и `basic`, а также корпоративные корневые сертификаты CA (`ca_pem_path`, TLS 1.2+). Клиент MUST преобразовывать HTML (`body.view` с fallback на `body.storage`) в GFM Markdown (`html-to-markdown/v2`), извлекать оглавление TOC, выполнять fail-closed сканирование секретов и маскирование PII, сохранять версии в PostgreSQL и публиковать их в `viking://resources/confluence/<space>/<page_id>.md`. При временных сбоях сети или HTTP `4xx`/`5xx` от Confluence индексатор MUST фиксировать ошибку синхронизации и сохранять ранее индексированные снимки материалов без удаления.

#### Scenario: Синхронизация страницы Confluence DC с PAT и пользовательским CA
- **GIVEN** источник `confluence_dc` настроен с внутренним HTTPS URL, `auth_mode="pat"` и валидным `ca_pem_path`
- **WHEN** выполняется `confluence.Sync` для заданной страницы с HTML в `body.view`
- **THEN** страница загружается с заголовком `Authorization: Bearer <PAT>`, конвертируется в чистый Markdown, проходит маскирование PII и проверку секретов
- **AND** сохраняется в PostgreSQL и публикуется в `viking://resources/confluence/<space>/<page_id>.md`

#### Scenario: Сохранение предыдущих снимков при временной недоступности Confluence
- **GIVEN** страница Confluence уже была успешно синхронизирована ранее и присутствует в PostgreSQL
- **WHEN** очередной запуск `confluence.Sync` получает HTTP `503` от Confluence DC
- **THEN** ошибка фиксируется через `RecordSourceSyncResult`, а ранее сохраненная версия материала остается доступной для поиска и Context Pack

### Requirement: Планировщик River и дедупликация фоновой синхронизации
Пакет `internal/jobs` SHALL запускать фоновые воркеры на базе `riverqueue/river` и PostgreSQL 17 (`SyncSourceWorker`, `SyncAllWorker`, `ReconcilePublicationsWorker`) с периодическим интервалом (`SYNC_INTERVAL`, по умолчанию 2 минуты). Постановка задач синхронизации одного источника (`SyncSourceArgs`) MUST использовать уникальность River по аргументам (`ByArgs: true`, окно 30 секунд, до 5 попыток), чтобы параллельные триггеры схлопывались в один проход. После успешной синхронизации Git-источника `RunSourceSyncByName` SHALL вызывать `DetectContractDrift` для обновления флага `drifted` в `repo_dependencies` и генерации дедуплицированных событий `contract_drift_detected`. Конфликты владения URI (`store.ErrOwnershipConflict`) MUST учитываться в сводке без перезаписи чужого ресурса.

#### Scenario: Дедупликация задач синхронизации и проверка дрейфа контрактов
- **GIVEN** настроенный River-клиент и включенный Git-источник в PostgreSQL
- **WHEN** `SyncSourceArgs` для одного и того же `source_name` ставится в очередь повторно в пределах 30 секунд, а затем выполняется воркер
- **THEN** River схлопывает дублирующиеся задачи по аргументам
- **AND** после завершения `gitsource.Sync` вызывается `DetectContractDrift` для выявления расхождений `pinned_sha256`

### Requirement: Защищенный локальный архив личных источников (~/.ctx/sources)
Пакет `internal/sources/localstore` SHALL хранить нормализованные записи личных источников (`owa`, `achat`) локально в помесячных JSONL-файлах (`<root>/<source>/YYYY-MM.jsonl`) в каталоге `$SDD_SOURCES_STATE_DIR` или каноническом `~/.ctx/sources` (с read-fallback на legacy `~/.local/state/sdd-harness/sources`, если канонический каталог еще не создан). Хранилище MUST обеспечивать права доступа `0700` на каталоги и `0600` на файлы архива, детерминированную генерацию `StableID`, дедупликацию по `ID` (с выставлением `edited: true` при изменении заголовка, текста или группы) и обязательное маскирование PII и секретов (`[REDACTED_SECRET]`) через `internal/security` до записи на диск.

#### Scenario: Маскирование секретов, права 0600 и отслеживание правок в localstore
- **GIVEN** открытое локальное хранилище `localstore.Store` во временном или пользовательском каталоге `~/.ctx/sources`
- **WHEN** вызывается `Upsert` для записи с сырым токеном и PII, а затем повторный `Upsert` того же `ID` с обновленным текстом
- **THEN** файл `YYYY-MM.jsonl` создается с правами `0600` и содержит `[REDACTED_SECRET]` вместо исходного секрета
- **AND** повторная запись фиксируется с `Edited == true`, а `Search` и `GetByID` возвращают последнюю редакцию

### Requirement: Read-only коннекторы Exchange OWA и А-Чат (Express)
Пакет `internal/sources/owa` SHALL подключаться к Exchange OWA (`/owa/service.svc`, операции `FindItem` и `GetItem`) в режиме только чтения через нативный `curl --ntlm --noproxy * -K -` с явным срезом аргументов `os/exec`, получая пароль из macOS Keychain (`security find-generic-password`) или `OWA_PASSWORD`, передавая учетные данные строго через `stdin` (никогда в `argv` или логах) и сохраняя cookie-сессию (`X-OWA-CANARY`) в `~/.ctx/owa-cookies.txt` с правами `0600`. Запросы OWA MUST сериализоваться со строгим первым полем `"__type"` в каждом JSON-объекте, короткими именами `FieldURI` (`Subject`, `DateTimeReceived`, `From`, `Body`, `Attachments`) и заголовком `X-Requested-With: XMLHttpRequest`, с автоматическим однократным повтором при HTTP `401`/`440`/`449`. Пакет `internal/sources/achat` SHALL подключаться в режиме только чтения к локальному Chromium DevTools Protocol (порт по умолчанию `9333`) на чистом Go без Node.js, приоритетно выбирая вкладку `type == "page"` по фильтру `ACHAT_URL_FILTER` (по умолчанию `achat24.ru`, с fallback на первую страницу), читая расшифрованные сообщения из Redux store и пропуская чаты с `unread > 0` при `MarkRead == false`.

#### Scenario: Запрос Exchange OWA без утечки учетных данных в argv и с ретраем 401
- **GIVEN** настроенный `owa.Client` с `Login`, паролем и файлом cookie `~/.ctx/owa-cookies.txt`
- **WHEN** вызывается `owa.Client.Recent` и первый ответ OWA возвращает HTTP `401`
- **THEN** клиент повторяет запрос один раз, передавая `user = "..."` исключительно через `stdin` в `curl -K -` (без пароля в `argv`)
- **AND** JSON-тело запроса начинается с `"__type"`, использует короткие `FieldURI` и заголовок `X-Requested-With: XMLHttpRequest`

#### Scenario: Чтение А-Чата через чистый Go CDP с защитой непрочитанных чатов
- **GIVEN** локальный CDP-сервер возвращает вкладку стороннего сайта и вкладку `https://achat24.ru/#/`, а в Redux store есть один прочитанный чат и один чат с `unread == 3`
- **WHEN** вызывается `achat.Client.Since` с `MarkRead == false`
- **THEN** клиент выбирает WebSocket-URL вкладки `achat24.ru`, возвращает сообщения из прочитанного чата
- **AND** чат с `unread == 3` не открывается и попадает в список `Skipped`

### Requirement: Строгая изоляция личных источников от общего командного контекста
Личные источники (`owa`, `achat`) и локальный архив `~/.ctx/sources` MUST быть строго изолированы от общего командного контекста: синхронизация `ctx source sync` и поиск `ctx source search`/`show` MUST выполняться только локально и MUST NOT записывать данные в `viking://resources/` или автоматически отправлять их в `ctx-serve`. Явная передача отдельной записи в командную задачу через `ctx source attach <id> --task <task-id>` MUST выполнять повторное fail-closed сканирование секретов и маскирование PII (`SanitizeForIngestion`) и публиковать заметку `status_note` в `/api/v1/tasks/{id}/messages` с аудиторией `restricted` по умолчанию (расширение до `team` допускается только явным флагом `--audience team` и никогда не обходит governance-слой для `viking://resources/`).

#### Scenario: Блокировка секрета и аудитория restricted по умолчанию в ctx source attach
- **GIVEN** локальный архив `~/.ctx/sources` содержит очищенную запись и запись с невычищенным секретом
- **WHEN** пользователь выполняет `ctx source attach <id> --task <task-id>` без флага `--audience`
- **THEN** для записи с секретом команда завершается ошибкой fail-closed без отправки HTTP-запроса в `ctx-serve`
- **AND** для чистой записи отправляется `POST /api/v1/tasks/{id}/messages` с `kind="status_note"` и `audience="restricted"`, без прямой записи в `viking://resources/`

### Requirement: Read-only коннектор Jira (REST API v2/v3)
Пакет `internal/sources/jira` SHALL предоставлять read-only HTTP-клиент на чистом Go (`net/http`, TLS 1.2+, опциональный кастомный CA), поддерживающий аутентификацию Bearer PAT и Basic Auth, и выполняющий исключительно `GET`-запросы к Jira REST API (`/rest/api/2/issue/{key}` и `/rest/api/2/search?jql=...`, с опциональной версией API `3`) без операций записи в Jira. Загруженные тикеты (ключ, summary, status, description, комментарии) MUST форматироваться в Markdown с явным provenance (`trust_level: external_evidence`, `ticket_key`). Перед использованием в системе содержимое тикета MUST проходить fail-closed проверку секретов и маскирование PII через `security.Scanner.SanitizeForIngestion`; при обнаружении секрета загрузка блокируется с ошибкой `ErrSecretBlocked`. Воркер `internal/jobs/connectors_worker.go` SHALL поддерживать провайдер `jira` в `ConnectorRuntime` и `RunConnectorTriggerIngest`, создавая предложения без прямой записи в `viking://resources/`.

#### Scenario: Успешная загрузка тикета Jira по ключу с Bearer PAT и provenance
- **GIVEN** настроенный `jira.Client` с Bearer PAT и тестовый HTTP-сервер Jira, отвечающий на `GET /rest/api/2/issue/PROJ-123`
- **WHEN** вызывается `jira.IngestIssue` с чистым тикетом и `security.Scanner`
- **THEN** выполняется только `GET`-запрос с заголовком `Authorization: Bearer <PAT>`
- **AND** возвращается `IngestItem` с Markdown, содержащим ключ, summary, status, description, комментарии и provenance (`trust_level: external_evidence`, `ticket_key: PROJ-123`)

#### Scenario: Fail-closed блокировка секрета в тикете Jira
- **GIVEN** тикет Jira содержит секретный ключ в описании или комментарии
- **WHEN** вызывается `jira.IngestIssue` или `jira.IngestJQL` с `security.Scanner`
- **THEN** обработка завершается ошибкой `ErrSecretBlocked` без возврата сырого секрета

#### Scenario: Ошибка HTTP от сервера Jira
- **GIVEN** сервер Jira возвращает HTTP `404` или `500`
- **WHEN** вызывается `jira.Client.GetIssue` или `jira.Client.SearchIssues`
- **THEN** клиент возвращает ошибку с кодом статуса HTTP без утечки учетных данных

### Requirement: Сверка жизненного цикла Git-материалов и спецификаций по полному снимку коммита
При каждом успешном запуске `gitsource.Sync` пакет `internal/sources/git` SHALL формировать множество актуальных путей `presentPaths` (и активных slug спецификаций `baselineSlugs` / `activeSpecSlugs`) из списка файлов целевого коммита (`git ls-tree -r --name-only <commit_sha>`) строго после применения `matchesAllowlist` и проверки `!ignorer.Match` (`.ctxignore`), но до fail-closed сканирования секретов. Если ранее синхронизированный активный материал данного `source_id` отсутствует в `presentPaths` (файл удален из коммита, исключен правилом `.ctxignore` или выведен из `allowlist`), индексатор MUST отозвать этот материал без физического удаления истории ревизий в PostgreSQL. Если отозванный материал соответствовал спецификации `(repo_name, slug)` и данный `slug` больше не представлен ни одним активным файлом в `presentPaths` этого источника, спецификация MUST быть переведена в статус `superseded`, а открытые Action Pages `spec_approve` для `(repo_name, slug)` MUST быть закрыты без затрагивания других репозиториев с тем же `slug`. Индексатор MUST NOT отзывать материал или переводить спецификацию в `superseded` из-за блокировки fail-closed сканером секретов, пока файл присутствует в `presentPaths`.

#### Scenario: Отзыв материала и перевод спецификации в superseded при удалении файла из Git
- **GIVEN** Git-источник ранее синхронизировал `openspec/specs/legacy-cap/spec.md` для репозитория `repo-a`, а в другом репозитории `repo-b` существует открытая Action Page `spec_approve` для одноименного `slug="legacy-cap"`
- **WHEN** в новом коммите `repo-a` файл `openspec/specs/legacy-cap/spec.md` удален и выполняется `gitsource.Sync`
- **THEN** материал `repo-a` отзывается с сохранением истории ревизий, спецификация `(repo-a, legacy-cap)` переходит в статус `superseded`, а открытая `spec_approve` Action Page для `repo-a` закрывается
- **AND** спецификация и открытая Action Page для `(repo-b, legacy-cap)` остаются нетронутыми

#### Scenario: Отзыв материала при исключении через `.ctxignore` или `allowlist` с сохранением файла при блокировке секрета
- **GIVEN** ранее синхронизированные файлы `docs/guide.md`, `openspec/specs/ignored-cap/spec.md` и `openspec/specs/secret-cap/spec.md` все еще присутствуют в дереве целевого коммита Git
- **WHEN** `docs/guide.md` исключается из `allowlist`, `openspec/specs/ignored-cap/spec.md` попадает под закоммиченное правило `.ctxignore`, а в `openspec/specs/secret-cap/spec.md` появляется секретный токен, и выполняется `gitsource.Sync`
- **THEN** `docs/guide.md` и `openspec/specs/ignored-cap/spec.md` не попадают в `presentPaths` и отзываются (`RevokedMaterials == 2`), а спецификация `ignored-cap` переводится в статус `superseded`
- **AND** `openspec/specs/secret-cap/spec.md` остается в `presentPaths`, не отзывается, а в `audit_events` фиксируется fail-closed отказ `source.ingest` с `decision="deny"`

### Requirement: Восстановление возвращённых Git-спецификаций и видимость статуса superseded
При возвращении ранее удалённого файла спецификации в дерево целевого коммита `gitsource.Sync` SHALL обработать файл обычным путём загрузки (проверка `allowlist`, `.ctxignore`, fail-closed сканирование секретов, маскирование PII), восстановить материал и открыть для `superseded` спецификации новую ревизию в статусе `draft` — в том числе если SHA-256 содержимого совпадает с прежней ревизией до отзыва. Согласование (`spec_approve`) отозванной или `superseded` ревизии MUST отклоняться с ошибкой. Страница `/specs` по умолчанию и глобальный поиск Cmd+K MUST скрывать спецификации со статусом `superseded`, тогда как вкладка `/specs?status=superseded` SHALL отображать их статус и метаданные.

#### Scenario: Восстановление удалённой спецификации с тем же SHA-256 открывает новую ревизию draft
- **GIVEN** спецификация `(repo-a, restored-cap)` была переведена в статус `superseded` после удаления `openspec/specs/restored-cap/spec.md`
- **WHEN** в следующем коммите файл `openspec/specs/restored-cap/spec.md` возвращается с тем же содержимым (идентичным SHA-256) и выполняется `gitsource.Sync`
- **THEN** файл проходит fail-closed сканирование секретов и маскирование PII, материал восстанавливается, а для `(repo-a, restored-cap)` создаётся новая ревизия с увеличенным номером в статусе `draft`

#### Scenario: Запрет одобрения superseded ревизии и фильтрация в /specs и Cmd+K
- **GIVEN** спецификация `(repo-a, legacy-cap)` находится в статусе `superseded`
- **WHEN** пользователь пытается одобрить её через `spec_approve`, открывает `/specs`, выполняет поиск через Cmd+K и открывает `/specs?status=superseded`
- **THEN** попытка одобрения `superseded` ревизии отклоняется, запись отсутствует в `/specs` по умолчанию и в результатах Cmd+K
- **AND** на вкладке `/specs?status=superseded` отображаются статус `superseded` и метаданные спецификации

### Requirement: Container Mount Fallback for Git Source LocalPath

When `git.Sync` receives a `Config.LocalPath` that does not exist on the local filesystem (such as a host path registered from outside Docker), it SHALL fall back to `<SDD_REPOS_DIR>/<basename>` (defaulting `SDD_REPOS_DIR` to `/var/lib/sdd/repos`) if that directory exists.

#### Scenario: Missing host path resolves to SDD_REPOS_DIR/<basename>
- **GIVEN** `SDD_REPOS_DIR` pointing to a temp directory containing `sdd-harness/`
- **WHEN** `resolveGitSourceLocalPath("/nonexistent/host/path/sdd-harness")` is called
- **THEN** it returns `<SDD_REPOS_DIR>/sdd-harness`.

#### Scenario: Existing local path is returned unchanged
- **GIVEN** an existing directory `/tmp/.../my-repo`
- **WHEN** `resolveGitSourceLocalPath` is called with that path
- **THEN** it returns the exact original path without consulting `SDD_REPOS_DIR`.

### Requirement: UTF-8 Unquoted Path Listing in Git Source Sync and Dry-Run

`gitsource.Sync` and `gitsource.DryRun` SHALL invoke `git -c core.quotepath=false ls-tree -r --name-only` so non-ASCII (including Cyrillic) Markdown and ADR file paths are listed and indexed without octal escaping.

#### Scenario: Cyrillic ADR filename is discovered by DryRun
- **GIVEN** a git repository containing `adr/001 ADR Тестовое решение.md` committed on `main`
- **WHEN** `gitsource.DryRun` is called with allowlist `["adr/"]`
- **THEN** `adr/001 ADR Тестовое решение.md` is included in `ToIndex` with zero errors.

### Requirement: RFC-3986 Safe viking:// URI Construction in Git Sync

`gitsource.Sync` and `gitsource.DryRun` SHALL percent-encode each `/`-separated path segment (`url.PathEscape`) when constructing `viking://` resource URIs so filenames with spaces or Cyrillic characters do not trigger `HTTP 400 INVALID_ARGUMENT` in OpenViking.

#### Scenario: Filename with spaces and Cyrillic produces valid escaped VikingURI
- **GIVEN** a committed file `adr/001 ADR Тестовое решение.md`
- **WHEN** `gitsource.DryRun` builds its `VikingURI`
- **THEN** the resulting `VikingURI` contains no raw spaces and preserves `/` segment separators.

### Requirement: OpenViking batch resource publishing compatibility

`openviking.Client.BatchPutResources` MUST resolve `root_uri="viking://resources"` to each operation group's first subdirectory under `viking://resources/` (and ensure that directory exists) before invoking `sdk.BatchWrite`, so OpenViking `_validate_batch_root` accepts the request.

#### Scenario: BatchPutResources resolves top-level resources root to subdirectory root

- **GIVEN** a `BatchResource` with URI `viking://resources/architecture/adr/ADR-0001.md`
- **WHEN** `Client.BatchPutResources` is called with `rootURI = "viking://resources"`
- **THEN** `Client.BatchPutResources` ensures `viking://resources/architecture` exists and sends `root_uri: "viking://resources/architecture"` in `POST /api/v1/content/batch-write`
- **AND** `BatchPutResources` returns `nil` on HTTP 200

### Requirement: Fail-Closed Secret Scanning and PII Redaction for Connector Titles
`confluence.Sync` (`internal/sources/confluence/client.go`) and `jobs.RunConnectorTriggerIngest` (`internal/jobs/connectors_worker.go`) MUST pass item titles (`p.Title` and `it.title`) through `scanner.SanitizeForIngestion` and `security.RedactPII` prior to persistence or publication. If a secret is detected in a title, ingestion MUST fail closed by incrementing the blocked-secret counter, recording a `decision="deny"` `AuditEvent` with only the `RuleID` and safe path/key (never the raw title), and skipping persistence/publication. When no secret is found, only the PII-redacted title SHALL be stored in materials, proposals, events, directory overviews, and OpenViking publication batches.

#### Scenario: Confluence page title PII is redacted and secret in title is blocked fail-closed
- **GIVEN** Confluence DC returns one page whose title contains a personal email address and a Russian phone number, and a second page whose title contains a private key or bearer credential
- **WHEN** `confluence.Sync` executes with an active `security.Scanner`
- **THEN** the first page is stored and published with `[REDACTED:EMAIL]` and `[REDACTED:PHONE]` in `Material.Title`, `EventSummary`, `DirectoryEntry.Title`, and `BatchResource.Title` (without raw PII)
- **AND** the second page is blocked fail-closed with `BlockedSecret == 1`, a `deny` audit event, and zero persisted material or OpenViking write

#### Scenario: Connector trigger ingest redacts PII and blocks secrets in proposal titles
- **GIVEN** `RunConnectorTriggerIngest` receives one item with an email address in `it.title` and one item with a secret token in `it.title` (and clean markdown bodies)
- **WHEN** `RunConnectorTriggerIngest` processes both items
- **THEN** the first item creates a proposal whose title contains `[REDACTED:EMAIL]` and no raw email
- **AND** the second item is blocked fail-closed (`BlockedSecrets == 1`), emits a `connector.ingest` `deny` audit event, and does not create a proposal

### Requirement: Unique Job Deduplication for Scheduled `SyncAllArgs`
`jobs.SyncAllArgs` (`internal/jobs/sync_worker.go`) SHALL implement `InsertOpts() river.InsertOpts` with `UniqueOpts` (`ByPeriod > 0`) and bounded `MaxAttempts`, ensuring concurrent or multi-replica scheduled `source_sync_all` enqueues collapse cleanly in River.

#### Scenario: `SyncAllArgs` defines River uniqueness window
- **GIVEN** `jobs.SyncAllArgs{}`
- **WHEN** `InsertOpts()` is called on `SyncAllArgs`
- **THEN** the returned `river.InsertOpts` specifies `UniqueOpts.ByPeriod > 0` and `MaxAttempts > 0`
