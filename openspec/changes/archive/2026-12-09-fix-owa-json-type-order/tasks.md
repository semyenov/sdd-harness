# Tasks: fix-owa-json-type-order

- [x] 1. Перевести JSON-запросы в `internal/sources/owa/client.go` на типизированные структуры с первым полем `__type`.
- [x] 2. Добавить проверку порядка `__type` в `internal/sources/owa/client_test.go` и прогнать `go test ./internal/sources/owa/...`, `go vet ./...`.
