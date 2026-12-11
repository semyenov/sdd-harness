# Capability: team-hub-and-auth

Центральный командный хаб CTX (`cmd/ctx-serve`) объединяет Huma v2 REST API, серверный Web UI на чистом Go, Streamable HTTP MCP, фоновые воркеры River и раздачу клиентских бинарников поверх единого хранилища PostgreSQL 17. Спецификация фиксирует инварианты аутентификации, ролевой модели RBAC, жизненного цикла акторов, fail-closed ACL и контейнерной изоляции OpenViking.

## Requirements

### Requirement: Единый серверный бинарник `cmd/ctx-serve`, Huma v2 OpenAPI и типизированный `hubclient`
Серверный бинарник `cmd/ctx-serve` SHALL объединять в одном процессе Huma v2 REST API (`humachi` + `huma/v2/sse` с OpenAPI 3.1), чистые Go SSR-страницы, Streamable HTTP MCP (`/mcp`), фоновые воркеры River и маршруты дистрибуции клиентского бинарника (`/api/v1/version`, `/install.sh`, `/downloads/{file}`). Загрузка из `/downloads/{file}` MUST ограничиваться строгим allowlist имен артефактов (`checksums.txt`, `ctx-<os>-<arch>`, `ctx-serve-<os>-<arch>`) без path traversal, а скрипт `/install.sh` MUST выполнять fail-closed проверку `SHA-256` перед установкой. Флаг `cmd/ctx-serve --dump-openapi` SHALL детерминированно экспортировать OpenAPI 3.0.3 без подключения к БД или OpenViking для генерации leaf-клиента `internal/hubclient` (`oapi-codegen/v2`) с Bearer-аутентификацией, политикой `http.ErrUseLastResponse`, отсутствием секретов в ошибках и сырой отправкой `audit.v1`.

#### Scenario: Детерминированный экспорт OpenAPI и вызов через `hubclient`
- **GIVEN** в окружении не заданы `DATABASE_URL` и `OPENVIKING_URL`, а `internal/hubclient` сгенерирован из `api/openapi.json`
- **WHEN** выполняется `cmd/ctx-serve --dump-openapi`, а клиент `hubclient.New` вызывает `GetMeWithResponse` и `PostAuditV1BatchRaw` с Bearer-токеном против тестового сервера
- **THEN** `--dump-openapi` завершается с кодом `0` и валидным JSON `"openapi": "3.0.3"`, а `hubclient` передает `Authorization: Bearer <token>`, не следует редиректам и не включает сырой токен в текст ошибок

#### Scenario: Безопасная раздача установщика `/install.sh` и бинарников `/downloads/{file}`
- **GIVEN** `cmd/ctx-serve` запущен с `CTX_DOWNLOADS_DIR`, содержащим `checksums.txt` и `ctx-linux-amd64`
- **WHEN** клиент запрашивает `GET /install.sh`, `GET /downloads/ctx-linux-amd64` и `GET /downloads/../secret.txt`
- **THEN** `/install.sh` возвращает shell-скрипт с проверкой `sha256sum`/`shasum`, `/downloads/ctx-linux-amd64` отдает бинарник со статусом `200 OK`, а запрос с недопустимым именем файла отклоняется со статусом `400 Bad Request`

### Requirement: Хранилище PostgreSQL 17, пул `pgxpool`, миграции Goose, `sqlc`, `LISTEN/NOTIFY` и гибридный поиск
`cmd/ctx-serve` SHALL подключаться к PostgreSQL 17 через `pgxpool.NewWithConfig` с конфигурируемыми лимитами `DB_MAX_CONNS` (по умолчанию `32`), `DB_MIN_CONNS` (по умолчанию `4`, ограничивается `<= MaxConns`), `MaxConnIdleTime=5m` и `HealthCheckPeriod=30s`, никогда не логируя сырой `DATABASE_URL`. При старте `store.RunMigrations` MUST применять SQL-миграции Goose с `goose.WithAllowMissing()` (поддерживая параллельные timestamp-миграции поверх `00001`--`00013`) и миграции River, а доступ к таблицам SHALL использовать типизированные запросы `sqlc` (`internal/store/dbgen`). Постоянный SSE-поток `recovery.v1` (`/api/v1/events`) SHALL использовать `LISTEN/NOTIFY` по каналу `sdd_events` с воспроизведением пропущенных событий по `Last-Event-ID`, а поиск по активным материалам зон `confirmed` и `team` SHALL сочетать PostgreSQL Russian FTS (`plainto_tsquery('russian', ...)`) и `pg_trgm` для точных идентификаторов, исключая материалы со статусами `revoked` и `private`.

#### Scenario: Конфигурация пула, несмежные миграции и гибридный поиск с Russian FTS и `pg_trgm`
- **GIVEN** база PostgreSQL 17 с примененными миграциями `00001`--`00013` и новой timestamp-миграцией, содержащая активные материалы с `RISKINT-168` и русскоязычным текстом, а также отозванный материал `revoked` с тем же ID
- **WHEN** вызываются `buildPoolConfig` (`minConns > maxConns`), `store.RunMigrations` и `GET /api/v1/search?q=RISKINT-168`
- **THEN** `buildPoolConfig` клампит `MinConns <= MaxConns`, `RunMigrations` успешно применяет timestamp-миграцию без ошибки `missing migration`, а поиск возвращает активные материалы с приоритетом точного совпадения ID и исключает `revoked`

#### Scenario: Воспроизведение событий SSE по `Last-Event-ID` и `LISTEN/NOTIFY`
- **GIVEN** в таблице `events` сохранены события `seq 1..12` текущей эпохи потока
- **WHEN** аутентифицированный клиент подключается к `GET /api/v1/events` с заголовками `Recovery-Version: recovery.v1`, `Last-Event-ID: 10` и актуальным `Stream-Epoch`
- **THEN** сервер воспроизводит события `11` и `12` по порядку до перехода в режим живой подписки `LISTEN sdd_events`, а при устаревшем курсоре или чужой эпохе возвращает HTTP `409 Conflict` с `replay_gap`

### Requirement: Ролевая модель RBAC, разделение Principal/Executor и fail-closed ACL до чтения БД
`control-plane` SHALL поддерживать роли акторов `admin`, `member` и `viewer`, запрещая роли `viewer` любые изменяющие запросы (`POST`, `PUT`, `PATCH`, `DELETE`) под `/api/v1/` с HTTP `403 Forbidden`, за исключением `POST /api/v1/context/pack` и `DELETE /api/v1/auth/session`. На каждом запросе к `/api/` и `/mcp` middleware MUST вычислять `ExecutorIdentity` (`human`, `agent`, `system`) отдельно от `Principal`: маршруты `/mcp` и любые Bearer-запросы с непустым `X-Agent-Kind`/`X-Agent-Session` или `X-Executor-Kind != human` MUST трактоваться fail-closed как `agent` (даже при конфликтном `X-Executor-Kind: human`), а cookie-сессии MUST всегда трактоваться как `human`. Все SSR-маршруты MUST проверять аутентификацию строго до чтения данных из БД, все списочные выборки с `EnforceACL=true` MUST применять фильтрацию аудитории (`team`/`restricted`) на уровне SQL до `LIMIT` (отклоняя `restricted` при пустом `ViewerActorID`), а любые клиентские заголовки `X-OpenViking-*` MUST удаляться на входе и заменяться серверной идентичностью проверенного актора.

#### Scenario: Блокировка `viewer` и агентского исполнителя на административных мутациях
- **GIVEN** активные акторы с ролью `viewer` и ролью `admin`, а также запрос с токеном `admin` и конфликтными заголовками `X-Executor-Kind: human` и `X-Agent-Kind: codex`
- **WHEN** `viewer` отправляет `POST /api/v1/tasks`, а агент с токеном `admin` вызывает `POST /api/v1/actors` или `POST /api/v1/specs/{slug}/approve`
- **THEN** оба запроса отклоняются с HTTP `403 Forbidden` без изменения состояния БД

#### Scenario: Fail-closed ACL до чтения БД и защита от спуфинга `X-OpenViking-*`
- **GIVEN** неавторизованный клиент, активный `member` `dev-1` с поддельным заголовком `X-OpenViking-Role: admin` и более 200 новых `restricted`-событий другого актора в `audit_events`
- **WHEN** неавторизованный клиент открывает `/team` или `/pages/{id}`, `dev-1` вызывает `GET /api/v1/audit?limit=10` и поиск в OpenViking, а также выполняется `ListAuditEvents` с `EnforceACL=true` и пустым `ViewerActorID`
- **THEN** SSR-маршруты возвращают форму входа без чтения таблиц, `GET /api/v1/audit` фильтрует чужие `restricted`-записи до `LIMIT`, пустой `ViewerActorID` скрывает все `restricted`-записи, а в OpenViking передаются только серверные `X-OpenViking-User: dev-1` и `X-OpenViking-Role: user`

### Requirement: Браузерные HttpOnly cookie-сессии с защитой от CSRF и Bearer API-аутентификация
`control-plane` SHALL поддерживать два режима аутентификации: заголовки `Authorization: Bearer <token>` / `X-Workspace-Token` для CLI, демона и MCP (с проверкой по `SHA-256` хешу токена активного актора) и серверные браузерные сессии `web_sessions` для Web UI. Эндпоинт `POST /api/v1/auth/session` SHALL принимать токен активного актора только от человеческого исполнителя (`403 Forbidden` для агентов), сохранять в `web_sessions` исключительно `SHA-256` хеш сессионного токена и устанавливать cookie `sdd_session` с флагами `HttpOnly`, `SameSite=Lax`, `Path=/` (и `Secure` при HTTPS или `WEB_SECURE_COOKIES=true`), возвращая `{actor, csrf_token, expires_at}`. Любой изменяющий запрос, аутентифицированный через cookie `sdd_session` (кроме `POST /api/v1/auth/session`), MUST проверять `X-CSRF-Token` (или поле формы `csrf_token`/`_csrf`) константным по времени сравнением и возвращать `403 Forbidden` при ошибке, а `DELETE /api/v1/auth/session` MUST удалять сессию из БД и сбрасывать cookie (`Max-Age=-1`).

#### Scenario: Обмен токена на cookie-сессию, проверка CSRF и отзыв при выходе
- **GIVEN** активный актор `dev-1` с валидным Bearer-токеном
- **WHEN** браузер выполняет `POST /api/v1/auth/session`, затем отправляет `POST /api/v1/tasks` по cookie без `X-CSRF-Token`, затем вызывает `DELETE /api/v1/auth/session` с валидным `X-CSRF-Token` и повторяет `GET /api/v1/me` со старой cookie
- **THEN** вход возвращает `200 OK` с `Set-Cookie: sdd_session=...; HttpOnly; SameSite=Lax`, мутация без CSRF отклоняется с `403 Forbidden`, а после выхода сессия удаляется и повторный `GET /api/v1/me` возвращает `401 Unauthorized`

#### Scenario: Агент не может создать человеческую браузерную сессию
- **GIVEN** валидный Bearer-токен активного актора и заголовок `X-Agent-Kind: agy`
- **WHEN** выполняется `POST /api/v1/auth/session`
- **THEN** сервер отклоняет запрос со статусом `403 Forbidden` и не создает запись в `web_sessions`

### Requirement: Жизненный цикл акторов, одноразовые онбординг-токены и защита последнего администратора
Стартовая инициализация `BOOTSTRAP_ACTORS` (`UpsertActor`) MUST вставлять только отсутствующих акторов (`ON CONFLICT (id) DO NOTHING`) и MUST NOT перезаписывать рантаймовые `name`, `role`, `active` или `token_hash`. Административные маршруты управления акторами (`POST /api/v1/actors`, `PATCH /api/v1/actors/{id}/role`, `POST /api/v1/actors/{id}/deactivate`, `/{id}/activate`, `/{id}/rotate-token` и HTML-формы `/team/actors/*`) MUST быть доступны только человеку с ролью `admin`, отдаваться с `Cache-Control: no-store` и генерировать токены через `crypto/rand` (256 бит энтропии) с хранением только `SHA-256` хеша. Plaintext-токен (и однострочная команда онбординга на `/team` с `hx-history="false"`) MUST показываться ровно один раз в немедленном ответе создания или ротации и MUST NOT попадать в `GET /api/v1/actors`, последующий `GET /team`, логи или `audit_events`. Понижение роли или деактивация последнего активного администратора MUST отклоняться с `409 Conflict` (`ErrLastActiveAdmin`) с сериализацией конкурентных транзакций (`pg_advisory_xact_lock` + `FOR UPDATE`), а деактивация или ротация токена MUST атомарно удалять все `web_sessions` актора и немедленно разрывать его активные SSE-потоки (`DisconnectActor`).

#### Scenario: Одноразовый показ онбординг-токена на `/team` и отсутствие утечки хешей
- **GIVEN** человек-администратор в браузерной cookie-сессии с валидным `csrf_token`
- **WHEN** администратор создает участника через `POST /team/actors`, а затем перезагружает `GET /team` и запрашивает `GET /api/v1/actors?include_inactive=true`
- **THEN** немедленный POST-ответ содержит `Cache-Control: no-store`, `Content-Security-Policy`, `hx-history="false"` и одноразовый баннер с plaintext-токеном и командой установки, а повторный `GET /team` и `GET /api/v1/actors` не содержат ни сырого токена, ни `token_hash`

#### Scenario: Защита последнего администратора и немедленный отзыв сессий и SSE
- **GIVEN** в системе два активных администратора (`admin-1`, `admin-2`) и участник `dev-1` с активной `web_sessions` и открытым SSE-соединением `/api/v1/events`
- **WHEN** одновременно запускаются два запроса на деактивацию `admin-1` и `admin-2`, а затем администратор деактивирует или ротирует токен `dev-1`
- **THEN** ровно одна деактивация администратора проходит успешно, а вторая получает `409 Conflict` (`ErrLastActiveAdmin`), а при деактивации или ротации токена `dev-1` все его `web_sessions` удаляются в той же транзакции и открытый SSE-поток `dev-1` немедленно закрывается

### Requirement: Топология Docker Compose, сетевая изоляция OpenViking и health-gated публикация встроенных навыков
Контейнерная топология (`deploy/docker/docker-compose.yml`) SHALL разворачивать стек из пяти сервисов (`postgres:17`, `llm-proxy`/Bifrost, `openviking`, `control-plane`, `agent-host`) с именованными постоянными томами (`postgres_data`, `openviking_data`, `worktrees_data`). Сервис `openviking` MUST быть изолирован во внутренней сети `cp-internal` без прямого сетевого доступа и без `OPENVIKING_API_KEY` из `agent-host` (работающего в `sdd-net`), а ключи вышестоящих LLM-провайдеров MUST храниться только в `llm-proxy`, выдавая `agent-host` и `openviking` исключительно виртуальные ключи. При старте `cmd/ctx-serve` с настроенным `OPENVIKING_URL` фоновая публикация встроенных навыков MUST проверять готовность OpenViking через `ovClient.Health(ctx)` с экспоненциальным backoff (`cenkalti/backoff/v5`, до 8 попыток) строго до вызова `PublishBuiltinSkills` (`PutSkill`) и немедленно прерываться при отмене контекста shutdown, чтобы стартовая неготовность OpenViking не открывала глобальный circuit breaker.

#### Scenario: Стартовая публикация навыков ждет готовности OpenViking через `Health`
- **GIVEN** `cmd/ctx-serve` запускается с `OPENVIKING_URL`, а OpenViking возвращает ошибку на первые две проверки `Health(ctx)` и `nil` на третьей
- **WHEN** выполняется фоновая функция `publishBuiltinSkillsWithHealthGate`
- **THEN** `PublishBuiltinSkills` (`PutSkill`) не вызывается во время первых двух неудачных проверок `Health`, а после успешного `Health` вызывается ровно один раз и завершается без ошибки

#### Scenario: Сетевая и секретная изоляция `agent-host` от `openviking` и провайдерских ключей
- **GIVEN** конфигурация `deploy/docker/docker-compose.yml` для сервисов `agent-host`, `control-plane`, `openviking` и `llm-proxy`
- **WHEN** проверяются сети и переменные окружения `agent-host` и `openviking`
- **THEN** `openviking` подключен только к `cp-internal` без `sdd-net`, `agent-host` не имеет `OPENVIKING_API_KEY` и мастер-ключей LLM-провайдеров и работает с контекстом исключительно через `control-plane:8080`

### Requirement: Подача предложений через MCP делегируется в `ProposalService`
Обработчик MCP-инструмента `sdd_propose_note` SHALL делегировать валидацию предложений, проверку RBAC, fail-closed сканирование секретов, маскирование PII, сохранение в хранилище, запись аудита и публикацию событий в `internal/service.ProposalService` с сохранением полей ответа MCP и контекста исполнителя.

#### Scenario: Успешная подача предложения через MCP с использованием `ProposalService`
- **WHEN** аутентифицированный участник с ролью `member` вызывает `sdd_propose_note` с валидными заголовком, телом и опциональным `repo_id`
- **THEN** `ProposalService.CreateProposal` выполняет валидацию, маскирует PII, сохраняет предложение в статусе `pending`, записывает событие аудита и добавляет событие `proposal.created`
- **AND** MCP-инструмент возвращает ID предложения, `repo_id`, статус `pending` и дайджест SHA-256

#### Scenario: Подача предложения через MCP отклоняет секреты в режиме fail-closed через `ProposalService`
- **WHEN** аутентифицированный участник с ролью `member` вызывает `sdd_propose_note` с секретом в заголовке или теле либо при `nil`-сканере
- **THEN** `ProposalService.CreateProposal` отклоняет запрос в режиме fail-closed и предложение не сохраняется

### Requirement: Эндпоинт создания или получения проектной задачи принимает опциональный `repo_id`
Эндпоинт `PUT /api/v1/projects/{project}/tickets/{ticket}` SHALL принимать опциональную строку `repo_id` в JSON-теле запроса без ошибки валидации схемы.

#### Scenario: Запрос создания или получения командной задачи включает `repo_id` в теле
- **WHEN** клиент отправляет `PUT /api/v1/projects/{project}/tickets/{ticket}` с полями `title` и `repo_id` в JSON-теле
- **THEN** API принимает запрос со статусом HTTP `200` и возвращает разрешенный идентификатор задачи вместо HTTP `422`

### Requirement: Создание предложения через HTTP API делегируется в `ProposalService`
Эндпоинт `POST /api/v1/proposals` SHALL делегировать валидацию предложений, fail-closed сканирование секретов, маскирование PII, сохранение в хранилище, запись аудита и публикацию событий в `service.ProposalService.CreateProposal`, сохраняя разрешение скоупа репозитория и контракты HTTP-кодов ответа.

#### Scenario: Разработчик отправляет валидное предложение через HTTP
- **WHEN** аутентифицированный актор (не `viewer`) отправляет `POST /api/v1/proposals` с валидными заголовком, телом и скоупом репозитория/спецификации/задачи
- **THEN** обработчик определяет скоуп репозитория через `resolveProposalRepoName` и делегирует создание в `service.ProposalService.CreateProposal`
- **AND** возвращает HTTP `200` с созданной записью `ProposalRecord`

#### Scenario: Предложение с секретом отклоняется в режиме fail-closed
- **WHEN** актор отправляет `POST /api/v1/proposals` с секретом в заголовке или теле
- **THEN** `ProposalService.CreateProposal` возвращает `service.ErrSecretDetected`
- **AND** HTTP-обработчик отвечает статусом HTTP `422 Unprocessable Entity`

#### Scenario: Неавторизованный актор или недоступный сканер отклоняются
- **WHEN** актор с ролью `viewer` отправляет `POST /api/v1/proposals` либо сканер секретов недоступен
- **THEN** `ProposalService.CreateProposal` возвращает `service.ErrForbidden` (преобразуется в HTTP `403`) или `service.ErrScannerUnavailable` (преобразуется в HTTP `503`)

### Requirement: Брокер рассылки PG `LISTEN/NOTIFY` на одном выделенном соединении
Метод `PGStore.SubscribeEvents(ctx)` SHALL мультиплексировать уведомления PostgreSQL `LISTEN sdd_events` через одно выделенное соединение на экземпляр `PGStore` вместо захвата соединения из `pgxpool` на каждого подписчика. Брокер SHALL запускаться лениво при появлении первого подписчика, переподключаться с экспоненциальным backoff при разрыве соединения, доставлять уведомления без блокировки на медленных подписчиках, отписывать при отмене контекста и корректно останавливаться при вызове `PGStore.Close()`.

#### Scenario: Несколько подписчиков разделяют один брокер рассылки
- **WHEN** несколько вызывающих сторон вызывают `SubscribeEvents(ctx)` на одном экземпляре `PGStore`
- **THEN** все активные подписчики получают широковещательные номера последовательностей событий через свои буферизованные каналы без захвата дополнительных соединений `pgxpool`

#### Scenario: Медленный подписчик не блокирует быстрых подписчиков
- **WHEN** буферизованный канал одного подписчика переполнен и приходит новое уведомление
- **THEN** брокер отбрасывает уведомление для переполненного подписчика и доставляет его остальным подписчикам без блокировки

#### Scenario: Отмена контекста отписывает подписчика и закрывает канал
- **WHEN** контекст подписчика отменяется или вызывается его функция отмены
- **THEN** подписчик удаляется из брокера и его канал закрывается

#### Scenario: Закрытие брокера останавливает слушатель и всех подписчиков
- **WHEN** вызывается `PGStore.Close()`
- **THEN** фоновый слушатель останавливается и все активные каналы подписчиков закрываются

### Requirement: Инкрементальная сверка публикаций
Функция `ReconcileAuthoritativeProjections` SHALL работать инкрементально по умолчанию, пропуская принадлежащие URI, которые уже находятся в статусе `confirmed` и не изменились, и одновременно поддерживать опциональный режим полного прохода (`ReconcileOptions{FullSweep: true}`) для полной конвергенции.

#### Scenario: Инкрементальная сверка пропускает подтвержденные неизмененные URI
- **WHEN** выполняется `ReconcileAuthoritativeProjections` и принадлежащий URI уже находится в статусе `confirmed` с совпадающей ревизией
- **THEN** `PutResource` не вызывается для этого URI и счетчик `summary.Skipped` увеличивается

#### Scenario: Полный проход повторно публикует подтвержденные URI
- **WHEN** вызывается `ReconcileAuthoritativeProjectionsWithOptions` с `FullSweep: true`
- **THEN** подтвержденные URI публикуются повторно для схождения отложенных удаленных записей

### Requirement: Сохранение первопричины ошибки в River-воркерах
Методы `SyncSourceWorker.Work` и `ReconcilePublicationsWorker.Work` SHALL сохранять исходную причину ошибки в возвращаемой цепочке ошибок (`errors.Is`/`errors.As`), оставляя выводимые сообщения об ошибках санитизированными.

#### Scenario: Воркер сохраняет причину ошибки для программной проверки
- **WHEN** `SyncSourceWorker.Work` или `ReconcilePublicationsWorker.Work` завершается с ошибкой
- **THEN** возвращаемая ошибка оборачивает исходную причину так, что `errors.Is` совпадает с корневой ошибкой, а `Error()` не раскрывает сырые учетные данные

### Requirement: Доменный сервисный слой `internal/service` для создания предложений
Пакет `internal/service` SHALL предоставлять `ProposalService`, принимающий узкие зависимости (`store.SpecProposalStore`, `store.EventStreamStore`, интерфейс записи аудита и `*security.Scanner`) без зависимости от полного `store.Repository`. Метод `ProposalService.CreateProposal` MUST обеспечивать единую доменную логику создания предложений: запрещать роль `viewer` (RBAC), выполнять fail-closed сканирование секретов и маскирование PII через `SanitizeForIngestion`, валидировать `ProposalKind` (`decision`, `note`, `spec_delta`, по умолчанию `note`), сохранять `repo_id` через `CreateProposalForRepo`, записывать `AuditEvent` (`proposal.created`) и публиковать событие `proposal_created` через `AppendEvent`. Компонент `service` SHALL быть зарегистрирован в `openspec/architecture.yaml` с разрешенным импортом из `api` и `mcp`.

#### Scenario: Создание предложения через `ProposalService` с маскированием PII, `repo_id`, аудитом и событием
- **GIVEN** `ProposalService` инициализирован с узкими интерфейсами хранилища и рабочим `security.Scanner`
- **WHEN** актор с ролью `member` вызывает `CreateProposal` с `repo_id = "org/app"`, пустым `Kind` и текстом, содержащим email-адрес
- **THEN** предложение сохраняется с `kind = "note"`, `repo_name = "org/app"` и замаскированным `[REDACTED:EMAIL]`, записывается `AuditEvent` с `HookEvent = "proposal.created"` и публикуется `contracts.EventProposalCreated`

#### Scenario: Отказ `ProposalService` для `viewer`, секретов и невалидного `ProposalKind`
- **GIVEN** `ProposalService` с `security.Scanner`
- **WHEN** `CreateProposal` вызывается актором с ролью `viewer`, или с секретом в заголовке/теле, или с неподдерживаемым `ProposalKind`
- **THEN** вызов завершается соответствующей доменной ошибкой (`ErrForbidden`, `ErrSecretDetected`, `ErrInvalidInput`) без создания записи в хранилище

### Requirement: Периодические River-воркеры watchdog и backup для многорепличного `ctx-serve`
Пакет `internal/jobs` SHALL предоставлять River-воркеры `WatchdogPeriodicWorker` и `BackupPeriodicWorker` с аргументами `WatchdogPeriodicArgs` и `BackupPeriodicArgs`, реализующими `river.JobArgs` и уникальность `UniqueOpts`, а также конструкторы `river.NewPeriodicJob` (`NewWatchdogPeriodicJob`, `NewBackupPeriodicJob`) для безопасного исполнения периодических проверок OpenViking watchdog и резервного копирования PostgreSQL при запуске более одной реплики `ctx-serve`.

#### Scenario: Регистрация и выполнение `WatchdogPeriodicWorker` и `BackupPeriodicWorker`
- **GIVEN** `WatchdogPeriodicWorker` и `BackupPeriodicWorker` сконфигурированы с функциями выполнения `Run` и зарегистрированы в `river.Workers`
- **WHEN** выполняются `Work(ctx, job)` для обоих воркеров и создаются периодические задачи через `NewWatchdogPeriodicJob` и `NewBackupPeriodicJob`
- **THEN** оба воркера вызывают свои `Run`-обработчики и возвращают ошибку при отсутствии `Run`, а аргументы задач имеют непустые `Kind()` и дедупликацию `UniqueOpts.ByPeriod > 0`

### Requirement: Изолированный тестовый харнес PostgreSQL 17 в `internal/store`

Пакет `internal/store` MUST предоставлять единый тестовый хелпер `openIsolatedPostgresStore(t *testing.T) *PostgresStore` для запуска тестов хранилища против реального PostgreSQL 17 в изолированной схеме на каждый тест.

- Хелпер MUST создавать уникальную схему PostgreSQL 17 с валидным идентификатором (не более 63 байт) и настраивать `search_path=<schema>,public`.
- Хелпер MUST применять все миграции `goose` внутри изолированной схемы.
- Хелпер MUST гарантированно закрывать пул соединений и удалять созданную схему (`DROP SCHEMA IF EXISTS ... CASCADE`) в `t.Cleanup`.
- При отсутствии переменной окружения `SDD_TEST_POSTGRES_DSN` хелпер MUST пропускать тест через `t.Skip`.
- При заданном, но недоступном или невалидном `SDD_TEST_POSTGRES_DSN` хелпер MUST завершать тест с ошибкой (`t.Fatalf`) и MUST NOT откатываться на `MemoryStore`.

#### Scenario: Параллельные тесты выполняются в изолированных схемах PG17 без утечки состояния
- **GIVEN** запущенный экземпляр PostgreSQL 17 и заданная переменная `SDD_TEST_POSTGRES_DSN`
- **WHEN** два параллельных теста вызывают `openIsolatedPostgresStore(t)` и создают сущности с одинаковыми ключами
- **THEN** каждый тест получает собственную схему `test_*`, операции не конфликтуют между собой, а после завершения тестов обе схемы удаляются через `t.Cleanup`

#### Scenario: Отсутствие `SDD_TEST_POSTGRES_DSN` корректно пропускает тест хранилища PG17
- **GIVEN** переменная окружения `SDD_TEST_POSTGRES_DSN` не задана (пустая строка)
- **WHEN** тест вызывает `openIsolatedPostgresStore(t)`
- **THEN** тест корректно пропускается через `t.Skip` без падения и без обращения к хостовым ресурсам

#### Scenario: Недоступный `SDD_TEST_POSTGRES_DSN` завершается ошибкой fail-closed без fallback
- **GIVEN** переменная окружения `SDD_TEST_POSTGRES_DSN` указывает на недоступный или невалидный адрес PostgreSQL
- **WHEN** тест вызывает `openIsolatedPostgresStore(t)`
- **THEN** тест завершается с ошибкой (`t.Fatalf`) и не выполняет fallback на `MemoryStore`

### Requirement: Миграция тестов хранилища Волны 1 и предохранитель против роста `MemoryStore`

Первая волна миграции в `internal/store/` MUST перевести целевые тесты хранилища (`adrs`, `core_integrity`, `tiered_gates`, `peer_session_consult`, `events_before`, `audit_export`, `task_subscriptions`, `agent_sessions`) на `openIsolatedPostgresStore` и MUST предотвратить появление новых зависимостей на `MemoryStore` внутри `internal/store/`.

- Дублирующий файл `internal/store/adrs_memory_test.go` MUST быть удален.
- Целевые тестовые файлы Wave 1 MUST NOT вызывать `NewMemoryStore()`.
- Автоматический guardrail-тест `memory_store_guard_test.go` MUST проверять, что в `internal/store/*_test.go` не добавляются новые вызовы `NewMemoryStore(` сверх зафиксированного allowlist для Wave 2/3, и что число файлов `*_memory.go` не растет.
- Существующий публичный конструктор `NewMemoryStore()` MUST оставаться работоспособным для внешних пакетов (`internal/api/`, `internal/sources/`, `internal/mcp/` и др.) в рамках Wave 1.

#### Scenario: Предохранитель проходит для мигрированного в Волне 1 пакета хранилища
- **GIVEN** целевые тесты Wave 1 переведены на `openIsolatedPostgresStore`, а `adrs_memory_test.go` удален
- **WHEN** выполняется `go test -race ./internal/store -run TestMemoryStoreGuardrail`
- **THEN** тест проходит успешно, подтверждая отсутствие новых вызовов `NewMemoryStore(` и новых `*_memory.go` файлов

#### Scenario: Предохранитель отклоняет несанкционированное использование `NewMemoryStore` в тестах `internal/store`
- **GIVEN** в `internal/store/` добавлен новый тестовый файл или возвращен вызов `NewMemoryStore(` в мигрированный файл Wave 1
- **WHEN** выполняется `TestMemoryStoreGuardrail` (или внутренняя функция проверки allowlist на тестовом каталоге `t.TempDir()`)
- **THEN** проверка возвращает ошибку с указанием имени файла-нарушителя

### Requirement: Настраиваемый базовый образ для быстрой локальной сборки `ctx-serve`

Файлы `deploy/docker/Dockerfile.control-plane.fast` и `deploy/docker/docker-compose.fast.yml` MUST позволять переопределять базовый образ Alpine через аргумент сборки `ALPINE_IMAGE` со значением по умолчанию `alpine:3.21`.

#### Scenario: Базовый образ по умолчанию при незаданном `ALPINE_IMAGE`

- **GIVEN** в окружении хоста переменная `ALPINE_IMAGE` не задана
- **WHEN** выполняется рендеринг `docker compose -f deploy/docker/docker-compose.yml -f deploy/docker/docker-compose.fast.yml config`
- **THEN** `services.ctx-serve.build.args.ALPINE_IMAGE` SHALL разрешаться в `alpine:3.21`

#### Scenario: Переопределение базового образа через `ALPINE_IMAGE`

- **GIVEN** в окружении хоста задано `ALPINE_IMAGE=alpine:latest` (или адрес корпоративного зеркала реестра)
- **WHEN** выполняется рендеринг `docker compose -f deploy/docker/docker-compose.yml -f deploy/docker/docker-compose.fast.yml config`
- **THEN** `services.ctx-serve.build.args.ALPINE_IMAGE` SHALL разрешаться в `alpine:latest`, а `Dockerfile.control-plane.fast` SHALL использовать `FROM ${ALPINE_IMAGE}`

### Requirement: Транзакционное сохранение уровней L0/L1 в `material_versions`
Методы `PGStore.UpsertMaterial` (`writeMaterial`) и `PGStore.CommitSourceVersion` MUST сохранять детерминированные или переданные вызывающим значения уровней `abstract_l0` и `overview_l1` в `material_versions` внутри той же транзакции БД `tx`, которая вставляет строку версии, MUST проверять и пробрасывать любую SQL-ошибку и MUST NOT выполнять вне-транзакционное обновление `s.pool.Exec` по незафиксированной строке.

#### Scenario: `UpsertMaterial` и `CommitSourceVersion` атомарно сохраняют колонки L0/L1 внутри `tx`
- **GIVEN** изолированная база PostgreSQL 17 и `PGStore`, настроенный с `pgxpool`
- **WHEN** `UpsertMaterial` и `CommitSourceVersion` вставляют новые версии материалов с Markdown-содержимым
- **THEN** зафиксированные строки `material_versions` содержат непустые значения `abstract_l0` и `overview_l1` сразу после коммита
- **AND** ни одного вне-транзакционного вызова `s.pool.Exec` не выполняется, пока открыта транзакция `tx`

### Requirement: Реактивация восстановленного материала и вытеснение намерения `pending_delete`
Когда `PGStore.CommitSourceVersion` принимает материал, чей `blob_sha256` совпадает с ранее сохраненной версией (`curSHA == sha`), он MUST сбрасывать `materials.exposure = 'active'` и обновлять `materials.viking_uri` внутри `tx`, чтобы файлы, восстановленные через `git revert`, снова становились активными. Обновления вытеснения в таблице `publication_intents` в `PGStore.CommitSourceVersion`, `PGStore.TransferURIOwnership`, `MemoryStore.CommitSourceVersion` и `MemoryStore.TransferURIOwnership` MUST переводить намерения из статусов `('pending', 'degraded', 'pending_delete')` в `'superseded'`.

#### Scenario: Отозванный материал, восстановленный с тем же SHA-256, реактивируется и вытесняет `pending_delete`
- **GIVEN** активный материал был отозван через `RevokeMaterial`, оставив `materials.exposure = 'revoked'` и строку `publication_intents` со `status = 'pending_delete'`
- **WHEN** вызывается `CommitSourceVersion` для той же тройки `(source_id, external_key, viking_uri)` с тем же самым SHA-256 содержимого
- **THEN** `materials.exposure` возвращается в `'active'` и материал появляется в `ListActiveMaterials`
- **AND** прежнее намерение `'pending_delete'` помечается как `'superseded'`, а в статусе ожидания остается только новое намерение `'pending'`

### Requirement: Уникальные по репозиториям URI спецификаций в снимках восстановления
Метод `CreateRecoverySnapshot` в `PGStore` и `MemoryStore` SHALL выбирать `repo_name` для каждой строки `specs` и формировать URI элемента снимка в виде `spec://<repo_name>/<slug>` всякий раз, когда `strings.TrimSpace(repo_name) != ""`, используя `spec://<slug>` только при пустом `repo_name`, чтобы несколько репозиториев с одинаковым slug возможности никогда не нарушали ограничение `UNIQUE (snapshot_id, kind, uri)` (`23505`).

#### Scenario: Снимок восстановления успешно создается при дублирующихся slug спецификаций в разных репозиториях
- **GIVEN** в PostgreSQL 17 хранятся спецификации `(repo-a, auth)` и `(repo-b, auth)`, а также спецификация без репозитория `("", legacy)`
- **WHEN** активный актор вызывает `CreateRecoverySnapshot` с `scope = "all"`
- **THEN** создание снимка завершается успешно без ошибки PostgreSQL `23505`
- **AND** `GetRecoveryPage` возвращает отдельные элементы спецификаций с URI `spec://repo-a/auth`, `spec://repo-b/auth` и `spec://legacy`

### Requirement: Атомарный upsert сессии агента и ACL-подписка исполнителя в `AcceptTaskHandoff`
Когда `PGStore.AcceptTaskHandoff` передает lease worktree актору `h.ToActorID` с непустым санитизированным `SessionID`, метод MUST выполнить upsert сессии в `agent_sessions` внутри той же транзакции `tx` до выполнения `UPDATE agent_leases` (возвращая `ErrConflict`, если `SessionID` уже принадлежит другому актору), чтобы внешний ключ `fk_agent_leases_session` (`23503`) никогда не нарушался. Независимо от передачи lease, `AcceptTaskHandoff` MUST атомарно добавлять `h.ToActorID` в `task_subscriptions` (`<to_actor_id>@human`, `source = 'auto'`), чтобы новый исполнитель получал ACL-доступ к ограниченным сообщениям и страницам действий задачи.

#### Scenario: Принятие передачи задачи с новой сессией переводит lease и выдает ACL на задачу
- **GIVEN** открытая передача задачи с `transfer_lease = true` от `dev-1` к `dev-2` по задаче с ограниченной почтой и новый `session_id`, еще отсутствующий в `agent_sessions`
- **WHEN** `dev-2` вызывает `AcceptTaskHandoff` с этим новым `session_id`
- **THEN** запись в `agent_sessions` создается или обновляется и `agent_leases` переводится на `dev-2` без ошибки внешнего ключа `23503`
- **AND** `dev-2` подписан в `task_subscriptions` и может читать ограниченные сообщения этой задачи

#### Scenario: Принятие передачи задачи с сессией другого актора завершается конфликтом
- **GIVEN** в `agent_sessions` уже существует `session_id = "sess-other"`, принадлежащий `dev-1`
- **WHEN** `dev-2` вызывает `AcceptTaskHandoff` с `transfer_lease = true` и `session_id = "sess-other"`
- **THEN** `AcceptTaskHandoff` возвращает `ErrConflict` и откатывает принятие передачи и переназначение задачи

### Requirement: Контроль идентичности актора в `PGStore.InsertAuditV1Batch`
Метод `PGStore.InsertAuditV1Batch` MUST проверять, что каждый элемент события в пакете имеет `ev.ActorID == actorID` (совпадающий с аутентифицированным актором, привязанным к `producerID`). Если хотя бы одно событие содержит иной `ActorID`, `PGStore.InsertAuditV1Batch` MUST отклонять весь пакет с ошибкой `ErrProducerForbidden` и откатывать транзакцию без сохранения каких-либо событий из этого пакета.

#### Scenario: Пакет аудита с подмененным `ev.ActorID` отклоняется атомарно
- **GIVEN** активный продюсер `prod-1`, привязанный к участнику `dev-1` с ролью `member` в PostgreSQL 17
- **WHEN** вызывается `PGStore.InsertAuditV1Batch` для `(prod-1, dev-1)` с одним валидным событием (`ActorID = "dev-1"`) и одним подмененным событием (`ActorID = "admin-1"`)
- **THEN** вызов возвращает `ErrProducerForbidden`
- **AND** ни одно из событий не сохраняется в `audit_events`

### Requirement: Предотвращение взаимной блокировки пула в транзакциях `PGStore`
Методы `PGStore.CommitSourceVersion` (на ветке дедупликации `transition_key`), `PGStore.AcquireOrHeartbeatAgentLease` (на fallback-ветке конфликта или запрета lease) и `PGStore.ReleaseAgentLease` (на fallback-ветке отсутствия или запрета) MUST закрывать, фиксировать или откатывать открытую транзакцию `tx` до выполнения последующих запросов через `s.pool` (либо выполнять эти чтения внутри `tx`), чтобы операции не приводили к self-deadlock на насыщенном пуле или пуле с одним соединением (`MaxConns=1`).

#### Scenario: Ветки конфликта, освобождения и дедупликации завершаются без deadlock при `MaxConns=1`
- **GIVEN** `PGStore` поверх `pgxpool`, настроенного с `MaxConns = 1`
- **WHEN** вызывающие стороны выполняют дедуплицированный `CommitSourceVersion`, конфликтующий `AcquireOrHeartbeatAgentLease` и неавторизованный `ReleaseAgentLease` с ограниченным таймаутом контекста
- **THEN** каждый вызов возвращает ожидаемый результат или доменную ошибку (`Deduplicated = true`, `ErrLeaseConflict`, `ErrLeaseForbidden`) без блокировки и превышения таймаута

### Requirement: Потокобезопасные миграции Goose и корректное завершение `PGStore`
Функция `store.RunMigrations` MUST применять встроенные SQL-миграции без изменения несинхронизированного глобального состояния пакета Goose (используя экземплярный `goose.NewProvider` с `WithAllowOutofOrder(true)` и `WithDisableGlobalRegistry(true)` или эквивалентную синхронизацию), оставаясь свободной от гонок данных при конкурентном вызове на изолированных схемах под `go test -race`. Сервер `cmd/ctx-serve` MUST регистрировать `defer pgStore.Close()` сразу после `store.NewPGStore(pool)`, чтобы брокер рассылки `LISTEN/NOTIFY` корректно останавливался до `pool.Close()`.

#### Scenario: Параллельный запуск `RunMigrations` выполняется без гонок данных на изолированных схемах PostgreSQL
- **GIVEN** две изолированные схемы PostgreSQL 17, открытые одновременно под `go test -race`
- **WHEN** обе горутины параллельно вызывают `store.RunMigrations`
- **THEN** оба запуска миграций завершаются успешно без ошибок, а детектор гонок Go сообщает о нулевом числе data race

### Requirement: Поддержка Windows `.exe` артефактов в `GET /downloads/{file}`

Регулярное выражение allowlist `validDownloadFilePattern` в `cmd/ctx-serve/downloads.go` MUST допускать клиентские и серверные бинарники Windows: `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe` и `ctx-serve-windows-amd64.exe` наряду с существующими `checksums.txt`, `ctx-(darwin|linux)-(amd64|arm64)` и `ctx-serve-(linux|darwin)-(amd64|arm64)`, продолжая отклонять path traversal и неразрешенные имена со статусом HTTP `400 Bad Request`.

#### Scenario: Скачивание разрешенных Windows .exe бинарников через /downloads/{file}
- **GIVEN** `CTX_DOWNLOADS_DIR` содержит файлы `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe` и `ctx-serve-windows-amd64.exe`
- **WHEN** клиент запрашивает `GET /downloads/ctx-windows-amd64.exe`, `GET /downloads/ctx-windows-arm64.exe` и `GET /downloads/ctx-serve-windows-amd64.exe`
- **THEN** сервер возвращает HTTP `200 OK` с `Content-Type: application/octet-stream` и заголовком `Content-Disposition: attachment`

#### Scenario: Неразрешенное имя Windows-артефакта отклоняется с HTTP 400
- **GIVEN** настроенный маршрут `/downloads/{file}`
- **WHEN** клиент запрашивает `GET /downloads/ctx-windows-386.exe` или `GET /downloads/ctx-serve-windows-arm64.exe`
- **THEN** сервер отвечает HTTP `400 Bad Request`

### Requirement: Запрет автоутверждения спецификаций в `POST /api/v1/repos/register`

Обработчик `POST /api/v1/repos/register` (`internal/api/repos_api.go`) MUST NOT автоматически вызывать `deps.Repo.ApproveSpecForRepo` при синхронизации массива `in.Body.Specs`. Спецификации MUST сохраняться через `UpsertSpecForRepo` без обхода процедуры утверждения спецификаций человеком-`admin` по SHA-256.

#### Scenario: Синхронизация спецификации через /api/v1/repos/register сохраняет статус draft без автоутверждения
- **GIVEN** аутентифицированный участник с ролью `member` (или агент)
- **WHEN** он вызывает `POST /api/v1/repos/register` с новой спецификацией в `specs[]`
- **THEN** спецификация сохраняется в хранилище со статусом `draft` (`ApprovedSHA256 == ""`) и не переводится автоматически в `approved`

### Requirement: Строгий RBAC и проверка человека-исполнителя в `POST /api/v1/adrs/{id}/approve`

Обработчик `POST /api/v1/adrs/{id}/approve` (`internal/api/routes_adrs.go`) MUST вызывать `requireHumanExecutor(ctx)` и проверять, что аутентифицированный актор имеет роль `contracts.RoleAdmin`, отклоняя с HTTP `403 Forbidden` любые запросы от `member`, `viewer` или `agent`-исполнителя (включая агента с токеном `admin`).

#### Scenario: Агент с токеном admin и обычный участник не могут утвердить ADR
- **GIVEN** существующий ADR в статусе `proposed`
- **WHEN** запрос `POST /api/v1/adrs/{id}/approve` отправляется от участника `member`, а затем от `agent`-исполнителя (`X-Agent-Kind: codex`) с Bearer-токеном `admin`
- **THEN** оба запроса отклоняются со статусом HTTP `403 Forbidden`, а ADR остается неутвержденным

#### Scenario: Человек с ролью admin успешно утверждает ADR
- **GIVEN** существующий ADR в статусе `proposed` и активный человек-`admin`
- **WHEN** человек-`admin` отправляет `POST /api/v1/adrs/{id}/approve`
- **THEN** сервер возвращает HTTP `200 OK` с утвержденным `ApprovedSHA256 == CurrentSHA256`

### Requirement: Изоляция скоупа репозитория и проекта в `approveProposalCore`

Функция `approveProposalCore` (`internal/api/decision_actions.go`) MUST сохранять и пробрасывать `repo_name`, `repo_id` и `project_id` из утверждаемого `ProposalRecord`:
- Формировать скоупированный OpenViking URI (`viking://resources/projects/<project_id>/repos/<repo_id>/decisions/...`, `viking://resources/projects/<project_id>/platform/decisions/...` или `viking://resources/repos/<repo_id>/decisions/...` при наличии `project_id`/`repo_name`, сохраняя `viking://resources/team/decisions/...` только при отсутствии обоих) и валидировать его через `openviking.ValidateResourceURI`.
- Записывать `repo_name`, `repo_id` и `project_id` в `Provenance` публикуемого материала и в `Payload` событий `CommitSourceVersion` и `EventProposalApproved`.
- При автоматическом создании задачи для предложений видов `spec_delta` и `decision` и непустом `repo_name` MUST привязывать созданную задачу к репозиторию через `deps.Repo.SetTaskRepositories(ctx, createdTask.ID, []store.TaskRepositoryLink{{TaskID: createdTask.ID, RepoID: repoName, Role: "primary"}})`.

#### Scenario: Утверждение скоупированного предложения изолирует URI, provenance, события и автосозданную задачу
- **GIVEN** предложение вида `decision` в статусе `pending` с `ProjectID = "payments"` и `RepoName = "acme/billing-api"`
- **WHEN** человек-`admin` утверждает предложение через `approveProposalCore`
- **THEN** ресурс публикуется по скоупированному URI под `viking://resources/projects/payments/repos/acme/billing-api/decisions/`, `Provenance` и `Payload` событий содержат `project_id`, `repo_id` и `repo_name`, а автосозданная задача связана с `"acme/billing-api"` через `SetTaskRepositories`

#### Scenario: Утверждение глобального предложения без project_id и repo_name сохраняет обратную совместимость
- **GIVEN** предложение вида `note` без `ProjectID` и `RepoName`
- **WHEN** человек-`admin` утверждает предложение через `approveProposalCore`
- **THEN** ресурс публикуется под `viking://resources/team/decisions/` без ошибок и с корректным `Provenance`

### Requirement: Защита от OOM DoS в блокировках Action Pages и кэше прочтения UI-уведомлений

Функция `lockActionPageRespond` (`internal/api/action_pages.go`) MUST использовать фиксированный массив striped mutexes `[256]sync.Mutex`, индексируемый хэшем от `pageID`, вместо неограниченной `sync.Map`, гарантируя константное потребление памяти O(1) при произвольном числе уникальных `pageID`.
Структура `uiNotificationReadStore` (`internal/api/ui_notifications.go`) MUST ограничивать потребление памяти через TTL устаревания отметок прочтения, максимальное число отметок на одного актора и максимальное число акторов с детерминированной эвикцией просроченных и самых старых записей.

#### Scenario: Striped locks сериализуют ответы на один pageID без роста памяти на уникальных UUID
- **GIVEN** `lockActionPageRespond` реализован поверх `[256]sync.Mutex`
- **WHEN** обработчик вызывается для 10 000 уникальных `pageID` и одновременно два потока вызывают `lockActionPageRespond` для одного и того же `pageID`
- **THEN** дополнительная куча под карту мьютексов не растет, а одновременные операции для одного `pageID` строго сериализуются

#### Scenario: uiNotificationReadStore вытесняет просроченные и лишние записи по TTL и лимитам
- **GIVEN** `uiNotificationReadStore` с настроенными `TTL`, лимитом записей на актора и лимитом акторов
- **WHEN** актор помечает прочитанными больше элементов, чем позволяет лимит на актора, превышается лимит акторов или истекает `TTL`
- **THEN** число акторов и элементов на актора не превышает заданных лимитов, старейшие/просроченные записи эвиктятся, а `IsRead` возвращает `false` для записей старше `TTL`
