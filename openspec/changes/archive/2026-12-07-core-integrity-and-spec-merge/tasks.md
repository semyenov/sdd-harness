# Tasks: Волна 1 -- целостность хранилища, сканера, harnessd и настоящий merge OpenSpec (`core-integrity-and-spec-merge`)

- [x] 1. Удалить пустой шаблон `openspec/changes/core-integrity-and-spec-merge/specs/core-integrity-and-spec-merge/` и выполнить `ctx agent spec repin`.
- [x] 2. Исправить `recovery_leases` (`page_secret_hash` + `makePageToken` с `leaseToken`, персистентный `handoff_pinned` с refcount) в `internal/store/{postgres,memory}_reliability.go`, а также `UpsertSpec` (`approved -> draft`) и `RejectProposal` (сохраняя контракт `pending`) в `internal/store/`.
- [x] 3. Закрыть дыры сканера и унифицировать публикацию: fail-closed скан `Title`+`Body` в `internal/mcp/server.go`, fail-closed скан в `republish_openviking` и перевод `POST /api/v1/proposals/{id}/approve` на `CommitSourceVersion` в `internal/api/server.go`, плюс `PublishDirectoryOverviews` в `internal/jobs/publication_reconciler.go`.
- [x] 4. Реализовать авто-резолв единственного активного вложенного worktree на `SessionStart`/`BeforeTurn`/`Stop` и автоопределение реального `ActorID` через `GET /api/v1/me` в `internal/harness/{engine,daemon}.go`.
- [x] 5. Переписать `mergeDeltaIntoBaseline` в `internal/openspec/openspec.go` для настоящего слияния `ADDED`/`MODIFIED`/`REMOVED` и очистить `openspec/specs/` (удалить 3 мертвых каталога и нормализовать 7 базовых спецификаций при архивации).
- [x] 6. Написать автоматизированные тесты для всех 5 блоков и прогнать `ctx agent check` (`go vet` + `go test -race ./...`) и `ctx agent spec validate`.
