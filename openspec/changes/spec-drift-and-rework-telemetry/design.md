# Design: Spec-to-Code Drift Detection and Short-Term Rework Telemetry

## Архитектура

Реализация размещается в `internal/openspec/spec_drift.go` без внешних зависимостей и без вызовов `git` (чистые функции поверх срезов путей), что обеспечивает детерминизм и простоту тестирования.

### Типы данных

- `SpecDriftReport`:
  - `Status string` (`"clean"` или `"orphan_changes"`)
  - `OrphanCodeFiles []string` (отсортированный дедуплицированный список production-файлов без сопутствующей правки спецификации)
  - `ChangedSpecFiles []string` (отсортированный список затронутых файлов спецификаций)
  - `ExistingSpecCount int` (число уникальных существующих спецификаций из `existingSpecs`)
- `ChurnReport`:
  - `TotalEdits int` (суммарное число правок файлов по всем коммитам окна)
  - `UniqueFiles int` (число уникальных файлов в окне)
  - `ReworkRatio float64` (`len(HighChurnFiles) / UniqueFiles`, либо `0` при `UniqueFiles == 0`)
  - `HighChurnFiles []string` (отсортированный список файлов, затронутых в >= 2 коммитах окна)

### Нормализация путей

Все пути приводятся к `/` (`filepath.ToSlash`), обрезаются пробелы и ведущий префикс `./`. Пустые строки игнорируются.

### Правила `DetectSpecDrift`

1. Файл считается спецификацией, если его нормализованный путь начинается с `openspec/specs/` или `openspec/changes/`.
2. Файл считается production-кодом, если его нормализованный путь начинается с `cmd/` или `internal/` и не заканчивается на `_test.go`.
3. Если среди `changedFiles` есть хотя бы один файл спецификации или нет ни одного production-файла, `Status` равен `"clean"` и `OrphanCodeFiles` пуст.
4. Если среди `changedFiles` есть production-файлы и нет ни одного файла спецификации, `OrphanCodeFiles` содержит отсортированный список этих production-файлов, а `Status` равен `"orphan_changes"`.

### Правила `ComputeShortTermChurn`

1. Для каждого коммита из `commitFiles` выполняется дедупликация нормализованных путей внутри коммита.
2. Для каждого уникального пути в коммите счётчик правок увеличивается на 1, а `TotalEdits` увеличивается на 1.
3. `HighChurnFiles` содержит все файлы со счётчиком >= 2 в лексикографическом порядке.
4. `ReworkRatio` вычисляется как `float64(len(HighChurnFiles)) / float64(UniqueFiles)` (при `UniqueFiles == 0` возвращается `0`).
