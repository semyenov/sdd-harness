# Proposal: Волна 3 -- единый движок решений, чистый тред, SQL ACL, embed.FS шаблоны и Push-Wakeup (`unified-decisions-and-clean-thread`)

## Why

После склейки задач и worktree в Волне 2 в системе остаются четыре ключевых архитектурных разрыва:

1. **Фрагментация согласований:** `/p/{id}` (`action_pages`), `/review/{id}` (`task_workflows`) и `proposals/approve` + `specs/approve` живут раздельно; у `proposals` и `specs` вообще нет Go SSR интерфейса согласования в браузере.
2. **Дублирование ответов и N+1 / обрезка до ACL:** `RecordActionPageResponseTx` копирует ответ страницы в `task_messages`, из-за чего `/t/{task_id}` вынужден держать fixed-point дедупликатор; при этом `buildUnifiedInbox` и `/api/v1/pages` читают `LIMIT 200` до проверки ACL и делают N+1 запросы `ReadWorkflow`/`GetActionPage`.
3. **Монолитные HTML-строки:** `internal/api/page_templates.go` разросся до 1727 строк Go-строк, что затрудняет сопровождение и ревью Go SSR страниц.
4. **Нет проактивного пробуждения агента из `harnessd`:** при клике пользователя на `/p/{id}` или новом сообщении в треде `harnessd` кладет уведомление только в `PendingNotices` (читается на следующем ходе `BeforeTurn`), но не умеет активно разбудить клиент (`agy` или opt-in headless `codex exec resume`).

## What Changes

1. **Единый движок Decision Request + Go SSR согласование `proposals` и `specs`:**
   - Миграция `00012_unified_decisions_and_acl.sql`: расширение `action_pages` полями `kind` (`checkpoint | question | proposal_approve | spec_approve | signoff`), `target_id`, `target_sha256`, `target_revision` + partial unique index `(kind, target_id) WHERE status='open' AND target_id <> ''` и индексы для быстрых SQL ACL выборок.
   - Общие доменные helpers `approveProposalCore`, `rejectProposalCore`, `approveSpecCore` в `internal/api`, вызываемые и из существующих REST API, и из `POST /p/{id}/respond` для `kind=proposal_approve|spec_approve` (строго `RoleAdmin`, выполнение доменного эффекта и fail-closed проверок ДО перевода страницы в `answered`).
   - Go SSR обзор `/proposals` и идемпотентное открытие Decision Page для `proposal` / `spec` (`POST /api/v1/proposals/{id}/decision-page`, `POST /api/v1/specs/{slug}/decision-page` и кнопки в `/proposals`, `/specs`, `/s/{slug}`).
2. **Чистый тред без эхо-дублей и SQL ACL без N+1:**
   - `RecordActionPageResponseTx` атомарно фиксирует ответ в `action_pages` и событие `action_page.responded` в `events`, больше не создавая дублирующую строку `reply` в `task_messages`.
   - Удаление fixed-point дедупликатора в `/t/{task_id}` (с аккуратной обратной совместимостью для исторических строк).
   - Перенос фильтрации ACL (`ViewerActorID`, `ViewerIsAdmin`) в SQL/store `ListActionPages` и `ListTaskMessages` ДО `LIMIT`, плюс пакетный `ListWorkflows(ctx, taskIDs)` для устранения N+1 в `/inbox`, `/api/v1/pages`, `/api/v1/tasks/{id}/messages` и `/tasks`.
3. **Вынос `internal/api/page_templates.go` в `embed.FS`:**
   - Перенос всех шаблонов и CSS в `internal/api/templates/*.html` и `internal/api/templates/styles.css` через `//go:embed templates/*` с сохранением строгого CSP (`default-src 'none'; style-src 'unsafe-inline'; ...`).
4. **Push-Wakeup в `harnessd` (`WakeRouter` + `WakeDriver`) и защита от воскрешения удаленных worktree:**
   - Сохранение `LastAgentKind`, `LastHookSessionID`, `IsBusy`, `LastActiveAt` в `harness.SessionBinding` (и подгрузка `AgentConversationID` в `refreshSessionFromDisk`).
   - Неблокирующий `WakeRouter` с zero-PII `WakeSignal`, дедупликацией по `(target, event.Seq)`, rate-limit (`3s`) и драйверами: `AgyHTTPWakeDriver` (loopback HTTP Conversations API при явной настройке), opt-in `CodexResumeWakeDriver` (`codex exec resume` через `os/exec` без shell-интерполяции) и универсальный opt-in `CommandWakeDriver`.
   - Защита `harnessd` (`ApplyEventEffectsDurably`) от воскрешения удаленных worktree: если каталог worktree (или его `.git`/`.ctx/session.json`) удален, `harnessd` вычищает сессию из памяти (`EvictSession`) и не вызывает `MaterializeContext`; `RemoveWorktree` подчищает остаточный gitignored каталог `.ctx/` после `git worktree remove`.

5. Обновить рабочий экран входящих и сделать `/r/{id}` основным адресом согласования задач. Ранее выданные ссылки `/review/{id}` продолжают открывать тот же снимок решения.

6. По комментарию владельца добавить поиск по доступным записям почты в текущей вкладке и выбранной задаче.

7. Устранить повтор названия при просмотре спецификации.

## Boundaries & Constraints

- **Always:**
  - Все браузерные страницы рендерятся на чистом Go (`html/template` + `embed.FS`) без Node.js/TypeScript/SPA; строгий CSP `actionPageCSP` не ослабляется.
  - Для `kind=proposal_approve|spec_approve` проверяются `RoleAdmin`, cookie-сессия + CSRF, точный `page_sha256` и `target_sha256`/`target_revision`; публикация в OpenViking и fail-closed сканирование секретов/PII выполняются ДО перевода `ActionPage` в `answered`.
  - Сохраняется обратная совместимость `ComputeContentSHA256` для существующих страниц (`kind == "" || kind == "question"`, `target_id == ""`).
  - `WakeSignal` и логи `WakeRouter` содержат строго метаданные (ID, kind, selected_ids, короткая команда-подсказка) без сырых комментариев, промптов, PII или токенов; сбой `WakeDriver` никогда не блокирует `recovery.v1` SSE-курсор.
  - `cmd/harness-hook` остается stdlib-only.
- **Ask First:**
  - Изменение схемы авторизации cookie/CSRF или ослабление CSP.
  - Удаление `/review/{id}` (в этой волне `/review/{id}` сохраняется полностью совместимым).
- **Never:**
  - Не передавать сырые пользовательские комментарии, токены или PII в `WakeSignal`, SSE payload, аргументы CLI или логи.
  - Не вызывать внешние команды через `sh -c` / shell-интерполяцию (только `os/exec` с явными срезами аргументов).
  - Не допускать, чтобы `LIMIT` в SQL применялся до фильтрации ACL.

## Non-Goals

- Удаление legacy TUI (`internal/tui/workbench`, `ui/opentui`, `workspacebridge`) и orphan SPA (`context_explorer.go`) -- это задача Волны 4 (`SDD-11`).
- Отказ от WebCrypto Ed25519 в `/review/{id}` (остается рабочим и совместимым).
- Внедрение сторонних протоколов push (WebSockets/gRPC) -- используется существующий SSE `recovery.v1` + локальный `WakeRouter` в `harnessd`.
