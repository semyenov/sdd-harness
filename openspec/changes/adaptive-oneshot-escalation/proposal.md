# Proposal: Авто-эскалация One-Shot -> OpenSpec (SDD-32)

## Проблема

В режиме One-Shot агент может начать небольшое изменение без формального OpenSpec-цикла, но в процессе работы затронуть критические подсистемы (`internal/store/`, `internal/security/`, `internal/harness/`, `internal/store/migrations/`) или разрастись на слишком большое число верхнеуровневых пакетов (`cmd/<x>`, `internal/<x>`). Без детерминированной проверки такие изменения обходят спецификацию и архитектурный контроль.

## Решение

Добавить в `internal/harness` детерминированный guard `CheckOneShotEscalation(touchedPaths []string, maxComponents int) OneShotEscalationResult`:
- При затрагивании любого критического пути (`internal/store/`, `internal/security/`, `internal/harness/`, `internal/store/migrations/`) возвращать `Escalate: true` с причиной `oneshot_critical_path`.
- При превышении числа уникальных верхнеуровневых пакетов (`cmd/<x>`, `internal/<x>`) порога `maxComponents` (по умолчанию `2` при `maxComponents <= 0`) возвращать `Escalate: true` с причиной `oneshot_scope_exceeded`.
- Во всех остальных случаях возвращать `Escalate: false`.

## Объём изменений

- `openspec/changes/adaptive-oneshot-escalation/` -- спецификация, дизайн и список задач.
- `internal/harness/oneshot_escalation.go` -- реализация `CheckOneShotEscalation` и типов результата.
- `internal/harness/oneshot_escalation_test.go` -- unit-тесты для всех сценариев и граничных случаев.
