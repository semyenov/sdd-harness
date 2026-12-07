---
wave: 1
owned_paths:
  - internal/openspec/wave_dag.go
  - internal/openspec/wave_dag_test.go
  - internal/ctxclient/brief.go
  - internal/ctxclient/workflow.go
  - internal/api/tasks.go
  - internal/harness/policy.go
  - cmd/ctx/human_cmd.go
  - cmd/ctx/agent_cmd.go
  - cmd/ctx/main.go
---
# Proposal: human-agent-coordination-and-ops

## Why

При одновременной работе человека и нескольких ИИ-агентов в разных worktree выявились 4 системных разрыва операционной модели:
1. **`openspec.AnalyzeActiveWaves` слеп к соседним worktree:** `brief.go` вызывает `AnalyzeActiveWaves(absDir)` только по текущему каталогу. Активные `openspec/changes/<slug>/proposal.md` живут внутри отдельных `.worktrees/feat-*`, поэтому `wave_plan`, `blocked_by` и `path_overlaps` не видят пересечения `owned_paths` между параллельными агентами. Кроме того, `ctx agent start` не умеет записывать `wave`/`owned_paths`/`depends_on` при создании изменения.
2. **Закрытие задачи (`done` / `archived`) оставляет висящие открытые `ActionPage` в `/inbox`:** `PATCH /api/v1/tasks/{id}` обновляет статус задачи, но не закрывает привязанные открытые страницы действий (`kind=question`/`signoff`), из-за чего в `/inbox` и `/tasks` копятся устаревшие чекпоинты уже завершенных задач.
3. **Человек вынужден вручную угадывать `make install-local` vs `make reload-cp` и рискует перезапустить `harnessd` посреди хода агента:** отсутствует единая операторская команда `ctx apply`, которая проверяет активные `agent_leases` и незакрытые маркеры `AuditSpool`, определяет по git-diff, какие компоненты изменились с прошлого применения, и безопасно обновляет локальный стенд (и строго запрещена для ИИ-агентов в `harnessd`).
4. **Заблокированные маркеры аудита `harnessd` не видны в единой сводке `ctx status` / `ctx agent brief`:** оператору приходится запускать отдельную диагностику, чтобы понять, почему агент остановился.

## What Changes

- **Кросс-worktree планировщик волн и заявленные области (`owned_paths`):**
  - Добавить `openspec.AnalyzeActiveWavesAcrossRoots(roots []string)` и подключить его в `BuildBrief` (`internal/ctxclient/brief.go`), собирая корни `main` и всех связанных worktree.
  - Добавить опциональные флаги `--wave`, `--owned-path`, `--depends-on` в `ctx start` и `ctx agent start` (`StartFeature`), формирующие YAML frontmatter в `proposal.md` и немедленно возвращающие предупреждения о пересечении `owned_paths` с другими активными worktree.
- **Автозакрытие устаревших открытых `ActionPage` при завершении задачи:**
  - В `PATCH /api/v1/tasks/{id}` (`internal/api/tasks.go`) при переводе задачи в `done` или `archived` автоматически закрывать все оставшиеся `open` `ActionPage` этой задачи с понятной причиной и записью в аудит/события.
- **Операторская команда `ctx apply` (`cmd/ctx/human_cmd.go`, `cmd/ctx/main.go`) и запрет для агентов (`internal/harness/policy.go`):**
  - Команда `ctx apply [--dry-run] [--all] [--force]` (только для человека; заблокирована для агентов в `PolicyEngine` как `ctx unlock`):
    - проверяет активные `agent_leases` и незакрытые маркеры `AuditSpool` (без `--force` отказывает в перезапуске `harnessd`, если агент прямо сейчас работает);
    - вычисляет по `git diff` от `.git/sdd-last-applied-sha` (или `--all`), нужно ли выполнить `make install-local` (CLI/harnessd/hook) и/или `make reload-cp` (Docker control-plane);
    - в `--dry-run` только печатает план без мутаций; при успешном выполнении обновляет `.git/sdd-last-applied-sha`.
- **Видимость неразрешенных маркеров аудита в `ctx agent brief` / `ctx status`:**
  - Добавить в `BriefSummary` поле `UnresolvedAuditMarkers` (read-only счетчик и краткий список из локального `AuditSpool`) и выводить предупреждение с подсказкой `ctx unlock` в `ctx status` и `ctx agent brief`.

## Impact

- Затронутые capability: `tui-cli`, `team-context-hub`, `remote-sdd-harness`.
- Совместимость: существующие `proposal.md` без frontmatter продолжают работать; существующие `ctx start` / `ctx agent start` без новых флагов работают без изменений; fail-closed ограничения `harnessd` усиливаются (добавляется запрет `ctx apply` для агентов).
