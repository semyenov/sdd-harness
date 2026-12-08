# Tasks: ov-batch-sync-and-dir-index

- [x] 1. Добавить `BatchResource`, `BatchPublisher` и `DirectoryIndexer` в `internal/openviking/interfaces.go` и реализовать `BatchPutResources` (чанкинг, валидация URI, `path_busy` retry, явный `Wait: &false`) и `EnsureDirectoryIndex` в `internal/openviking/batch.go`
- [x] 2. Обновить `PublishDirectoryOverviews` в `internal/openviking/overviews.go` для использования `DirectoryIndexer` (с fallback на `PutResource`) и добавить/обновить unit-тесты в `internal/openviking/batch_test.go` и `internal/openviking/client_test.go`
- [x] 3. Перевести `internal/sources/git/sync.go` и `internal/sources/confluence/client.go` на батчевую публикацию через `BatchPublisher` (с fallback на `PutResource` и обновлением статусов `PublicationIntent`) и добавить тесты
- [x] 4. Перевести `RepublishOpenViking` в `internal/api/server.go` на `BatchPublisher` после fail-closed pre-scan цикла (с fallback на `PutResource`) и подтвердить тестом в `internal/api/core_integrity_test.go`
- [x] 5. Выполнить `go build ./...`, `go vet ./...`, `go test -race ./internal/openviking/... ./internal/sources/...` и `ctx agent spec validate`
