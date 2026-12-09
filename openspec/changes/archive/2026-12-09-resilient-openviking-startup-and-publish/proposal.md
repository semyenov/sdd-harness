# Proposal: Устойчивый старт ctx-serve и публикация в OpenViking

## Why

При совместном старте `sdd-openviking` и `sdd-control-plane` (или после перезапуска OpenViking с восстановлением RocksDB) `ctx-serve` сразу запускает `publishBuiltinOpenVikingSkillsWithRetry`, который 5 раз подряд вызывает `PutSkill` через защищенный circuit breaker'ом клиент OpenViking. В результате стартовые таймауты сами открывают глобальный circuit breaker, и последующие действия пользователя (например, «Утвердить и опубликовать» предложение) отклоняются с `503 openviking unavailable; retry the reviewed revision`, даже когда OpenViking уже поднялся.

## What Changes

- Защитить стартовую публикацию встроенных навыков в `cmd/ctx-serve/main.go`:
  - Перед вызовом `publishFn` (который использует `PutSkill` через circuit breaker) проверять готовность OpenViking через легковесный `Health(ctx)` (не открывающий circuit breaker).
  - Если `Health(ctx)` возвращает ошибку, повторять с экспоненциальным backoff, не вызывая `PutSkill` и не триггеря circuit breaker.
- Проверить и усилить `deploy/docker/docker-compose.yml` (и `docker-compose.local.yml` при необходимости):
  - Гарантировать `depends_on: openviking: condition: service_healthy` для `control-plane` и `restart: unless-stopped`.
- Добавить автоматические тесты в `cmd/ctx-serve/` на то, что `publishBuiltinOpenVikingSkillsWithRetry` не вызывает `publishFn`, пока `healthFn` возвращает ошибку, и успешно публикует навыки, как только `healthFn` становится здоровым.

## Boundaries & Constraints

- **Always:**
  - Сохранять fail-closed поведение при реальной недоступности OpenViking во время публикации предложений (не терять гарантию консистентности `proposal_publish_resilience_test.go`).
  - Не блокировать запуск HTTP-сервера `ctx-serve` ожиданием OpenViking (публикация навыков остается асинхронной в горутине).
- **Ask First:**
  - Изменение синхронного контракта `POST /api/v1/proposals/{id}/approve` (на который опираются существующие тесты `proposal_publish_resilience_test.go`).
- **Never:**
  - Не отключать circuit breaker OpenViking полностью.

## Non-Goals

- Перевод `approve` на асинхронную River-очередь (требует отдельного изменения контракта `proposal_publish_resilience_test.go` и UI-поллинга статуса `publishing`).
