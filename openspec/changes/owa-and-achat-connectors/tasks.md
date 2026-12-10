# Tasks: Коннекторы OWA и А-Чат (ingestion по триггеру + L1-L3 уведомления)

## 1. Контракты, конфигурация и хранилище
- [ ] 1.1. Добавить типы конфигурации и статусов серверных коннекторов OWA и А-Чата в `internal/contracts` (без сериализации секретов в JSON-вывод).
- [ ] 1.2. Добавить методы фиксации статуса и дедупликации ingestion/уведомлений в `internal/store` (при необходимости добавить миграцию PostgreSQL 17 и обновить `sqlc`).

## 2. Серверный read-only ingestion по триггеру
- [ ] 2.1. Реализовать серверный read-only адаптер `ServerTriggerIngest` в `internal/sources/owa` на чистом Go (`net/http`, TLS 1.2+, `CAPEMPath`, конвертация HTML в Markdown, строгие лимиты выборки).
- [ ] 2.2. Реализовать серверный read-only адаптер `ServerTriggerIngest` в `internal/sources/achat` на чистом Go (`net/http`, TLS 1.2+, `CAPEMPath`, строгие лимиты выборки по `chat_id`/`thread_id`).
- [ ] 2.3. Реализовать River-воркер `TriggerConnectorIngestWorker` в `internal/jobs`: fail-closed сканирование секретов, маскирование PII, запись `audit_events` при блокировке, создание/обновление `/proposals` без прямой записи в `viking://resources/`.

## 3. Исходящие L1-L3 уведомления
- [ ] 3.1. Создать пакет `internal/notify` с интерфейсом `Dispatcher`, форматтером компактных карточек (без сырого дампа) и fail-closed проверкой через `internal/security.Scanner`.
- [ ] 3.2. Реализовать `AChatNotifier` (карточки `L1-L3` со ссылкой на Web UI) и `OWANotifier` (формальные `L3`-согласования и сводные дайджесты) на чистом Go.
- [ ] 3.3. Добавить River-воркер `SendConnectorNotificationWorker` с дедупликацией по `idempotency_key` и подключить отправку при создании Action Pages (`L1-L3`) в `internal/api` (исключая `L0`).

## 4. Huma v2 API и подключение в `ctx-serve`
- [ ] 4.1. Зарегистрировать эндпоинты `POST /api/v1/connectors/{kind}/ingest` (с RBAC) и `GET /api/v1/connectors/status` (без утечки секретов) в `internal/api`.
- [ ] 4.2. Подключить инициализацию коннекторов и диспетчера уведомлений в `cmd/ctx-serve` через переменные окружения / конфиг.

## 5. Тестирование и верификация
- [ ] 5.1. Написать герметичные unit/integration тесты для каждого `Scenario:` из `specs/owa-and-achat-connectors/spec.md` (с `httptest.NewTLSServer`, проверкой fail-closed, PII, RBAC, дедупликации и отсутствия утечек в логах).
- [ ] 5.2. Выполнить полную верификацию: `make check`, `ctx agent arch check --dir .`, а при изменении `internal/store/` — `SDD_TEST_POSTGRES_DSN='...' make test-postgres`.
