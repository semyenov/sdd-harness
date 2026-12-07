# Capability: team-context-hub

## ADDED Requirements

### Requirement: Типизированный адаптер OpenViking поверх официального Go SDK с отказоустойчивостью
When `control-plane` communicates with OpenViking, `internal/openviking` SHALL wrap `github.com/volcengine/OpenViking/sdk/go` behind narrow domain interfaces (`Publisher`, `Searcher`, `SkillPublisher`, `TieredReader`, `Deleter`, `RelationManager`, `Browser`, `SyncWaiter`) without leaking SDK types into other packages or adding dependencies to `cmd/harness-hook`, SHALL propagate request-scoped `RequestID` via `WithOptions`, SHALL enforce per-operation timeouts, `409 path_busy` exponential backoff with jitter, idempotent `404` handling on `Rm`, a fast-fail circuit breaker for read operations, and fail-closed `viking://resources/` URI validation on all mutating calls.

#### Scenario: Повторные попытки при 409 path_busy и идемпотентное удаление Rm
- **GIVEN** OpenViking возвращает `409 Conflict` (`path_busy`) на первые две попытки `PutResource` или `Rm`, а при повторном `Rm` возвращает `404 Not Found`
- **WHEN** `control-plane` вызывает `PutResource` и `Rm` для валидного URI под `viking://resources/`
- **THEN** клиент повторяет запрос с экспоненциальной задержкой и jitter до успеха, `Rm` трактует `404 Not Found` как успешное идемпотентное удаление (`nil`), а тексты ошибок не содержат сырого тела документа или `APIKey`.

#### Scenario: Fast-fail circuit breaker при деградации OpenViking
- **GIVEN** OpenViking недоступен или превышает таймаут чтения подряд заданное число раз
- **WHEN** вызываются read-методы `Find`, `Abstract` или `Overview`
- **THEN** circuit breaker немедленно возвращает `ErrUnavailable` без ожидания сетевого таймаута до истечения окна cooldown, а после восстановления `Health`/read снова замыкает цепь.

#### Scenario: Fail-closed блокировка URI за пределами viking://resources/ и сквозной RequestID
- **GIVEN** вызов `PutResource`, `Rm`, `Link` или `Unlink` с URI вне `viking://resources/` (либо с path traversal `..` или корнем `viking://resources/` для `Rm`), а также валидный вызов с `WithRequestID(ctx, "req-123")`
- **WHEN** адаптер обрабатывает вызовы
- **THEN** невалидный URI отклоняется до сетевого вызова с `ErrInvalidURI`, а валидный вызов передает `X-Request-ID: req-123` через `WithOptions` без мутации базового клиента.
