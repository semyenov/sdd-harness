# Design: ov-acl-and-proxy-hardening

## Architecture

1. **Серверная подстановка идентичности (`internal/openviking/`, `internal/api/server.go`)**:
   - HTTP-middleware в `internal/api/server.go` очищает любые клиентские заголовки `X-OpenViking-*` на входе и после аутентификации (`actorFromCtx`) кладет в `ctx` верифицированную структуру `openviking.ActorIdentity{Account, User: actor.ID, Role: "user"}` (fail-closed при `actor == nil || !actor.Active`).
   - Системные фоновые воркеры и publisher (`internal/jobs`, `internal/sources`, `approveProposalCore`) явно используют системный контекст (`WithSystemPublisher(ctx)` -> `User: "control-plane"`, `Role: "admin"`).
   - В `internal/openviking/client.go` read-методы (`Find`, `Search`, `Abstract`, `Overview`, `Read`, `Stat`, `Ls`, `Tree`, `Relations`) используют `ActorIdentity` из `ctx` (через `sdk.WithOptions`), а мутирующие методы (`PutResource`, `Rm`, `Link`, `Unlink`) требуют системного контекста и валидируют `viking://resources/` + fail-closed скан метаданных.
2. **Изоляция `agent-host` в Docker (`deploy/docker/`)**:
   - В `deploy/docker/docker-compose.yml` OpenViking подключается к внутренней сети `cp-internal` (доступной `control-plane` и `llm-proxy`), а `agent-host` остается в `sdd-net` без прямого маршрута к `openviking:1933` и без `OPENVIKING_API_KEY` в env.
   - В `deploy/docker/configs/{agy-mcp-config.json,codex-config.toml,pigo-config.json}` убираются прямые ссылки на `http://openviking:1933/mcp`, остается только `control-plane` MCP (`sdd-control-plane`).
   - В `deploy/docker/openviking.conf.template` сохраняется маршрутизация `embedding` и `vlm` через `llm-proxy`.

## Code Map

- `internal/openviking/identity.go` + `internal/openviking/client.go` -- `ActorIdentity`, `WithActorIdentity`, `WithSystemPublisher`, fail-closed проверка на read/write.
- `internal/api/server.go` -- очистка клиентских `X-OpenViking-*` и подстановка `WithActorIdentity` из `actorFromCtx(ctx)`.
- `internal/api/action_pages.go` / `internal/api/task_mail.go` / `internal/mcp/server.go` -- явный fail-closed запрет публикации `restricted`-сущностей и несканированных метаданных `Relations`.
- `deploy/docker/docker-compose.yml`, `deploy/docker/openviking.conf.template`, `deploy/docker/configs/{agy-mcp-config.json,codex-config.toml,pigo-config.json}` -- сетевая изоляция `agent-host` и сохранение `llm-proxy`.
- `internal/api/openviking_acl_test.go`, `internal/openviking/identity_test.go` -- тесты анти-спуфинга заголовков, ролей и fail-closed блокировки.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/openviking/... ./internal/api/... ./internal/mcp/...` -- проверка срезания поддельных `X-OpenViking-*`, подстановки `actor.ID`/`user`, fail-closed при неактивном акторе и блокировки `restricted`/сырых данных.
- Статический аудит `deploy/docker/docker-compose.yml`, `deploy/docker/openviking.conf.template` и `deploy/docker/configs/*` + `ctx agent check --dir <wt>`.
