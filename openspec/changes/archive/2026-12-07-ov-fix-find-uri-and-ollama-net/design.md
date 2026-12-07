# Design: ov-fix-find-uri-and-ollama-net

## Architecture

1. `internal/openviking/client.go`: в `Find` заменить `TargetURI: resourceURIPrefix` (`"viking://resources/"`) на `TargetURI: "viking://resources"` (без завершающего слэша), сохранив ограничение поиска поддеревом ресурсов.
2. `deploy/docker/docker-compose.fast.yml`: добавить `- cp-internal` в `services.ollama.networks`, чтобы `sdd-openviking` (работающий только в `cp-internal`) стабильно видел `http://ollama:11434/v1` после перезапусков стека.
3. Тесты: проверка `target_uri == "viking://resources"` в `internal/openviking/client_test.go` и проверка сети `cp-internal` в `deploy/docker/docker-compose.fast.yml` в `internal/api/openviking_acl_test.go`.

## Code Map

- `internal/openviking/client.go` -- `TargetURI: "viking://resources"` в `Find`.
- `deploy/docker/docker-compose.fast.yml` -- подключение `ollama` к `cp-internal`.
- `internal/openviking/client_test.go` -- тест payload `target_uri` для `Find`.
- `internal/api/openviking_acl_test.go` -- тест подключения `ollama` к `cp-internal` в `docker-compose.fast.yml`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/openviking/...` и `go test -race ./internal/api -run TestDockerConfigsIsolateAgentHostFromOpenViking`.
- `ctx agent spec validate --dir <wt> --change ov-fix-find-uri-and-ollama-net`.
