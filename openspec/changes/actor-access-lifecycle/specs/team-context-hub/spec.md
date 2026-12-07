# Capability: team-context-hub

## ADDED Requirements

### Requirement: Безопасный стартовый bootstrap акторов без перезаписи рантайм-состояния
При запуске `control-plane` и обработке `BOOTSTRAP_ACTORS` хранилище (`UpsertActor` в `PGStore` и `MemoryStore`) MUST вставлять только отсутствующих акторов (`INSERT INTO actors (...) VALUES (...) ON CONFLICT (id) DO NOTHING`) и MUST NOT перезаписывать `name`, `role`, `active` или `token_hash` уже сохраненных в БД акторов.

#### Scenario: Повторный запуск bootstrap сохраняет смену роли, деактивацию и ротацию токена
- **GIVEN** актор `dev-1` был создан при первом запуске `control-plane` с ролью `member`, `active = true` и токеном `T1`, а затем в рантайме его роль изменили на `admin`, ротировали токен на `T2` (либо деактивировали `active = false`)
- **WHEN** `control-plane` перезапускается и повторно выполняет `UpsertActor` из `BOOTSTRAP_ACTORS` со старыми параметрами `dev-1` (`role = member`, `active = true`, `T1`) и новым актором `dev-2`
- **THEN** новый актор `dev-2` добавляется, а `dev-1` сохраняет рантаймовые `role`, `active` и хеш токена `T2`; старый токен `T1` остается недействительным (`401 Unauthorized`)

### Requirement: Жизненный цикл акторов в хранилище, сериализованная защита последнего активного администратора и транзакционный отзыв сессий
`store.Repository` (`PGStore` и `MemoryStore` с полным паритетом) SHALL предоставлять операции `ListAllActors`, `CreateActor`, `UpdateActorRole`, `SetActorActive` и `RotateActorToken`, генерируя новые токены через `crypto/rand` (не менее 256 бит энтропии) и сохраняя исключительно их `SHA-256` хеш. Понижение роли последнего активного `admin` до `member`/`viewer` или его деактивация MUST отклоняться в режиме fail-closed ошибкой `ErrLastActiveAdmin` (HTTP `409 Conflict`) с сериализацией конкурентных попыток (`pg_advisory_xact_lock` и `FOR UPDATE` в PostgreSQL; эксклюзивная блокировка мьютекса в `MemoryStore`). Деактивация актора (`SetActorActive(..., false)`) и ротация его токена (`RotateActorToken`) MUST атомарно удалять все записи `web_sessions` этого актора в той же транзакции хранилища.

#### Scenario: Понижение или деактивация последнего активного администратора отклоняется с 409 Conflict
- **GIVEN** в системе ровно один активный актор с ролью `admin` (`admin-1`) и активный `member` (`dev-1`)
- **WHEN** администратор пытается изменить роль `admin-1` на `member`/`viewer` или деактивировать `admin-1`
- **THEN** операция завершается ошибкой `ErrLastActiveAdmin` (HTTP `409 Conflict`), роль `admin-1` остается `admin`, `active` остается `true`, а его активные `web_sessions` не удаляются

#### Scenario: Конкурентное понижение или деактивация двух последних администраторов оставляет ровно одного активного администратора
- **GIVEN** в системе ровно два активных администратора (`admin-1` и `admin-2`)
- **WHEN** одновременно выполняются два конкурентных запроса на деактивацию или понижение роли `admin-1` и `admin-2`
- **THEN** сериализация транзакций позволяет завершиться успешно ровно одному запросу, второй запрос получает `ErrLastActiveAdmin` (HTTP `409 Conflict`), и в системе гарантированно остается минимум один активный `admin`

#### Scenario: Деактивация и ротация токена атомарно удаляют web_sessions и отзывают доступ
- **GIVEN** активный актор `dev-1` имеет валидный bearer-токен `T1` и активную браузерную сессию `web_sessions` (`sdd_session`)
- **WHEN** администратор деактивирует `dev-1` либо ротирует токен `dev-1` на `T2`
- **THEN** в той же транзакции удаляются все `web_sessions` актора `dev-1`, последующие запросы со старым токеном `T1` и прежней cookie `sdd_session` получают `401 Unauthorized`, а после ротации новый токен `T2` успешно проходит аутентификацию

### Requirement: Немедленное отключение активных SSE-потоков при деактивации или ротации токена
`control-plane` SHALL вести потокобезопасный реестр активных SSE-подключений `/api/v1/events` по `actor_id` (`DisconnectActor(actorID)`) с повторной проверкой валидности учетных данных сразу после регистрации соединения для исключения race window. При деактивации актора или ротации его токена `control-plane` MUST немедленно разрывать все активные SSE-потоки этого актора.

#### Scenario: Деактивация или ротация токена немедленно закрывает открытый SSE-поток актора
- **GIVEN** актор `dev-1` удерживает активное SSE-соединение `GET /api/v1/events` (`Recovery-Version: recovery.v1`), а другой актор `dev-2` удерживает собственное SSE-соединение
- **WHEN** администратор деактивирует `dev-1` или выполняет ротацию токена `dev-1`
- **THEN** открытый SSE-поток `dev-1` немедленно завершается со стороны сервера, попытка переподключения `dev-1` со старым токеном или cookie получает `401 Unauthorized`, а SSE-поток `dev-2` продолжает работать без прерывания

### Requirement: Административный Huma v2 HTTP API управления акторами и санитизированный аудит
`control-plane` SHALL предоставлять Huma v2 JSON-эндпоинты `GET /api/v1/actors` (поддерживающий `?include_inactive=true` для возврата всех акторов без `token_hash` при сохранении возврата активных акторов по умолчанию), `POST /api/v1/actors`, `PATCH /api/v1/actors/{id}/role`, `POST /api/v1/actors/{id}/deactivate`, `POST /api/v1/actors/{id}/activate` и `POST /api/v1/actors/{id}/rotate-token` с заголовком `Cache-Control: no-store`. Все изменяющие эндпоинты управления акторами MUST требовать роль `admin` и человеческого исполнителя (`human`, отклоняя `member`, `viewer` и агентские запросы с HTTP `403 Forbidden`). Plaintext-токен MUST возвращаться только один раз в теле ответа `POST /api/v1/actors` (`201 Created`) и `POST /api/v1/actors/{id}/rotate-token` (`200 OK`). Записи `audit_events` и логи MUST фиксировать только идентификаторы акторов, действие и исход и MUST NOT содержать plaintext-токены или их `token_hash`.

#### Scenario: Полный CRUD жизненного цикла актора и ротация токена через Admin HTTP API
- **GIVEN** аутентифицированный человек-администратор `admin-1`
- **WHEN** `admin-1` вызывает `POST /api/v1/actors` для создания `qa-1` (`member`), проверяет вход новым токеном `T1`, меняет роль через `PATCH /api/v1/actors/qa-1/role` на `viewer`, ротирует токен через `POST /api/v1/actors/qa-1/rotate-token` на `T2`, деактивирует `qa-1` и затем снова активирует `qa-1`
- **THEN** каждый ответ содержит `Cache-Control: no-store`, `GET /api/v1/actors?include_inactive=true` отражает актуальные статусы без поля `token_hash`, старый токен `T1` после ротации возвращает `401 Unauthorized`, новый `T2` работает после активации, а записи `audit_events` содержат `actor_id`, действие и исход без каких-либо значений `T1`, `T2` или их хешей

#### Scenario: Не-администратор и агент получают 403 Forbidden на изменяющих эндпоинтах акторов
- **GIVEN** аутентифицированные акторы `dev-1` (`member`), `viewer-1` (`viewer`) и агентский запрос с токеном `admin-1` и заголовком `X-Executor-Kind: agent` (или `X-Agent-Kind: codex`)
- **WHEN** любой из них вызывает `POST /api/v1/actors`, `PATCH /api/v1/actors/{id}/role`, `POST /api/v1/actors/{id}/deactivate`, `POST /api/v1/actors/{id}/activate` или `POST /api/v1/actors/{id}/rotate-token`
- **THEN** `control-plane` возвращает HTTP `403 Forbidden` и не изменяет состояние акторов или их сессий

### Requirement: Чисто Go SSR-страница `/team` с одноразовым показом токена и защитой от кэширования
`control-plane` SHALL предоставлять серверную HTML-страницу `GET /team` и ссылку на нее в верхней навигации (`topNavShell`), отображающую список всех участников команды (активных и деактивированных с соответствующим бейджем, ролью и ID) всем аутентифицированным пользователям и возвращающую форму входа неаутентифицированным до обращения к таблице `actors`. Административные формы (`POST /team/actors`, `POST /team/actors/{id}/role`, `POST /team/actors/{id}/deactivate`, `POST /team/actors/{id}/activate`, `POST /team/actors/{id}/rotate-token`) MUST быть доступны только `admin` с браузерной cookie-сессией и валидным `csrf_token`. Все ответы `/team` MUST отправляться с `Content-Security-Policy` (`actionPageCSP`) и `Cache-Control: no-store`. Одноразовый баннер с plaintext-токеном при создании или ротации MUST рендериться исключительно в немедленном POST-ответе с атрибутом `hx-history="false"` и MUST NOT быть доступен при последующем `GET /team`.

#### Scenario: Администратор управляет участниками на `/team` и видит новый токен ровно один раз
- **GIVEN** администратор вошел через браузерную cookie-сессию `sdd_session` с валидным `csrf_token`
- **WHEN** администратор открывает `GET /team`, отправляет форму `POST /team/actors` (либо `POST /team/actors/{id}/rotate-token`) с валидным `csrf_token`, а затем перезагружает `GET /team`
- **THEN** `GET /team` и POST-ответ возвращаются с `Content-Security-Policy: actionPageCSP` и `Cache-Control: no-store`, немедленный POST-ответ содержит одноразовый баннер с plaintext-токеном и атрибутом `hx-history="false"`, а последующий `GET /team` показывает участника в списке без plaintext-токена и без `token_hash`

#### Scenario: Обычный участник видит справочник `/team` только для чтения, а POST без CSRF или прав admin блокируется
- **GIVEN** аутентифицированный `member` или `viewer` в браузерной сессии, а также `admin` с отсутствующим или неверным `csrf_token`
- **WHEN** `member`/`viewer` открывает `GET /team` и пытается отправить `POST /team/actors`, либо `admin` отправляет `POST /team/actors/dev-1/deactivate` с неверным `csrf_token`
- **THEN** `GET /team` показывает справочник команды (включая деактивированных участников) без административных форм, а все неавторизованные или не прошедшие CSRF-проверку POST-запросы возвращают HTTP `403 Forbidden` без изменения состояния
