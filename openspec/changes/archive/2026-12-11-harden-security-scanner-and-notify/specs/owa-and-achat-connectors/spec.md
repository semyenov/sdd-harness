# Capability: owa-and-achat-connectors

## MODIFIED Requirements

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
