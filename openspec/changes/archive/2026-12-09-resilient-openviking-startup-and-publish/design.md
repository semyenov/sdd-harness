# Design: Устойчивый старт ctx-serve и публикация в OpenViking

## Architecture

1. **`cmd/ctx-serve/main.go`:**
   - Расширить `publishBuiltinOpenVikingSkillsWithRetry` (или обернуть `publishFn` в health-gate): перед каждым вызовом `publishFn(attemptCtx)` выполняется `healthFn(healthCtx)` с коротким таймаутом (например `5s`).
   - Если `healthFn` возвращает ошибку, попытка завершается retryable-ошибкой **без** вызова `publishFn` (и следовательно без попадания в circuit breaker `PutSkill`).
   - Как только `healthFn` возвращает `nil`, выполняется `publishFn(attemptCtx)`.
2. **`deploy/docker/docker-compose.yml` и `docker-compose.local.yml`:**
   - Проверить `depends_on` сервиса `control-plane`: добавить `openviking: condition: service_healthy` (если отсутствует) и `restart: unless-stopped`.
3. **Тесты (`cmd/ctx-serve/`):**
   - Тест `TestPublishBuiltinOpenVikingSkillsWaitsForHealth`: `healthFn` падает первые 2 раза, затем возвращает `nil` -> убеждаемся, что `publishFn` вызвался ровно 1 раз (не 3!), и функция завершилась без ошибки.

## Code Map

- `cmd/ctx-serve/main.go` -- добавить health-gate перед публикацией builtin skills.
- `deploy/docker/docker-compose.yml` -- проверить/добавить `depends_on: openviking: condition: service_healthy`.
- `cmd/ctx-serve/main_test.go` (или `skills_startup_test.go`) -- модульный тест health-gate.

## Spec Change Log

<!-- Append-only log -->

## Review Triage Log

<!-- Append-only log -->

## Verification Strategy

- `go test -v ./cmd/ctx-serve/...`
- `ctx agent check --dir <wt>` и `ctx agent arch check --dir <wt>`.
