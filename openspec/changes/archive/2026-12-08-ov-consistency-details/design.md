# Design: Детализация отчета консистентности OpenViking

## Architecture

- В `internal/openviking/interfaces.go` в `ConsistencyReport` добавляется `Breakdown map[string]int`.
- В `internal/openviking/observer.go` функция `parseConsistencyReport(uri, raw)`:
  1. Определяет `Consistent` из верхних булевых/строковых индикаторов (`consistent`, `is_consistent`, `ok`, `status`).
  2. Собирает категории в `breakdown := map[string]int{}` по спискам (`fs_only`, `vector_only`, `missing_in_vector`, `missing_in_fs`, `drifted`, `mismatched`, `stale`, `unindexed`, `missing`, `orphans`) и числовым счетчикам (`missing_count`, `orphan_count`, `drifted_count`, `stale_count`, `unindexed_count`), включая вложенные `raw["details"]` / `raw["counts"]`.
  3. Вычисляет `IssueCount`: приоритетно берет `issue_count`/`inconsistent_count`/`total_issues`, иначе сумму категорий `breakdown`, иначе длину `issues`/`inconsistencies`.
  4. Если `IssueCount > 0`, принудительно выставляет `Consistent = false`.
  5. Если явный `Summary` отсутствует, формирует отсортированную строку `k1=v1, k2=v2` из `breakdown` (или `"inconsistent_no_details"`, если `Consistent == false` и `breakdown` пуст).

## Code Map

- `internal/openviking/interfaces.go` — добавление `Breakdown map[string]int` в `ConsistencyReport`.
- `internal/openviking/observer.go` — обновленный `parseConsistencyReport` и вспомогательный сборщик категорий.
- `internal/openviking/observer_test.go` — unit-тесты на `fs_only`/`vector_only`, `details`, `drifted`, и `consistent=false` без деталей.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/openviking/... ./internal/api/... -run "TestObserver|TestConsistency|TestOpenVikingOps"`
- `go vet ./...`
- `ctx agent spec validate --dir <wt> --change ov-consistency-details`
