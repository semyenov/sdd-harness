# Design: Волна 3 -- единый движок решений, чистый тред, SQL ACL, embed.FS шаблоны и Push-Wakeup

## Architecture

### 1. Единый Decision Request (`action_pages` + `proposals`/`specs` SSR)
- Миграция `internal/store/migrations/00012_unified_decisions_and_acl.sql`:
  - `ALTER TABLE action_pages ADD COLUMN kind TEXT NOT NULL DEFAULT 'question' CHECK (kind IN ('checkpoint','question','proposal_approve','spec_approve','signoff'))`
  - `ALTER TABLE action_pages ADD COLUMN target_id TEXT NOT NULL DEFAULT ''`
  - `ALTER TABLE action_pages ADD COLUMN target_sha256 TEXT NOT NULL DEFAULT ''`
  - `ALTER TABLE action_pages ADD COLUMN target_revision BIGINT NOT NULL DEFAULT 0`
  - `CREATE UNIQUE INDEX idx_action_pages_open_target_dedup ON action_pages (kind, target_id) WHERE status = 'open' AND target_id <> ''`
  - Индексы `idx_action_pages_task_created` и `idx_task_messages_task_created`.
- `internal/store/action_pages.go`:
  - Константы `ActionPageKindCheckpoint`, `ActionPageKindQuestion`, `ActionPageKindProposalApprove`, `ActionPageKindSpecApprove`, `ActionPageKindSignoff`.
  - В `ComputeContentSHA256()`: `kind` включается в канонический снапшот только если не пуст и не `"question"`; `target_id`/`target_sha256`/`target_revision` включаются только если непустые/ненулевые (полная обратная совместимость SHA-256).
  - В `CreateActionPage`: при `target_id != ""` и существующей `status='open'` странице с тем же `(kind, target_id)` возвращается существующая запись без дубля.
- `internal/api/decision_actions.go` (новый модуль):
  - `approveProposalCore(ctx, deps, actor, proposalID, expectedSHA) (*store.ProposalRecord, error)`
  - `rejectProposalCore(ctx, deps, actor, proposalID, expectedSHA, reason) (*store.ProposalRecord, error)`
  - `approveSpecCore(ctx, deps, actor, slug, expectedSHA, expectedRevision) (*store.SpecRecord, error)`
  - `openProposalDecisionPage(ctx, deps, actor, proposalID) (store.ActionPage, error)` и `openSpecDecisionPage(ctx, deps, actor, slug) (store.ActionPage, error)` -- создают/переиспользуют `ActionPage` (`kind=proposal_approve|spec_approve`, `mode=single`, варианты `approve`/`reject` или `approve`/`request_changes`, `target_id`, `target_sha256`, `target_revision`).
  - REST endpoints: `POST /api/v1/proposals/{id}/decision-page`, `POST /api/v1/specs/{slug}/decision-page`.
  - Go SSR endpoints: `GET /proposals`, `POST /proposals/{id}/open-decision`, `POST /s/{slug}/open-decision` (cookie + CSRF -> redirect на `/p/{page_id}`).
  - В `handleRespondActionPage`: для `kind=proposal_approve|spec_approve` проверяется `RoleAdmin` -> доменный эффект выполняется **до** `RecordActionPageResponseTx` -> при сбое (403/409/422/502) страница остается `open`.

### 2. Чистый тред `/t/{task_id}` и SQL ACL + Batch Workflows
- `RecordActionPageResponseTx` (`internal/store/action_pages_memory.go`, `action_pages_postgres.go`):
  - Атомарно обновляет `action_pages` (`status='answered'`, `response_json`, `responded_at`) и записывает `events` (`action_page.responded`) в одной транзакции.
  - Больше **не** вставляет эхо-строку `reply` в `task_messages` (возвращает `nil` в `*TaskMessage`).
  - `internal/api/inbox_page.go`: удален fixed-point цикл скрытия эхо-сообщений; карточки `taskPages` рендерятся напрямую из `action_pages`, а `taskMessages` -- напрямую из `task_messages` (исторические строки `ActionPageID != ""` без дочерних ответов мягко пропускаются без рекурсии).
- SQL-уровень ACL и устранение N+1:
  - `store.ActionPageFilter` и `store.TaskMessageFilter` получают `ViewerActorID string` и `ViewerIsAdmin bool`.
  - `PGStore.ListActionPages` и `PGStore.ListTaskMessages` (и зеркально `MemoryStore`) фильтруют видимость в `WHERE` **до `LIMIT`**, учитывая: `audience = 'team'`, автора/создателя, адресата, участников `tasks` (`created_by`, `assignee_actor_id`), участников `task_workflows` (`pending.reviewer`, `assignments.*.assignee`) и (для legacy `task_messages.action_page_id`) создателя/адресата страницы.
  - Новый метод `Repository.ListWorkflows(ctx context.Context, taskIDs []string) (map[string]Workflow, error)` (один SQL-запрос `WHERE task_id = ANY($1)`).
  - `buildUnifiedInbox`, `GET /api/v1/pages`, `GET /api/v1/tasks/{id}/messages`, `handleGetTasksHTML` переведены на SQL/store ACL и пакетный `ListWorkflows`.

### 3. Вынос `page_templates.go` в `embed.FS`
- Каталог `internal/api/templates/`:
  - `styles.css`, `nav.html`, `login.html`, `action_page.html`, `review_page.html`, `inbox.html`, `thread.html`, `tasks.html`, `specs.html`, `spec_detail.html`, `proposals.html`.
- `internal/api/page_templates.go`: `//go:embed templates/*`, `template.FuncMap{"baseCSS": ...}` (подставляет `styles.css` как `template.CSS` внутрь `<style>`, полностью сохраняя `actionPageCSP`).

### 4. Push-Wakeup в `harnessd` (`WakeRouter` + `WakeDriver`)
- `internal/harness/engine.go`:
  - В `SessionBinding`: неэкспортируемые/runtime поля `LastAgentKind hookwire.AgentKind`, `LastHookSessionID string`, `IsBusy bool`, `LastActiveAt time.Time` (обновляются в `Handle`), а `refreshSessionFromDisk` подтягивает `AgentConversationID` и `AgentConversationOwner`.
  - Метод `Engine.FindWakeTargets(actorIDs []string, excludeActorID, taskID string) []WakeTarget`.
- `internal/harness/wake.go` (новый модуль):
  - `WakeSignal` (строго метаданные: `EventSeq`, `EventKind`, `EntityID`, `TaskID`, `SelectedIDs`, `Hint` -- без сырых комментариев/PII/секретов).
  - `WakeDriver` интерфейс + 3 реализации:
    - `AgyHTTPWakeDriver` (`SDD_WAKE_AGY_URL` + опциональный `SDD_WAKE_AGY_TOKEN`, по умолчанию только loopback, без редиректов, таймаут 5s).
    - `CodexResumeWakeDriver` (opt-in `SDD_WAKE_CODEX_RESUME=1`, опционально `SDD_WAKE_CODEX_BIN`, вызывает `codex exec resume <session_id> <hint>` через `os/exec` без shell, только для idle `AgentCodex` сессий).
    - `CommandWakeDriver` (opt-in `SDD_WAKE_CMD`, передает метаданные через env-переменные `SDD_WAKE_*`, без shell-интерполяции).
  - `WakeRouter`: дедуп по `(targetKey, eventSeq)` (с ограничением размера), rate-limit `3s` на сессию, асинхронный неблокирующий dispatch (таймаут 5s, bounded concurrency), безопасное логирование.
- `internal/harness/recovery_cursor.go` и `cmd/harnessd/main.go`:
  - Вызов `d.wakeRouter.Dispatch(...)` из `ApplyEventEffectsDurably` для `EventActionPageResponded`, `EventTaskMessagePosted` (`question`/`handoff`) и `EventWorkflowDecisionRecorded` (best-effort, не влияет на коммит курсора).
  - В `ApplyEventEffectsDurably` перед `MaterializeContext` проверяется, что `sess.WorktreeRoot` по-прежнему существует на диске и является живым worktree (есть `.git` или `.ctx/session.json`); для удаленного worktree вызывается `d.engine.EvictSession(sess.WorktreeRoot)` без записи `.ctx/`.
  - В `internal/ctxclient/worktree.go` (`RemoveWorktree`): после успешного `git worktree remove`, если остался каталог только с `.ctx`/`.context`, он полностью удаляется.

## Code Map

- `internal/store/migrations/00012_unified_decisions_and_acl.sql`, `internal/store/schema/schema.sql` -- схема `action_pages` + индексы ACL.
- `internal/store/action_pages.go`, `action_pages_memory.go`, `action_pages_postgres.go`, `task_mail.go`, `task_mail_memory.go`, `task_mail_postgres.go`, `workflow.go`, `interface.go` -- Decision fields, no-echo `RecordActionPageResponseTx`, SQL ACL фильтры, `ListWorkflows`.
- `internal/api/decision_actions.go`, `server.go`, `action_pages.go`, `task_mail.go`, `inbox_page.go` -- общие governance-действия, SSR `/proposals`, отказ от fixed-point дедупа, SQL ACL + batch `ListWorkflows`.
- `internal/api/templates/*`, `internal/api/page_templates.go` -- `embed.FS` шаблоны и CSS с неизменным CSP.
- `internal/harness/wake.go`, `engine.go`, `daemon.go`, `recovery_cursor.go`, `cmd/harnessd/main.go` -- Push-Wakeup (`WakeRouter` + `WakeDriver`).
- Тесты: `internal/api/unified_decisions_test.go`, `internal/harness/wake_test.go`, обновления `internal/store/task_mail_test.go`, `task_mail_pg_test.go`, `internal/api/task_mail_test.go`, `task_thread_context_test.go`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- **Blind Hunter Wave 3 & Edge Case Hunter Wave 3 (исправлено в полном объеме):**
  1. **Governance spoof & TOCTOU (`internal/api/action_pages.go`, `decision_actions.go`):** публичный `POST /api/v1/pages` теперь отклоняет `kind=proposal_approve|spec_approve` и любые `target_id`/`target_sha256`/`target_revision` (`422`); `handleRespondActionPage` сериализует ответы по `page_id` мьютексом и проверяет `mode=single && len(selected)==1`; в `buildActionPageView` не-админы видят `CanRespond=false` на governance-страницах; `openProposalDecisionPage`/`openSpecDecisionPage` автоматически закрывают устаревшие open Decision Pages при росте SHA/ревизии (исключен deadlock); `openSpecDecisionPage` проверяет `ExposureActive` + зону материала; `approveProposalCore` сканирует секреты до `BeginPublication`, сохраняя recoverable publish при `OV == nil`; `rejectProposalCore` обрезает причину по рунам (UTF-8 safe) и санитизирует заголовок; `handleOpen*DecisionHTML` ограничивают тело `MaxBytesReader` и читают CSRF только из `PostFormValue`.
  2. **SQL ACL, миграция и batch `ListWorkflows` (`00012`, `schema.sql`, `internal/store/*`):** удалены дублирующиеся индексы из `00012`; добавлен fail-closed флаг `EnforceACL` во всех вызовах `ListActionPages`/`ListTaskMessages`; `PGStore.ListWorkflows` и `MemoryStore.ListWorkflows` валидируют UUID и используют `LEFT JOIN` от `tasks` (нет N+1 для задач без workflow-строки); `schema.sql` синхронизирован с `00012`.
  3. **Inbox, поиск `q`, навигация и AST H1 (`task_mail.go`, `inbox_page.go`, `page_templates.go`, `templates/inbox.html`, `thread.html`, `cmd/ctx/main.go`):** маршрутизация governance Decision Pages в `mine` только для `admin` и в `waiting` для не-админа создателя; слияние найденных `agg.msgs` с полным видимым тредом при поиске `q`, сохранение сортировки по активности треда (`fullLatest.CreatedAt`), точного `MessageCount` и якорного сообщения вкладки при совпадении только по задаче; исходящие личные вопросы маркируются как `"Личное обращение"`; невалидный `task_id` показывает баннер с кнопкой сброса; навигация и `<h1>` приведены к `"Входящие"`, добавлен `aria-label="Поиск по почте"`; `stripDuplicateLeadingH1` переписан на Goldmark AST (корректно обрабатывает BOM, 4-space code blocks, `#Title`, inline code, `# C#`, Setext `===` без мутации источника).
  4. **Push-Wakeup и защита worktree (`internal/harness/{wake.go,engine.go,daemon.go,recovery_cursor.go}`, `internal/ctxclient/worktree.go`):** добавлена очистка секретных переменных окружения `sanitizedChildEnv` в `CodexResumeWakeDriver` и `CommandWakeDriver`; валидация `SessionID` regex против flag injection и увеличенный lifecycle timeout (2m) для `CodexResumeWakeDriver`; захват `sem` в `WakeRouter.Dispatch` до фиксации `allowDispatch` и частичная эвикция `seenSeq`/`lastWake`; потокобезопасный `d.wakeRouter` + `baseCtx` + `Wait()` при остановке `Daemon.Start`; `isActiveWorktreeDir` требует `.git` под `.worktrees/` и вызывается также в `FindWakeTargets` (не будит чужой `TaskID`, выводит `AgentAgy` из `AgentConversationOwner`); `tryAttachNestedWorktree` атомарно проверяет владельца в памяти и `.ctx/session.json`, а `PreTool`/`PostTool` не перехватывают владельца; `RemoveWorktree` резолвит относительный путь от `repoDir` перед очисткой остаточного `.ctx/`.
  5. **Покрытие тестами:** расширены `task_mail_pg_test.go`, `unified_decisions_test.go`, `wake_test.go` и добавлен `worktree_remove_test.go`.

## Verification Strategy

- `go test -race ./...` (`ctx agent check --dir <wt>`):
  - Единые Decision Pages для `proposal_approve` и `spec_approve`: `RoleAdmin` enforce, SHA/revision check, OpenViking publish + `CommitSourceVersion` ДО `answered`, откат/сохранение `open` при ошибке OpenViking, дедуп по `(kind, target_id)`, SSR `/proposals` и кнопки открытия.
  - Отсутствие эхо-дублей в `task_messages` после ответа на `/p/{id}` и чистый рендер `/t/{task_id}`.
  - SQL/store ACL: более 200 чужих restricted-страниц НЕ вытесняют видимые страницы актора в `/inbox` и `/api/v1/pages`; `ListWorkflows` возвращает батчем без N+1.
  - `embed.FS` рендер всех 9 SSR страниц с сохранением строгого CSP и экранированием HTML.
  - `WakeRouter` + `WakeDriver`: zero-PII `WakeSignal`, дедуп по `EventSeq`, rate-limit, неблокирующий dispatch при падении/зависании драйвера, маршрутизация `agy` (`AgyHTTPWakeDriver`) и opt-in `codex` (`CodexResumeWakeDriver` только для idle).
- `ctx agent spec validate --dir <wt> --change unified-decisions-and-clean-thread`.

## Spec Change Log

- По запросу владельца: в общей навигации почта имеет один пункт "Входящие"; вкладки сохраняют scope и task_id. Контекст пользователя остается в шапке. При группировке видимых сообщений отдельно выбирать самое свежее сообщение, удовлетворяющее критерию вкладки (при равном времени по ID), и использовать его текст, адресацию, версию и якорь вместе. Сортировку по активности треда сохранить.
- KEEP: фильтрация доступа до отбора фрагмента, отметки видимости и устаревшей версии, история и существующие формы подписи. Канонический GET /r/{id}; GET /review/{id} принимает старые ссылки с исходной строкой запроса. Обновить генерацию ссылок в Go, CLI, шаблонах и действующих инструкциях. REST API решений сохраняется.

- Уточнение владельца "нужен поиск": поле "Поиск по почте" в /inbox отправляет GET с q, scope и task_id. Сервер сопоставляет буквальную подстроку без учета регистра после удаления крайних пробелов. Для треда сначала определить принадлежность вкладке и доступность реплик, затем искать по видимым сообщениям; при нескольких совпадениях выбрать новейшее (при равном времени по ID). При совпадении только по теме или задаче сохранить обычный якорь вкладки. KEEP: поиск до ограничения выдачи, прежние ACL и порядок записей, безопасное экранирование запроса и фрагмента.
- При показе /s/{slug} сравнивать первый содержательный блок Markdown с названием документа; исключать из представления только совпадающий заголовок первого уровня. KEEP: исходный текст, SHA, остальные заголовки и безопасный рендеринг.
