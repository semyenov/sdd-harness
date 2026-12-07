# Proposal: Волна 2 -- склейка локального SDD и серверных задач (`unified-task-and-session`)

## Why

Сейчас локальный SDD-цикл фичи (`ctx agent start` -> `.ctx/session.json` -> `openspec/changes/<slug>` -> `ctx agent finish`) и серверная модель задач (`tasks` + `/tasks` + `/t/{task_id}` + `action_pages` + `task_messages`) живут раздельно:
1. `ctx agent start <slug>` не создает серверную задачу и не записывает `task_id` в `.ctx/session.json` -- фичи не появляются в `/tasks`, а страницы подтверждения (`ctx agent page create`) без ручного `--task-id` становятся «сиротами».
2. `ctx agent phase` и `ctx agent finish` не синхронизируют этап и статус задачи в `control-plane`, а `ctx agent mail send|reply|thread|wait` требуют передавать `--task-id` вручную каждый раз.
3. `task_material_pins.task_id` и `proposals.task_uuid` не имеют внешних ключей (FK) на `tasks(id)`, а у `proposals.task_uuid` нет индекса, из-за чего возможны осиротевшие записи и full-scan.
4. `UpdateWorktreePhase` обнуляет `SpecID` при переходе в `implement`, а `detectLocalSpecChange` работает только при `SpecID == ""`, лишая локальные OpenSpec-изменения серверного `spec_id` в `admissions` и проверки дрейфа.
5. Логика определения шага навыка и следующего действия расщеплена на три реализации, а `harnessd` до сих пор советует агенту legacy-команды (`ctx worktree phase`, `ctx spec archive`) и пропускает `mail` в списке `ctx agent`.

## What Changes

1. **Миграция `00011_unified_task_and_pins.sql` и `tasks.change_slug`:**
   - Добавить колонку `change_slug text NOT NULL DEFAULT ''` в `tasks` с частичным индексом `idx_tasks_change_slug` и поддержкой фильтра/создания/обновления в `store` и `GET/POST/PATCH /api/v1/tasks`.
   - Очистить возможные осиротевшие ссылки и добавить реальные FK: `task_material_pins.task_id -> tasks(id) ON DELETE CASCADE` и `proposals.task_uuid -> tasks(id) ON DELETE SET NULL` (+ индекс `idx_proposals_task_uuid`).
   - Сохранить `tasks.pinned_uris_json` для обратной совместимости (префиксы директорий и ad-hoc `Request.PinnedURIs`).
2. **Единая привязка `TaskID` в `.ctx/session.json` и автоматическая синхронизация (`internal/harness`, `internal/ctxclient`, `cmd/ctx`):**
   - Добавить `TaskID string` (`json:"task_id,omitempty"`) в `harness.SessionBinding` и сохранять его во всех операциях обновления сессии.
   - В `ctx agent start <slug> [--ticket KEY] [--project KEY]`: при доступном `control-plane` автоматически резолвить реальный `actor_id` (`GET /api/v1/me`), создавать/находить серверную задачу в `tasks` (с `change_slug = slug`, `phase = spec`, `status = in_progress`), сохранять `TaskID` в `.ctx/session.json` и `.task-id` (строго best-effort -- офлайн-работа не ломается).
   - В `ctx agent phase` и `ctx agent finish`: best-effort синхронизировать `phase`/`status` (`in_progress`, `in_review`, `done`) серверной задачи через `PATCH /api/v1/tasks/{id}` (с чтением актуальной `revision`).
   - В `ctx agent page create|list` и `ctx agent mail send|reply|inbox|thread|wait`: сделать `--task-id` опциональным при наличии `TaskID` в `.ctx/session.json` (или `.task-id`) целевого каталога `--dir` (явный `--task-id` всегда имеет приоритет).
3. **Устранение взаимного исключения `SpecID` и `SpecSlug`:**
   - В `internal/harness/engine.go`: `detectLocalSpecChange` проверяет локальные `openspec/changes/<SpecSlug>/specs/*/spec.md` всегда при `SpecSlug != ""` (независимо от `SpecID`).
   - В `UpdateWorktreePhaseWithSpec`: не затирать `SpecID`, если `spec_slug` соответствует спецификации на сервере (при доступном `control-plane` подтягивать `SpecID` по `slug`).
4. **Единый `DeriveSkillStep` и актуальные подсказки `ctx agent ...`:**
   - Вынести каноническую функцию `harness.DeriveSkillStep` и переиспользовать ее в `internal/harness/engine.go` и `internal/ctxclient/brief.go`.
   - Обновить `deriveNextStepHint` и строку `CLI (ctx agent):` в `internal/harness/engine.go`: советовать только команды `ctx agent ...` и добавить `mail` в список подкоманд.

## Boundaries & Constraints

- **Always:**
  - Все сетевые вызовы `control-plane` внутри `ctx agent start`, `phase`, `finish` выполняются best-effort и не блокируют локальную работу в офлайне.
  - Миграция `00011` перед добавлением FK безопасно очищает/обнуляет неконсистентные ссылки, чтобы не падать на существующих базах данных, и имеет обратимый `-- +goose Down`.
  - Сохранить обратную совместимость `tasks.pinned_uris` и контракта `expected_revision` в `PATCH /api/v1/tasks/{id}`.
- **Ask First:**
  - Полное удаление `tasks.pinned_uris_json` или `task_workflows` (относится к Волнам 3-4).
- **Never:**
  - Не создавать дубликаты задач при повторном `start` для одного `change_slug` или `project+ticket`.
  - Не советовать агенту в подсказках `harnessd` команды, которые сам же `harnessd` блокирует политикой.

## Non-Goals

- Объединение `/p/{id}`, `/review/{id}`, `proposals/approve` и `specs/approve` (Волна 3).
- Удаление legacy TUI (`tui/workbench`), `context_explorer` и полная перегенерация `sqlc` (Волна 4).
