# Proposal: Pure-Go мутационное тестирование (gremlins) как верификационный гейт

## Проблема

Обычное покрытие тестами (line/branch coverage) не гарантирует, что тесты реально проверяют инварианты безопасности, политики хуков и целостность хранилища. В критических пакетах (`internal/security`, `internal/harness`, `internal/store`) слабые или формальные тесты могут давать высокое покрытие, но пропускать регрессии.

## Решение

Добавить в `internal/harness` детерминированный верификационный гейт мутационного тестирования на базе pure-Go инструмента `gremlins`:
- Определить конфигурацию `MutationGateConfig` с порогом эффективности по умолчанию `MinEfficacy = 0.80` и списком критических префиксов `CriticalPrefixes = ["internal/security", "internal/harness", "internal/store"]`.
- Определить структуру результата `MutationResult` (`Package`, `Killed`, `Lived`, `TimedOut`, `NotCovered`, `Efficacy`, `Passed`).
- Реализовать `ParseGremlinsOutput(raw string, minEfficacy float64) MutationResult` для разбора JSON и текстового вывода `gremlins unleash` и вычисления `Efficacy = Killed / (Killed + Lived)`.
- Реализовать `ShouldRunMutationGate(changedFiles []string, cfg MutationGateConfig) []string` для селективного отбора затронутых критических Go-пакетов.

## Объём изменений

- `openspec/changes/mutation-testing-gate/` -- спецификация, дизайн и задачи.
- `internal/harness/mutation_gate.go` -- типы конфигурации/результата, парсер вывода `gremlins` и селектор критических пакетов.
- `internal/harness/mutation_gate_test.go` -- unit-тесты на JSON/текстовый парсинг, пороги эффективности и селектор пакетов.
