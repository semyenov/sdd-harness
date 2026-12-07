# Proposal: Волна 4 -- очистка схемы, удаление legacy TUI/OpenTUI, Web SPA API и мертвого кода (`schema-cleanup-and-dead-code-sunset`)

## Why

После завершения Волн 1--3 (`core-integrity-and-spec-merge`, `unified-task-and-session`, `unified-decisions-and-clean-thread`) основной контур работы пользователя полностью перешел на:
- чистый Go SSR портал (`control-plane`: `/inbox`, `/t/{id}`, `/p/{id}`, `/r/{id}`, `/tasks`, `/proposals`, `/specs`, `/s/{slug}`);
- быстрые команды CLI `ctx` (`ctx go`, `ctx start`, `ctx status`, `ctx next`, `ctx done`, `ctx inbox`, `ctx approve/reject`, `ctx agent ...`) и компактный `inlinehelper` при вызове `ctx` в TTY.

При этом в репозитории остался большой объем устаревшего и дублирующего кода:
1. Полноэкранный legacy TUI `internal/tui/workbench/` (~20 тыс. строк), JSON-RPC мост `internal/workspacebridge/`, Bun/TypeScript клиент `ui/opentui/`, мультирепозиторный сканер `internal/ctxclient/tasks_multi.go` и скрытая команда `ctx tui` (пользователь явно подтвердил отказ от старого TUI).
2. Legacy Web SPA API проводника контекста (`internal/api/context_explorer.go`: `/api/v1/context/{tree,node,skills}`) и неиспользуемый read-only клиент `openviking.Browser` (`Tree`/`List`/`ReadLayer`).
3. Мертвые `!ok` fallback-ветки `deps.Repo.(store.ReliabilityRepository)` (включая старый `registerSSERoutes`, старый `POST /api/v1/audit/batch` и обход `CommitSourceVersion`), хотя и `MemoryStore`, и `PGStore` уже реализуют `ReliabilityRepository`.
4. Хрупкая фильтрация ограниченных записей в `GET /api/v1/audit` через поиск подстроки `strings.Contains(ev.Reason, "audience=restricted")` вместо явного поля `audience` и SQL ACL до `LIMIT`.

## What Changes

1. **Удаление legacy TUI и OpenTUI (100% чистый Go-репозиторий):**
   - Удаляются `internal/tui/workbench/`, `internal/workspacebridge/`, `ui/opentui/`, `cmd/ctx/opentui.go`, `cmd/ctx/tui_routing_test.go`, `internal/ctxclient/tasks_multi.go`, `internal/ctxclient/tasks_multi_test.go`, `internal/ctxclient/chat_stream*.go` и подкоманда `ctx tui` в `cmd/ctx/main.go`.
   - Сохраняется компактный `internal/tui/inlinehelper/` (TTY-помощник по умолчанию для `ctx` и `RenderMarkdown` для CLI), туда переносится легкий `IsTerminal(*os.File) bool`.
   - `Makefile`, `AGENTS.md`, `openspec/config.yaml`, `README.md`, `.gitignore`, `.dockerignore`, `.agents/skills/openspec-workflow/SKILL.md` и `.agents/skills/sdd-verify/SKILL.md` очищаются от целей и исключения `ui/opentui/` (`make check` запускает чистый Go `test` + `spec-validate`).
   - `go mod tidy` удаляет неиспользуемые зависимости.
2. **Удаление legacy Web SPA API (`/api/v1/context/{tree,node,skills}`):**
   - Удаляются `internal/api/context_explorer.go`, `internal/api/context_explorer_test.go` и вызов `registerContextExplorerRoutes` в `internal/api/server.go`.
   - `internal/openviking/browser.go` сокращается до `ErrForbiddenURI`, `ValidateResourceURI` и `normalizeAndCheckURI` (используемых валидатором `viking://resources/...` в `internal/api/tasks.go`).
   - `GET /api/v1/actors` и `/api/v1/tasks/{id}/workflow/decision[/confirm]` сохраняются как действующие REST-контракты.
3. **Унификация `ReliabilityRepository` в `store.Repository` и удаление мертвых fallback-веток:**
   - `ReliabilityRepository` встраивается напрямую в `store.Repository`.
   - Удаляются все мертвые `else` / `!ok` ветки (`registerSSERoutes`, legacy `POST /api/v1/audit/batch`, `501` заглушки и fallback на `UpsertMaterial`) в `internal/api/`, `internal/sources/`, `internal/jobs/` и `cmd/control-plane/`.
4. **Явная колонка `audience` и SQL ACL на `audit_events` + синхронизация `schema.sql`:**
   - Миграция `00013_audit_audience_and_schema_cleanup.sql` добавляет `audience TEXT NOT NULL DEFAULT 'team' CHECK (audience IN ('team', 'restricted'))` в `audit_events` с backfill исторических строк `WHERE reason LIKE '%audience=restricted%'`.
   - `contracts.AuditEvent` получает поле `Audience`, `store.AuditFilter` -- `ViewerActorID`/`ViewerIsAdmin`/`EnforceACL`, а `ListAuditEvents` (PG `dbgen` и `MemoryStore`) применяет ACL в `WHERE` до `LIMIT`.
   - `action_pages.go`, `task_mail.go`, `inbox_page.go` заполняют `AuditEvent.Audience` явно; `strings.Contains(ev.Reason, "audience=restricted")` удаляется из `internal/api/server.go`.
   - `internal/store/schema/schema.sql`, `internal/store/queries/audit.sql` и `internal/store/dbgen/audit.sql.go` приводятся в соответствие с миграциями `00001`--`00013`.

## Impact & Boundaries

- **MUST NOT break:** все действующие Go SSR маршруты (`/inbox`, `/t/{id}`, `/p/{id}`, `/r/{id}`, `/review/{id}`, `/tasks`, `/proposals`, `/specs`, `/s/{slug}`), MCP `/mcp`, `ctx` CLI (`go`, `start`, `status`, `next`, `done`, `inbox`, `approve`, `reject`, `search`, `sync`, `unlock`, `agent ...`), `inlinehelper`, `harnessd`, `harness-hook` (stdlib-only), `recovery.v1` SSE и `audit.v1`.
- **Non-goals:** изменение протоколов `recovery.v1`/`audit.v1` или переработка OpenViking publisher (`PutResource`, `PublishDirectoryOverviews`, `PublishBuiltinSkills`).
