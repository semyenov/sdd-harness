# Design: Коннекторы OWA и А-Чат (ingestion по триггеру + L1-L3 уведомления)

## 1. Архитектурный обзор

Решение реализуется на чистом Go (`go 1.26+`) внутри серверного бинарника `ctx-serve` с использованием существующего стека: Huma v2 (`internal/api`), PostgreSQL 17 (`internal/store`), фоновых очередей `riverqueue/river` (`internal/jobs`) и единого сканера безопасности (`internal/security`).

Внешний контур делится на два независимых, строго контролируемых потока:

1. **Входящий поток (Read-Only Ingestion по триггеру):**
   `Trigger (Huma API / River)` -> `Connector (OWA / A-Chat read-only)` -> `Normalize (Markdown + Metadata)` -> `security.Scanner (fail-closed secrets + PII mask)` -> `store.CreateProposal (зона /proposals)` -> (после ручного утверждения по SHA-256) `OpenViking (viking://resources/...)`.
2. **Исходящий поток (L1-L3 Notifications):**
   `Control-Plane Event (Action Page L1-L3 / L3 Digest)` -> `River Worker (dedup by key)` -> `Payload Builder (compact summary + Web UI URL, no raw dump)` -> `security.Scanner (fail-closed outbound check)` -> `Notifier (A-Chat Webhook/Bot API | OWA Mail API)` -> `audit_events`.

## 2. Компоненты и пакеты

### 2.1. Пакет `internal/sources/owa` (расширение для серверного контура)
- Сохраняет существующий локальный read-only клиент (`curl --ntlm`) без регрессий для `ctx source sync`.
- Добавляет серверный адаптер `ServerTriggerIngest(ctx, cfg, trigger)` на чистом Go (`net/http` с опциональным `CAPEMPath` и TLS 1.2+, по образцу `internal/sources/confluence`):
  - Читает только явно указанные в триггере элементы: идентификаторы писем/тредов, папку/метку или ограниченное временное окно (`since`, `max_items`, по умолчанию не более 20).
  - Никогда не делает полный дамп почтового ящика.
  - Конвертирует HTML-тело письма в чистый Markdown (через уже используемый в репозитории `html-to-markdown/v2`) и извлекает метаданные (`message_id`, `subject`, `from_masked`, `received_at`, `thread_id`).

### 2.2. Пакет `internal/sources/achat` (расширение для серверного контура)
- Сохраняет существующий локальный CDP-клиент без регрессий для `ctx source sync`.
- Добавляет серверный адаптер `ServerTriggerIngest(ctx, cfg, trigger)` на чистом Go (`net/http`, TLS 1.2+, опциональный `CAPEMPath`) для корпоративного Bot/Export HTTP API А-Чата:
  - Читает только явно запрошенный `chat_id` / `thread_id` и ограниченное окно (`since`, `max_messages`, по умолчанию не более 50).
  - Формирует компактную Markdown-выжимку треда с метаданными (`chat_id`, `thread_id`, `message_count`, `time_range`).

### 2.3. Governance-слой Ingestion (`internal/jobs` + `internal/store`)
- Новая River-задача `TriggerConnectorIngestArgs` (`Kind: "connector_trigger_ingest"`) с дедупликацией `UniqueOpts{ByArgs: true, ByPeriod: 30 * time.Second}` и ограничением попыток (`MaxAttempts: 3`).
- Для каждого полученного элемента:
  1. Проверка наличия `scanner != nil` (при отсутствии — fail-closed ошибка).
  2. Вызов `scanner.SanitizeForIngestion(markdown)`:
     - при обнаружении секрета элемент **не сохраняется** в PostgreSQL и не попадает в `/proposals`, счетчик `blocked_secrets` инкрементируется, в `audit_events` пишется запись `hook_event="connector.ingest"`, `decision="deny"`, `reason="secret blocked (<RuleID>)"`, без сырого текста и без секрета;
     - PII (email, телефоны, ФИО/идентификаторы по правилам `internal/security`) маскируются детерминированными плейсхолдерами.
  3. Вычисление `content_sha256` и дедупликация по `external_key` (`owa:<message_id>` или `achat:<chat_id>:<thread_id>`).
  4. Создание или обновление предложения (`proposal`) в PostgreSQL со статусом `pending_review`, источником `connector:owa` / `connector:achat` и provenance-метаданными.
  5. **Запрет прямой записи в `viking://resources/`:** публикация в OpenViking происходит исключительно после стандартного утверждения proposal человеком по SHA-256.

### 2.4. Пакет `internal/notify` (исходящие L1-L3 уведомления)
- Единый интерфейс `Dispatcher` и реализации на чистом Go (`net/http`, TLS 1.2+, `CAPEMPath`):
  - `AChatNotifier`: отправка структурированной карточки в настроенный канал/чат А-Чата для событий уровней `L1`, `L2`, `L3`.
  - `OWANotifier`: отправка формальных писем для событий уровня `L3` (критические согласования, merge/release gates) и сводных периодических дайджестов.
- **Фильтрация по уровням риска:**
  - `L0` (автономная рутина) **никогда** не отправляется во внешние каналы.
  - `L1`, `L2` -> А-Чат.
  - `L3` -> А-Чат и OWA.
- **Формат полезной нагрузки (без сырого дампа):**
  - Только заголовок события, уровень риска (`L1`/`L2`/`L3`), идентификатор задачи/страницы, краткое структурированное резюме (ограничено по длине, например <= 500 символов) и прямая ссылка на Web UI `ctx-serve` (`/pages/{id}`, `/tasks/{id}`, `/proposals/{id}`).
  - Запрещено включать сырой diff кода, полные тела писем/тредов, логи агентов или внутренние токены.
- **Fail-closed проверка перед отправкой:**
  - Перед сериализацией и отправкой HTTP-запроса весь текст уведомления проходит `scanner.SanitizeForIngestion`.
  - Если обнаружен секрет — отправка **блокируется** (fail-closed), HTTP-запрос не выполняется, в `audit_events` пишется `hook_event="connector.notify"`, `decision="deny"`, `reason="secret blocked (<RuleID>)"`.
- **River-воркер `SendConnectorNotificationArgs`:**
  - Дедупликация по `idempotency_key` (`<channel>:<gate>:<entity_id>:<sha256_prefix>`) через River `UniqueOpts`, до 5 попыток с экспоненциальным backoff при сетевых сбоях.
  - При недоступности внешнего канала основная операция в `ctx-serve` (создание Action Page или задачи) не откатывается; статус доставки фиксируется в `audit_events`.

### 2.5. HTTP API (Huma v2 в `internal/api`)
- `POST /api/v1/connectors/{kind}/ingest` (`kind` in `["owa", "achat"]`):
  - Доступен только авторизованным пользователям с ролью `maintainer`/`admin` (RBAC).
  - Принимает явные параметры триггера (`target_ids`, `since`, `max_items`, опциональный `task_id` для привязки контекста).
  - Валидирует лимиты (`max_items` в допустимых границах) и ставит задачу `TriggerConnectorIngestArgs` в River.
  - Возвращает `202 Accepted` с `job_id` и нормализованными параметрами триггера.
- `GET /api/v1/connectors/status`:
  - Возвращает состояние настроенных коннекторов (`enabled`, `last_sync_at`, `last_error_code`, `blocked_secrets_count`, `notifications_sent_count`).
  - Никогда не возвращает пароли, токены, webhook URL с секретами или сырые тела сообщений.

## 3. Безопасность и аудит

- Все секреты коннекторов (`CTX_OWA_*`, `CTX_ACHAT_*`) хранятся только на стороне `ctx-serve` и передаются через переменные окружения или файлы с правами `0600`.
- Локальные агенты (`ctx`, `agy`, `codex`, `pi-go`) не имеют доступа к учетным данным OWA и А-Чата.
- В логах и `audit_events` фиксируются только: `actor_id`, `connector_kind`, `external_key`, `content_sha256`, `decision` (`allow`/`deny`), `reason` (`RuleID`), `http_status`.
- Все HTTP-клиенты используют явные таймауты (`15-30s`), лимиты чтения тела ответа (`io.LimitReader`) и минимальную версию `tls.VersionTLS12`.

## 4. Стратегия тестирования

- Юнит- и интеграционные тесты на чистом Go (`httptest.NewTLSServer` с тестовым CA) без обращений к внешним серверам и без модификации `~/.ctx`:
  - Read-only ingestion по триггеру для OWA и А-Чата: проверка лимитов, конвертации HTML->Markdown, маскирования PII, fail-closed блокировки секретов, создания proposal без записи в `viking://resources/`.
  - Исходящие уведомления `L1-L3`: проверка маршрутизации (`L0` игнорируется, `L1-L2` -> А-Чат, `L3` -> А-Чат + OWA), отсутствия сырого дампа, fail-closed блокировки секретов до HTTP-отправки, дедупликации в River.
  - API и RBAC: проверка `POST /api/v1/connectors/{kind}/ingest` и `GET /api/v1/connectors/status`, отсутствие утечки секретов в ответах и аудит-логах.
