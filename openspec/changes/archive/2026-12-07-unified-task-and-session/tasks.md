# Tasks: Волна 2 -- склейка локального SDD и серверных задач (`unified-task-and-session`)

- [x] 1. Удалить пустой шаблон `openspec/changes/unified-task-and-session/specs/unified-task-and-session/` в `phase=implement` и выполнить `ctx agent spec repin`.
- [x] 2. Добавить миграцию `internal/store/migrations/00011_unified_task_and_pins.sql` (`tasks.change_slug`, FK `task_material_pins.task_id -> tasks(id)` и `proposals.task_uuid -> tasks(id)`) и поддержку `change_slug` в `contracts`, `store` и `internal/api/tasks.go`.
- [x] 3. Добавить `TaskID` в `harness.SessionBinding`/`BriefInput`, снять взаимоисключение `SpecID`/`SpecSlug` в `detectLocalSpecChange`, вынести единый `harness.DeriveSkillStep` и обновить подсказки `harnessd` на `ctx agent ...` (+ `mail`).
- [x] 4. Добавить в `internal/ctxclient` клиентские методы задач (`Me`, `CreateTask`, `ListTasksByChangeSlug`, `GetTask`, `PatchTask`, `SyncTaskStage`), авто-привязку задачи и реального `actor_id` в `StartFeature`, синхронизацию этапа в `ctx agent phase` и `FinishChange`, а также переиспользование `harness.DeriveSkillStep` в `brief.go`.
- [x] 5. Добавить флаги `--ticket`/`--project` в `ctx agent start`, поддержку `--timeout 0`/`2h` в `page wait`/`mail wait` и авто-подхват `--task-id` из `.ctx/session.json`/`.task-id` в `ctx agent page` и `ctx agent mail`.
- [x] 6. Написать автотесты (`internal/api/unified_task_session_test.go`, `cmd/ctx/agent_task_binding_test.go`, обновления `harness_test.go`, `agent_page_test.go`) и прогнать `ctx agent check` и `ctx agent spec validate`.
