# Proposal: C3 Write-Scope Guard для параллельных worktree

## Проблема

При параллельной работе нескольких агентов в изолированных git worktree на одном репозитории (C3-декомпозиция задач) необходимо гарантировать, что каждый агент изменяет только выделенные ему каталоги/префиксы и не мутирует общие контракты в `openspec/specs/`, когда включён режим заморозки контрактов (`FreezeContracts`). Без жёсткой проверки на уровне `PolicyEngine` параллельные ветки создают конфликты слияния и нарушают изоляцию скоупа.

## Решение

Добавить в `internal/harness` проверку `C3 Write-Scope Guard`:
- Расширить `ToolCheckInput` полями `AllowedWritePaths []string` и `FreezeContracts bool`.
- При пустом `AllowedWritePaths` сохранять обратную совместимость (проверка write-scope не блокирует).
- При заданном `AllowedWritePaths` блокировать любые операции записи/удаления файлов за пределами разрешённых префиксов с `DecisionDeny`, статусом `c3_write_scope_violation` и понятной причиной на русском языке.
- При `FreezeContracts: true` блокировать любые операции записи/удаления под `openspec/specs/` (даже если `openspec/` или `openspec/specs/` указан в `AllowedWritePaths`) с `DecisionDeny`, статусом `c3_write_scope_violation` и понятной причиной на русском языке.
- Сохранять чтение файлов за пределами `AllowedWritePaths` полностью разрешённым.

## Объём изменений

- `openspec/changes/c3-write-scope-guard/` -- спецификация и план.
- `internal/harness/c3_write_scope.go` -- нормализация путей и функция проверки write-scope и заморозки контрактов.
- `internal/harness/policy.go` -- поля `AllowedWritePaths`, `FreezeContracts` в `ToolCheckInput` и вызов проверки в `PolicyEngine.Evaluate`.
- `internal/harness/c3_write_scope_test.go` -- автоматизированные unit-тесты всех сценариев.
