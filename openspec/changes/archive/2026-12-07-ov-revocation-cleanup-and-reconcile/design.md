# Design: ov-revocation-cleanup-and-reconcile

## Architecture

1. **Надежное намерение удаления при `RevokeMaterial`**:
   - При вызове `RevokeMaterial(ctx, id)` в `PGStore` и `MemoryStore` в той же транзакции выставляется `exposure = 'revoked'` и создается/обновляется запись в `publication_intents` (операция `delete`, статус `pending_delete`) с инкрементом `desired_generation` в `uri_ownership`.
   - `RepublishOpenViking` и `ReconcileAuthoritativeProjections` проверяют `exposure`: для `revoked` материалов публикация запрещена, выполняется ветка удаления.
2. **Асинхронная сверка и пересборка L0/L1 (`internal/jobs/sync_worker.go`)**:
   - `ReconcileAuthoritativeProjections` при наличии `openviking.Deleter` вызывает `deleter.Rm(ctx, uri, false)` для `pending_delete`/`degraded` удалений; `404` трактуется как успех.
   - После удаления пересобираются `.abstract.md` и `.overview.md` для родительской директории (`PublishDirectoryOverviews` для затронутых префиксов).
   - При недоступности OpenViking намерение помечается `degraded` с санитизированной ошибкой и сходится на следующем цикле `ReconcilePublicationsWorker`.
3. **Выравнивание `confluence.Sync` и фоновый `WaitProcessed`**:
   - В `confluence.Sync` после цикла `PutResource` вызывается `openviking.PublishDirectoryOverviews` (как в `gitsource.Sync`).
   - В конце `gitsource.Sync`, `confluence.Sync` и `ReconcilePublicationsWorker` (только если была хотя бы одна мутация в OpenViking) вызывается `waiter.WaitProcessed(waitCtx)` с таймаутом `30s`; ненулевой `ErrorCount` логируется санитизированно без отката PostgreSQL.

## Code Map

- `internal/store/migrations/` -- миграция Up/Down для поддержки операции `delete` / статуса `pending_delete` в `publication_intents` (при необходимости).
- `internal/store/postgres.go` / `internal/store/memory.go` / `internal/store/reliability.go` -- транзакционная постановка `pending_delete` при `RevokeMaterial` и паритет сторов.
- `internal/jobs/sync_worker.go` -- обработка `pending_delete` через `openviking.Deleter`, пересборка обзоров каталогов и фоновый `SyncWaiter.WaitProcessed`.
- `internal/sources/confluence/client.go` -- вызов `PublishDirectoryOverviews` и фоновый `WaitProcessed`.
- `internal/sources/git/sync.go` -- фоновый `WaitProcessed` в конце батча.
- `internal/api/server.go` -- защита `RepublishOpenViking` от повторной публикации `revoked`-материалов.
- `internal/jobs/sync_worker_test.go`, `internal/store/postgres_integration_test.go` -- тесты отзыва, деградации, сверки и `WaitProcessed`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/store/... ./internal/jobs/... ./internal/sources/... ./internal/api/...` -- проверка паритета `PGStore`/`MemoryStore`, удаления при `RevokeMaterial`, деградации и `WaitProcessed`.
- Интеграционный тест PostgreSQL (миграция Up/Down + симуляция отказа OpenViking) и `ctx agent check --dir <wt>`.
