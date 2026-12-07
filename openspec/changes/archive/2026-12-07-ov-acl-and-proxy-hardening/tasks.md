# Tasks: ov-acl-and-proxy-hardening

- [x] 1. Добавить `internal/openviking/identity.go` (`WithActorIdentity`, `WithSystemPublisher`, fail-closed проверка для read/write) и подключить его в `internal/openviking/client.go` через `WithOptions`.
- [x] 2. Обновить middleware в `internal/api/server.go`: срезать входящие клиентские заголовки `X-OpenViking-*` и выставлять `WithActorIdentity` строго из верифицированного `actorFromCtx(ctx)` (`Role="user"`).
- [x] 3. Добавить fail-closed проверки в `internal/api/` и `internal/mcp/`: блокировка отправки `restricted`-переписки, `private`/`revoked` материалов и несканированных метаданных `Relations` (`scanTextClean`) в OpenViking.
- [x] 4. Обновить `deploy/docker/docker-compose.yml`, `deploy/docker/openviking.conf.template` и `deploy/docker/configs/{agy-mcp-config.json,codex-config.toml,pigo-config.json}`: изолировать `agent-host` от прямого доступа к `openviking:1933` и `OPENVIKING_API_KEY`, сохранив `embedding`/`vlm` через `llm-proxy`.
- [x] 5. Написать тесты в `internal/openviking/identity_test.go` и `internal/api/openviking_acl_test.go` (анти-спуфинг заголовков, fail-closed, запрет `restricted`) и прогнать `ctx agent check`.
