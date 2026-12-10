# Proposal: Spec-Derived Property-Based Testing (Invariant Blocks)

## Проблема

OpenSpec-спецификации хорошо описывают конкретные примеры поведения через `#### Scenario:` (`GIVEN/WHEN/THEN`), но не фиксируют универсальные свойства (инварианты), которые должны выполняться для всех допустимых входов (например, идемпотентность, round-trip сериализация, сохранение порядка или монотонность). Из-за этого свойственные (property-based) и fuzz-тесты (`Fuzz*`, `TestProperty*`) не связаны со спецификацией, и невозможно автоматически проверить, покрыты ли заявленные инварианты тестами.

## Решение

Добавить в `internal/openspec/` поддержку опциональных блоков `#### Invariant: <title>` в спецификациях OpenSpec и проверку их покрытия тестами на базе `go/ast`:

1. `ParseSpecInvariants(specMarkdown string) []SpecInvariant` — детерминированный парсер блоков `#### Invariant: <title>` с извлечением `FORALL`, `HOLDS` и произвольного описания свойства.
2. `CheckInvariantTestCoverage(invariants []SpecInvariant, testDir string) InvariantCoverageReport` — pure-Go `go/ast` сканер `*_test.go` в указанной директории, который находит функции `Fuzz*` и `TestProperty*` и сопоставляет их с заявленными инвариантами.

## Вне скоупа

- Автоматическая генерация кода `Fuzz*` или `TestProperty*` тестов.
- Запуск `go test -fuzz` из самого анализатора.
- Обязательность блоков `#### Invariant:` во всех спецификациях (блоки остаются опциональными).
