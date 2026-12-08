---
wave: 1
depends_on: []
owned_paths:
  - internal/openviking/interfaces.go
  - internal/openviking/observer.go
  - internal/openviking/observer_test.go
---

# Proposal: Детализация отчета консистентности OpenViking (`parseConsistencyReport`)

## Why

На живом OpenViking вызов `./bin/ctx agent ov consistency` вернул `consistent=false issues=0`, поскольку сервер OpenViking может возвращать детали расхождений в полях, которые текущая версия `parseConsistencyReport` в `internal/openviking/observer.go` не разбирает (например `fs_only`, `vector_only`, `missing_in_vector`, `missing_in_fs`, `drifted`, `mismatched`, `stale`, `unindexed`, `total_issues` или вложенная карта `details`). В результате оператор видит `consistent=false`, но не видит количества и категорий проблем.

## What Changes

1. Добавить в `openviking.ConsistencyReport` (`internal/openviking/interfaces.go`) опциональное поле `Breakdown map[string]int` (`json:"breakdown,omitempty"`) с санитизированными категориями расхождений.
2. Расширить `parseConsistencyReport` в `internal/openviking/observer.go`:
   - Разбирать все известные счетчики и массивы OpenViking (`issue_count`, `inconsistent_count`, `total_issues`, `missing_count`, `orphan_count`, `drifted_count`, `stale_count`, `unindexed_count`, `fs_only`, `vector_only`, `missing_in_vector`, `missing_in_fs`, `drifted`, `mismatched`, `stale`, `unindexed`, `missing`, `orphans`, `issues`, `inconsistencies`, а также вложенную карту `details`/`counts`).
   - Заполнять `Breakdown` для ненулевых категорий и формировать понятный санитизированный `Summary` из `Breakdown` (например `missing_in_vector=3, orphans=1`), если сервер не вернул явный `summary`.
   - Если `Consistent == false` и сервер не прислал ни одного счетчика/списка, сохранять честный `Summary: "inconsistent_no_details"`.
3. Добавить unit-тесты в `internal/openviking/observer_test.go` на все форматы ответа.

## Boundaries & Constraints

- **Always:** сохранять обратную совместимость JSON-схемы `ConsistencyReport` (`uri`, `consistent`, `issue_count`, `summary`); санитизировать все строковые ключи/значения без утечки секретов.
- **Ask First:** изменение URL/сигнатуры `GET /api/v1/openviking/consistency`.
- **Never:** не логировать и не возвращать сырые тела документов или произвольные строки ошибок из OpenViking.

## Non-Goals

- Автоматический запуск `Reindex` при обнаружении расхождений.
