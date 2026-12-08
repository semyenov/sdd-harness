# Design: agent-live-activity-ui

## Architecture

Изменение состоит из двух согласованных слоев: безопасной телеметрии живой активности в `harnessd` + `control-plane` (`agent_leases`) и человекочитаемого обогащения Go SSR представлений на `/inbox` и `/tasks`.

### 1. Безопасное формирование `activity_summary` и `task_progress` в `harnessd`

- В `SessionBinding` (`internal/harness/engine.go`) добавляется in-memory поле `LastActivitySummary string` (`json:"-"`).
- На каждом разрешенном вызове `EventPreTool` (`resp.Decision == hookwire.DecisionAllow`) и успешном `EventPostTool` (`req.ToolError == ""`) движок обновляет `sess.LastActivitySummary` через чистую функцию `formatSafeActivitySummary(worktreeRoot, toolName string, args map[string]any) string` без сетевых вызовов и без тяжелого I/O:
  - Имя инструмента очищается от управляющих символов и пробелов; пустое имя игнорируется.
  - Для файловых инструментов (когда `extractPath(args)` возвращает непустой путь) путь проверяется через `resolveInsideWorktree(worktreeRoot, p)`:
    - если путь находится строго внутри `worktreeRoot`, формируется `<tool_name> <rel/path>` в POSIX-формате (`filepath.ToSlash`);
    - если путь указывает за пределы `worktreeRoot` (абсолютный путь хоста, `..`, симлинк наружу) или невалиден, путь отбрасывается и сохраняется только `<tool_name>`.
  - Для shell-инструментов (`isShellTool`) из `extractCommand(args)` извлекается только безопасный префикс: basename исполняемого бинарника и не более одной безопасной подкоманды без флагов, путей и значений (например, `run_command go test`, `run_command git status`, `bash ctx agent`). Токены, начинающиеся с `-`, содержащие `=`, `/`, `\`, `:`, кавычки, переменные окружения или спецсимволы shell, никогда не попадают в сводку. Если команда не распознана безопасно, сохраняется только `<tool_name>`.
  - Для прочих инструментов сохраняется только `<tool_name>`.
  - Итоговая строка очищается от управляющих символов (`U+0000..U+001F`, `U+007F`), схлопывает повторы пробелов и усекается до 160 рун.
- Прогресс `tasks.md` вычисляется не в горячем пути хука, а в фоновом `syncLeasesOnce` (`internal/harness/leases.go`) через существующую функцию `countChangeTasks(sess.WorktreeRoot, sess.SpecSlug)`: если `total > 0`, формируется строка `"<done>/<total>"` (например, `"2/6"`), иначе пустая строка.
- `syncLeasesOnce` передает `activity_summary` и `task_progress` в JSON-теле `POST /api/v1/leases/heartbeat` (асинхронно, fail-open). Структура `RemoteLease` дополняется теми же полями для согласованности.

### 2. Хранение и API `agent_leases` в `control-plane`

- Новая миграция PostgreSQL `internal/store/migrations/20261208010000_agent_lease_activity.sql`:
  - `ALTER TABLE agent_leases ADD COLUMN IF NOT EXISTS activity_summary TEXT NOT NULL DEFAULT '';`
  - `ALTER TABLE agent_leases ADD COLUMN IF NOT EXISTS task_progress TEXT NOT NULL DEFAULT '';`
  - Откат (`-- +goose Down`): `ALTER TABLE agent_leases DROP COLUMN IF EXISTS task_progress;` и `DROP COLUMN IF EXISTS activity_summary;`.
- Обновление `internal/store/schema/schema.sql`, `store.AgentLease`, `agent_leases_postgres.go` и `agent_leases_memory.go`.
- Валидация и нормализация в `AgentLease.Normalize()` (`internal/store/agent_leases.go`):
  - `ActivitySummary`: удаление управляющих символов (`U+0000..U+001F`, `U+007F`), схлопывание переносов строк/табов в пробелы, `strings.TrimSpace`, ограничение длины 160 рун.
  - `TaskProgress`: `strings.TrimSpace`, длина до 32 рун; если не пусто, строго формат `N/M` (неотрицательные целые числа, `total > 0`, `done <= total`), иначе возвращается `ErrLeaseInput` (`422 Unprocessable Entity`).
- Сканирование безопасности в `internal/api/agent_leases.go`:
  - `POST /api/v1/leases/heartbeat` и `POST /api/v1/leases/takeover` принимают необязательные `activity_summary` (`maxLength:"160"`) и `task_progress` (`maxLength:"32"`).
  - Оба поля проходят через `scanLeaseTextFields(deps, ...)` в fail-closed режиме: при обнаружении секрета или PII запрос отклоняется с `422 Unprocessable Entity`, при недоступности сканера -- `503 Service Unavailable`.
- Обратная совместимость при upsert (`PGStore` и `MemoryStore`):
  - Если старый клиент или heartbeat без инструмента присылает пустые `activity_summary` или `task_progress` для того же владельца (`actor_id` + `session_id`) активного не-`released` lease (без `forceTakeover`), существующие значения в `agent_leases` сохраняются.
  - При смене владельца, `forceTakeover` или повторном захвате после `released` поля перезаписываются новыми значениями (или очищаются, если не переданы).
  - При `ReleaseAgentLease` поля `activity_summary` и `task_progress` очищаются (`''`), чтобы старая активность не оставалась в освобожденном lease.

### 3. Обогащение `activeAgentLeaseView` и Go SSR UI (`/inbox`, `/tasks`)

- В `activeAgentLeaseView` (`internal/api/page_templates.go`) добавляются поля:
  - `PhaseLabel string` -- локализованное название фазы (`spec` -> `Спецификация`, `implement` -> `Реализация`, `review` -> `Ревью`).
  - `TaskTitle string`, `TicketKey string` -- название и ключ тикета связанной задачи (при непустом `TaskID`).
  - `ActivitySummary string` -- безопасная строка текущей активности из lease.
  - `TaskProgress string` -- прогресс `N/M` из lease.
  - `StatusNote string` -- последняя видимая текущему пользователю L0-заметка `status_note` по `TaskID` (очищенная от markdown-шума и усеченная до 140 рун).
  - `HeartbeatRelative string` -- относительное время (`только что`, `N сек назад`, `N мин назад`, `N ч назад`), при сохранении точного UTC в `HeartbeatAt` для атрибута `title="..."`.
- В `buildActiveAgentLeaseViews` (`internal/api/agent_leases.go`):
  - Для уникальных `TaskID` среди активных leases запрашиваются метаданные задач (`repo.GetTask`) и последние `status_note` (`repo.ListTaskMessages` с `TaskID`, `Kind: store.TaskMessageKindStatusNote`, `ViewerActorID`, `ViewerIsAdmin`, `EnforceACL: true`, `Limit: 20`).
  - Для каждого кандидата `status_note` выполняется дополнительная явная проверка `canAccessTaskMail(ctx, repo, res.Actor, msg.Audience, msg.AuthorActorID, msg.RecipientActorID, msg.TaskID)` перед выбором самой свежей заметки; заметки, не прошедшие ACL, никогда не попадают в view.
- В `taskOverviewItemView` (`internal/api/page_templates.go`, `internal/api/tasks_page.go`) добавляются `ActiveAgentPhase`, `ActiveAgentProgress`, `ActiveAgentActivity`, которые заполняются из `activeByTask[t.ID]`.
- Обновляются шаблоны `inbox.html`, `tasks.html`, `agents_strip.html` и стили `styles.css`:
  - В `tg-agents-strip` (подробный список в `<details>`) вместо сырого `phase=implement` и `heartbeat 12:34:56 UTC` отображаются `PhaseLabel`, бейдж `TaskProgress`, ссылка на задачу с `TicketKey`/`TaskTitle`, строка `ActivitySummary`, строка `StatusNote`, `WorktreeKey` и относительное время heartbeat с `title="{{.HeartbeatAt}}"`.
  - В карточке задачи на `/tasks` при наличии активного агента отображается компактный бейдж прогресса (`TaskProgress`) и краткая текущая активность (`ActivitySummary`).

## Code Map

- `internal/store/migrations/20261208010000_agent_lease_activity.sql` -- добавление колонок `activity_summary` и `task_progress` в `agent_leases`.
- `internal/store/schema/schema.sql` -- синхронизация канонической схемы таблицы `agent_leases`.
- `internal/store/agent_leases.go` -- поля `ActivitySummary`, `TaskProgress` и их нормализация/валидация в `Normalize()`.
- `internal/store/agent_leases_memory.go` -- сохранение, обратная совместимость при пустых полях и очистка при release в `MemoryStore`.
- `internal/store/agent_leases_postgres.go` -- SQL-запросы `INSERT ... ON CONFLICT`, `SELECT`, `ReleaseAgentLease` с новыми колонками в `PGStore`.
- `internal/harness/engine.go` -- `SessionBinding.LastActivitySummary`, функция `formatSafeActivitySummary` и фиксация активности на `EventPreTool`/`EventPostTool`.
- `internal/harness/leases.go` -- поля `RemoteLease`, чтение `countChangeTasks` и отправка `activity_summary` + `task_progress` в `syncLeasesOnce`.
- `internal/api/agent_leases.go` -- прием и fail-closed сканирование новых полей в `/api/v1/leases/heartbeat` и `/api/v1/leases/takeover`; обогащение `buildActiveAgentLeaseViews` (задача, ACL-проверенная `status_note`, русская фаза, относительное время heartbeat).
- `internal/api/page_templates.go` -- расширение `activeAgentLeaseView` и `taskOverviewItemView`.
- `internal/api/tasks_page.go` -- проброс прогресса и активности агента в карточки `/tasks`.
- `internal/api/templates/inbox.html`, `internal/api/templates/tasks.html`, `internal/api/templates/agents_strip.html`, `internal/api/templates/styles.css` -- человекочитаемый рендер `tg-agents-strip` и бейджей карточек задач.

## Failure Modes & Rollback

- **Недоступность или ошибка сканера секретов:** `POST /api/v1/leases/heartbeat` завершается fail-closed (`503`), `harnessd` обрабатывает ошибку fail-open и не блокирует хуки агента.
- **Секрет или PII в `activity_summary`:** отклоняется сервером с `422 Unprocessable Entity` до записи в БД.
- **Старый клиент `harnessd` без новых полей:** поля опциональны (`omitempty`); сервер сохраняет существующие значения для активного владельца или оставляет пустые строки, UI скрывает пустые блоки.
- **Ошибка чтения задачи или `status_note` при рендере `/inbox` или `/tasks`:** graceful degradation -- карточка агента рендерится без `TaskTitle`/`StatusNote`, страница не падает.
- **Откат:** миграция обратима (`DROP COLUMN`), старый UI/API совместим с отсутствующими полями; откат бинарников не требует потери данных lease.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- 2026-12-08: pass 1 (Blind Hunter + Edge Case Hunter): intent_gap=0, bad_spec=0, patch=4 (high=2, medium=1, low=1), defer=0, reject=0. Addressed: (1) scan both raw and normalized activity_summary in heartbeat/takeover to prevent control-char scanner bypass; (2) case-insensitive isShellTool + explicit binary allowlist and strict ^[a-z][a-z0-9-]{0,23}$ subcommand regex in formatSafeActivitySummary; (3) clear activity_summary/task_progress in AcceptTaskHandoff (MemoryStore + PGStore) and LastActivitySummary on disk owner change or remote actor/session takeover; (4) enforce <= 140 runes for StatusNote including ellipsis.

## Verification Strategy

- Unit-тесты `internal/harness`: проверка `formatSafeActivitySummary` (file-инструменты внутри/вне worktree, shell-команды с флагами/токенами/путями, прочие инструменты, усечение и очистка управляющих символов) и `syncLeasesOnce` (передача `activity_summary` и `task_progress`).
- Unit- и интеграционные тесты `internal/store`: `Normalize()`, обратная совместимость upsert, очистка при release для `MemoryStore` и `PGStore` (с миграцией).
- HTTP и SSR тесты `internal/api`: `POST /api/v1/leases/heartbeat` (валидные поля, старый клиент без полей, fail-closed `422` при секрете/невалидном `task_progress`), рендер `/inbox` и `/tasks` (локализация фаз, относительное время + `title` UTC, `ActivitySummary`, `TaskProgress`, бейджи на карточках задач, строгая ACL-изоляция `restricted` `status_note` и `waiting_page_id`).
- Полный прогон `make check` (`go vet ./...`, `go test -race ./...`, `make spec-validate`).
