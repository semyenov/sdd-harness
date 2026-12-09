# Tasks: fix-owa-fielduri-json

- [x] 1. Исправить `propURI` и `callService` в `internal/sources/owa/client.go` (короткий `FieldURI`, `X-Requested-With: XMLHttpRequest`, сброс cookie при 302/401/440/449).
- [x] 2. Обновить `internal/sources/owa/client_test.go` и прогнать `go test ./internal/sources/owa/...`, `go vet ./...`, `ctx agent arch check`.
