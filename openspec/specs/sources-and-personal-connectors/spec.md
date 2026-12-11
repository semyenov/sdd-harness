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
Пакет `internal/sources/confluence` SHALL загружать настроенные страницы (`page_ids`) и пространства (`space_keys`) через REST API v1 Confluence Data Center (`/rest/api/content`), поддерживая аутентификацию `pat` (`Authorization: Bearer`, по умолчанию) и `basic`, корпоративные корневые сертификаты CA (`ca_pem_path`, TLS 1.2+), пагинацию пространств по `_links.next` и ограниченный retry/backoff при ответах HTTP `429` и `503`. Клиент MUST преобразовывать HTML (`body.view` с fallback на `body.storage`) в GFM Markdown (`html-to-markdown/v2`), извлекать оглавление TOC, выполнять fail-closed сканирование секретов и маскирование PII, сохранять версии в PostgreSQL и публиковать отложенные намерения в `viking://resources/confluence/<space>/<page_id>.md` через общий механизм `sources.PublishPendingIntents`. При исчерпании повторных попыток или неповторяемых ошибках HTTP `4xx`/`5xx` от Confluence индексатор MUST фиксировать санитизированную ошибку синхронизации и сохранять ранее индексированные снимки материалов без удаления.

#### Scenario: Синхронизация страницы Confluence DC с PAT и пользовательским CA
- **GIVEN** источник `confluence_dc` настроен с внутренним HTTPS URL, `auth_mode="pat"` и валидным `ca_pem_path`
- **WHEN** выполняется `confluence.Sync` для заданной страницы с HTML в `body.view`
- **THEN** страница загружается с заголовком `Authorization` в режиме Bearer, конвертируется в чистый Markdown, проходит маскирование PII и проверку секретов
- **AND** сохраняется в PostgreSQL и публикуется в `viking://resources/confluence/<space>/<page_id>.md`

#### Scenario: Сохранение предыдущих снимков при временной недоступности Confluence
- **GIVEN** страница Confluence уже была успешно синхронизирована ранее и присутствует в PostgreSQL
- **WHEN** очередной запуск `confluence.Sync` получает устойчивый HTTP `503` от Confluence DC на всех повторных попытках
- **THEN** ошибка с кодом `HTTP 503` фиксируется через `RecordSourceSyncResult`, а ранее сохраненная версия материала остается доступной для поиска и Context Pack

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
При возвращении ранее удалённого файла спецификации в дерево целевого коммита `gitsource.Sync` SHALL обработать файл обычным путём загрузки (проверка `allowlist`, `.ctxignore`, fail-closed сканирование секретов, маскирование PII), восстановить материал и открыть для `superseded` спецификации новую ревизию в статусе `draft` -- в том числе если SHA-256 содержимого совпадает с прежней ревизией до отзыва. Согласование (`spec_approve`) отозванной или `superseded` ревизии MUST отклоняться с ошибкой. Страница `/specs` по умолчанию и глобальный поиск Cmd+K MUST скрывать спецификации со статусом `superseded`, тогда как вкладка `/specs?status=superseded` SHALL отображать их статус и метаданные.

#### Scenario: Восстановление удалённой спецификации с тем же SHA-256 открывает новую ревизию draft
- **GIVEN** спецификация `(repo-a, restored-cap)` была переведена в статус `superseded` после удаления `openspec/specs/restored-cap/spec.md`
- **WHEN** в следующем коммите файл `openspec/specs/restored-cap/spec.md` возвращается с тем же содержимым (идентичным SHA-256) и выполняется `gitsource.Sync`
- **THEN** файл проходит fail-closed сканирование секретов и маскирование PII, материал восстанавливается, а для `(repo-a, restored-cap)` создаётся новая ревизия с увеличенным номером в статусе `draft`

#### Scenario: Запрет одобрения superseded ревизии и фильтрация в /specs и Cmd+K
- **GIVEN** спецификация `(repo-a, legacy-cap)` находится в статусе `superseded`
- **WHEN** пользователь пытается одобрить её через `spec_approve`, открывает `/specs`, выполняет поиск через Cmd+K и открывает `/specs?status=superseded`
- **THEN** попытка одобрения `superseded` ревизии отклоняется, запись отсутствует в `/specs` по умолчанию и в результатах Cmd+K
- **AND** на вкладке `/specs?status=superseded` отображаются статус `superseded` и метаданные спецификации

### Requirement: Запасной путь монтирования в контейнере для `LocalPath` Git-источника

Когда `git.Sync` получает `Config.LocalPath`, который не существует в локальной файловой системе (например, хостовый путь, зарегистрированный вне Docker), он SHALL использовать запасной путь `<SDD_REPOS_DIR>/<basename>` (где `SDD_REPOS_DIR` по умолчанию равен `/var/lib/sdd/repos`), если такой каталог существует.

#### Scenario: Отсутствующий хостовый путь разрешается в `SDD_REPOS_DIR/<basename>`
- **GIVEN** переменная `SDD_REPOS_DIR` указывает на временный каталог, содержащий `sdd-harness/`
- **WHEN** вызывается `resolveGitSourceLocalPath("/nonexistent/host/path/sdd-harness")`
- **THEN** возвращается `<SDD_REPOS_DIR>/sdd-harness`.

#### Scenario: Существующий локальный путь возвращается без изменений
- **GIVEN** существующий каталог `/tmp/.../my-repo`
- **WHEN** вызывается `resolveGitSourceLocalPath` с этим путем
- **THEN** возвращается точный исходный путь без обращения к `SDD_REPOS_DIR`.

### Requirement: Вывод путей UTF-8 без экранирования при синхронизации и `DryRun` Git-источника

Функции `gitsource.Sync` и `gitsource.DryRun` SHALL вызывать `git -c core.quotepath=false ls-tree -r --name-only`, чтобы пути к Markdown-файлам и ADR с не-ASCII символами (включая кириллицу) перечислялись и индексировались без восьмеричного экранирования.

#### Scenario: Файл ADR с кириллическим именем обнаруживается в `DryRun`
- **GIVEN** Git-репозиторий, содержащий файл `adr/001 ADR Тестовое решение.md`, закоммиченный в ветку `main`
- **WHEN** вызывается `gitsource.DryRun` со списком разрешений `["adr/"]`
- **THEN** файл `adr/001 ADR Тестовое решение.md` включается в `ToIndex` с нулем ошибок.

### Requirement: Безопасное по RFC-3986 формирование `viking://` URI при Git-синхронизации

Функции `gitsource.Sync` и `gitsource.DryRun` SHALL выполнять percent-кодирование каждого сегмента пути, разделенного `/` (`url.PathEscape`), при формировании URI ресурсов `viking://`, чтобы имена файлов с пробелами или кириллицей не вызывали `HTTP 400 INVALID_ARGUMENT` в OpenViking.

#### Scenario: Имя файла с пробелами и кириллицей формирует валидный экранированный `VikingURI`
- **GIVEN** закоммиченный файл `adr/001 ADR Тестовое решение.md`
- **WHEN** `gitsource.DryRun` формирует его `VikingURI`
- **THEN** итоговый `VikingURI` не содержит неэкранированных пробелов и сохраняет разделители сегментов `/`.

### Requirement: Совместимость пакетной публикации ресурсов с OpenViking

Метод `openviking.Client.BatchPutResources` MUST разрешать `root_uri="viking://resources"` в первый подкаталог под `viking://resources/` для каждой группы операций (и гарантировать существование этого каталога) перед вызовом `sdk.BatchWrite`, чтобы проверка OpenViking `_validate_batch_root` принимала запрос.

#### Scenario: `BatchPutResources` разрешает корневой `resources` в корень подкаталога

- **GIVEN** `BatchResource` с URI `viking://resources/architecture/adr/ADR-0001.md`
- **WHEN** вызывается `Client.BatchPutResources` с `rootURI = "viking://resources"`
- **THEN** `Client.BatchPutResources` гарантирует существование `viking://resources/architecture` и отправляет `root_uri: "viking://resources/architecture"` в `POST /api/v1/content/batch-write`
- **AND** `BatchPutResources` возвращает `nil` при HTTP `200`

### Requirement: Fail-closed сканирование секретов и маскирование PII для заголовков коннекторов
Функции `confluence.Sync` (`internal/sources/confluence/client.go`) и `jobs.RunConnectorTriggerIngest` (`internal/jobs/connectors_worker.go`) MUST пропускать заголовки элементов (`p.Title` и `it.title`) через `scanner.SanitizeForIngestion` и `security.RedactPII` до сохранения или публикации. Если в заголовке обнаружен секрет, загрузка MUST завершаться в режиме fail-closed: увеличивать счетчик заблокированных секретов, записывать `AuditEvent` с `decision="deny"`, содержащий только `RuleID` и безопасный путь/ключ (никогда сырой заголовок), и пропускать сохранение и публикацию. Если секрет не обнаружен, в материалах, предложениях, событиях, обзорах каталогов и пакетах публикации OpenViking SHALL сохраняться только заголовок с замаскированным PII.

#### Scenario: В заголовке страницы Confluence маскируется PII, а секрет блокируется fail-closed
- **GIVEN** Confluence DC возвращает одну страницу, заголовок которой содержит личный email-адрес и российский номер телефона, и вторую страницу, заголовок которой содержит приватный ключ или Bearer-учетные данные
- **WHEN** выполняется `confluence.Sync` с активным `security.Scanner`
- **THEN** первая страница сохраняется и публикуется с `[REDACTED:EMAIL]` и `[REDACTED:PHONE]` в `Material.Title`, `EventSummary`, `DirectoryEntry.Title` и `BatchResource.Title` (без сырого PII)
- **AND** вторая страница блокируется в режиме fail-closed с `BlockedSecret == 1`, событием аудита `deny` и нулем записей материала или в OpenViking

#### Scenario: Загрузка по триггеру коннектора маскирует PII и блокирует секреты в заголовках предложений
- **GIVEN** `RunConnectorTriggerIngest` получает один элемент с email-адресом в `it.title` и один элемент с секретным токеном в `it.title` (и чистыми Markdown-телами)
- **WHEN** `RunConnectorTriggerIngest` обрабатывает оба элемента
- **THEN** первый элемент создает предложение, чей заголовок содержит `[REDACTED:EMAIL]` без сырого email
- **AND** второй элемент блокируется в режиме fail-closed (`BlockedSecrets == 1`), создает событие аудита `connector.ingest` с `deny` и не создает предложение

### Requirement: Дедупликация уникальных задач для запланированного `SyncAllArgs`
Тип `jobs.SyncAllArgs` (`internal/jobs/sync_worker.go`) SHALL реализовывать `InsertOpts() river.InsertOpts` с `UniqueOpts` (`ByPeriod > 0`) и ограниченным `MaxAttempts`, гарантируя корректное схлопывание в River конкурентных или многорепличных запланированных постановок `source_sync_all`.

#### Scenario: `SyncAllArgs` задает окно уникальности River
- **GIVEN** экземпляр `jobs.SyncAllArgs{}`
- **WHEN** вызывается `InsertOpts()` на `SyncAllArgs`
- **THEN** возвращенный `river.InsertOpts` задает `UniqueOpts.ByPeriod > 0` и `MaxAttempts > 0`

### Requirement: Пагинация пространств Confluence Data Center с ограничением объема и защитой ссылок
Метод `confluence.Client.FetchSpacePages` SHALL выполнять последовательную пагинацию по `_links.next` для `GET /rest/api/content`, используя ограниченный размер одной HTTP-страницы (`PageSize`, по умолчанию `50`, не более `200`). При `MaxPages <= 0` клиент MUST обойти все доступные страницы пространства до отсутствия `_links.next` или пустого списка `results`; при `MaxPages > 0` клиент MUST вернуть не более `MaxPages` страниц и прекратить дальнейшие запросы по достижении лимита. Разрешение `_links.next` MUST поддерживать `BaseURL` с context-path (не теряя и не дублируя префикс пути), сохранять параметр `expand=body.view,body.storage,version,space` и дедуплицировать повторяющиеся `Page.ID` в рамках прохода. Клиент MUST работать в режиме fail-closed при нарушении инвариантов пагинации: абсолютная ссылка `_links.next` на иной хост или схему относительно `BaseURL` MUST отклоняться ошибкой без отправки HTTP-запроса и заголовка `Authorization`, а повторно встреченный URL `_links.next` MUST прерывать обход ошибкой обнаружения цикла.

#### Scenario: Многостраничная выгрузка пространства через _links.next с context-path и дедупликацией
- **GIVEN** сервер Confluence DC размещен по `BaseURL` с context-path `/confluence` и отдает 3 страницы пространства `ENG` через `_links.next`, причем на стыке второй и третьей страниц один `Page.ID` повторяется из-за конкурентного обновления
- **WHEN** вызывается `FetchSpacePages(ctx, "ENG", 0)` с `PageSize=2`
- **THEN** клиент последовательно запрашивает все 3 страницы по корректно разрешенным URL внутри `/confluence/rest/api/content`
- **AND** возвращает полный набор уникальных страниц пространства без дублей и без усечения

#### Scenario: Ограничение выгрузки пространства явным лимитом MaxPages
- **GIVEN** пространство `DOCS` в Confluence DC содержит 10 страниц, разбитых на порции по 3 элемента с заполненным `_links.next`
- **WHEN** вызывается `FetchSpacePages(ctx, "DOCS", 5)` с `PageSize=3`
- **THEN** клиент выполняет только 2 HTTP-запроса (не запрашивая 3-ю и 4-ю страницы)
- **AND** возвращает ровно 5 страниц

#### Scenario: Fail-closed блокировка междоменной ссылки _links.next без утечки Authorization
- **GIVEN** первая страница ответа `FetchSpacePages` возвращает `_links.next`, указывающий на внешний хост, отличный от `BaseURL`
- **WHEN** выполняется `FetchSpacePages` с настроенным режимом аутентификации `pat` или `basic`
- **THEN** метод завершается ошибкой отклонения недоверенного хоста
- **AND** на внешний хост не выполняется ни одного HTTP-запроса и не передается заголовок `Authorization`

#### Scenario: Прерывание бесконечного цикла при повторяющемся _links.next
- **GIVEN** сервер Confluence DC возвращает непустой список `results` и `_links.next`, совпадающий с уже запрошенным URL
- **WHEN** выполняется `FetchSpacePages`
- **THEN** клиент немедленно прекращает пагинацию и возвращает ошибку обнаружения цикла без зацикливания

### Requirement: Ограниченные повторные попытки и backoff при HTTP 429 и 503 в клиенте Confluence DC
Метод `confluence.Client.doGet` (используемый в `FetchPage` и `FetchSpacePages`) MUST выполнять ограниченные повторные попытки (по умолчанию до 3 повторов сверх начального запроса) при получении HTTP `429 Too Many Requests` или HTTP `503 Service Unavailable`. Если ответ содержит валидный заголовок `Retry-After` (в целых секундах или формате HTTP-date RFC 9110), клиент SHALL выдерживать указанную паузу, ограниченную сверху параметром `MaxBackoff`; при отсутствии или некорректном значении `Retry-After` клиент MUST использовать экспоненциальный backoff с ограниченным джиттером. Перед каждой повторной попыткой тело предыдущего ответа MUST быть закрыто для переиспользования соединений. Неповторяемые коды `4xx` (`400`, `401`, `403`, `404`) MUST завершаться ошибкой на первой попытке без повторов. При отмене контекста (`ctx.Done()`) во время ожидания backoff клиент MUST немедленно прервать ожидание, освободить таймер и вернуть `ctx.Err()`. Тексты ошибок MUST NOT содержать сырые учетные данные Confluence или сырое тело ответа.

#### Scenario: Восстановление после временных HTTP 429 с Retry-After и HTTP 503
- **GIVEN** сервер Confluence DC отвечает на первый запрос HTTP `429` с заголовком `Retry-After`, на второй запрос HTTP `503` без `Retry-After`, а на третий запрос возвращает HTTP `200` с валидным JSON страницы
- **WHEN** вызывается `FetchPage` или `FetchSpacePages` в рамках `confluence.Sync`
- **THEN** клиент выполняет 3 попытки с учетом `Retry-After` и backoff и успешно возвращает страницу
- **AND** синхронизация завершается без ошибки и сохраняет материал в PostgreSQL

#### Scenario: Немедленный отказ без ретраев при HTTP 401 и 404
- **GIVEN** сервер Confluence DC возвращает HTTP `401` или HTTP `404`
- **WHEN** вызывается `FetchPage` или `FetchSpacePages`
- **THEN** выполняется ровно 1 HTTP-запрос без повторных попыток
- **AND** возвращается санитизированная ошибка с кодом HTTP статуса без раскрытия учетных данных

#### Scenario: Немедленное прерывание backoff при отмене контекста
- **GIVEN** сервер Confluence DC возвращает HTTP `429` с длительной задержкой `Retry-After`
- **WHEN** переданный `context.Context` отменяется во время ожидания перед следующей попыткой
- **THEN** `doGet` немедленно завершается с `context.Canceled` (или `context.DeadlineExceeded`) без выполнения следующей попытки

### Requirement: Общий механизм публикации отложенных намерений OpenViking (PublishPendingIntents)
Пакет `internal/sources` SHALL предоставлять общую функцию `PublishPendingIntents`, используемую индексаторами `internal/sources/git` и `internal/sources/confluence` вместо дублирующихся циклов публикации `pendingPubs`. Если `ov == nil` или список отложенных намерений пуст, `PublishPendingIntents` MUST завершаться без ошибок и без обращений к `store.Repository` и `openviking.Publisher`. Если `ov` реализует `openviking.BatchPublisher`, функция MUST публиковать все намерения одним вызовом `BatchPutResources(ctx, "viking://resources", items)` и помечать каждое намерение как `PublicationConfirmed` при успехе либо все намерения батча как `PublicationDegraded` с санитизированной причиной `"remote publication failed (outcome unknown)"` при сбое. Если `ov` реализует только `openviking.Publisher`, функция MUST публиковать намерения последовательно через `PutResource`, помечая подтвержденные элементы `PublicationConfirmed`; при сбое на элементе `i` функция MUST пометить элемент `i` как `PublicationDegraded`, сохранить подтвержденный статус элементов `0..i-1`, оставить незапущенные элементы `i+1..n-1` в статусе `PublicationPending` для последующего подбора `jobs.ReconcilePendingPublications` и вернуть ошибку вместе с числом успешно опубликованных записей.

#### Scenario: Пакетная публикация намерений в git и confluence через общий PublishPendingIntents
- **GIVEN** `ov` реализует `openviking.BatchPublisher`, а `gitsource.Sync` и `confluence.Sync` зафиксировали новые версии материалов с намерениями в статусе `PublicationPending`
- **WHEN** каждый индексатор вызывает `sources.PublishPendingIntents`
- **THEN** публикация выполняется через `BatchPutResources` с корнем `"viking://resources"`
- **AND** все намерения переходят в статус `PublicationConfirmed`, а возвращенный `PublishResult` отражает фактическое число опубликованных ресурсов и `UsedBatch == true`

#### Scenario: Сбой пакетной публикации переводит все намерения батча в degraded
- **GIVEN** `ov` реализует `openviking.BatchPublisher` и возвращает ошибку из `BatchPutResources` для батча из двух намерений
- **WHEN** вызывается `sources.PublishPendingIntents`
- **THEN** оба намерения в `store.Repository` помечаются статусом `PublicationDegraded` с причиной `"remote publication failed (outcome unknown)"`
- **AND** `PublishPendingIntents` возвращает ошибку, а `jobs.ReconcilePendingPublications` может впоследствии повторно опубликовать и подтвердить эти намерения

#### Scenario: Частичный сбой последовательного fallback сохраняет границы статусов намерений
- **GIVEN** `ov` реализует только `openviking.Publisher` (без `BatchPublisher`), список содержит 3 отложенных намерения, и `PutResource` завершается успешно для 1-го элемента, но возвращает ошибку на 2-м элементе
- **WHEN** вызывается `sources.PublishPendingIntents`
- **THEN** 1-е намерение получает статус `PublicationConfirmed`, 2-е -- `PublicationDegraded`, а 3-е остается `PublicationPending`
- **AND** возвращаются `PublishedCount == 1`, `UsedBatch == false` и ошибка от 2-го элемента

#### Scenario: Пустой список намерений или nil Publisher обрабатываются как no-op
- **GIVEN** `ov == nil` либо список `pending` пуст
- **WHEN** вызывается `sources.PublishPendingIntents`
- **THEN** функция возвращает `PublishResult{PublishedCount: 0}, nil` без вызовов `ov` и без мутаций в `store.Repository`
