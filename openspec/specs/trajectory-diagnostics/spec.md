# Возможность: trajectory-diagnostics

Детерминированная диагностика траекторий выполнения агента в `internal/contracts`, выявляющая повторяющиеся антипаттерны и отслеживающая восстановление после ошибок в сравнении с неустраненными первопричинными ошибками.

## ADDED Requirements

### Requirement: Обнаружение антипаттерна search_loop

`DiagnoseTrajectory` MUST формировать замечание `search_loop` всякий раз, когда происходят 4 или более последовательных события `search` без промежуточного действия `edit` или `verify` (или другого действия, отличного от `search`).

#### Scenario: Четыре и более последовательных события search вызывают search_loop
- **GIVEN** траектория, содержащая 4 последовательных события с `ActionKind: "search"`
- **WHEN** вызывается `DiagnoseTrajectory(events)`
- **THEN** `TrajectoryDiagnosis.AntiPatterns` содержит замечание с `Kind: "search_loop"` и `Count: 4`

#### Scenario: Три последовательных события search с последующим edit не вызывают search_loop
- **GIVEN** траектория, содержащая 3 последовательных события `search`, за которыми следуют событие `edit` и событие `test`
- **WHEN** вызывается `DiagnoseTrajectory(events)`
- **THEN** `TrajectoryDiagnosis.AntiPatterns` не содержит `search_loop`

### Requirement: Обнаружение антипаттерна reread_churn

`DiagnoseTrajectory` MUST формировать замечание `reread_churn` всякий раз, когда один и тот же непустой `Target` читается 3 или более раз без промежуточного события `edit` для этого `Target`.

#### Scenario: Трехкратное чтение одного и того же целевого объекта без edit вызывает reread_churn
- **GIVEN** траектория с 3 событиями `read` для `internal/contracts/contracts.go` без промежуточного события `edit` для этого целевого объекта
- **WHEN** вызывается `DiagnoseTrajectory(events)`
- **THEN** `TrajectoryDiagnosis.AntiPatterns` содержит замечание с `Kind: "reread_churn"`, `Target: "internal/contracts/contracts.go"` и `Count: 3`

#### Scenario: Промежуточное событие edit сбрасывает счетчик повторных чтений для целевого объекта
- **GIVEN** траектория с 2 событиями `read` для `file.go`, затем событием `edit` для `file.go`, затем еще 2 событиями `read` для `file.go` и событием `verify`
- **WHEN** вызывается `DiagnoseTrajectory(events)`
- **THEN** `TrajectoryDiagnosis.AntiPatterns` не содержит `reread_churn`

### Requirement: Обнаружение антипаттерна verification_skip

`DiagnoseTrajectory` MUST формировать замечание `verification_skip` всякий раз, когда существует хотя бы одно событие `edit` и после последнего `edit` не происходит ни одного события `test` или `verify`.

#### Scenario: Событие edit без последующего test или verify вызывает verification_skip
- **GIVEN** траектория, завершающаяся событием `edit` (или за которым следуют только события `read`/`search`/`tool`)
- **WHEN** вызывается `DiagnoseTrajectory(events)`
- **THEN** `TrajectoryDiagnosis.AntiPatterns` содержит замечание с `Kind: "verification_skip"`, ссылающееся на последнее событие `edit`

#### Scenario: Событие edit с последующим test или verify не вызывает verification_skip
- **GIVEN** траектория с событием `edit`, за которым следует событие `test` или `verify`
- **WHEN** вызывается `DiagnoseTrajectory(events)`
- **THEN** `TrajectoryDiagnosis.AntiPatterns` не содержит `verification_skip`

### Requirement: Отслеживание жизненного цикла ошибок и определение первопричины

`DiagnoseTrajectory` MUST отслеживать события с `EffectLabel: "error"`: когда последующее событие `test` или `verify` завершается успешно (`EffectLabel: "ok"`) для того же `Target` (или с пустым `Target` на уровне всего набора тестов), соответствующие неустраненные ошибки помечаются как восстановленные (`RecoveredErrors++`). Все оставшиеся неустраненные ошибки увеличивают `UnresolvedErrors`, а `EventID` последней неустраненной ошибки записывается в `RootCauseEventID`.

#### Scenario: Ошибка с последующим успешным test для того же целевого объекта помечается как восстановленная
- **GIVEN** траектория с событием `error` для `pkg/foo`, за которым следуют событие `edit` и событие `test` с `EffectLabel: "ok"` для `pkg/foo`
- **WHEN** вызывается `DiagnoseTrajectory(events)`
- **THEN** `RecoveredErrors` равен `1`, `UnresolvedErrors` равен `0`, а `RootCauseEventID` пуст

#### Scenario: Неустраненные ошибки увеличивают UnresolvedErrors и устанавливают RootCauseEventID в последнюю неустраненную ошибку
- **GIVEN** траектория с двумя событиями `error` (`ev-1`, `ev-2`) для `pkg/foo` без последующего успешного (`ok`) события `test` или `verify`
- **WHEN** вызывается `DiagnoseTrajectory(events)`
- **THEN** `RecoveredErrors` равен `0`, `UnresolvedErrors` равен `2`, а `RootCauseEventID` равен `"ev-2"`
