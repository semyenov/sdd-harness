---
wave: 1
depends_on: []
owned_paths:
  - internal/openviking/resilience.go
  - internal/openviking/client.go
  - internal/openviking/client_test.go
  - internal/api/decision_actions.go
  - internal/api/proposal_publish_resilience_test.go
---

# Proposal: fix-openviking-proposal-publish

## Why

При утверждении командного предложения (`POST /api/v1/proposals/{id}/approve` -> `approveProposalCore` в `internal/api/decision_actions.go`) пользователи получают непрозрачную ошибку `502 Bad Gateway: publish to openviking failed` во время конкурентной синхронизации с `sdd-openviking`:

1. Запись ресурса (`POST /api/v1/content/write`) в `sdd-openviking` при параллельной синхронизации может занимать 11-13 секунд, а конкурентные записи получают `HTTP 409` с `error_code="CONFLICT"` и `error_type="ResourceBusyError"`.
2. Функция `isPathBusyErr` в `internal/openviking/resilience.go` проверяет только подстроки `"path_busy"` и `"busy"`, из-за чего пропускает `HTTP 409` с кодом `"CONFLICT"` (если сообщение не содержит `"busy"`).
3. `doWithPathBusyRetry` выполняет всего 4 попытки с `InitialInterval=150ms` (~1.05 с суммарно), чего недостаточно при удержании блокировки 11-13 секунд, а `defaultWriteTimeout` (`15s` в `internal/openviking/client.go`) слишком мал для комбинации retry-ожидания и медленной записи.
4. В `approveProposalCore` ошибка `deps.OV.PutResource(...)` полностью проглатывается без структурированного логирования и всегда отображается в `502 Bad Gateway`, даже для временных ошибок `ErrPathBusy` и `ErrUnavailable`, где корректнее возвращать `503 Service Unavailable` с понятным retryable-сообщением.

## What Changes

- Расширить `isPathBusyErr` в `internal/openviking/resilience.go` на `HTTP 409` с маркерами `CONFLICT`, `resourcebusy`, `locked`, `path_busy`, `busy`.
- Увеличить бюджет повторных попыток в `doWithPathBusyRetry` / `doSDKWriteRetry` (с ограничением максимального интервала `MaxInterval` и строгим соблюдением `opCtx` deadline).
- Увеличить `defaultWriteTimeout` в `internal/openviking/client.go` с `15s` до `30s`.
- Добавить в `approveProposalCore` (`internal/api/decision_actions.go`) структурированное zero-PII логирование `slog.WarnContext` с `proposal_id`, `viking_uri` и санитизированной ошибкой `err`, а также маппинг `ErrPathBusy` / `ErrUnavailable` -> `503 Service Unavailable` (прочие ошибки -> `502 Bad Gateway`) при сохранении идемпотентного повторного утверждения из состояния `ProposalPublishing`.
- Покрыть все сценарии автоматизированными unit-тестами в `internal/openviking/client_test.go` и `internal/api/proposal_publish_resilience_test.go`.

## Priority & Overlaps

- Активных пересекающихся изменений в `openspec/changes/` нет.
- Изменение дополняет существующие спецификации `ov-sdk-transport-and-resilience` и `team-context-hub`.

## Boundaries & Constraints

- **Always:** Сохранять zero-PII/zero-secrets инвариант в логах и ответах API; не записывать активный материал в Postgres до успешного `PutResource`; не размыкать circuit breaker на временных HTTP 409.
- **Ask First:** Любое изменение публичной схемы OpenAPI, контрактов хранилища или таймаутов, выходящих за пределы `internal/openviking` и `approveProposalCore`.
- **Never:** Не логировать сырой `Title`, `BodyText`, PII, токены или учетные данные; не ослаблять fail-closed сканирование секретов; не обходить SDD-фазы.

## Non-Goals

- Изменение протокола блокировок на стороне сервера `sdd-openviking`.
- Перевод утверждения предложений на асинхронный фоновый job River вместо синхронного HTTP-ответа.
- Изменения в других эндпоинтах или Web UI, не связанных с `approveProposalCore`.
