# Capability: owa-and-achat-connectors

## Requirements

### Requirement: Серверный read-only ingestion OWA и А-Чата по явному триггеру
Сервер `ctx-serve` SHALL предоставлять Huma v2 эндпоинт `POST /api/v1/connectors/{kind}/ingest` (`kind` в `{"owa", "achat"}`) с проверкой RBAC (`maintainer`/`admin`), который ставит в очередь `riverqueue/river` дедуплицированную задачу read-only сбора контекста только по явно заданным параметрам триггера (`target_ids`, `since`, `max_items`). Коннекторы MUST работать на чистом Go (`net/http`, TLS 1.2+, опциональный `ca_pem_path`), не выполнять полный фоновый дамп почтового ящика или всех чатов и не выдавать серверные учетные данные локальным агентам или в ответы API.

#### Scenario: Запуск read-only ingestion OWA по триггеру с созданием proposal
- **GIVEN** в `ctx-serve` настроен серверный коннектор `owa` с валидным TLS/CA и авторизованный пользователь с ролью `maintainer`
- **WHEN** отправляется `POST /api/v1/connectors/owa/ingest` с `target_ids` и `max_items=5`, а затем выполняется River-воркер
- **THEN** коннектор загружает только указанные письма в режиме read-only, конвертирует HTML в Markdown и создает запись в `/proposals` со статусом `pending_review`
- **AND** данные не записываются напрямую в `viking://resources/` до ручного утверждения proposal по SHA-256

#### Scenario: Отклонение запуска ingestion для пользователя без прав
- **GIVEN** авторизованный клиент без роли `maintainer` или `admin`
- **WHEN** отправляется `POST /api/v1/connectors/achat/ingest`
- **THEN** сервер возвращает HTTP `403 Forbidden` и не ставит задачу в очередь River

### Requirement: Fail-closed сканирование секретов и маскирование PII при ingestion
Перед сохранением любого материала из OWA или А-Чата в PostgreSQL воркер ingestion MUST прогонять нормализованный Markdown через `internal/security.Scanner.SanitizeForIngestion`. При недоступности сканера или обнаружении секрета воркер MUST действовать fail-closed: заблокировать сохранение элемента в PostgreSQL и `/proposals`, зафиксировать в `audit_events` событие `connector.ingest` с `decision="deny"` и `RuleID` (без сырого текста, PII и секрета) и продолжить обработку остальных чистых элементов пакета. Найденные PII MUST маскироваться детерминированными плейсхолдерами до записи в БД.

#### Scenario: Fail-closed блокировка секрета и маскирование PII в сообщении А-Чата
- **GIVEN** триггер `achat` возвращает два сообщения: одно содержит сырой API-токен, второе содержит корпоративный email и номер телефона без секретов
- **WHEN** выполняется River-воркер `TriggerConnectorIngestWorker`
- **THEN** сообщение с токеном отклоняется без создания записи в `/proposals`, а в `audit_events` пишется событие `connector.ingest` с `decision="deny"` и `RuleID` без исходного токена
- **AND** второе сообщение сохраняется в `/proposals` с замаскированными PII

#### Scenario: Fail-closed отказ при отсутствии сканера безопасности
- **GIVEN** воркер ingestion вызван с `scanner == nil`
- **WHEN** выполняется обработка элементов из OWA или А-Чата
- **THEN** воркер немедленно завершается ошибкой и не сохраняет ни одного элемента в PostgreSQL

### Requirement: Исходящие L1-L3 уведомления в А-Чат и OWA без сырого дампа
Пакет `internal/notify` и River-воркер `SendConnectorNotificationWorker` SHALL доставлять исходящие уведомления во внешние каналы строго по уровням риска: события `L0` MUST NOT отправляться во внешние каналы; события `L1` и `L2` SHALL отправляться в А-Чат; события `L3` (критические согласования и сводные дайджесты) SHALL отправляться в А-Чат и OWA. Полезная нагрузка уведомления MUST содержать только компактное структурированное резюме (уровень риска, заголовок, идентификатор сущности, краткое описание) и ссылку на Action Page/задачу в Web UI `ctx-serve`, без сырого diff кода, полных тел писем/тредов и логов агентов.

#### Scenario: Маршрутизация уведомлений по уровням риска L0-L3
- **GIVEN** настроены `AChatNotifier` и `OWANotifier` и активен `SendConnectorNotificationWorker`
- **WHEN** в `ctx-serve` создаются события уровней `L0`, `L1`, `L2` и `L3`
- **THEN** для `L0` не выполняется ни одного исходящего HTTP-запроса
- **AND** для `L1` и `L2` отправляется компактная карточка со ссылкой на Web UI только в А-Чат
- **AND** для `L3` уведомление отправляется и в А-Чат, и в OWA

#### Scenario: Дедупликация повторных уведомлений через River
- **GIVEN** для одной и той же Action Page `L2` и ревизии повторно инициируется отправка уведомления в пределах окна дедупликации
- **WHEN** задачи обрабатываются в River
- **THEN** во внешний канал А-Чат отправляется ровно одно уведомление

### Requirement: Fail-closed защита исходящих уведомлений и изоляция секретов

Перед отправкой любого исходящего уведомления в А-Чат или OWA диспетчер `Dispatcher.Dispatch` MUST независимо сканировать и очищать каждое текстовое поле события `ev.EntityID`, `ev.Title`, полный неусеченный `ev.Summary` и `ev.WebURL` через `d.Scanner.SanitizeForIngestion`:
- Усечение `ev.Summary` до `maxSummaryRunes` (500 рун) MUST выполняться строго ПОСЛЕ прохождения проверки на секреты и маскирования PII, чтобы секреты за пределами 500-й руны не могли обойти fail-closed блокировку.
- Диспетчер MUST NOT объединять поля через `\n` с последующим разбиением `strings.SplitN(..., "\n", 3)` и MUST NOT использовать откат (fallback) к сырым неочищенным значениям полей; многострочные `ev.Title` и `ev.Summary` не должны искажать `payload.WebURL` или перетекать между полями.
- При обнаружении секрета в любом из полей (`ev.EntityID`, `ev.Title`, полный `ev.Summary`, `ev.WebURL`) или при `d.Scanner == nil` / неинициализированном `&security.Scanner{}` отправка MUST блокироваться fail-closed без выполнения HTTP-запроса во внешний сервис, с увеличением счетчика блокировок, возвратом `ErrSecretBlocked` и записью события `connector.notify` (`decision="deny"`, `RuleID`) в `audit_events`.
- В `audit_events` MUST NOT попадать сырые секреты или сырые незамаскированные PII из любого поля (включая `ev.EntityID`): при блокировке самого `ev.EntityID` или недоступном/неинициализированном сканере вместо сырого `ev.EntityID` в запись аудита MUST подставляться безопасная заглушка `[REDACTED:ENTITY_ID]`, а в остальных случаях используется очищенный `safeEntityID`.
- Эндпоинт `GET /api/v1/connectors/status` и все логи/аудит-события MUST NOT раскрывать пароли, PAT, webhook-секреты или сырые тела сообщений.

#### Scenario: Блокировка исходящего уведомления при попадании секрета в текст
- **GIVEN** заголовок или краткое описание события `L2` содержит строку, распознаваемую как секрет
- **WHEN** `SendConnectorNotificationWorker` или `Dispatcher.Dispatch` пытается отправить уведомление в А-Чат
- **THEN** диспетчер блокирует отправку fail-closed с `ErrSecretBlocked`, внешний HTTP-сервер А-Чата не получает ни одного запроса
- **AND** в `audit_events` записывается событие `connector.notify` с `decision="deny"` и `RuleID` без исходного секрета

#### Scenario: Секрет после 500 рун в Summary, в EntityID/WebURL или при неинициализированном Scanner блокирует отправку fail-closed без утечки в audit_events
- **GIVEN** событие `L2`, где секрет находится после 500-й руны в `ev.Summary`, либо секрет содержится в `ev.EntityID` или `ev.WebURL`, либо `Dispatcher` создан с `Scanner == nil` или неинициализированным `&security.Scanner{}`
- **WHEN** вызывается `Dispatcher.Dispatch`
- **THEN** отправка блокируется с `errors.Is(err, ErrSecretBlocked)`, внешний HTTP-сервер получает 0 запросов, счетчик `blocked` увеличивается
- **AND** в `audit_events` фиксируется событие `connector.notify` с `decision="deny"`, не содержащее сырого секрета или незамаскированного `ev.EntityID`

#### Scenario: Многострочные Title и Summary с PII очищаются независимо без повреждения WebURL и без отката к сырым значениям
- **GIVEN** событие `L2` с многострочным `ev.Title`, многострочным `ev.Summary` длиннее 500 рун, содержащими email/телефон/ИНН, и валидным `ev.WebURL = "https://hub.internal/pages/p-42"`, а также `ev.EntityID`, содержащим email
- **WHEN** вызывается `Dispatcher.Dispatch` с инициализированным `Scanner`
- **THEN** внешний HTTP-сервер получает `OutboundPayload`, в котором `web_url` в точности равен `"https://hub.internal/pages/p-42"`, `summary` усечен до `maxSummaryRunes` после маскирования PII, а во всех полях (`title`, `summary`, `entity_id`) и в `audit_events` сырые PII заменены на `[REDACTED:...]`

#### Scenario: Безопасный вывод статуса коннекторов без утечки учетных данных
- **GIVEN** в `ctx-serve` настроены коннекторы OWA и А-Чат с паролями и токенами
- **WHEN** авторизованный клиент запрашивает `GET /api/v1/connectors/status`
- **THEN** ответ содержит статус работы, время последней синхронизации и счетчики, но не содержит паролей, токенов или секретных URL
