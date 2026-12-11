# Спецификация гигиены worktree

## ADDED Requirements

### Requirement: Классификация чистых смерженных или устаревших worktree как безопасных для очистки

`ClassifyStaleWorktrees` SHALL классифицировать любой worktree с `Dirty == false` в `SafeToPrune`, когда либо `MergedToMain == true`, либо `now.Sub(LastActivity) > staleAfter`, с сохранением исходного порядка.

#### Scenario: Чистый worktree, смерженный в main, безопасен для очистки даже при недавней активности
- **GIVEN** структура `WorktreeInfo` с `Dirty: false`, `MergedToMain: true` и `LastActivity` в пределах `staleAfter` от `now`
- **WHEN** вызывается `ClassifyStaleWorktrees`
- **THEN** worktree включается в `SafeToPrune`
- **AND** список `NeedsAttention` пуст

#### Scenario: Чистый worktree, неактивный дольше staleAfter, безопасен для очистки
- **GIVEN** структура `WorktreeInfo` с `Dirty: false`, `MergedToMain: false` и `now.Sub(LastActivity) > staleAfter`
- **WHEN** вызывается `ClassifyStaleWorktrees`
- **THEN** worktree включается в `SafeToPrune`
- **AND** список `NeedsAttention` пуст

#### Scenario: Активный чистый несмерженный worktree остается нетронутым
- **GIVEN** структура `WorktreeInfo` с `Dirty: false`, `MergedToMain: false` и `now.Sub(LastActivity) <= staleAfter`
- **WHEN** вызывается `ClassifyStaleWorktrees`
- **THEN** список `SafeToPrune` пуст
- **AND** список `NeedsAttention` пуст

### Requirement: Защита устаревших worktree с незафиксированными изменениями от скрытой очистки

`ClassifyStaleWorktrees` SHALL никогда не помещать worktree с `Dirty == true` в `SafeToPrune` и SHALL помещать любой worktree с `Dirty == true` и `now.Sub(LastActivity) > staleAfter` в `NeedsAttention`.

#### Scenario: Устаревший worktree с незафиксированными изменениями требует внимания и небезопасен для очистки
- **GIVEN** структура `WorktreeInfo` с `Dirty: true` и `now.Sub(LastActivity) > staleAfter`
- **WHEN** вызывается `ClassifyStaleWorktrees`
- **THEN** worktree включается в `NeedsAttention`
- **AND** список `SafeToPrune` пуст

#### Scenario: Устаревший смерженный worktree с незафиксированными изменениями все равно требует внимания
- **GIVEN** структура `WorktreeInfo` с `Dirty: true`, `MergedToMain: true` и `now.Sub(LastActivity) > staleAfter`
- **WHEN** вызывается `ClassifyStaleWorktrees`
- **THEN** worktree включается в `NeedsAttention`
- **AND** список `SafeToPrune` пуст

#### Scenario: Активный worktree с незафиксированными изменениями не очищается и не помечается
- **GIVEN** структура `WorktreeInfo` с `Dirty: true` и `now.Sub(LastActivity) <= staleAfter`
- **WHEN** вызывается `ClassifyStaleWorktrees`
- **THEN** список `SafeToPrune` пуст
- **AND** список `NeedsAttention` пуст
