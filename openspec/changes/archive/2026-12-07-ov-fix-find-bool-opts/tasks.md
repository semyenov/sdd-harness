# Tasks: ov-fix-find-bool-opts

- [x] 1. Обновить `internal/openviking/client.go`: в `(*Client).Find` явно передавать не-`nil` `IncludeProvenance: &falseVal` и `ReadContent: &falseVal` в `ovsdk.FindOptions`.
- [x] 2. Обновить `internal/openviking/client_test.go`: проверить в `TestClientFindUsesNormalizedTargetURI`, что `include_provenance` и `read_content` сериализуются как `bool` (`false`), а не `null`, и прогнать `go test -race ./internal/openviking/...` и `go vet ./...`.
