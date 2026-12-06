# Design: Автодоставка ответов со страниц действий и удаление legacy Web-панели (`action-pages-delivery-and-web-sunset`)

## Architecture

### 1. SSE-события ответов (`internal/contracts/`, `internal/api/`)

- В `internal/contracts/contracts.go` добавить константы:
  - `EventActionPageResponded EventKind = "action_page.responded"`
  - `EventWorkflowDecisionRecorded EventKind = "workflow.decision_recorded"`
- В `internal/api/action_pages.go` (`handleRespondActionPage`) сразу после `RecordActionPageResponse` вызвать `deps.Repo.AppendEvent`:
  - `Kind`: `contracts.EventActionPageResponded`
  - `EntityID`: `updated.ID`
  - `Summary`: `"Action page " + shortSHA(updated.ID) + " answered by " + updated.Response.ActorID + " (selected=" + strings.Join(updated.Response.SelectedIDs, ",") + ")"`
  - `Payload`: `map[string]any{"page_id": updated.ID, "task_id": updated.TaskID, "actor_id": updated.Response.ActorID, "selected_ids": updated.Response.SelectedIDs, "page_sha256": updated.ContentSHA256, "page_path": "/p/" + updated.ID}` (без сырого текста `Comment`).
- В `internal/api/chat_confirmation.go` и `internal/api/workflow_decision.go` сразу после `WriteWorkflow(..., true)` вызвать `deps.Repo.AppendEvent`:
  - `Kind`: `contracts.EventWorkflowDecisionRecorded`
  - `EntityID`: `in.ID`
  - `Revision`: `receipt.Revision`
  - `Summary`: `"Workflow decision recorded for task " + in.ID + " (rev=" + strconv.FormatInt(receipt.Revision, 10) + ")"`
  - `Payload`: `map[string]any{"task_id": in.ID, "revision": receipt.Revision, "digest": receipt.Digest, "action": action, "decision_id": decisionID}`.

### 2. Надежный SSE-клиент и `ctx agent page wait` (`internal/ctxclient/`, `cmd/ctx/`)

- В `internal/ctxclient/sse.go` исправить `streamOnce`: сохранять реальный `Stream-Epoch` из заголовка ответа `resp.Header.Get("Stream-Epoch")` вместо захардкоженного `"e1"` (и при `409 stream_reset` сбрасывать курсор/эпоху и переподключаться).
- Добавить в `cmd/ctx/agent_page.go` подкоманду `Wait AgentPageWaitCmd` (`ctx agent page wait --id <uuid> [--timeout 10m]`):
  1. Валидирует UUID и `--timeout` (`> 0`, по умолчанию `10m`).
  2. Вызывает `GET /api/v1/pages/{id}` — если `status == "answered"`, сразу печатает JSON `{page, page_path, page_url}` и выходит с кодом `0`.
  3. Открывает SSE-поток `GET /api/v1/events` (`Recovery-Version: recovery.v1`) в цикле с контекстом таймаута.
  4. Сразу после установки SSE-соединения (и при каждом переподключении) повторно проверяет `GET /api/v1/pages/{id}`, закрывая гонку между шагом 2 и подпиской.
  5. При получении события `action_page.responded` с `entity_id == id` запрашивает `GET /api/v1/pages/{id}`, печатает JSON `{page, page_path, page_url}` и завершается с кодом `0`.
  6. При истечении таймаута возвращает ошибку таймаута (ненулевой exit code).
- Команда `ctx agent page wait ...` автоматически проходит `isPureCtxAgentCommand` во всех фазах SDD.

### 3. Доставка уведомлений в `harnessd` (`internal/harness/`)

- В `SessionBinding` (`internal/harness/engine.go`) добавить поле `PendingNotices []string` (отдельно от `PendingDelta`, максимум 10 записей, дедупликация по тексту, чтобы параллельные `context.updated` и `action_page.responded` не затирали друг друга).
- Добавить метод `Engine.AppendSessionNotice(worktreeRoot, notice string)` (и broadcast на все активные сессии при глобальном SSE-событии `action_page.responded` / `workflow.decision_recorded`, т.к. страница может быть открыта из любого worktree).
- В `internal/harness/recovery_cursor.go` (`ApplyEventEffectsDurably`):
  - Обрабатывать `contracts.EventActionPageResponded` и `contracts.EventWorkflowDecisionRecorded` (не возвращаясь раньше времени), формировать короткую безопасную подсказку (для `action_page.responded`: `"Action page <id> answered by <actor>: selected=[...] (run ctx agent page get --id <id>)"`, для `workflow.decision_recorded`: `"Workflow decision recorded for task <id> (rev=<rev>)"`) и записывать через `d.engine.BroadcastNotice(notice)`.
- В `Engine.handleBeforeTurn`: считывать и очищать `sess.PendingNotices`, добавляя их в `resp.InjectContext` (с ограничением суммарной длины `<= 700` символов).

### 4. Удаление legacy Web-панели (`ui/web/`, `internal/api/`, `cmd/`, `deploy/`, `Makefile`)

- Удалить каталог `ui/web/`, файлы `internal/api/web_static.go` и `internal/api/web_static_test.go`.
- В `internal/api/server.go` удалить поле `Dependencies.WebUI` и вызов `registerWebStaticRoutes`. Все неизвестные пути под `/p/...`, `/review/...` и прочие получают стандартный `404 Not Found` от `chi`/Go-обработчиков без SPA-fallback.
- В `cmd/control-plane/main.go` удалить `WebDistDir` / `CONTROL_PLANE_WEB_DIST_DIR` и блок `os.DirFS` (сохранив `WebSessionTTL` и `SecureCookies`!).
- В `cmd/ctx/human_cmd.go`, `cmd/ctx/main.go`, `internal/ctxclient/brief.go`, `internal/tui/inlinehelper/helper.go` удалить `WebCmd` (`ctx web`), `WebUIURL`, строку `Web Portal:` и пункт меню `"web"`.
- В `Makefile`, `deploy/docker/Dockerfile.control-plane`, `Dockerfile.control-plane.fast`, `Dockerfile.control-plane.local`, `.dockerignore`, `.gitignore` удалить все стадии/цели сборки Node/Bun/Vite `ui/web`.
- Обновить `AGENTS.md`, `.agents/skills/sdd-verify/SKILL.md` и `.agents/skills/sdd-harness/{SKILL.md,step-01-brief-and-route.md,team-task-chat.md}`.

## Code Map

- `internal/contracts/contracts.go` — новые `EventActionPageResponded`, `EventWorkflowDecisionRecorded`.
- `internal/api/action_pages.go` — `AppendEvent(EventActionPageResponded)` в `handleRespondActionPage`.
- `internal/api/chat_confirmation.go`, `internal/api/workflow_decision.go` — `AppendEvent(EventWorkflowDecisionRecorded)`.
- `internal/api/server.go` — удаление `Dependencies.WebUI` и `registerWebStaticRoutes`.
- `internal/api/web_static.go`, `internal/api/web_static_test.go` — удаление.
- `cmd/control-plane/main.go` — удаление `WebDistDir` / `CONTROL_PLANE_WEB_DIST_DIR`.
- `internal/ctxclient/sse.go` — сохранение `Stream-Epoch` из заголовка ответа и вспомогательный wait/stream.
- `cmd/ctx/agent_page.go` — подкоманда `ctx agent page wait --id <uuid> [--timeout ...]`.
- `internal/harness/engine.go`, `internal/harness/recovery_cursor.go` — `PendingNotices`, `BroadcastNotice`, обработка `action_page.responded` / `workflow.decision_recorded` на SSE и инжект на `BeforeTurn`.
- `cmd/ctx/human_cmd.go`, `cmd/ctx/main.go`, `internal/ctxclient/brief.go`, `internal/tui/inlinehelper/helper.go` — удаление `ctx web`, `WebUIURL` и `Web Portal:`.
- `ui/web/` — удаление каталога.
- `Makefile`, `deploy/docker/Dockerfile.control-plane*`, `.dockerignore`, `.gitignore` — удаление стадий и целей `ui/web`.
- `AGENTS.md`, `.agents/skills/sdd-harness/{SKILL.md,step-01-brief-and-route.md,team-task-chat.md}`, `.agents/skills/sdd-verify/SKILL.md` — актуализация правил и цикла `ctx agent page create` + `wait`.
- Тесты: `internal/api/action_pages_test.go`, `cmd/ctx/agent_page_test.go`, `internal/harness/action_page_policy_test.go`, `internal/harness/daemon_test.go`, `cmd/ctx/main_test.go`, `internal/tui/inlinehelper/helper_test.go`.

## Spec Change Log

- **2026-12-07 (Review pass #1 hardening):**
  - *Триггер:* находки `blind+edge` — бесконечный цикл `409 replay_gap` в `ctxclient/sse.go` при `RetentionBoundary > 0`, задержка доставки на бэклоге `>200` событий в `reliability_recovery.go`, гонка `-race` между `BroadcastNotice` (`LastSeenSeq`) и `guidanceFingerprint`, байтовая обрезка кириллицы `[:700]`, несанитизированные `selected_ids` и отсутствие дельты `docker-runtime-and-proxy` / некорректный `REMOVED` в `tui-cli`.
  - *Исправлено:* `sse.go` парсит JSON-тело `409` (`boundary`/`epoch`), сбрасывает `lastSeq` при смене `Stream-Epoch` и немедленно завершает `StreamEvents` на терминальных `401`/`403`/`426`; `sendPending` в `reliability_recovery.go` дочитывает все батчи по 200 событий; `AgentPageWaitCmd` делает ретраи на временный сбой `GET` и fail-fast на терминальных ошибках; `BroadcastNotice` не мутирует `LastSeenSeq`, `guidanceFingerprint` читается под `e.mu`, уведомления обрезаются через `truncateUTF8` с приоритетом свежих, `selected_ids` санитизируются и валидируются без `\r\n` (`<= 64`); добавлена дельта `specs/docker-runtime-and-proxy/spec.md`, исправлена `specs/tui-cli/spec.md` (`MODIFIED` для сохранения `ctx approve`/`ctx reject`), обновлены `openspec/config.yaml` и `team-task-chat.md`.
  - *Избегаемое плохое состояние:* вечный `409`-цикл при обрезке событий, гонка данных `-race` в `harnessd`, порча UTF-8 в `InjectContext`, инъекция переводов строк через `option.id`.
  - *KEEP:* чистые метаданные в SSE без сырых комментариев/PII, сохранность `auth_session.go`/`/p/{id}`/`/review/{id}`, полная очистка `ui/web/` и Node/Bun из `control-plane`.

## Review Triage Log

- **2026-12-07 (Pass #1 — Blind Hunter + Edge Case Hunter):**
  - `intent_gap`: 0
  - `bad_spec`: 2 (high: отсутствующая дельта `docker-runtime-and-proxy` + некорректный `REMOVED` в `tui-cli` — исправлены, потребуется `ctx agent spec repin` после подтверждения diff; также отмечен остаточный untracked шаблон `specs/action-pages-delivery-and-web-sunset/spec.md` к удалению до архивации)
  - `patch`: 7 (3 high, 3 medium, 1 low) — все исправлены и покрыты тестами (`addressed_findings`: sse-409-replay-gap-and-backlog, harnessd-lastseenseq-race, page-wait-transient-get-and-failfast, notice-utf8-truncation-and-sanitization, team-task-chat-and-config-yaml, inlinehelper-dead-openbrowser, expanded-sse-and-race-tests)
  - `defer`: 1 (low: `PendingNotices` в памяти не переживает рестарт `harnessd` при уже сохраненном курсоре SSE — приемлемо для v1, т.к. `ctx agent page get` / `wait` всегда читают актуальное состояние из `control-plane`)
  - `reject`: 0

## Verification Strategy

- `go test -race ./internal/api/...`: проверка эмиссии `action_page.responded` (без сырого комментария) и `workflow.decision_recorded` в SSE, проверка 404/400 на `/p/...` и `/review/...` без `WebUI`.
- `go test -race ./cmd/ctx/... ./internal/ctxclient/...`: сквозной тест `ctx agent page wait` (немедленный возврат для уже отвеченной, живое пробуждение по SSE при ответе в параллельной горутине, таймаут, сохранение `Stream-Epoch`), обновленные тесты `ctx status` и help без `ctx web`.
- `go test -race ./internal/harness/...`: тест `ApplyEventEffectsDurably` -> `BeforeTurn` инжекта для `action_page.responded` и `workflow.decision_recorded` без затирания `PendingDelta`, плюс тест `PolicyEngine` для `ctx agent page wait`.
- `go test -race ./internal/tui/inlinehelper/...`: проверка меню без `"web"`.
- `ctx agent spec validate`, `ctx agent check` (`go vet ./...`, `go test -race ./...`), `make build` и `make build-linux` (проверка сборки без `ui/web`).
