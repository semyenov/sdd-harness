# Design: C3 Write-Scope Guard

## Архитектура

Проверка встраивается в `PolicyEngine.Evaluate` в `internal/harness/policy.go` сразу после разрешения относительного пути `relPath` внутри worktree и проверки защищённых/чувствительных путей, для любых инструментов записи/удаления (`isWrite == true`).

### Изменения в `ToolCheckInput`

```go
type ToolCheckInput struct {
    // ... существующие поля ...
    AllowedWritePaths []string
    FreezeContracts   bool
}
```

### Константа кода нарушения

```go
const StatusC3WriteScopeViolation = "c3_write_scope_violation"
```

### Логика проверки (`checkC3WriteScope`)

1. Если `!isWrite` или `relPath == ""`, проверка не применяется (чтение файлов вне `AllowedWritePaths` всегда разрешено).
2. Путь `relPath` нормализуется через `path.Clean` с удалением ведущего `./` и приведением разделителей к `/`.
3. Если `FreezeContracts == true` и `relPath` совпадает с `openspec/specs` или начинается с `openspec/specs/`, возвращается `DecisionDeny` со `Status: "c3_write_scope_violation"` и причиной на русском о заморозке контрактов.
4. Если `len(AllowedWritePaths) == 0`, проверка префиксов пропускается (режим обратной совместимости).
5. Иначе каждый элемент `AllowedWritePaths` нормализуется (удаляются пробелы, ведущие `./` и `/`, завершающие `/`). Пустые элементы игнорируются; если после нормализации не осталось валидных префиксов, срабатывает fail-closed отказ.
6. Совпадение по префиксу выполняется строго по границе сегмента пути: `relPath == prefix || strings.HasPrefix(relPath, prefix+"/")` (или `prefix == "."` для корня). Это предотвращает ложное совпадение `internal/harness2/a.go` с префиксом `internal/harness`.
7. При несовпадении возвращается `DecisionDeny` со `Status: "c3_write_scope_violation"` и понятной причиной на русском, содержащей путь и разрешённые префиксы.
