# Capability: ctx-cli-and-home

## ADDED Requirements

### Requirement: Параллельное обогащение worktree и быстрый компактный `ctx agent brief`
Функции `ListWorktrees` (`internal/ctxclient/worktree.go`) и `collectLinkedWorktreeBriefsWithOptions` (`internal/ctxclient/brief.go`) SHALL оставаться отзывчивыми при большом числе связанных worktree:
- `ListWorktrees` выполняет обогащение записей параллельно в ограниченном пуле воркеров с сохранением детерминированного порядка `git worktree list --porcelain`;
- чтение прогресса задач (`DoneTasks`/`TotalTasks`) в связанных worktree при построении `BriefSummary` выполняется через легкий разбор каталога `openspec/changes/` и `tasks.md` без полного `openspec.ValidateChange` и рекурсивного обхода файлов;
- в компактном режиме (`!full`) `BriefSummary` приоритизирует локальные `.worktrees/` и активные фазы (`implement`/`review`) перед внешними субагентными worktree и ограничивает запуск `git status` на хвосте внешних worktree, сохраняя полный счетчик `len(LinkedWorktrees)` и полную информацию при `--full`.

#### Scenario: Параллельный ListWorktrees и приоритет локальных worktree в компактном brief
- **GIVEN** репозиторий с локальным worktree внутри `.worktrees/feat-active` (`phase=implement`, 1/2 задач в `tasks.md`) и внешним worktree в `phase=spec`
- **WHEN** вызываются `ListWorktrees` и компактный `BuildBriefSummaryWithOptions(..., BriefOptions{Full: false})`
- **THEN** локальный активный worktree возвращается раньше внешнего с точным прогрессом `1/2` и числом `DirtyCount`
- **AND** полный список связанных worktree сохраняет оба элемента без потери записей и без гонок под `-race`
