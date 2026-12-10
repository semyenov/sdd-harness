# Proposal: Spec-to-Code Drift Detection and Short-Term Rework Telemetry

## Проблема

В SDD-процессе изменения production-кода в `cmd/` и `internal/` должны сопровождаться обновлениями спецификаций в `openspec/specs/` или `openspec/changes/`. Без автоматической проверки правки кода без сопутствующих изменений спецификации (orphan changes) приводят к дрейфу между спецификацией и реализацией. Кроме того, при работе агентов важно отслеживать краткосрочный churn (повторное переписывание одних и тех же файлов в окне последних коммитов), чтобы вовремя выявлять циклы переделок (rework).

## Решение

Добавить в `internal/openspec/spec_drift.go` чистые детерминированные функции анализа:

- `DetectSpecDrift(changedFiles []string, existingSpecs []string) SpecDriftReport`: выявляет изменения production-файлов в `cmd/` и `internal/` (исключая `*_test.go`), выполненные без сопутствующей правки в `openspec/specs/` или `openspec/changes/`, и выставляет статус `"clean"` или `"orphan_changes"`.
- `ComputeShortTermChurn(commitFiles [][]string) ChurnReport`: вычисляет общее число правок файлов в окне коммитов, долю повторно изменённых файлов (`ReworkRatio` = файлы с >= 2 правками / уникальные файлы) и отсортированный список `HighChurnFiles`.

## Вне скоупа

- Автоматическая генерация или обновление спецификаций по diff кода.
- Чтение git-истории напрямую внутри `internal/openspec/` (функции принимают уже собранные списки путей).
- Интеграция с CI-хуками и UI-дашбордами (подключается отдельным изменением поверх данного API).
