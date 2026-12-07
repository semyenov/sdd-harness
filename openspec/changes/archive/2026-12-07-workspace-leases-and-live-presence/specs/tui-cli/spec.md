# Delta: tui-cli

## ADDED Requirements

### Requirement: Радар конфликтов `git merge-tree` в `ctx agent brief` / `ctx status` и управление leases через `ctx agent lease`
`ctxclient.GitMergeTreeCheckRefs` SHALL parse exact conflicting file paths into `ConflictFiles []string` using native `git merge-tree --write-tree --name-only`. `ctxclient.BuildBrief` (used by `ctx agent brief` and `ctx status`) SHALL perform read-only conflict checks for active linked worktrees against `main` and pairwise against sibling active worktrees, and SHALL include active `agent_leases` from `control-plane` (fail-open when offline). CLI `ctx` SHALL provide `ctx agent lease list|takeover|release`.

#### Scenario: Брифинг обнаруживает конфликтный файл между двумя параллельными worktree до слияния
- **GIVEN** репозиторий с двумя параллельными worktree `feat-a` и `feat-b`, изменившими один и тот же файл `shared.go`
- **WHEN** разработчик или агент запускает `ctx agent brief --dir <repo> --json` или `ctx status`
- **THEN** результат содержит предупреждение о конфликте между `feat-a` и `feat-b` с точным путем `shared.go`, без модификации индекса или рабочих деревьев.
