# Design: Закрытие неактуальных страниц действий (`action-page-close`)

## Architecture

### 1. Миграция `internal/store/migrations/00010_action_page_close.sql`
- Заменяет constraint `action_pages_status_check` на `CHECK (status IN ('open', 'answered', 'closed'))`.
- Добавляет колонки `closed_by text NOT NULL DEFAULT ''`, `close_reason text NOT NULL DEFAULT ''`, `closed_at timestamptz NULL`.
- Down-миграция удаляет колонки, удаляет строки со статусом `closed` (`task_messages.action_page_id` имеет `ON DELETE SET NULL`, что исключает `23505` по `idx_action_pages_open_dedup` и не воскрешает закрытые запросы) и возвращает прежний `CHECK`.

### 2. Хранилище (`internal/store/`)
- В `action_pages.go`: константа `ActionPageStatusClosed = "closed"`, поля `ClosedBy string`, `CloseReason string`, `ClosedAt *time.Time` в `ActionPage`.
- В `interface.go`: `CloseActionPage(ctx context.Context, id, actorID, reason string) (ActionPage, bool, error)` (возвращает `closedNow = true` только при реальном переходе `open -> closed`).
- В `action_pages_memory.go` и `action_pages_postgres.go`:
  - `id` валидируется как UUID (`ErrNotFound` если не найден).
  - Если `status == "closed"` -> идемпотентный возврат `(existing, false, nil)`.
  - Если `status == "answered"` -> `ErrConflict`.
  - Атомарно обновляет `status = 'closed'`, `closed_by`, `close_reason`, `closed_at = now()` с условием `WHERE id = $1 AND status = 'open' RETURNING ...`; при `pgx.ErrNoRows` перечитывает строку и возвращает либо `(existing, false, nil)` для `closed`, либо `ErrConflict` для `answered`.
  - В `action_pages_postgres.go`: все `SELECT` и `scanActionPage` обновляются для чтения `closed_by, close_reason, closed_at`.

### 3. API и Go SSR (`internal/api/`)
- `POST /api/v1/pages/{id}/close` (`action_pages.go`):
  - `actor == nil || actor.Role == contracts.RoleViewer` -> `403`.
  - `deps.Scanner == nil` -> `503`; `utf8.RuneCountInString(reason) > 300` или `!scanTextClean(deps.Scanner, reason)` -> `422`.
  - Читает `page := deps.Repo.GetActionPage(ctx, in.ID)` (`ErrNotFound` -> `404`).
  - Проверка ACL `canAccessTaskMail(...)` -> `404` при отказе.
  - Проверка права закрытия: `page.CreatedBy != actor.ID && actor.Role != contracts.RoleAdmin` -> `403`.
  - Вызывает `deps.Repo.CloseActionPage(ctx, page.ID, actor.ID, reason)` (`ErrConflict` -> `409`).
  - Пишет `audit_events` (`HookEvent: "action_page.closed"`, `Reason: "audience=" + closed.Audience`, без сырого текста `close_reason`).
- `actionPageView` & `actionPageTmpl` (`action_pages.go`, `page_templates.go`):
  - При `Status == "closed"`: статус-пилюля `Закрыт`, форма скрыта, рендерится нейтральный баннер `.tg-banner.neutral` с `CloseReason`, `ClosedBy`, `ClosedAt`.
- `buildUnifiedInbox` (`task_mail.go`) и `handleGetInboxHTML` / `buildTaskThreadView` (`inbox_page.go`):
  - `scope=mine`/`waiting` не меняются (`Status: open`), поэтому закрытые страницы исчезают из входящих.
  - `scope=all`: для `closed` выставляет `UpdatedAt = ClosedAt`, `StatusLabel = "Закрыт"`, `ResponseSummary = formatActionPageClosedSummary(p)`.
  - На `/t/{task_id}`: закрытая страница отображается в карточках документов с `StatusLabel = "Закрыт"`, `IsClosed = true`, `OpenByDefault = false` и нейтральным блоком причины закрытия.

### 4. CLI (`cmd/ctx/agent_page.go`) и навык SDD
- `AgentPageCmd.Close AgentPageCloseCmd`: `ctx agent page close --id <uuid> [--reason "..."]` -> `POST /api/v1/pages/{id}/close`.
- `AgentPageWaitCmd.Run`: проверяет `status == store.ActionPageStatusAnswered || status == store.ActionPageStatusClosed` (и добавляет тикер сверки БД каждые 2 сек на случай закрытия страницы без SSE-события).
- В `.agents/skills/sdd-harness/step-02-spec.md` и `step-05-finalize-and-sync.md`: фиксируется правило закрывать устаревшую ActionPage через `ctx agent page close` после ответа в чате или перехода к следующему этапу.

## Code Map

- `internal/store/migrations/00010_action_page_close.sql` -- расширение `CHECK` и колонки `closed_by`, `close_reason`, `closed_at`.
- `internal/store/action_pages.go`, `action_pages_memory.go`, `action_pages_postgres.go`, `interface.go` -- `ActionPageStatusClosed` и `CloseActionPage`.
- `internal/api/action_pages.go`, `task_mail.go`, `inbox_page.go`, `page_templates.go` -- `POST /api/v1/pages/{id}/close` и отображение `closed` в `/p/{id}`, `/inbox`, `/t/{task_id}`.
- `cmd/ctx/agent_page.go` -- `ctx agent page close` и завершение `wait` при `closed`.
- `.agents/skills/sdd-harness/SKILL.md`, `step-02-spec.md`, `step-05-finalize-and-sync.md` -- обязательная публикация ссылки подтверждения, оформление карточки в чате и правило автозакрытия устаревших ActionPage.
- `internal/api/action_page_close_test.go`, `internal/store/task_mail_test.go`, `internal/store/task_mail_pg_test.go`, `cmd/ctx/agent_page_close_test.go` -- автоматизированные тесты.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->
- [2026-12-07 | Loop 1 | F1/B1 HIGH | fixed]: В `00010_action_page_close.sql` Down-миграция переводила `closed -> open`, что нарушало `idx_action_pages_open_dedup` (`23505`) и воскрешало закрытые запросы. Заменено на `DELETE FROM action_pages WHERE status = 'closed';` (ссылки в `task_messages` обнуляются через `ON DELETE SET NULL`).
- [2026-12-07 | Loop 1 | F2 MEDIUM | fixed]: В `internal/api/inbox_page.go` единственная закрытая страница задачи раскрывалась по умолчанию (`len(visiblePages) == 1`). Исправлено на `OpenByDefault: !isClosed && (!isAnswered || len(visiblePages) == 1)`.
- [2026-12-07 | Loop 1 | F5/B2 MEDIUM | fixed]: Устранена TOCTOU-гонка по `wasOpen` при параллельном `POST /api/v1/pages/{id}/close`: `CloseActionPage` теперь возвращает `(ActionPage, bool, error)` с атомарным `UPDATE ... RETURNING` в `PGStore`, аудит `action_page.closed` пишется только при `closedNow == true`.
- [2026-12-07 | Loop 1 | F6 LOW | fixed]: При `store.ErrConflict` в `POST /p/{id}/respond` страница перечитывается из хранилища перед рендерингом HTML-ошибки, чтобы пользователь видел актуальный баннер `closed`/`answered`.
- [2026-12-07 | Loop 1 | F3/F4/B3 MEDIUM | fixed]: Добавлены unit/race тесты `CloseActionPage` в `internal/store/task_mail_test.go`, PG-тест миграции и дедупликации в `internal/store/task_mail_pg_test.go`, проверки `scope=waiting`, single-closed collapse, idempotent audit count и secret-в-reason в `internal/api/action_page_close_test.go`, а также тест live-close тикера `ctx agent page wait` в `cmd/ctx/agent_page_close_test.go`.
- [2026-12-07 | Loop 1 | F7 LOW | fixed]: Приведена пунктуация к ASCII в `proposal.md` и `step-05-finalize-and-sync.md`, уточнено автозакрытие при `[E]` и переходе `CHECKPOINT 1 -> CHECKPOINT 2`, синхронизирован Code Map и `tasks.md`.

## Verification Strategy

- `go test -race ./internal/store/... ./internal/api/... ./cmd/ctx/...`:
  - `CloseActionPage` (`open -> closed`, идемпотентный повтор на `closed`, `409 Conflict` на `answered`);
  - `POST /api/v1/pages/{id}/close`: creator/admin -> `200`, чужой `member` -> `403`, чужой на `restricted` -> `404`, `viewer` -> `403`, PII в `reason` -> `422`, `POST /p/{id}/respond` на закрытой странице -> `409`;
  - закрытая страница исчезает из `/inbox?scope=mine`, видна как `Закрыт` в `/inbox?scope=all` и `/t/{task_id}`, и показывает баннер без формы на `/p/{id}`;
  - `ctx agent page close --id <uuid> --reason "..."` и выход `ctx agent page wait` при `closed`.
- `ctx agent spec validate --dir <wt> --change action-page-close` и `ctx agent check --dir <wt>`.
