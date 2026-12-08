---
wave: 4
depends_on: []
owned_paths:
  - cmd/control-plane/
---

# Proposal: Фоновый retry публикации встроенных скиллов OpenViking на старте `control-plane` (`retry-builtin-skills-startup`)

## Why

При старте `sdd-control-plane` публикация встроенных скиллов (`openviking.PublishBuiltinSkills`) выполняется один раз с таймаутом 15s. Когда `sdd-openviking` еще прогревается после рестарта стека, в логах появляется `WARN publish builtin openviking skills failed: context deadline exceeded`, и скиллы не публикуются до следующего рестарта контейнера.

## What Changes

1. В `cmd/control-plane/main.go` вынести функцию `publishBuiltinSkillsWithRetry(ctx context.Context, logger *slog.Logger, publishFn func(context.Context) error, initialInterval time.Duration, maxTries uint)` на базе `github.com/cenkalti/backoff/v5` (уже в `go.mod`) с экспоненциальным backoff (до 5 попыток, по 15s на попытку, с корректной отменой по `ctx.Done()`).
2. Добавить unit-тесты в `cmd/control-plane/main_test.go`, проверяющие успех после временных ошибок, отмену по `ctx` и исчерпание попыток.

## Boundaries & Constraints

- **Always:** публикация остается неблокирующей (в фоновой горутине, не задерживает `ListenAndServe`), уважает `ctx` при graceful shutdown и не логирует секреты; не менять `go.mod`.
- **Ask First:** изменение списка встроенных скиллов.
- **Never:** не блокировать старт HTTP-сервера `control-plane` ожиданием OpenViking.

## Non-Goals

- Изменение самого `openviking.PublishBuiltinSkills`.
