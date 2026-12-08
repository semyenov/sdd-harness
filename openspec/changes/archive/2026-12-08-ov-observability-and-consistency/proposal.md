---
wave: 1
depends_on: []
owned_paths:
  - internal/openviking/
  - internal/api/
  - internal/ctxclient/
  - cmd/ctx/
  - go.mod
---

# Proposal: Наблюдаемость OpenViking и управление консистентностью индекса

## Why

Сейчас `control-plane` и `ctx doctor` проверяют только бинарный `Health()` OpenViking (`openviking=true/false`). Когда локальная модель эмбеддингов/VLM (Ollama) останавливается, в очереди индексации накапливаются ошибки или векторный индекс расходится с файловой системой `viking://resources/`, `/health` продолжает отвечать `200 OK`, а семантический поиск в `ctx agent pack` тихо деградирует. При этом официальный Go SDK (`github.com/volcengine/OpenViking/sdk/go v0.0.7`) уже предоставляет методы наблюдателя (`GetStatus`, `QueueStatus`, `ModelsStatus`, `VikingDBStatus`, `ListTasks`) и управления консистентностью (`CheckConsistency`, `Reindex`).

## What Changes

1. **Адаптер `internal/openviking`:**
   - Добавить опциональные интерфейсы `Observer` (`Status`, `QueueStatus`, `ModelsStatus`, `VikingDBStatus`, `ListTasks`) и `ConsistencyManager` (`CheckConsistency`, `Reindex`) в `internal/openviking/interfaces.go` и реализовать их в `internal/openviking/client.go` поверх `ovsdk.Client`.
   - Обеспечить строгую валидацию URI (`viking://resources` или `viking://resources/...`), соблюдение таймаутов, `X-Request-ID`, circuit breaker, retry на `409 path_busy` для `Reindex` и санитизацию всех возвращаемых ошибок/полей.
   - Убрать пометку `// indirect` у `github.com/volcengine/OpenViking/sdk/go` в `go.mod` через `go mod tidy`.
2. **HTTP API `control-plane` (`internal/api`):**
   - Сохранить публичный `GET /health` обратно совместимым и без утечки внутренней топологии.
   - Добавить аутентифицированные read-only эндпоинты Huma v2:
     - `GET /api/v1/openviking/status` (статус наблюдателя: модели, VikingDB, очередь, опционально последние задачи `limit <= 20`).
     - `GET /api/v1/openviking/consistency?uri=viking://resources` (проверка согласованности файловой системы и векторного индекса).
   - Добавить операторский admin-only эндпоинт `POST /api/v1/openviking/reindex` с проверкой `RoleAdmin`, валидацией URI строго под `viking://resources`, вызовом под системной идентичностью (`WithSystemPublisher`) и записью санитизированного события в `audit_events`.
3. **Клиент и CLI (`internal/ctxclient`, `cmd/ctx`):**
   - Добавить методы клиента для новых эндпоинтов OpenViking.
   - Расширить `ctx doctor` дополнительной read-only проверкой `openviking_observer` (предупреждение `WARN` при сбое моделей, VikingDB или ненулевых ошибках очереди; мягкий пропуск на старых серверах с `404`).
   - Добавить read-only диагностику `ctx agent ov status` / `ctx agent ov consistency` для агентов и операторские команды `ctx ov status` / `ctx ov consistency` / `ctx ov reindex` для человека.

## Boundaries & Constraints

- **Always:**
  - Использовать исключительно чистый Go (`go 1.26+`), `huma/v2` для HTTP API и официальный `github.com/volcengine/OpenViking/sdk/go`.
  - Валидировать все URI строго внутри `viking://resources` (или `viking://resources/...`) с защитой от path traversal и управляющих символов.
  - Санитизировать ошибки и ответы наблюдателя: никогда не возвращать и не логировать API-ключи, токены, сырые промпты или PII.
  - Проверять RBAC fail-closed: `POST /api/v1/openviking/reindex` доступен только активному `admin`, а в `ctx agent ...` разрешены только read-only подкоманды (`status`, `consistency`).
- **Ask First:**
  - Изменение публичной схемы `GET /health` или добавление новых обязательных параметров в существующие эндпоинты.
  - Автоматический запуск `Reindex` в фоновых воркерах River без явного действия оператора.
- **Never:**
  - Не добавлять мутирующую команду `reindex` под `ctx agent ...`.
  - Не обходить существующие интерфейсы `Publisher` (все новые возможности оформляются опциональными интерфейсами `Observer` и `ConsistencyManager` с сохранением обратной совместимости моков).
  - Не выполнять `CheckConsistency` или `Reindex` для URI вне `viking://resources`.

## Non-Goals

- Пакетная запись `BatchWrite` и `EnsureDirectoryIndex` (отдельное изменение `ov-batch-sync-and-dir-index`).
- Фильтрованный поиск `FindOptions`/`SearchContext` и пагинация `ListPage`/`TreePage` (отдельное изменение `ov-scoped-search-and-paging`).
- Синхронизация пользователей/ACL OpenViking и бэкапы `.ovpack` (отдельное изменение `ov-acl-sync-and-backup`).
- Новые Web UI страницы (только API + `ctx doctor` + CLI в рамках этого изменения).
