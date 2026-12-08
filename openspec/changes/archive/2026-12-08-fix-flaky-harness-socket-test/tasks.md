# Tasks: fix-flaky-harness-socket-test

- [x] 1. Сделать `TestHelperHarnessSocketListener` в `internal/ctxclient/ctxclient_test.go` устойчивым к нагрузке CPU (с автозавершением при удалении каталога сокета) и проверить таймаут ожидания в `internal/ctxclient/chat.go`
- [x] 2. Прогнать `go test -race -count=5 -run TestBuildAgentCommandRestartsStaleHarnessSocket ./internal/ctxclient/...`, полный `go test -count=1 ./internal/ctxclient/...` и `ctx agent spec validate`
