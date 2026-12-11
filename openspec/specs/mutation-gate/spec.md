# Спецификация: гейт мутационного тестирования

## Назначение

Обеспечить детерминированный верификационный гейт мутационного тестирования (`gremlins`) для критических Go-пакетов (`internal/security`, `internal/harness`, `internal/store`) с порогом эффективности мутаций и селективным запуском по изменённым файлам.

## ADDED Requirements

### Requirement: Разбор отчёта gremlins и расчёт эффективности мутаций

Система MUST разбирать JSON и текстовый вывод `gremlins unleash` через `ParseGremlinsOutput(raw, minEfficacy)`, вычислять `Efficacy = Killed / (Killed + Lived)` и выставлять `Passed = true` только при `Killed + Lived > 0` и `Efficacy >= minEfficacy` (с порогом по умолчанию `0.80`, если передан `minEfficacy <= 0`).

#### Scenario: JSON-отчёт gremlins проходит гейт при эффективности >= 0.80
- GIVEN JSON-отчёт `gremlins unleash` с `mutants_killed: 16`, `mutants_lived: 4`, `mutants_timed_out: 1`, `mutants_not_covered: 2`
- WHEN вызывается `ParseGremlinsOutput(raw, 0.80)`
- THEN возвращается `MutationResult` с `Killed: 16`, `Lived: 4`, `TimedOut: 1`, `NotCovered: 2`, `Efficacy: 0.80` и `Passed: true`

#### Scenario: Текстовый отчёт gremlins не проходит гейт при эффективности ниже порога
- GIVEN текстовый вывод `gremlins unleash` с `Killed: 7, Lived: 3, Not covered: 1, Timed out: 0`
- WHEN вызывается `ParseGremlinsOutput(raw, 0.80)`
- THEN возвращается `MutationResult` с `Killed: 7`, `Lived: 3`, `Efficacy: 0.70` и `Passed: false`

#### Scenario: Пустой или невалидный вывод завершается fail-closed
- GIVEN пустая строка или вывод без метрик мутаций (`Killed == 0` и `Lived == 0`)
- WHEN вызывается `ParseGremlinsOutput(raw, 0.80)`
- THEN возвращается `MutationResult` с `Efficacy: 0` и `Passed: false`

### Requirement: Селективный отбор критических пакетов по изменённым файлам

Система MUST через `ShouldRunMutationGate(changedFiles, cfg)` возвращать отсортированный дедуплицированный список затронутых критических Go-пакетов, соответствующих `cfg.CriticalPrefixes` (по умолчанию `internal/security`, `internal/harness`, `internal/store`), игнорируя не-Go файлы и пакеты вне критических префиксов.

#### Scenario: Изменения в критических пакетах выбираются для мутационного прогона
- GIVEN список изменённых файлов `["internal/security/redact.go", "internal/store/pg/repo.go", "internal/harness/policy.go", "internal/harness/policy_test.go"]` и конфигурация по умолчанию
- WHEN вызывается `ShouldRunMutationGate(changedFiles, DefaultMutationGateConfig())`
- THEN возвращается отсортированный список `["internal/harness", "internal/security", "internal/store/pg"]`

#### Scenario: Некритические пакеты и не-Go файлы игнорируются
- GIVEN список изменённых файлов `["cmd/ctx/main.go", "internal/security/README.md", "internal/store_extra/foo.go"]` и конфигурация по умолчанию
- WHEN вызывается `ShouldRunMutationGate(changedFiles, DefaultMutationGateConfig())`
- THEN возвращается пустой список пакетов
