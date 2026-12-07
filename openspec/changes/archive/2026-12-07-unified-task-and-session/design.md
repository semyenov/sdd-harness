# Design: Волна 2 -- склейка локального SDD и серверных задач (`unified-task-and-session`)

## Architecture

### 1. Миграция `internal/store/migrations/00011_unified_task_and_pins.sql` и `tasks.change_slug`
- `-- +goose Up`:
  - `ALTER TABLE tasks ADD COLUMN IF NOT EXISTS change_slug text NOT NULL DEFAULT '';`
  - `CREATE INDEX IF NOT EXISTS idx_tasks_change_slug ON tasks (change_slug) WHERE change_slug <> '';`
  - `DELETE FROM task_material_pins WHERE NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_material_pins.task_id);`
  - `ALTER TABLE task_material_pins DROP CONSTRAINT IF EXISTS fk_task_material_pins_task;`
  - `ALTER TABLE task_material_pins ADD CONSTRAINT fk_task_material_pins_task FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE;`
  - `UPDATE proposals SET task_uuid = NULL WHERE task_uuid IS NOT NULL AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = proposals.task_uuid);`
  - `ALTER TABLE proposals DROP CONSTRAINT IF EXISTS fk_proposals_task_uuid;`
  - `ALTER TABLE proposals ADD CONSTRAINT fk_proposals_task_uuid FOREIGN KEY (task_uuid) REFERENCES tasks(id) ON DELETE SET NULL;`
  - `CREATE INDEX IF NOT EXISTS idx_proposals_task_uuid ON proposals (task_uuid) WHERE task_uuid IS NOT NULL;`
- `-- +goose Down`: удаляет индексы, FK-ограничения и колонку `tasks.change_slug`.
- `contracts.Task.ChangeSlug`, `store.TaskFilter.ChangeSlug`, `store.CreateTaskInput.ChangeSlug`, `store.UpdateTaskInput.ChangeSlug`, `internal/store/tasks_sessions_{memory,postgres}.go`, `internal/api/tasks.go`.
- В `MemoryStore.SetTaskPin`: проверяется существование задачи в `m.tasks` (`ErrNotFound`, если `task_id` отсутствует) -- зеркалит FK в PostgreSQL! (Wait: проверить существующие тесты `SetTaskPin` на наличие задачи перед `SetTaskPin`!)

### 2. Единый `TaskID` в `.ctx/session.json` и автосинхронизация этапов
- `harness.SessionBinding`: новое поле `TaskID string` (`json:"task_id,omitempty"`).
- `harness.BriefInput`: новое поле `TaskID string`; `MaterializeContext` и `refreshSessionFromDisk` сохраняют `TaskID`.
- Типизированные методы в `internal/ctxclient/client.go`:
  - `Me(ctx) (*contracts.PublicActor, error)` (`GET /api/v1/me`)
  - `CreateTask(ctx, req) (*contracts.Task, error)` (`POST /api/v1/tasks`)
  - `ListTasksByChangeSlug(ctx, slug) ([]contracts.Task, error)` (`GET /api/v1/tasks?change_slug=<slug>`)
  - `GetTask(ctx, id) (*contracts.Task, error)` (`GET /api/v1/tasks/{id}`)
  - `PatchTask(ctx, id, patch) (*contracts.Task, error)` (`PATCH /api/v1/tasks/{id}`)
  - `SyncTaskStage(ctx, taskID, phase, status, specID, changeSlug) error`: читает `GetTask` -> берет актуальный `Revision` -> вызывает `PatchTask` (1 ретрай при 409).
- `ctxclient.StartFeature` (`ctx agent start <slug> [--ticket KEY] [--project KEY]`):
  - При `client != nil`:
    1. Если `opts.Actor == "" || opts.Actor == "dev"`, пытается получить реальный `actor.id` через `client.Me(ctx)`.
    2. Если задан `--ticket`, вызывает `ResolveProjectTask` (`PUT /api/v1/projects/{project}/tickets/{ticket}`), затем best-effort патчит `change_slug = slug`, `phase = spec`, `status = in_progress`.
    3. Иначе ищет `ListTasksByChangeSlug(ctx, slug)`; если не найдено -- вызывает `CreateTask` (`change_slug = slug`, `title`, `description = why`, `phase = spec`, `status = in_progress`, `assignee_actor_id = actorID`).
    4. Записывает `binding.TaskID = taskID` в `.ctx/session.json` и сохраняет `openspec/changes/<slug>/.task-id` для обратной совместимости.
- `cmd/ctx/main.go` (`WorktreePhaseCmd`, используется и в `ctx agent phase`): после `UpdateWorktreePhaseWithSpec` при `binding.TaskID != ""` best-effort вызывает `client.SyncTaskStage(ctx, binding.TaskID, phase, statusForPhase(phase), binding.SpecID, binding.SpecSlug)`.
- `ctxclient.FinishChange`: до `ArchiveChange` читает `binding.TaskID`; после успешного `--merge` (или коммита при архивации) best-effort вызывает `client.SyncTaskStage(ctx, taskID, contracts.PhaseReview, contracts.TaskDone, "", "")`.
- Авто-подхват `--task-id` в `cmd/ctx/`:
  - Общий helper `resolveTaskIDFlag(explicitTaskID, dir string) string`: возвращает `explicitTaskID`, иначе `LoadSessionBinding(dir).TaskID`, иначе `.task-id` из активного OpenSpec-изменения в `dir`.
  - Подключен в `AgentPageCreateCmd`, `AgentPageListCmd`, `AgentMailSendCmd`, `AgentMailReplyCmd`, `AgentMailThreadCmd`, `AgentMailWaitCmd` (добавлен флаг `--dir` по умолчанию `"."`, у `mail` снят жесткий `required:""` с `--task-id`, с понятной ошибкой если ни флаг, ни сессия не содержат `task_id`).

### 3. Устранение взаимного исключения `SpecID` и `SpecSlug`
- `internal/harness/engine.go` (`detectLocalSpecChange`): проверяет локальный бандл `openspec/changes/<SpecSlug>/specs/*/spec.md` всегда при `sess.SpecSlug != ""` (убираем условие `sess.SpecID != ""`).
- `internal/ctxclient/worktree.go` (`updateWorktreePhase`): при переходе в `implement` не обнуляет `binding.SpecID` насильно, а сохраняет его (или при наличии клиента подтягивает ID спецификации из `control-plane`, если slug совпадает).

### 4. Единый `harness.DeriveSkillStep` и подсказки `ctx agent ...`
- `internal/harness/engine.go`: экспортируемая функция `DeriveSkillStep(phase contracts.SDDPhase, specSlug string, localDrifted bool, activeChangesCount, openTasksCount int) string`.
- `internal/ctxclient/brief.go` (`deriveBriefSkillStep`): делегирует в `harness.DeriveSkillStep(...)`.
- `internal/harness/engine.go` (`deriveNextStepHint` и `buildGuidanceBlock`):
  - В строке `CLI (ctx agent):` добавлен `mail`.
  - Все подсказки `Next step:` используют исключительно команды `ctx agent ...` (`ctx agent start <slug>`, `ctx agent spec validate --dir . -> approval -> ctx agent phase implement --dir . --spec <slug>`, `ctx agent spec repin <slug> --dir .`, `ctx agent finish <slug> --dir .`).

## Code Map

- `internal/store/migrations/00011_unified_task_and_pins.sql` -- `tasks.change_slug`, FK `task_material_pins` и `proposals.task_uuid`.
- `internal/contracts/contracts.go`, `internal/store/interface.go`, `tasks_sessions_{memory,postgres}.go`, `internal/api/tasks.go` -- поддержка `change_slug`.
- `internal/harness/engine.go`, `brief.go` -- `SessionBinding.TaskID`, `DeriveSkillStep`, снятие взаимоисключения `SpecID`/`SpecSlug`, актуальные подсказки `ctx agent ...`.
- `internal/ctxclient/{client,workflow,worktree,agent_ops,brief}.go` -- `StartFeature` -> auto-create/bind `tasks`, `SyncTaskStage`, `FinishChange` -> `done`, переиспользование `harness.DeriveSkillStep`.
- `cmd/ctx/{agent_cmd,agent_page,agent_mail,main}.go` -- `--ticket`/`--project` в `ctx agent start`, авто-подхват `--task-id` из `.ctx/session.json`, синк этапа в `ctx agent phase`.
- Тесты: `internal/api/unified_task_session_test.go`, `cmd/ctx/agent_task_binding_test.go`, обновления `internal/harness/harness_test.go`.

## Spec Change Log

<!-- Append-only -->
- [2026-12-07 | SDD-9 | user feedback]: В `ctx agent page wait` и `ctx agent mail wait` добавлена поддержка `--timeout 0` (ждать без ограничения до ответа/закрытия) и увеличен дефолтный таймаут с `10m` до `2h`, обновлены `step-02-spec.md` и `step-05-finalize-and-sync.md`.
- [2026-12-07 | SDD-9 | user feedback]: В `step-02-spec.md` и `step-05-finalize-and-sync.md` добавлено обязательное предложение пользователю просмотреть изменения в репозитории в редакторе на CHECKPOINT 1 и CHECKPOINT 2.

## Review Triage Log

<!-- Append-only -->
- [2026-12-07 | Blind Hunter + Edge Case Hunter | Cycle 1]:
  - **[HIGH] FIX:** `PGStore.SetTaskPin` и `PGStore.CreateProposal` мапят PG FK violation (`23503`) в `store.ErrNotFound`; `MemoryStore.SetTaskPin`/`CreateProposal` проверяют существование задачи; `POST /api/v1/proposals` возвращает HTTP `404` вместо `500`; `internal/store/task_pins_test.go`, `internal/api/server_test.go`, `internal/workspacebridge/tasks.go` обновлены под FK `00011`; синхронизирован `internal/store/schema/schema.sql`.
  - **[HIGH] FIX:** `SyncTaskStage` возвращает `lastErr` при исчерпании ретраев `409 Conflict` вместо `nil`.
  - **[HIGH] FIX:** `StartFeature` сначала генерирует каркас OpenSpec (без orphan-задач при откате), вычисляет `mainRoot` для дефолтного `project`, не создает дубль при ошибке `ListTasksByChangeSlug`, пропускает `done`/`archived` задачи, не передает placeholder `"dev"` как `AssigneeActorID`, сохраняет `.ctx/materials/` (`PreserveMaterials: true`) и не сбрасывает прогресс существующей задачи тикета `--ticket`.
  - **[HIGH] FIX:** `FinishChange` ищет `.task-id` также в `openspec/changes/archive/*-<change>/`, синхронизирует `in_review` при коммите без `--merge` и `done` при `--merge` (вынесено из `if !opts.NoSync`, с отдельным таймаутом и записью ошибки вместо молчаливого `_ = ...`).
  - **[HIGH] FIX:** Удалены оставшиеся проверки `session.SpecID == ""` в `internal/ctxclient/brief.go` и `workflow.go`, `detectLocalSpecChange` согласован с `FinishChange` (`PhaseImplement || PhaseReview`), `RepinLocalSpec` сохраняет `SpecID` при том же `slug`.
  - **[MEDIUM] FIX:** `AgentPageCreateCmd` и `AgentMail*Cmd` используют `cli.clientForDir(c.Dir)`; `resolveWorktreeTaskID` валидирует UUID, поднимается к корню worktree/репозитория и поддерживает fallback на единственное активное `.task-id`; `BriefInput.TaskID` рендерится в `.ctx/brief.md`; `refreshSessionFromDisk` синхронизирует `s.TaskID` безусловно; обновлены устаревшие подсказки `ctx worktree`/`ctx spec` в `internal/harness/{engine,policy}.go`.
  - **[LOW] FIX:** `DeriveSkillStep` для `PhaseReview` с активным `specSlug` возвращает `step-05-finalize-and-sync.md` (или `step-03-implement.md` при дрейфе); `WorktreePhaseCmd` и `ctx next --run` синхронизируют этап задачи с предупреждением в stderr без сброса закрытых задач; `StartCmd` поддерживает `--ticket`/`--project`; `page wait`/`mail wait` обрабатывают `SIGINT`/`SIGTERM` и не пишут `(0s)` при `--timeout 0`.

## Verification Strategy

- `go test -race ./...` (`ctx agent check --dir <wt>`):
  - `POST/GET/PATCH /api/v1/tasks` с `change_slug` и фильтрацией `?change_slug=...`;
  - `ctx agent start <slug>` автоматически создает задачу в `tasks`, записывает `task_id` и реальный `actor_id` в `.ctx/session.json`; повторный вызов не плодит дубль; офлайн-режим продолжает работать;
  - `ctx agent page create` и `ctx agent mail send|thread` автоматически подхватывают `task_id` из `.ctx/session.json` без ручного `--task-id`;
  - `ctx agent phase implement|review` и `ctx agent finish --merge` обновляют `phase`/`status` серверной задачи;
  - `detectLocalSpecChange` срабатывает при `SpecSlug != ""` даже если задан `SpecID`;
  - `harness.DeriveSkillStep` используется единым образом в `harness` и `ctxclient`, а подсказки `harnessd` содержат `ctx agent ...` и `mail`.
- `ctx agent spec validate --dir <wt> --change unified-task-and-session`.
