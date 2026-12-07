# Design: human-agent-coordination-and-ops

## Architectural Decisions

1. **Кросс-worktree анализ волн (`internal/openspec/wave_dag.go`, `internal/ctxclient/brief.go`):**
   - `AnalyzeActiveWavesAcrossRoots(roots []string) (WavePlanReport, error)` дедуплицирует канонические пути, собирает множество `archived` со всех переданных корней (включая `main`) и объединяет все активные `openspec/changes/<slug>` из всех worktree (если один и тот же `<slug>` присутствует в нескольких корнях, приоритет отдается первому по порядку в `roots`, т.е. текущему worktree).
   - `AnalyzeActiveWaves(repoRoot)` делегирует в `AnalyzeActiveWavesAcrossRoots([]string{repoRoot})`.
   - `BuildBrief` (`internal/ctxclient/brief.go`) передает `[absDir, mainRoot, linkedWorktrees...]` в `AnalyzeActiveWavesAcrossRoots`, так что и `ctx agent brief`, и `ctx status` видят реальные кросс-worktree зависимости (`blocked_by`) и пересечения `owned_paths`.

2. **Декларация scope на старте (`internal/ctxclient/workflow.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/main.go`):**
   - `StartFeatureOptions` расширяется полями `Wave int`, `OwnedPaths []string`, `DependsOn []string`.
   - Если задано хотя бы одно из них, `StartFeature` записывает валидный YAML frontmatter в начало `openspec/changes/<slug>/proposal.md` (валидируемый через `ParseProposalWaveMetadata`).
   - После создания worktree `StartFeature` запускает `AnalyzeActiveWavesAcrossRoots` по `mainRoot` + всем связанным worktree и заполняет `StartFeatureResult.OverlapWarnings` (не блокируя старт, но сразу предупреждая агента и человека о пересечении `owned_paths` или невыполненных `depends_on`).

3. **Автозакрытие устаревших `ActionPage` при завершении задачи (`internal/api/tasks.go`):**
   - В `PATCH /api/v1/tasks/{id}`, если `updated.Status == contracts.TaskStatusDone || updated.Status == contracts.TaskStatusArchived`, вызывается `deps.Repo.ListActionPages(ctx, store.ActionPageFilter{TaskID: updated.ID, Status: store.ActionPageStatusOpen, Limit: 200})`.
   - Для каждой открытой страницы вызывается `deps.Repo.CloseActionPage(ctx, p.ID, actor.ID, "Задача завершена ("+string(updated.Status)+")")` с записью `EventActionPageClosed` и `audit_events` (`action_page.closed`, `reason="auto_close_on_task_"+string(updated.Status)`), соблюдая `Audience` (`visible_actors` для restricted).
   - Это best-effort post-commit шаг (ошибка закрытия отдельной страницы не откатывает обновление задачи), гарантирующий чистоту `/inbox` после `ctx agent finish --merge`.

4. **Операторская команда `ctx apply` (`cmd/ctx/human_cmd.go`, `cmd/ctx/main.go`) + запрет в `PolicyEngine` (`internal/harness/policy.go`):**
   - В `cmd/ctx/human_cmd.go` выделяется чистая тестируемая функция планирования `PlanApplyActions(changedFiles []string, forceAll bool) ApplyPlan` (`NeedInstallLocal bool`, `NeedReloadCP bool`, `ChangedLocal []string`, `ChangedCP []string`):
     - `NeedInstallLocal`: любые изменения под `cmd/ctx/`, `cmd/harnessd/`, `cmd/harness-hook/`, `internal/ctxclient/`, `internal/harness/`, `internal/openspec/`, `internal/hookwire/`, `internal/adapters/`, `go.mod`, `go.sum`, `Makefile`, `scripts/launch-harnessd-local.sh`.
     - `NeedReloadCP`: любые изменения под `cmd/control-plane/`, `internal/api/`, `internal/store/`, `internal/jobs/`, `internal/sources/`, `internal/contextpack/`, `internal/openviking/`, `internal/contracts/`, `deploy/docker/`, `go.mod`, `go.sum`.
   - `ApplyCmd` перед выполнением:
     1. Проверяет, что репозиторий чист (или предупреждает, при `--dry-run` просто печатает план).
     2. Проверяет `AuditSpool.UnresolvedMarkers()` (если есть неразрешенные маркеры и не задан `--force` -> отказывает с подсказкой `ctx unlock`).
     3. Проверяет активные `agent_leases` через `GET /api/v1/leases?active_only=true` (fail-open только если control-plane недоступен; если найдены активные leases в состоянии `working` и `NeedInstallLocal == true` и не задан `--force` -> отказывает с перечислением активных агентов, чтобы не перезапустить `harnessd` посреди хода агента!).
     4. Запускает `make install-local` и/или `make reload-cp` через `os/exec` с явными аргументами (без shell-интерполяции) и при успехе записывает `HEAD` SHA в `<git-common-dir>/sdd-last-applied-sha`.
   - В `internal/harness/policy.go` `ctx apply` добавляется в список человеческих команд (рядом с `ctx unlock`, `ctx approve`, `ctx reject`), чтобы ИИ-агенты не могли сами перезапускать хостовые бинарники или Docker-контейнеры.

5. **Статус неразрешенных маркеров аудита в `BriefSummary` (`internal/ctxclient/brief.go`):**
   - `BuildBrief` в режиме best-effort читает маркеры из локального `AuditSpool` (`SDD_HARNESS_STATE_DIR`, по умолчанию `/tmp`) без падения, если spool отсутствует, и заполняет `BriefSummary.UnresolvedAuditMarkers` (`Count`, `Summary`). `ctx status` и `ctx agent brief` выводят явную строку предупреждения с подсказкой `ctx unlock`, когда `Count > 0`.

## Verification Plan

- Unit-тесты:
  1. `internal/openspec/wave_dag_test.go`: `AnalyzeActiveWavesAcrossRoots` находит `PathOverlaps` и `BlockedBy` между двумя отдельными каталогами worktree, а архивированная в `main` зависимость снимает `BlockedBy`.
  2. `internal/ctxclient/agent_ops_test.go`: `StartFeature` с `OwnedPaths`/`DependsOn`/`Wave` генерирует валидный frontmatter в `proposal.md` и возвращает `OverlapWarnings` при пересечении с соседним worktree; `BuildBrief` включает кросс-worktree `WavePlan` и `UnresolvedAuditMarkers`.
  3. `internal/api/tasks_test.go` (или `action_pages_test.go`): перевод задачи `PATCH /api/v1/tasks/{id}` в `done` автоматически закрывает открытые `ActionPage` этой задачи и не трогает уже `answered` страницы и страницы других задач.
  4. `cmd/ctx/apply_test.go`: `PlanApplyActions` точно разделяет `install-local` и `reload-cp`; `ctx apply --dry-run` печатает план без мутаций; `ctx apply` без `--force` блокируется при активном `working` lease или неразрешенном маркере аудита.
  5. `internal/harness/harness_test.go`: `PolicyEngine` отклоняет `ctx apply` и `ctx apply --force` от ИИ-агента.
- `ctx agent check` (`go-vet`, `go-test`), `go test -race ./...`, `ctx agent spec validate`.

## Review Pass 1

- Проверен полный diff в `internal/openspec/wave_dag.go`, `internal/ctxclient/{brief,workflow}.go`, `internal/api/tasks.go`, `internal/contracts/contracts.go`, `internal/harness/policy.go`, `cmd/ctx/{apply_cmd,agent_cmd,main}.go` и тестах.
- Подтверждено: `inspectUnresolvedAuditMarkersReadOnly` не создает каталогов на диске, `ctx apply` использует явные аргументы `os/exec` без shell-интерполяции и заблокирован для агентов в `PolicyEngine`, `autoCloseOpenTaskActionPages` соблюдает `AudienceRestricted` (`visible_actors`) и не трогает `answered`/`closed` страницы и другие задачи.
- Находки: `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`.
