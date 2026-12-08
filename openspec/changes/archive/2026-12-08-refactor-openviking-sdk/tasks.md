# Tasks: refactor-openviking-sdk

- [x] 1. Добавить generic-хелперы `doSDKCall` и `doSDKWriteRetry` в `internal/openviking/resilience.go` и собрать все экспортируемые интерфейсы/DTO в `internal/openviking/interfaces.go`
- [x] 2. Перевести `client.go`, `observer.go`, `search.go`, `batch.go`, `skills.go`, `acl_pack.go` на общие хелперы и удалить дубли `formatResourceContent`/`extractSafeTags`/`decodeGrepMatches`/`decodeGlobMatches`
- [x] 3. Прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/openviking/...` и `ctx agent spec validate`
