# Tasks: fix-preexisting-api-cli-tests

- [x] 1. Обновить `cmd/ctx/wave4_cli_test.go`: добавить `t.Setenv("SDD_AGENT_KIND", "")` и `t.Setenv("SDD_SESSION_ID", "")` в начало `TestWave4MaintainersHandoffAndDraftAnswerCLI`.
- [x] 2. Прогнать `SDD_AGENT_KIND=agy go test -count=1 -race ./cmd/ctx/...` и `go vet ./...` и подтвердить прохождение всех тестов.
