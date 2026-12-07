# Capability Delta: tui-cli

## ADDED Requirements

### Requirement: Кросс-worktree планировщик волн и декларация `owned_paths` на старте
`openspec.AnalyzeActiveWavesAcrossRoots` and `ctx agent brief` / `ctx status` SHALL aggregate active OpenSpec changes across the main worktree and all linked feature worktrees (while reading archived changes across roots) so `blocked_by` dependencies and `owned_paths` overlaps are visible across parallel agent sessions. `ctx start` and `ctx agent start` SHALL accept optional `--wave`, `--owned-path`, and `--depends-on` flags, write valid YAML frontmatter into `proposal.md`, and surface immediate overlap warnings when another active worktree already claims overlapping `owned_paths`.

#### Scenario: Пересечение `owned_paths` между двумя отдельными worktree обнаруживается в `brief` и на `start`
- **GIVEN** worktree `.worktrees/feat-a` имеет активное изменение `a` с `owned_paths: [internal/api/task_mail.go]`
- **WHEN** запускается `ctx agent start b --owned-path internal/api/task_mail.go` и затем `ctx agent brief`
- **THEN** `StartFeature` записывает валидный frontmatter в `proposal.md` ветки `feat/b` и возвращает предупреждение о пересечении с `a`, а `WavePlan.PathOverlaps` в `BriefSummary` фиксирует пересечение `a` и `b` по `internal/api/task_mail.go`

### Requirement: Операторская команда `ctx apply` с защитой активных агентов и маркеров аудита
CLI `ctx` SHALL provide a human-only `ctx apply [--dry-run] [--all] [--force]` command that inspects files changed since `<git-common-dir>/sdd-last-applied-sha` (or all targets with `--all`) to plan `make install-local` (CLI/harnessd/hook changes) and/or `make reload-cp` (control-plane/API/store changes), refuses without `--force` when unresolved `harnessd` audit markers exist or active `working` agent leases would be disrupted by `install-local`, supports `--dry-run` without executing builds or writing state, and persists `HEAD` SHA upon successful application.

#### Scenario: `ctx apply --dry-run` точно определяет цели пересборки, а активный lease или маркер аудита блокирует запуск без `--force`
- **GIVEN** репозиторий, где изменились файлы `internal/api/tasks.go` и `internal/harness/policy.go`
- **WHEN** оператор запускает `ctx apply --dry-run`, а затем `ctx apply` при наличии активного `working` agent lease или неразрешенного маркера аудита
- **THEN** `--dry-run` выводит план с обоими шагами (`install-local` и `reload-cp`) без мутаций, а `ctx apply` без `--force` завершается ошибкой с предупреждением об активном агенте или незакрытом маркере аудита

### Requirement: Видимость неразрешенных маркеров аудита в `ctx status` и `ctx agent brief`
`BuildBrief`, `ctx status`, and `ctx agent brief` SHALL include a read-only summary of unresolved `harnessd` audit markers from the local `AuditSpool` (when present) and display a clear warning directing the operator to `ctx unlock`.

#### Scenario: Неразрешенный маркер аудита отображается в `ctx agent brief`
- **GIVEN** в `SDD_HARNESS_STATE_DIR` присутствует 1 неразрешенный pre-action маркер аудита
- **WHEN** вызывается `BuildBrief` / `ctx agent brief`
- **THEN** `BriefSummary.UnresolvedAuditMarkers` содержит `Count=1`, а текстовый вывод предупреждает оператора о блокировке и команде `ctx unlock`
