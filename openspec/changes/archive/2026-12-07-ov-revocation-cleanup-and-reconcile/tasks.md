# Tasks: ov-revocation-cleanup-and-reconcile

- [x] 1. Добавить поддержку намерения удаления (`delete` / `pending_delete`) в `internal/store/` (`reliability.go`, `postgres.go`, `memory.go`, при необходимости миграция Goose Up/Down) с транзакционной постановкой при `RevokeMaterial`.
- [x] 2. Обновить `ReconcileAuthoritativeProjections` и `ReconcilePublicationsWorker` в `internal/jobs/sync_worker.go`: выполнять `openviking.Deleter.Rm`, пересобирать `.abstract.md`/`.overview.md` родительских директорий и переводить ошибки OpenViking в статус `degraded`.
- [x] 3. Добавить в `internal/api/server.go` (`RepublishOpenViking`) гарантированный пропуск `revoked`-материалов и обработку отложенных удалений.
- [x] 4. Выровнять `internal/sources/confluence/client.go` с `internal/sources/git/sync.go`: добавить `PublishDirectoryOverviews` и вызов фонового `openviking.SyncWaiter.WaitProcessed` (таймаут `<= 30s`) в конце батча обоих синков и `ReconcilePublicationsWorker`.
- [x] 5. Написать автоматизированные тесты в `internal/jobs/sync_worker_test.go` и `internal/store/` (отзыв с живым OpenViking, отзыв при отказе OpenViking + последующая сверка, защита от восстановления `revoked` при `republish`, фоновый `WaitProcessed`) и прогнать `ctx agent check`.
