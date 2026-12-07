# Design: Асинхронная почта задач и единый Inbox (`task-mail-inbox`)

## Architecture

### 1. Модель данных и миграция `00009_task_mail_inbox.sql`

- **Новая таблица `task_messages`:**
  - `id uuid PRIMARY KEY`
  - `task_id uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE`
  - `parent_id uuid NULL REFERENCES task_messages(id) ON DELETE SET NULL` (цепочка ответов в стиле `lore.kernel.org`)
  - `idempotency_key text NOT NULL DEFAULT ''`
  - `author_actor_id text NOT NULL REFERENCES actors(id)`
  - `author_kind text NOT NULL CHECK (author_kind IN ('human', 'agent', 'system'))`
  - `recipient_actor_id text NOT NULL DEFAULT ''` (адресат; если пуст — командная реплика в рамках задачи)
  - `audience text NOT NULL DEFAULT 'team' CHECK (audience IN ('team', 'restricted'))`
  - `kind text NOT NULL CHECK (kind IN ('question', 'reply', 'handoff', 'decision_note'))`
  - `requirement_ref text NOT NULL DEFAULT ''` (например `R3`)
  - `version_ref text NOT NULL DEFAULT ''` (например `v1`)
  - `capability text NOT NULL DEFAULT ''` (например `tui-cli`)
  - `action_page_id uuid NULL REFERENCES action_pages(id) ON DELETE SET NULL`
  - `decision_id text NOT NULL DEFAULT ''`
  - `body_markdown text NOT NULL`
  - `content_sha256 text NOT NULL`
  - `created_at timestamptz NOT NULL DEFAULT now()`
  - Уникальный индекс `(author_actor_id, idempotency_key) WHERE idempotency_key <> ''` для идемпотентных повторов.
  - Индексы `(task_id, created_at ASC)` для чтения треда и `(recipient_actor_id, created_at DESC)` для `/inbox`.
- **Расширение `action_pages` (обратно совместимое, с DEFAULT значениями):**
  - `recipient_actor_id text NOT NULL DEFAULT ''`
  - `audience text NOT NULL DEFAULT 'team' CHECK (audience IN ('team', 'restricted'))`
  - `requirement_ref text NOT NULL DEFAULT ''`
  - `version_ref text NOT NULL DEFAULT ''`
  - `capability text NOT NULL DEFAULT ''`
  - `parent_message_id uuid NULL REFERENCES task_messages(id) ON DELETE SET NULL`
  - Частичный уникальный индекс дедупликации открытых запросов:
    `CREATE UNIQUE INDEX idx_action_pages_open_dedup ON action_pages (created_by, task_id, recipient_actor_id, version_ref, requirement_ref, mode) WHERE status = 'open' AND task_id IS NOT NULL AND recipient_actor_id <> ''`
    — гарантирует на уровне БД не более 1 открытого запроса на сочетание `(created_by, task, recipient, version, requirement, mode)` (повтор от того же создателя возвращает ссылку на уже открытый запрос вместо спама, не создавая кросс-акторной утечки).
- **Маршрутизация `MAINTAINERS` (`capability_maintainers`):**
  - Небольшая таблица `capability_maintainers (capability text PRIMARY KEY, reviewer_actor_id text NOT NULL REFERENCES actors(id), updated_at timestamptz NOT NULL DEFAULT now())` + опциональный fallback на `tasks.assignee_id` / первого `admin` при явном запросе резолвера `GET /api/v1/maintainers/resolve?capability=<cap>&task_id=<uuid>`.

### 2. Транзакционная запись (устранение рассинхрона БД <-> тред <-> SSE)

- В `store.Repository` (и в `PGStore`, и в `MemoryStore`) добавляются атомарные методы:
  - `PostTaskMessage(ctx, msg, emitEvent) (TaskMessage, bool, error)` — в одной транзакции проверяет идемпотентность + квоту (например <= 20 сообщений/час на пару `(author, recipient)` для `agent`), вставляет `task_messages` и вызывает `appendEventTx` (metadata-only `task_message.posted` **только** для `question`/`handoff`, чтобы обычная `reply` не создавала цикл пробуждений агентов).
  - `RecordActionPageResponseTx(ctx, id, expectedSHA, resp, eventSummary)` (обновление `RecordActionPageResponse`): в **одной транзакции** обновляет `action_pages` (`status='answered'`), при наличии `task_id` добавляет связанную `reply`-запись в `task_messages` (с `parent_id = page.ParentMessageID`, `action_page_id = page.ID`, `requirement_ref`, `version_ref`), и вызывает `appendEventTx` с `EventActionPageResponded` (включая `recipient_actor_id` и `created_by` в payload без сырого текста комментария!).
  - В `workflow_decision.go` / `chat_confirmation.go` при фиксации решения `/review/{id}` дополнительно записывается системная запись `decision_note` в `task_messages` со ссылкой на решение и новую ревизию, а также `EventWorkflowDecisionRecorded`.
- Ошибка коммита откатывает все изменения целиком — ситуация «страница отвечена, а в треде/SSE пусто» исключена.

### 3. Единая модель доступа (ACL) и границы безопасности

- Helper `canAccessTaskMail(actor *store.Actor, audience, authorID, recipientID string, task *contracts.Task, workflow *store.Workflow) bool`:
  - `actor == nil` -> отказ (`401`).
  - `actor.Role == contracts.RoleAdmin` -> разрешено.
  - `audience == "team"` -> разрешено всем аутентифицированным участникам инсталляции (и в UI честно отображается бейдж `Видно команде`).
  - `audience == "restricted"` -> разрешено только `authorID`, `recipientID`, `task.CreatedBy`, `task.AssigneeID`, `workflow.Pending.Reviewer` и исполнителям поручений `workflow.Assignments`.
- Одинаково применяется во всех точках входа:
  - `GET /api/v1/pages/{id}`, `GET /api/v1/pages`, `GET /p/{id}`, `POST /p/{id}/respond` (плюс проверка права ответа: при заданном `recipient_actor_id` отвечать может адресат или `admin`!).
  - `GET /api/v1/tasks/{id}/messages`, `POST /api/v1/tasks/{id}/messages`, `GET /t/{task_id}`.
  - `GET /api/v1/inbox`, `GET /inbox`.
  - SSE `GET /api/v1/events`: события для `audience == "restricted"` отдаются только подписчику, проходящему проверку аудитории (в `payload` хранится `audience` и список `visible_actors` для фильтрации на сервере без утечки текста!).
- Fail-closed сканирование (`Scanner.SanitizeForIngestion`) на все текстовые поля `task_messages` и `action_pages` до записи.
- Защита от prompt injection и подмены решений:
  - Текстовые строки `Acked-by:` / `Approved-by:` / `Nacked-by:` внутри `body_markdown` никогда не меняют статус `workflow` или `spec`.
  - Формальное утверждение остается строго за `/review/{id}` (cookie + CSRF + роль + SHA).
  - При выводе треда агенту (`ctx agent mail thread` / `inbox`) реплики явно маркируются как авторские данные (`author_actor_id`, `author_kind`, `untrusted_content: true`).

### 4. Чистый Go SSR: `/inbox` и `/t/{task_id}` (`internal/api/inbox_page.go`, `page_templates.go`)

- Использует существующий `telegraphBaseCSS` (ноль SPA, строгий CSP `actionPageCSP`, `Cache-Control: no-store`, безопасный `renderSafeMarkdown`).
- **`GET /inbox`** (query: `scope=mine|waiting|all`, `task_id=<uuid>`):
  - Объединяет в единый хронологический список:
    1. открытые страницы действий `/p/{id}` (с бейджем `Вопрос` / `Выбор`, адресатом, `R3/v1` и предупреждением `Устарело: уже есть v2`, если `workflow.Approved` / последняя версия задачи новее `version_ref`);
    2. ожидающие формальные решения `/review/{id}` (`workflow.Pending != nil`, с бейджем `Согласование` и ссылкой на `/review/{task_id}?snapshot=...`);
    3. активные треды `task_messages` (группировка по задаче, количество реплик, последнее сообщение, ссылка на `/t/{task_id}` и прямой якорь `#msg-<id>`).
  - Каждая карточка честно показывает бейдж видимости (`Видно команде` или `Ограниченный доступ`).
- **`GET /t/{task_id}`:**
  - Редакционная страница треда задачи: заголовок задачи, актуальная версия workflow (и ссылка на `/review/{task_id}`, если есть `Pending`), дерево сообщений по `parent_id` с постоянными якорями `#msg-<id>`, пометками `R3/v1` (и бейджем `v1 -> v2`), ссылками на связанные `/p/{id}`, и форма ответа с цитированием `> ...` (cookie + CSRF + fail-closed скан).
- **`GET /p/{id}`:**
  - Если у страницы есть `task_id` / `parent_message_id`, показывает краткую сводку родительского треда, привязку к `R3/v1` (с предупреждением при выходе `v2`), бейдж видимости, ссылку на `/inbox` и `/t/{task_id}` (и `/review/{task_id}`, если есть `Pending`).

### 5. Адресный SSE в `harnessd` и CLI (`internal/harness/`, `cmd/ctx/`, `internal/ctxclient/`)

- Новое событие `contracts.EventTaskMessagePosted = "task_message.posted"` (metadata-only: `message_id`, `task_id`, `parent_id`, `author_actor_id`, `author_kind`, `recipient_actor_id`, `kind`, `requirement_ref`, `version_ref`, `audience`, `thread_path`).
- В `internal/harness/engine.go`:
  - `BroadcastNoticeForActors(seq int64, notice string, targetActors ...string)`: доставляет уведомление только сессиям, у которых `sess.ActorID` входит в `targetActors` (если `targetActors` пуст — прежнее широковещательное поведение для обратной совместимости).
  - `ApplyEventEffectsDurably`:
    - `action_page.responded` -> доставляет автору страницы (`created_by`) и адресату (`recipient_actor_id`, если задан); если оба пусты — всем сессиям.
    - `task_message.posted` -> доставляет **только** при `kind == "question" || kind == "handoff"` и только `recipient_actor_id` (обычная `reply` не будит чужого агента!).
- CLI:
  - `ctx agent mail inbox [--scope mine|waiting|all] [--task-id <uuid>]`
  - `ctx agent mail send --task-id <uuid> --to <actor> [--capability <cap>] [--kind question|handoff] [--ref R3] [--version v1] [--parent <msg-id>] [--audience team|restricted] [--key <idem>] --body "..."`
  - `ctx agent mail reply --task-id <uuid> --parent <msg-id> [--to <actor>] [--key <idem>] --body "..."`
  - `ctx agent mail thread --task-id <uuid>` (JSON/компактный вывод с явной меткой `untrusted_content`)
  - `ctx agent mail wait --task-id <uuid> [--message-id <id>] [--timeout 10m]` (перепроверяет БД при старте и на реконнекте SSE — устойчиво к обрывам SSE!)
  - `ctx inbox` (человеческая команда для просмотра входящих в терминале со ссылками на `/inbox`, `/p/{id}`, `/t/{task_id}`, `/review/{id}`).
  - В `ctx agent page create` добавляются необязательные флаги `--to`, `--ref`, `--version`, `--capability`, `--audience`, `--parent`.
  - В `ctx agent brief` при доступном `control-plane` показывается строка `Входящие: N открытых` (чтение из `GET /api/v1/inbox?scope=mine`).

## Code Map

- `internal/store/migrations/00009_task_mail_inbox.sql` — таблицы `task_messages`, `capability_maintainers`, расширение `action_pages` и уникальный индекс дедупликации.
- `internal/contracts/contracts.go` — `EventTaskMessagePosted`.
- `internal/store/task_mail.go`, `task_mail_memory.go`, `task_mail_postgres.go`, `action_pages.go`, `action_pages_memory.go`, `action_pages_postgres.go`, `interface.go` — модели, транзакционная запись ответа+треда+SSE, квоты, дедупликация, маршрутизация `capability_maintainers`.
- `internal/api/task_mail.go`, `inbox_page.go`, `action_pages.go`, `page_templates.go`, `review_page.go`, `workflow_decision.go`, `chat_confirmation.go`, `reliability_recovery.go`, `server.go` — ACL, Huma API, чистый Go SSR `/inbox` и `/t/{task_id}`, фильтрация SSE по аудитории.
- `internal/harness/engine.go`, `recovery_cursor.go` — `BroadcastNoticeForActors`, обработка `task_message.posted` и адресная доставка `action_page.responded`.
- `internal/ctxclient/client.go`, `brief.go`, `cmd/ctx/agent_mail.go`, `agent_page.go`, `agent_cmd.go`, `human_cmd.go`, `main.go` — CLI `ctx agent mail`, `ctx inbox`, флаги `--to`/`--ref`/`--version`/`--capability`/`--audience`, сводка входящих в `ctx agent brief`.

## Spec Change Log

<!-- Append-only -->
- 2026-12-07 (review loop #1):
  - **Триггер:** находки Blind Hunter + Edge Case Hunter (F1: утечка restricted ActionPage через межпользовательскую дедупликацию `idx_action_pages_open_dedup`; F3: утечка `selected_ids` restricted-страниц через `/api/v1/audit`; F5: гонка квоты в PGStore и обход через неадресные сообщения).
  - **Что исправлено:** (1) индекс дедупликации открытых `action_pages` ограничен по `created_by` (`(created_by, task_id, recipient_actor_id, version_ref, requirement_ref, mode)`) + проверка `canAccessTaskMail`; (2) `audit_events` для restricted-страниц не записывает `selected_ids`, а `GET /api/v1/audit` фильтрует restricted-события для чужих участников; (3) почасовая квота агента защищена `pg_advisory_xact_lock`, использует серверное время и охватывает неадресные сообщения агента.
  - **Какого плохого состояния избегаем:** эксфильтрации чужих restricted-страниц через dedup, утечки выбора через аудит и обхода лимитов спама.
  - **KEEP:** транзакционный `RecordActionPageResponseTx`, единый `/inbox`, запрет на текстовые `Acked-by:` и адресную маршрутизацию `harnessd`.

## Review Triage Log

<!-- Append-only -->
- 2026-12-07 (review loop #1, `blind+edge`): `intent_gap=0`, `bad_spec=1 (high: 1)`, `patch=12 (high: 9, medium: 3)`, `defer=0`, `reject=0`.
  - `addressed_findings`:
    - F1 (`blind+edge`, high, bad_spec): ограничение `idx_action_pages_open_dedup` по `created_by` + проверка `canAccessTaskMail`.
    - F2 (`blind+edge`, high, patch): валидация `parent_message_id` в `POST /api/v1/pages` (ACL, совпадение `task_id`, наследование `audience=restricted` и `requirement_ref`/`version_ref`).
    - F3 (`blind`, high, patch): скрытие `selected_ids` в аудите restricted-страниц и фильтрация restricted-записей в `GET /api/v1/audit`.
    - F4 (`blind`, high, patch): устранение existence oracle в `POST /api/v1/tasks/{id}/messages` (проверка ACL до `task_id`) и `GET /t/{task_id}` (единый 200 OK).
    - F5 (`blind+edge`, high, patch): `pg_advisory_xact_lock` + серверное время + квота для неадресных сообщений агента.
    - F6 (`blind`, high, patch): учет `action_page.recipient_actor_id` в `canAccessTaskMail` для ответов администратора от имени адресата.
    - F7 (`blind+edge`, high, patch): приоритет `wf.Draft` -> `wf.Approved` в `latestWorkflowVersion()`.
    - F8 (`blind+edge`, high, patch): выборка последних N сообщений (`DESC` + разворот в `ASC`) в `ListTaskMessages` и возврат уже записанного ответа в `ctx agent mail wait` без `--message-id`.
    - F9 (`edge`, high, patch): наследование `requirement_ref`/`version_ref`/`capability` от родителя в `POST /api/v1/tasks/{id}/messages`.
    - F10 (`blind+edge`, high, patch): добавление `?snapshot=<sha>` в ссылку `/review/{taskID}` внутри `recordWorkflowDecisionNote`.
    - F11 (`blind+edge`, high, patch): проверка `GetActorByID`, скан `recipient`, аудит и запрет self-addressing цитат в `POST /t/{task_id}/reply`.
    - F12 (`blind+edge`, medium, patch): исключение self-wakeup на `action_page.responded`, broadcast fallback для неадресных `question`/`handoff` и whitelist `[A-Za-z0-9._/-]` для `ref`/`ver` в `BeforeTurn`.
    - F13 (`blind+edge`, medium, patch): кешированный ACL и `GetTask` в `buildUnifiedInbox`, чистый `scope=mine`, проверка `Active`/не-`viewer` и `utf8.RuneCountInString`.
- 2026-12-07 (review loop #2, `blind+edge`): `intent_gap=0`, `bad_spec=0`, `patch=7 (high: 3, medium: 4)`, `defer=0`, `reject=0`.
  - `addressed_findings`:
    - G1 (`blind`, high, patch): `EventActionPageResponded` в `harnessd` всегда уведомляет `created_by` (включая сценарий «агент -> собственный разработчик»), исключая `responder` только для `recipient_actor_id != created_by`.
    - G2 (`blind+edge`, high, patch): неадресный `task_message.posted` (`recipient_actor_id == ""`) в `harnessd` исключает `author_actor_id` (via `BroadcastNoticeExcludingActors`) и соблюдает `visible_actors` для `audience=restricted`.
    - G3 (`blind+edge`, high, patch): в `PGStore.CreateActionPage` проверка `parent_message_id` и наследование `audience=restricted` перенесены до `ComputeContentSHA256()` и проверки `IdempotencyKey` (паритет с `MemoryStore`).
    - G4 (`blind+edge`, medium, patch): индекс `idx_task_messages_quota` расширен до `WHERE author_kind = 'agent'`; в `PGStore.PostTaskMessage` lock переведен на 64-битный `hashtextextended`, проверка идемпотентности повторяется под lock, а перед чтением по `23505` транзакция явно откатывается.
    - G5 (`blind+edge`, medium, patch): в `buildUnifiedInbox` фильтр `scope=waiting` учитывает только неотвеченные (`!repliedParents`) `question`/`handoff` от `actor.ID` (включая неадресные); актуализирована сигнатура индекса в `design.md`.
    - G6 (`blind`, medium, patch): `in.Limit` в `GET /api/v1/tasks/{id}/messages`, `GET /api/v1/pages`, `GET /api/v1/audit` применяется ПОСЛЕ ACL-фильтрации; `canActorSeeEvent` в SSE использует живой `canAccessTaskMail`.
    - G7 (`edge`, medium, patch): добавлены тесты на fail-closed 422, happy-path `POST /t/{task_id}/reply`, HTTP 429, same-creator dedup, `GET /p/{id}`/`GET /api/v1/pages` ACL, `ctx agent mail inbox`, `ctx agent page create` с новыми флагами и интеграционный тест `PGStore` (миграция 00009 + откат транзакции `RecordActionPageResponseTx`).

## Verification Strategy

- `go test -race ./internal/store/...`:
  - `MemoryStore` и (при доступном PG) `PGStore`: идемпотентность `task_messages`, дедупликация открытых `action_pages` по `(task, recipient, version, requirement, mode)`, квота агента, транзакционная запись `RecordActionPageResponse` (ответ + `task_messages` + `events` атомарно), резолвер `capability_maintainers`.
- `go test -race ./internal/api/...`:
  - единый ACL (`team` vs `restricted`, `403`/`404` для чужого актора на HTML, REST API, `/inbox` и SSE);
  - рендер `/inbox` (объединение `/p/{id}`, `/review/{id}`, `task_messages`, подсветка устаревшей версии `R3/v1` при наличии `v2`, честный бейдж видимости);
  - рендер `/t/{task_id}` (дерево `parent_id`, экранирование `<script>`, ответ через cookie + CSRF + fail-closed скан);
  - защита от подмены решений (текстовый `Acked-by:` в Markdown не меняет `workflow`, подтверждение в `/review/{id}` добавляет `decision_note` в тред);
  - metadata-only SSE `task_message.posted` (без сырого текста, `reply` не эмитит пробуждающий push для чужого агента).
- `go test -race ./internal/harness/...`:
  - адресная доставка `BroadcastNoticeForActors` (`dev-1` получает свои уведомления, `dev-2` не получает чужие; `reply` не будит чужого агента).
- `go test -race ./cmd/ctx/...`:
  - сквозной приемочный сценарий: агент задает вопрос по `R3/v1` -> появляется `v2` -> человек отвечает -> новая сессия агента после отключения SSE читает `/inbox` и `/t/{task_id}`, видит ответ, привязку к `R3/v1` и текущую `v2`; повтор с тем же ключом идемпотентен.
- `ctx agent spec validate --change task-mail-inbox` и `ctx agent check` (`go vet ./...`, `go test -race ./...`).
