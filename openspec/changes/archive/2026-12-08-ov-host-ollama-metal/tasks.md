# Tasks: ov-host-ollama-metal

- [x] 1. Обновить `deploy/docker/openviking.codex.conf`: переключить `embedding.dense.api_base` на `http://host.docker.internal:11434/v1`.
- [x] 2. Обновить `deploy/docker/docker-compose.fast.yml`: убрать сервис `ollama`/`ollama_data`, настроить для `openviking` `extra_hosts: ["host.docker.internal:host-gateway"]` и сети `cp-internal` + `ov-egress` (без `sdd-net`).
- [x] 3. Обновить `TestDockerConfigsIsolateAgentHostFromOpenViking` в `internal/api/openviking_acl_test.go` и прогнать `go test -race ./internal/api -run TestDockerConfigsIsolateAgentHostFromOpenViking` и `go vet ./...`.
