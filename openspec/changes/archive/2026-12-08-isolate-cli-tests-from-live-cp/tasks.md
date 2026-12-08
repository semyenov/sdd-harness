# Tasks: isolate-cli-tests-from-live-cp

- [x] 1. Добавить `cmd/ctx/testmain_test.go` и `internal/ctxclient/testmain_test.go` с изоляцией `HOME`, `XDG_CONFIG_HOME`, токенов и `SDD_CONTROL_PLANE_URL=http://127.0.0.1:1` + тестом-регрессией
- [x] 2. Прогнать `go test -count=1 ./cmd/ctx/... ./internal/ctxclient/...`, убедиться что все тесты проходят и ни одна задача не создается в живом `control-plane`, и выполнить `ctx agent spec validate`
