# Tasks: ov-fix-find-uri-and-ollama-net

- [x] 1. Обновить `internal/openviking/client.go`: передавать `TargetURI: "viking://resources"` (без завершающего `/`) в `ovsdk.FindOptions`.
- [x] 2. Обновить `deploy/docker/docker-compose.fast.yml`: добавить сеть `cp-internal` к сервису `ollama`.
- [x] 3. Добавить тесты в `internal/openviking/client_test.go` и `internal/api/openviking_acl_test.go`, прогнать `go test -race`.
