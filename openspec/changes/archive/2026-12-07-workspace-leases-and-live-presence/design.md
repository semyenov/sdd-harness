# Design: Волна 2 -- agent_leases, мульти-сессионная изоляция harnessd, радар конфликтов и панель агентов

## Architecture

### 1. Логический ключ `worktree_key` и хранилище `agent_leases`
- Чтобы в БД, API и SSE не утекали локальные пути хоста (`/Users/...`), каждый worktree идентифицируется нормализованным логическим ключом `worktree_key` формата `<repo_name>/<branch>` (fallback `<repo_name>/<dir_basename>`, санитизированный ASCII-slug до 180 символов).
- Миграция `internal/store/migrations/20261207190000_agent_leases.sql`:
  - `agent_leases(worktree_key PK, task_id UUID NULL FK tasks, repo_name, branch, actor_id FK actors, agent_kind, session_id, phase CHECK, state CHECK ('working','waiting_human','idle','released'), waiting_page_id UUID NULL FK action_pages, conflict_summary, heartbeat_at, expires_at, updated_at)` + индексы по `(state, expires_at DESC)`, `(task_id)`, `(actor_id)`.
  - `-- +goose Down` удаляет таблицу `agent_leases`.
- Новые файлы хранилища:
  - `internal/store/agent_leases.go`: `AgentLease`, `AgentLeaseFilter`, константы статусов, `ErrLeaseConflict`, нормализация/валидация.
  - `internal/store/agent_leases_postgres.go`: `AcquireOrHeartbeatAgentLease` (транзакция с `SELECT ... FOR UPDATE` по `worktree_key`, проверка истечения `expires_at <= now` или совпадения `(actor_id, session_id)` или `forceTakeover`), `ReleaseAgentLease`, `GetAgentLease`, `ListAgentLeases`.
  - `internal/store/agent_leases_memory.go`: полный паритет с `PGStore` под `m.mu`.
  - В `internal/store/interface.go` интерфейс `Repository` встраивает `AgentLeaseRepository`.

### 2. REST API и события (`internal/api/agent_leases.go`)
- В `internal/contracts/contracts.go` добавляется `EventAgentLeaseUpdated EventKind = "agent_lease.updated"`.
- Маршруты (подключаются 1 строкой `registerAgentLeaseRoutes(r, humaAPI, deps)` в `internal/api/server.go`):
  - `POST /api/v1/leases/heartbeat` -- non-viewer; проверяет `Scanner` для `conflict_summary`; TTL по умолчанию `120s` (диапазон `15s..600s`); при активном чужом lease возвращает `409 Conflict` с текущим держателем.
  - `POST /api/v1/leases/takeover` -- non-viewer; проверяет права (`existing.ActorID == actor.ID || actor.Role == RoleAdmin`, иначе `403 Forbidden`); атомарно передает lease, пишет `agent_lease.takeover` в `audit_events` и публикует metadata-only SSE `agent_lease.updated`.
  - `POST /api/v1/leases/release` -- non-viewer; проверяет права (`existing.ActorID == actor.ID || actor.Role == RoleAdmin`, иначе `403 Forbidden`); переводит в `released`, пишет `agent_lease.released` в `audit_events` и публикует SSE `agent_lease.updated`.
  - `GET /api/v1/leases` -- аутентифицированный (включая `viewer`); параметры `active_only` (default `true`), `task_id`, `actor_id`, `limit`.
  - HTML-действие `POST /leases/release` (cookie + CSRF + проверка `actor_id` или `admin`) для кнопки `"Освободить"` в `/inbox` и `/tasks` с редиректом обратно на `/inbox` или `/tasks`.

### 3. Мульти-сессионная изоляция и `leaseLoop` в `harnessd` (`internal/harness/`)
- **Маршрутизация нескольких worktree (`internal/harness/engine.go`):**
  - При `SessionStart`/`BeforeTurn`/`Stop` из корня репозитория при `>1` активном `.worktrees/*` добавляется поиск `findMatchingNestedWorktreeForSession(root, req.Agent, req.SessionID)` (сверяет `AgentConversationID`, `LastHookSessionID`, `SessionID` в `.ctx/session.json` и в `e.sessions`). При ровно одном активном worktree сохраняется существующая логика `tryAttachNestedWorktree`.
  - `Handle` не перезаписывает `sess.LastAgentKind` и `sess.LastHookSessionID` на `SessionStart`/`BeforeTurn`, если worktree уже удерживается другой активной (не stale-idle) сессией.
- **Защита `PreToolUse` (`internal/harness/engine.go`, `policy.go`):**
  - `Engine` хранит in-memory кэш `remoteLeases map[string]RemoteLease` (по `worktree_key`).
  - `isMutatingToolCall(toolName, toolArgs)` возвращает `true` для `isWriteTool` и мутирующих shell-команд, исключая чистые `ctx agent ...` (`isPureCtxAgentCommand`).
  - В `handlePreTool`: если `isMutatingToolCall` и worktree занят другой активной локальной сессией ИЛИ активным неистекшим `RemoteLease` (другой `session_id` или `actor_id`), возвращается `DecisionDeny` (`Status: "lease_conflict"`) с именем владельца и подсказкой `ctx agent lease takeover --dir <wt>`.
- **Асинхронный `leaseLoop` (`internal/harness/leases.go`, `daemon.go`, `recovery_cursor.go`):**
  - В `EngineCallbacks` добавляется неблокирующий `OnLeaseDirty func()`.
  - `Daemon` держит буферизованный `leaseWakeCh chan struct{}` (размер 1) и запускает `go d.leaseLoop(ctx)` в `Start`.
  - `leaseLoop` (тикер `20s` + `leaseWakeCh`, timeout `3s`, fail-open) отправляет `POST /api/v1/leases/heartbeat` для активных сессий `SessionsSnapshot()`, обновляет кэш `Engine.SyncRemoteLeases(...)` из `GET /api/v1/leases?active_only=true` и при получении SSE `agent_lease.updated` немедленно пробуждает `leaseWakeCh`.

### 4. Радар конфликтов `git merge-tree` (`internal/ctxclient/git.go`, `brief.go`)
- `GitMergeTreeCheckRefs` использует `git merge-tree --write-tree --name-only <base> <head>`:
  - При exit 0 -> `Clean: true`, `TreeSHA`.
  - При exit 1 -> `Clean: false`, парсит имена конфликтующих файлов между первой строкой (tree OID) и первой пустой строкой в `ConflictFiles []string` (дедуплицировано, отсортировано).
- В `internal/ctxclient/brief.go`:
  - `BriefWorktreeSummary` получает `Conflicts []BriefConflictWarning` (`TargetBranch`, `Files`) и `Lease *BriefLeaseSummary`.
  - `BriefSummary` получает `ActiveLeases []BriefLeaseSummary`.
  - `collectLinkedWorktreeBriefs` проверяет каждый связанный worktree против базовой ветки (`main`/`master`) и попарно против остальных активных веток `linkedWorktrees`, формируя точный список конфликтующих файлов.
  - `BuildBrief` подгружает `GET /api/v1/leases?active_only=true` (fail-open).

### 5. Живая панель агентов в UI и CLI `ctx agent lease`
- `internal/api/inbox_page.go`, `page_templates.go`, `templates/inbox.html`, `templates/tasks.html`:
  - Загружают активные leases (`ListAgentLeases(ActiveOnly: true)`), связывают с открытыми `ActionPage` по `WaitingPageID` или `(CreatedBySession, TaskID)` (с проверкой ACL!), резолвят имена акторов и бейджи через `resolveActorName` + `formatExecutorBadge`.
  - Компактная секция `"Активные агенты"` в `/inbox` и `/tasks` + бейдж активного агента на карточке задачи в `/tasks` + CSRF-кнопка `"Освободить"`.
- `cmd/ctx/agent_lease.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/main.go`:
  - `ctx agent lease list|takeover|release` (при `takeover` обновляет и сервер, и локальный `AgentConversationID`/`AgentConversationOwner` в `.ctx/session.json`).
  - `BriefCmd.Run` (обслуживает и `ctx agent brief`, и `ctx status`) выводит активных агентов и предупреждения о конфликтах `merge-tree`.

## Code Map

- Новые файлы:
  - `internal/store/migrations/20261207190000_agent_leases.sql` -- timestamp-миграция `agent_leases`.
  - `internal/store/agent_leases.go`, `agent_leases_postgres.go`, `agent_leases_memory.go`, `agent_leases_test.go`, `agent_leases_pg_test.go`.
  - `internal/api/agent_leases.go`, `agent_leases_test.go`.
  - `internal/harness/leases.go`, `leases_test.go`.
  - `cmd/ctx/agent_lease.go`, `agent_lease_test.go`.
- Изменяемые файлы:
  - `internal/contracts/contracts.go`, `internal/store/interface.go`, `internal/store/memory.go`, `internal/store/schema/schema.sql`.
  - `internal/api/server.go`, `internal/api/inbox_page.go`, `internal/api/page_templates.go`, `internal/api/templates/inbox.html`, `internal/api/templates/tasks.html`.
  - `internal/harness/engine.go`, `internal/harness/policy.go`, `internal/harness/daemon.go`, `internal/harness/recovery_cursor.go`.
  - `internal/ctxclient/git.go`, `internal/ctxclient/brief.go`, `internal/ctxclient/ctxclient_test.go`.
  - `cmd/ctx/agent_cmd.go`, `cmd/ctx/main.go`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `ctx agent check --dir <wt>` (`go vet ./...`, `go test -race ./...`).
- `go build ./...` и проверка `cmd/harness-hook` (`TestHarnessHookUsesStdlibOnly`, `TestHarnessHookStdlibOnlyDeps`).
- Unit/HTTP тесты в `internal/store/agent_leases_test.go`, `internal/store/agent_leases_pg_test.go` (включая `Down` миграцию) и `internal/api/agent_leases_test.go`:
  - heartbeat `200`, чужой активный lease -> `409 Conflict`, истечение TTL -> свободный захват;
  - `takeover` и `release`: свой актор и `admin` -> `200` + `audit_events` + SSE `agent_lease.updated`, чужой `member` и `viewer` -> `403`;
  - рендер панели `"Активные агенты"` в `/inbox` и `/tasks` с прямой ссылкой на `/p/{id}` и соблюдением ACL на `restricted` страницы, плюс CSRF-кнопка `"Освободить"`.
- Тесты в `internal/harness/leases_test.go`:
  - 2+ параллельных worktree в одном репозитории: маршрутизация по `SessionID` без перехвата;
  - `PreToolUse` блокирует запись второго агента (`status=lease_conflict`) при локальном или кэшированном удаленном lease, разрешая `ctx agent lease takeover`;
  - неблокирующий `leaseLoop` обновляет удаленный кэш и не падает при недоступном `control-plane` (fail-open).
- Тесты в `internal/ctxclient/` и `cmd/ctx/agent_lease_test.go`:
  - `GitMergeTreeCheckRefs` возвращает точные `ConflictFiles` для конфликтующих веток и `Clean: true` для чистых;
  - `BuildBrief` выявляет попарный конфликт между двумя соседними worktree (`feat-a` vs `feat-b`);
  - `ctx agent lease list|takeover|release` и `ctx status` / `ctx agent brief`.
- `ctx agent spec validate --dir <wt> --change workspace-leases-and-live-presence`.

## Review Triage Log (Double Adversarial Review)

По итогам двойного adversarial-ревью (`Blind Hunter` + `Edge Case Hunter`) подтверждены и исправлены все P0/P1 и значимые P2 находки:

- **[P0, исправлено] Гонка phantom-insert и TOCTOU RBAC в PostgreSQL/Memory `agent_leases`**: `AcquireOrHeartbeatAgentLease` и `ReleaseAgentLease` переведены на атомарные SQL-предикаты (`INSERT ... ON CONFLICT DO UPDATE ... WHERE` и `UPDATE ... WHERE worktree_key = $1 AND ($isAdmin OR actor_id = $actor)`) с паритетом в `MemoryStore` и `ErrLeaseForbidden`, а также сохранением `waiting_page_id` / `conflict_summary` при обычном heartbeat владельца.
- **[P0, исправлено] Утечка абсолютного пути ФС хоста в `audit_events` при `lease_conflict`**: `CheckWorktreeLeaseConflict` теперь указывает логический ключ `ctx agent lease takeover --key <worktree_key>` без пути ФС.
- **[P0, исправлено] Утечка `restricted` `waiting_page_id` в `GET /api/v1/leases` и existence oracle в `heartbeat`/`takeover`**: добавлена ACL-проверка `canActorViewWaitingPage` на запись (`404` при отсутствии доступа) и редактирование `waiting_page_id` на чтение в `GET /api/v1/leases`.
- **[P0/P1, исправлено] Локальная синхронизация `takeover` и анти-воскрешение при `release` в `harnessd`**: `refreshSessionFromDisk` немедленно синхронизирует `LastHookSessionID`/`LastAgentKind`/`IsBusy`/`LeaseReleased` при изменении `.ctx/session.json`; `HandleRemoteLeaseEvent` обрабатывает SSE `agent_lease.updated` (`released` и `takeover`), предотвращая воскрешение освобожденного lease циклом `leaseLoop`.
- **[P1, исправлено] Единообразие `worktree_key` между `harnessd` и `cmd/ctx`**: добавлены `contracts.NormalizeWorktreeKey`, быстрый `readGitBranchFast` без подпроцессов git, поиск корня worktree при вызове CLI из подкаталога, нормализация `HEAD` -> `DETACHED` и очистка `.ctx/session.json` при `release`.
- **[P1, исправлено] Fail-closed при пустом `req.SessionID`, защита от самоблокировки при placeholder `ActorID`, усиление `isMutatingToolCall`**: пустой `SessionID` при активном владельце блокируется; placeholder `ActorID` не вызывает ложного конфликта со своим lease; `isMutatingToolCall` ловит компактные редиректы (`>file`, `>>file`) и `gofmt -w`/`python -c`.
- **[P1/P2, исправлено] `git merge-tree --write-tree --name-only -z`, detached HEAD, лимит пар и `repo_name`/`branch` сканирование**: парсинг NUL-разделителя поддерживает Unicode и пробелы; ветки без `main`/`master` также проверяются попарно с ограничением 12 worktree и таймаутом 5с; `/tasks` отдельно запрашивает открытые ACL-страницы; `openByActorSession` индексируется по `(actor_id, session_id)`.
- **[Тесты, закрыты все пробелы]**: добавлены тесты на конкурентный захват в PG, `audit_events` + SSE на `takeover`/`release`, права `admin`/`viewer`, ACL в `GET /api/v1/leases` и HTML, `SessionStart`/`Stop` маршрутизацию, shell `>file`, анти-воскрешение `leaseLoop`, fail-open 500, Unicode merge-tree, detached HEAD, `ctx status` text/`--json` и обновление `.ctx/session.json`.
