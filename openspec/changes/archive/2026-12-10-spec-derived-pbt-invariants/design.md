# Design: Spec-Derived Property-Based Testing (Invariant Blocks)

## Формат блока в спецификации

Внутри `spec.md` рядом с `#### Scenario:` допускаются опциональные блоки:

```markdown
#### Invariant: Round-trip serialization preserves fields
- FORALL valid Task objects
- HOLDS Decode(Encode(task)) == task
```

Также допускаются блоки со свободным описанием свойства без явных строк `FORALL` / `HOLDS`.

## API в `internal/openspec/invariant_spec.go`

- `SpecInvariant`:
  - `Title string` — заголовок после `#### Invariant:`.
  - `ForAll string` — содержимое строк `FORALL` (если присутствуют).
  - `Holds string` — содержимое строк `HOLDS` (если присутствуют).
  - `Description string` — текстовое описание свойства (все прочие непустые строки блока).
  - `Line int` — 1-based номер строки заголовка в исходном markdown.
- `ParseSpecInvariants(specMarkdown string) []SpecInvariant`:
  - Игнорирует fenced code blocks (`` ``` `` и `~~~`).
  - Разбирает каждый заголовок `#### Invariant: <title>` до следующего markdown-заголовка любого уровня или конца файла.
- `InvariantCoverageItem` и `InvariantCoverageReport`:
  - `Total`, `Covered`, `Uncovered`, `Items`, `PropertyFns`, `ScanErrors`.
- `CheckInvariantTestCoverage(invariants []SpecInvariant, testDir string) InvariantCoverageReport`:
  - Рекурсивно обходит `testDir`, парсит `*_test.go` через `go/parser` и `go/ast` (без запуска компилятора или внешних процессов).
  - Собирает top-level функции `Fuzz*` и `TestProperty*` (с `Recv == nil`).
  - Сопоставляет каждый инвариант с найденной функцией по:
    1. точному совпадению нормализованного заголовка инварианта с суффиксом имени функции;
    2. упоминанию заголовка инварианта в doc-комментарии функции;
    3. пересечению значимых токенов заголовка инварианта и имени функции.
