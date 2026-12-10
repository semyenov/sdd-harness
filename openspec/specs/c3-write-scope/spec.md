# C3 Write-Scope Guard Specification

## Purpose

Обеспечить изоляцию записи файлов для параллельных агентов в worktree по списку разрешённых префиксов (`AllowedWritePaths`) и защитить замороженные контракты в `openspec/specs/` при `FreezeContracts: true`.

## ADDED Requirements

### Requirement: Совместимость при пустом AllowedWritePaths

Система MUST не блокировать операции записи по правилу write-scope, если `AllowedWritePaths` не задан (пуст) и `FreezeContracts` равен `false`.

#### Scenario: Запись разрешена при пустом AllowedWritePaths
- GIVEN `PolicyEngine` в фазе `implement` с пустым `AllowedWritePaths` и `FreezeContracts: false`
- WHEN агент вызывает `write_file` для `internal/harness/example.go`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionAllow`

### Requirement: Ограничение записи разрешёнными префиксами

Когда `AllowedWritePaths` задан, система MUST разрешать запись и удаление только для файлов внутри указанных префиксов (с учётом границ сегментов пути) и блокировать остальные пути с `DecisionDeny`, статусом `c3_write_scope_violation` и понятной причиной на русском.

#### Scenario: Запись внутри разрешённого префикса разрешена
- GIVEN `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness/"]`
- WHEN агент вызывает `edit_file` для `internal/harness/c3_write_scope.go`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionAllow`

#### Scenario: Запись или удаление за пределами разрешённых префиксов запрещены
- GIVEN `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness"]`
- WHEN агент вызывает `write_file` для `internal/store/db.go` или `delete_file` для `internal/harness2/other.go`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionDeny` со статусом `c3_write_scope_violation` и причиной на русском языке

### Requirement: Заморозка контрактов в openspec/specs

Когда `FreezeContracts: true`, система MUST блокировать любую запись или удаление файлов внутри `openspec/specs/` со статусом `c3_write_scope_violation` и причиной на русском языке, даже если путь попадает в `AllowedWritePaths` или `AllowedWritePaths` пуст.

#### Scenario: Запись в openspec/specs заблокирована при FreezeContracts
- GIVEN `PolicyEngine` в фазе `spec` с `FreezeContracts: true` и `AllowedWritePaths: ["openspec/"]`
- WHEN агент вызывает `write_file` для `openspec/specs/auth/spec.md`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionDeny` со статусом `c3_write_scope_violation` и причиной на русском языке

### Requirement: Чтение вне AllowedWritePaths остаётся разрешённым

Ограничение `AllowedWritePaths` и `FreezeContracts` MUST применяться только к операциям записи/удаления и не блокировать чтение файлов за пределами `AllowedWritePaths`.

#### Scenario: Чтение файла вне AllowedWritePaths разрешено
- GIVEN `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness/"]` и `FreezeContracts: true`
- WHEN агент вызывает `read_file` для `internal/store/db.go` или `openspec/specs/auth/spec.md`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionAllow`
