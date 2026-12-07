# Design: Волна 1 -- двойная идентичность Principal + Executor и прицельный session-wakeup

## Architecture

### 1. Контракт `ExecutorIdentity` и разрешение в middleware (`internal/api/identity.go`)
- В `internal/contracts/contracts.go` добавляются:
  - `ExecutorHuman = "human"`, `ExecutorAgent = "agent"`, `ExecutorSystem = "system"`.
  - `ExecutorIdentity { Kind string; AgentKind string; SessionID string }`.
- Заголовки протокола:
  - `X-Executor-Kind`: `"human"` | `"agent"` (необязательный).
  - `X-Agent-Kind`: нормализуется к нижнему регистру, допустимы `[a-z0-9_-]`, длина до `32` символов (иначе отбрасывается до `"agent"` при `executor=agent` или отклоняется/очищается).
  - `X-Agent-Session`: допустимы `[A-Za-z0-9._:-]`, длина до `128` символов (невалидные символы отбрасываются, без передачи сырых данных в БД/SSE).
- Правила `resolveExecutorFromRequest(authMode string, sess *contracts.WebSession, req *http.Request, isMCP bool) contracts.ExecutorIdentity`:
  1. `authMode == "cookie" && sess != nil`: всегда `{Kind: "human", AgentKind: "web", SessionID: sess.ID}`.
  2. `isMCP == true`: всегда `{Kind: "agent", AgentKind: firstNonEmpty(sanitizeAgentKind(X-Agent-Kind), "mcp"), SessionID: sanitizeSessionID(X-Agent-Session)}`.
  3. `authMode == "token"`:
     - если `strings.EqualFold(X-Executor-Kind, "agent")` ИЛИ `sanitizeAgentKind(X-Agent-Kind) != ""` (включая конфликт `X-Executor-Kind: human` + непустой `X-Agent-Kind` -> fail-closed в `agent`): `{Kind: "agent", AgentKind: firstNonEmpty(sanitizeAgentKind(X-Agent-Kind), "agent"), SessionID: sanitizeSessionID(X-Agent-Session)}`;
     - иначе: `{Kind: "human", AgentKind: "cli", SessionID: ""}`.
- Middleware в `internal/api/server.go` и `/mcp` кладет `ExecutorIdentity` в `context.Context` (`executorFromCtx(ctx)`).
- В `internal/api/identity.go` также размещаются:
  - `requireHumanExecutor(ctx) error` -> `huma.Error403Forbidden("human approval required: agent executor cannot sign governance decisions")`;
  - `auditAgentAndSession(ctx) (agentKind, sessionID string)` для унифицированного аудита;
  - `formatExecutorBadge(kind, agentKind string) string` (`human` -> `"Участник"`, `agent` с `agentKind` -> `"Агент · <agentKind>"`, `agent` без `agentKind` -> `"Агент"`, `system` -> `"Система"`).
- Честное ограничение модели угроз: при общем Bearer-токене raw `curl` без агентских заголовков неотличим от человеческого `ctx approve`; в Волне 1 защита обеспечивается четырьмя слоями: `harnessd` shell-policy -> `SDD_AGENT_KIND` taint в `cmd/ctx` -> серверный запрет `executor=agent` на L2/L3 -> cookie+CSRF для `/p/{id}/respond`.

### 2. Клиент `ctxclient` и CLI `cmd/ctx`
- `ctxclient.Client` получает поля `ExecutorKind`, `AgentKind`, `SessionID`. `DoJSON` и `StreamEvents` отправляют непустые `X-Executor-Kind`, `X-Agent-Kind`, `X-Agent-Session`.
- В `cmd/ctx/main.go`:
  - После `kctx, err := parser.Parse(args)` определяется `isAgentCmd := kctx.Command() == "agent" || strings.HasPrefix(kctx.Command(), "agent ")`.
  - Если `isAgentCmd` ИЛИ `os.Getenv("SDD_AGENT_KIND") != ""` -> `cli.executorKind = contracts.ExecutorAgent`, `cli.agentKind = firstNonEmpty(sanitize(SDD_AGENT_KIND), "agent")`.
  - В `cli.clientForDir(dir)`: при `executorKind == "agent"` подставляется `SessionID` из `os.Getenv("SDD_SESSION_ID")` -> `.ctx/session.json` (`AgentConversationID`, затем `SessionID`).
- В `internal/ctxclient/chat.go`:
  - `prepareAgentEnvironment` добавляет `SDD_AGENT_KIND=<agent>` (`agy`, `codex`, `pigo`).
  - `WriteWorktreeMCP` добавляет заголовки `X-Executor-Kind: agent` и `X-Agent-Kind: <agent>` для `agy`, `codex`, `pigo`.

### 3. Параллельно-безопасные миграции и схема БД
- `internal/store/migrations.go`: `goose.UpContext(ctx, db, "migrations", goose.WithAllowMissing())`.
- Миграция `internal/store/migrations/20261207180000_actor_executor_identity.sql`:
  - `action_pages`: `created_by_kind TEXT NOT NULL DEFAULT 'human' CHECK (created_by_kind IN ('human', 'agent', 'system'))`, `created_by_agent TEXT NOT NULL DEFAULT ''`, `created_by_session TEXT NOT NULL DEFAULT ''`.
  - `task_messages`: `author_agent TEXT NOT NULL DEFAULT ''`, `author_session TEXT NOT NULL DEFAULT ''`.
  - `proposals`: `author_kind TEXT NOT NULL DEFAULT 'human' CHECK (author_kind IN ('human', 'agent', 'system'))`, `author_agent TEXT NOT NULL DEFAULT ''`.
  - `-- +goose Down` корректно удаляет добавленные колонки `IF EXISTS`.
- `internal/store/schema/schema.sql`, `queries/proposals.sql`, `dbgen/proposals.sql.go`, `dbgen/models.go`, `action_pages_{postgres,memory}.go`, `task_mail_{postgres,memory}.go`, `postgres.go`, `memory.go` синхронизируются с новыми полями (с нормализацией пустого `kind` -> `"human"`).
- `ComputeContentSHA256()` у `ActionPage` не изменяется, чтобы не ломать существующие хеши страниц.

### 4. Защита L2/L3 ворот, аудит и UI бейджи
- Серверная проверка `requireHumanExecutor(ctx)` добавляется в:
  - `POST /api/v1/proposals/{id}/approve` (`server.go` / `decision_actions.go`)
  - `POST /api/v1/proposals/{id}/reject`
  - `POST /api/v1/specs/{slug}/approve`
  - `POST /p/{id}/respond` (дополнительно к `AuthMode == "cookie"` + CSRF)
- `POST /api/v1/tasks/{id}/workflow/decision` и `/workflow/decision/confirm` сохраняют поддержку ретрансляции криптографически подписанного Ed25519 решения через `ctx agent team-task decision`.
- Аудит: `action_pages.go` (`create`, `close`), `task_mail.go` (`POST /messages`), `server.go` (`proposals create/approve/reject`, `specs approve`) записывают реальные `AgentKind` и `SessionID` из `executorFromCtx(ctx)`.
- HTML SSR и JSON API:
  - `InboxItem` получает `AuthorKind`, `AuthorAgent` (и `AuthorName` во view);
  - `inbox.html`, `thread.html` (карточки `ActionPage` и реплики), `action_page.html` и `proposals.html` показывают резолвленное имя актора + бейдж `Участник` / `Агент · agy` / `Система`.

### 5. Прицельный session-wakeup для параллельных агентов (`harnessd`)
- В `internal/store/action_pages_{postgres,memory}.go` событие `action_page.responded` добавляет в `Payload` метаданные `created_by_session` (если не пусто) и `created_by_agent` (без сырого комментария/PII).
- В `internal/harness/engine.go` и `internal/harness/recovery_cursor.go`:
  - `FindWakeTargets(actorIDs, excludeActorID, taskID, targetSessionID string)` и `BroadcastNoticeForActors(actorIDs, targetSessionID, notice string)`: если `targetSessionID != ""` и среди зарегистрированных сессий есть точное совпадение (`sess.SessionID == targetSessionID || sess.AgentConversationID == targetSessionID || sess.LastHookSessionID == targetSessionID`), уведомление и wakeup доставляются **только** этой сессии; при отсутствии точного совпадения сохраняется fallback на `(actorIDs, taskID)`.

## Code Map

- Новые файлы:
  - `internal/api/identity.go` -- разрешение `ExecutorIdentity`, `requireHumanExecutor`, санитизация заголовков, форматирование бейджей.
  - `internal/api/identity_test.go` -- unit/HTTP тесты двойной идентичности, L2/L3 блокировки `executor=agent`, UI бейджей и реального `audit_events`.
  - `internal/store/migrations/20261207180000_actor_executor_identity.sql` -- timestamp-миграция Goose.
  - `internal/store/identity_pg_test.go` -- PostgreSQL тест `goose.WithAllowMissing()` и новых колонок идентичности.
- Изменяемые файлы:
  - `internal/contracts/contracts.go` -- `ExecutorKind`, `ExecutorIdentity`.
  - `internal/ctxclient/client.go`, `internal/ctxclient/sse.go`, `internal/ctxclient/chat.go` -- заголовки `X-Executor-Kind`/`X-Agent-Kind`/`X-Agent-Session`, `SDD_AGENT_KIND`, MCP-заголовки.
  - `cmd/ctx/main.go` -- определение `ctx agent` / `SDD_AGENT_KIND` и `SessionID` в `clientForDir`.
  - `internal/store/migrations.go`, `internal/store/schema/schema.sql`, `internal/store/interface.go`, `internal/store/action_pages.go`, `internal/store/action_pages_{postgres,memory}.go`, `internal/store/task_mail.go`, `internal/store/task_mail_{postgres,memory}.go`, `internal/store/queries/proposals.sql`, `internal/store/dbgen/{models.go,proposals.sql.go}`, `internal/store/postgres.go`, `internal/store/memory.go`.
  - `internal/api/server.go`, `internal/api/action_pages.go`, `internal/api/task_mail.go`, `internal/api/decision_actions.go`, `internal/api/inbox_page.go`, `internal/api/page_templates.go`, `internal/api/templates/{inbox.html,thread.html,action_page.html,proposals.html}`, `internal/mcp/server.go`.
  - `internal/harness/engine.go`, `internal/harness/recovery_cursor.go`, `internal/harness/wake_test.go`.

## Spec Change Log

- **2026-12-07 (post-review hardening):**
  - **Причина:** Blind Hunter + Edge Case Hunter выявили обход L2/L3 через `POST /api/v1/auth/session` и дублирующиеся HTTP-заголовки, утечку браузерного `web_sessions.id` в `action_pages`/`task_messages`/SSE, отсутствие клиентской санитизации заголовков в `ctxclient`/`cmd/ctx`, пропуск `task_id` и zombie-проверки в `BroadcastNoticeForSession`, а также запись `"cli"` в `proposals.author_agent` и пропуск `audit_events` в MCP `sdd_propose_note`.
  - **Что исправлено:** `SanitizeAgentKind`/`SanitizeAgentSession` вынесены в `internal/contracts` и применяются на клиенте и сервере; `resolveExecutorFromHeaders` проверяет все значения заголовков (fail-closed для любого непустого `X-Executor-Kind != "human"` и дубликатов); `POST /api/v1/auth/session` отклоняет агентские заголовки (`403`); `requireHumanExecutor` переведен на allowlist (`!= ExecutorHuman`); `CreatedBySession`/`AuthorSession` и `created_by_session` в SSE заполняются строго для `executor=agent` (браузерный `web_sessions.id` остается только в `audit_events`); `resolveAgentSessionID` поднимается к корню worktree; `BroadcastNoticeForSession` учитывает `task_id` и вычищает zombie-worktree; `ExplicitHuman` сохраняет обратную совместимость bare-Bearer `POST /api/v1/tasks/{id}/messages` с квотой агентов.
  - **KEEP:** сохранена обратная совместимость `ComputeContentSHA256()`, Ed25519 `/workflow/decision`, человеческого CLI `ctx approve` без `SDD_AGENT_KIND` и stdlib-only изоляция `cmd/harness-hook`.

## Review Triage Log

- **2026-12-07 -- Blind Hunter Wave 1 Identity + Edge Case Hunter Wave 1 Identity:**
  - `intent_gap`: 0 | `bad_spec`: 1 (medium: клиентская санитизация вынесена в `contracts`) | `patch`: 11 (2 high, 4 medium, 1 low, 4 test-coverage) | `defer`: 0 | `reject`: 0.
  - **Закрытые находки (`addressed_findings`):**
    1. Блокировка `POST /api/v1/auth/session` для агентских заголовков (`403`), проверка всех дублирующихся заголовков (`EachHeader`/`Header.Values`), fail-closed неизвестных `X-Executor-Kind` и allowlist в `requireHumanExecutor`.
    2. Исключена утечка `web_sessions.id` в `action_pages`, `task_messages`, JSON API и SSE `action_page.responded`; добавлен `maps.Clone(ev.Payload)` в `RecordActionPageResponseTx`.
    3. Общая клиент+серверная allowlist-санитизация в `internal/contracts`, case-insensitive `NormalizeExecutorKind`, подъем к корню worktree в `resolveAgentSessionID`.
    4. Паритет `BroadcastNoticeForSession` с `FindWakeTargets` (`task_id` fallback + вычищение zombie-worktree).
    5. Пустой `author_agent` для человеческих `proposals`, запись `proposal.created` в `audit_events` из MCP `sdd_propose_note`, удаление мертвой `authorKindLabel`.
    6. Расширены автотесты (`identity_test.go`, `identity_pg_test.go`, `identity_cli_test.go`, `wake_test.go`).

## Verification Strategy

- `ctx agent check --dir <wt>` (`go vet ./...`, `go test -race ./...`).
- `go build ./...` и проверка stdlib-only `cmd/harness-hook` (`TestHarnessHookUsesStdlibOnly`).
- Новые unit/HTTP тесты в `internal/api/identity_test.go`:
  - cookie vs Bearer + `X-Agent-Kind` vs конфликт `X-Executor-Kind: human` + `X-Agent-Kind: codex` (fail-closed в `agent`) vs `/mcp` (всегда `agent`);
  - `403 Forbidden` для `executor=agent` на `proposals/{id}/approve`, `proposals/{id}/reject`, `specs/{slug}/approve` и `200 OK` для `executor=human`;
  - реальный `AgentKind`/`SessionID` в `audit_events` (не `"api"`);
  - рендер бейджей `Агент · agy` / `Участник` и имен акторов на `/inbox`, `/t/{id}`, `/p/{id}`, `/proposals` + экранирование невалидных заголовков.
- Тесты в `internal/harness/wake_test.go`: при двух параллельных сессиях одного актора (`dev-1`, `sess-1` и `sess-2`) событие `action_page.responded` с `created_by_session=sess-2` будит и уведомляет строго `sess-2`, не затрагивая `sess-1`.
- Тесты в `internal/ctxclient/` и `cmd/ctx/`: автоматическая маркировка `ctx agent ...`, taint по `SDD_AGENT_KIND` даже для `ctx approve`, проброс `SDD_AGENT_KIND` в `prepareAgentEnvironment` и MCP-заголовков в `WriteWorktreeMCP`.
- PostgreSQL тест `internal/store/identity_pg_test.go` на `goose.WithAllowMissing()` с timestamp-миграцией и чтением/записью новых полей.
- `ctx agent spec validate --dir <wt> --change actor-executor-identity`.
