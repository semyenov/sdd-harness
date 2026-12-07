# Design: Волна 4 -- очистка схемы, удаление legacy TUI/OpenTUI, Web SPA API и мертвого кода

## Architecture

### 1. Удаление legacy TUI (`workbench`, `workspacebridge`, `ui/opentui`, `tasks_multi`)
- Удаляемые деревья и файлы:
  - `internal/tui/workbench/`
  - `internal/workspacebridge/`
  - `ui/opentui/`
  - `cmd/ctx/opentui.go`, `cmd/ctx/tui_routing_test.go`
  - `internal/ctxclient/tasks_multi.go`, `internal/ctxclient/tasks_multi_test.go`, `internal/ctxclient/chat_stream*.go`
- Сохраняемые компоненты:
  - `internal/tui/inlinehelper/` -- получает экспортируемую функцию `IsTerminal(f *os.File) bool` (на базе `github.com/charmbracelet/x/term`, уже используемого в пакете) вместо `workbench.IsTerminal`.
  - `cmd/ctx/main.go` и `cmd/ctx/human_cmd.go`: убираются `TuiCmd` и импорт `workbench`, используется `inlinehelper.IsTerminal`.
  - `internal/ctxclient/config.go`: сохраняет `UserConfig` (`DefaultAgent`, `ControlPlaneURL`, `WorktreeParentDir`), удаляются неиспользуемые TUI-хелперы `ManagedRepo`/`WorkspaceConfig` (JSON-десериализация `UserConfig` игнорирует старое поле `managed_repos` в существующих файлах без ошибки).
- Сборочные и проектные правила:
  - `Makefile`: `.DEFAULT_GOAL := build`, `check: test spec-validate`, удалены `tui`, `tui-open`, `opentui-install`, `opentui-test`.
  - `deploy/docker/docker-compose.yml`: базовый образ `postgres:17` вместо неиспользуемого `pgvector/pgvector:pg17` (векторных колонок в схеме нет, `00001_initial.sql` уже безопасно пропускает `CREATE EXTENSION vector`).
  - `AGENTS.md`, `openspec/config.yaml`, `README.md`, `.gitignore`, `.dockerignore`, `.agents/skills/openspec-workflow/SKILL.md`, `.agents/skills/sdd-verify/SKILL.md`: зафиксировано, что репозиторий на 100% написан на Go без исключения `ui/opentui/` и работает на стандартном `postgres:17`.

### 2. Удаление legacy Web SPA Context Explorer API
- Удаляются `internal/api/context_explorer.go`, `internal/api/context_explorer_test.go` и регистрация `registerContextExplorerRoutes(humaAPI, deps)` в `internal/api/server.go`.
- `internal/openviking/browser.go` сокращается до валидации `ValidateResourceURI` / `normalizeAndCheckURI` и `ErrForbiddenURI`, необходимых `internal/api/tasks.go` для проверки `pinned_uris`.
- `internal/openviking/browser_test.go` обновляется под `ValidateResourceURI`.

### 3. Встраивание `ReliabilityRepository` в `store.Repository`
- В `internal/store/interface.go` интерфейс `Repository` встраивает `ReliabilityRepository` (`MemoryStore` и `PGStore` уже реализуют все его методы).
- Во всех потребителях (`internal/api/server.go`, `decision_actions.go`, `reliability_ownership.go`, `reliability_recovery.go`, `reliability_audit.go`, `internal/sources/git/sync.go`, `internal/sources/confluence/client.go`, `internal/jobs/publication_reconciler.go`, `cmd/control-plane/main.go`) удаляются type assertions `repo.(store.ReliabilityRepository)` и мертвые `else` ветки:
  - в `internal/api/server.go` удаляется мертвая `registerSSERoutes` и legacy `POST /api/v1/audit/batch` fallback; всегда регистрируются `registerAuditV1Route` и `registerRecoveryAndSSERoutes`;
  - публикация материалов в `decision_actions.go`, `git/sync.go`, `confluence/client.go` всегда идет через `CommitSourceVersion`.

### 4. Явное поле `audience` и SQL ACL на `audit_events` + синхронизация `schema.sql`
- Миграция `internal/store/migrations/00013_audit_audience_and_schema_cleanup.sql`:
  - `ALTER TABLE audit_events ADD COLUMN IF NOT EXISTS audience TEXT NOT NULL DEFAULT 'team' CHECK (audience IN ('team', 'restricted'));`
  - `UPDATE audit_events SET audience = 'restricted' WHERE reason LIKE '%audience=restricted%';`
  - `CREATE INDEX IF NOT EXISTS idx_audit_events_occurred ON audit_events (occurred_at DESC, id DESC);`
- `internal/contracts/contracts.go`: добавлено поле `Audience string` (`json:"audience,omitempty"`) в `AuditEvent`.
- `internal/store/interface.go`: в `AuditFilter` добавлены `ViewerActorID string`, `ViewerIsAdmin bool`, `EnforceACL bool`.
- `internal/store/queries/audit.sql` и `internal/store/dbgen/audit.sql.go`:
  - `InsertAuditEvent` записывает `audience` (по умолчанию `'team'`).
  - `ListAuditEvents` фильтрует `audience = 'team' OR ($4::boolean AND (actor_id = $5 OR $6::boolean))` (или `NOT $4::boolean`) в `WHERE` **до `LIMIT`**, с fail-closed проверкой при `EnforceACL && !ViewerIsAdmin && ViewerActorID == ""`.
- `internal/store/memory.go` и `internal/store/postgres.go`:
  - Нормализация `Audience` (`"restricted"` -> `"restricted"`, иначе `"team"`) при вставке.
  - Fail-closed ACL фильтрация до `LIMIT` в `ListAuditEvents`.
- `internal/api/server.go`: `GET /api/v1/audit` передает `ViewerActorID`, `ViewerIsAdmin`, `EnforceACL: true` напрямую в `ListAuditEvents` без `strings.Contains(ev.Reason, "audience=restricted")` и без ручного пост-фильтра.
- `internal/api/action_pages.go`, `task_mail.go`, `inbox_page.go`: записывают `Audience: ...` в `contracts.AuditEvent` (при этом сохраняя безопасный `Reason` без сырых PII/секретов).
- `internal/store/schema/schema.sql`: синхронизирован с полным набором таблиц миграций `00001`--`00013`.

## Code Map

- Удаление: `internal/tui/workbench/`, `internal/workspacebridge/`, `ui/opentui/`, `cmd/ctx/opentui.go`, `cmd/ctx/tui_routing_test.go`, `internal/ctxclient/tasks_multi.go`, `internal/ctxclient/tasks_multi_test.go`, `internal/api/context_explorer.go`, `internal/api/context_explorer_test.go`.
- Изменение: `internal/tui/inlinehelper/helper.go`, `cmd/ctx/main.go`, `cmd/ctx/human_cmd.go`, `internal/ctxclient/config.go`, `internal/ctxclient/config_test.go`, `internal/openviking/browser.go`, `browser_test.go`, `Makefile`, `AGENTS.md`, `.agents/skills/sdd-verify/SKILL.md`, `go.mod`, `go.sum`.
- Унификация store & API: `internal/store/interface.go`, `internal/store/migrations/00013_audit_audience_and_schema_cleanup.sql`, `internal/store/schema/schema.sql`, `internal/store/queries/audit.sql`, `internal/store/dbgen/audit.sql.go`, `internal/store/postgres.go`, `internal/store/memory.go`, `internal/contracts/contracts.go`, `internal/api/{server.go,decision_actions.go,action_pages.go,task_mail.go,inbox_page.go,reliability_audit.go,reliability_ownership.go,reliability_recovery.go}`, `internal/sources/git/sync.go`, `internal/sources/confluence/client.go`, `internal/jobs/publication_reconciler.go`, `cmd/control-plane/main.go`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- **Blind Hunter Wave 4 & Edge Case Hunter Wave 4 (исправлено в полном объеме):**
  1. **Безопасный откат `00013` (`00013_audit_audience_and_schema_cleanup.sql`):** перед `DROP COLUMN IF EXISTS audience` в `-- +goose Down` добавлен backfill `reason` маркером `audience=restricted` для строк с `audience = 'restricted'`, исключая fail-open утечку при откате.
  2. **Defense-in-depth `InsertAuditV1Batch` (`postgres_reliability.go`, `memory_reliability.go`):** принудительно выставляется `AudienceTeam` (телеметрия хуков `audit.v1` всегда командно-аудируема и `audience` не входит в `payload_hash`).
  3. **Согласованность `sqlc` и `schema.sql` (`queries/audit.sql`, `dbgen/audit.sql.go`, `dbgen/models.go`, `postgres.go`, `schema.sql`):** переведены параметры `ListAuditEvents` на именованные `sqlc.arg(...)`, синхронизирован `dbgen/models.go`, выровнена таблица `task_workflows` по `00007`, добавлен внешний ключ `action_pages.parent_message_id -> task_messages(id)` и недостающие индексы из `00001`/`00005`/`00009`.
  4. **Точность OpenSpec дельт (`specs/{docker-runtime-and-proxy,operator-tui,tui-cli}/spec.md`):** исправлен заголовок `MODIFIED` в `docker-runtime-and-proxy` на точный `Стек Docker Compose из пяти сервисов`, добавлены все 19 оставшихся устаревших требований `operator-tui` в `REMOVED` и обновлены 3 оставшихся упоминания `ctx tui` в `tui-cli`.
  5. **Очистка устаревших комментариев и тесты:** очищены упоминания `OpenTUI`/`ctx tui` в скиллах и комментариях (`sdd-verify`, `sdd-harness`, `agent_cmd.go`, `client.go`, `workflow.go`), расширен regex `make test-postgres`, добавлены тесты в `wave4_cleanup_test.go`, `audit_pg_test.go` и `cmd/harness-hook/deps_test.go`.

## Verification Strategy

- `ctx agent check --dir <wt>` (`go vet ./...`, `go test -race ./...`).
- `go build ./...` и проверка `cmd/harness-hook` на отсутствие внешних зависимостей (stdlib-only).
- Тесты для `00013` и SQL/Memory ACL на `audit_events`: >200 чужих `restricted` audit-событий не вытесняют видимые записи `dev-1` в `GET /api/v1/audit`, не-админ не видит чужие `restricted` события, `admin` видит все, fail-closed при пустом `ViewerActorID` и `EnforceACL=true`.
- Проверка отсутствия `/api/v1/context/tree`, `/api/v1/context/node`, `/api/v1/context/skills` (`404`) и сохранения `GET /api/v1/actors`, `ValidateResourceURI`, `/inbox`, `/proposals`, `/r/{id}`, `/p/{id}`, `inlinehelper`.
- `ctx agent spec validate --dir <wt> --change schema-cleanup-and-dead-code-sunset`.
