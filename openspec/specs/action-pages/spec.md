# Capability: action-pages

Одноразовые серверные страницы действий (`/pages/{id}`) и формальные страницы согласования (`/reviews/{id}`) обеспечивают проверяемое принятие человеческих решений в CTX Hub без зависимости от SPA-бандлов. Спецификация фиксирует закрепление содержимого по SHA-256, уровни гейтов `L0`--`L3`, структурированные замечания с каноническим хешем, предупреждения об устаревших версиях, доставку решений через SSE и governance-утверждение предложений и спецификаций.

## Requirements

### Requirement: Неизменяемые одноразовые страницы действий `/pages/{id}`, закрепление по SHA-256 и защита от устаревшего снимка
При публикации страницы через `POST /api/v1/pages` `control-plane` SHALL проверять все поля fail-closed на секреты и PII, верифицировать ссылки `sources` по активным материалам зон `confirmed`/`team` с точным совпадением `material_id` и `blob_sha256` (`409 Conflict` при расхождении), вычислять канонический `content_sha256`, дедуплицировать открытые запросы по `(kind, target_id)` или `(task_id, recipient_actor_id, version_ref, requirement_ref, mode)` и поддерживать идемпотентные повторы по `(created_by, idempotency_key)`. Серверный рендер `GET /pages/{id}` на чистом Go (`html/template`) MUST проверять аутентификацию и ACL аудитории до раскрытия страницы, экранировать сырой HTML в Markdown и отдавать строгие заголовки `Content-Security-Policy` и `Cache-Control: no-store`. Обработчик `POST /pages/{id}/respond` MUST требовать человеческую cookie-сессию `sdd_session`, валидный CSRF-токен, роль не `viewer` (и права адресата или `admin`), точное совпадение `page_sha256 == content_sha256` и валидный выбор для режима (`single`, `multi`, `confirm`), отклоняя Bearer-запросы и неверный CSRF с `403 Forbidden`, а несовпадение SHA или повторный ответ -- с `409 Conflict`.

#### Scenario: Публикация страницы с проверенным источником и однократная фиксация ответа человека
- **GIVEN** активный материал зоны `confirmed` с известным `blob_sha256` и пользователь с браузерной cookie-сессией `sdd_session` и `csrf_token`
- **WHEN** агент создает страницу через `POST /api/v1/pages` со ссылкой на этот материал и режимом `single`, а затем человек отправляет `POST /pages/{id}/respond` с точным `page_sha256`, выбранным `option_id` и безопасным комментарием
- **THEN** страница переходит в статус `answered` с неизменяемой квитанцией ответа, повторный `GET /pages/{id}` скрывает форму выбора, а `GET /api/v1/pages/{id}` возвращает структуру `response` с `actor_id`, `selected_ids`, `comment` и `page_sha256`

#### Scenario: Блокировка подделки ответа агентом, неверного CSRF, секретов и устаревшего SHA
- **GIVEN** открытая страница `ActionPage` с `content_sha256 = H1`
- **WHEN** выполняется `POST /pages/{id}/respond` по Bearer-токену без cookie-сессии, либо по cookie с неверным `csrf_token`, либо с `page_sha256 = H2`, либо с секретом в комментарии
- **THEN** Bearer-запрос и неверный CSRF отклоняются с `403 Forbidden`, устаревший `page_sha256` отклоняется с `409 Conflict`, а комментарий с секретом отклоняется fail-closed с `422 Unprocessable Entity` без отражения секрета в HTML-черновике

### Requirement: Уровни гейтов `L0`/`L1`/`L2`/`L3`, быстрый ответ L1 из `/inbox` и явное подтверждение L3
`control-plane` SHALL хранить `gate_level` (`L1`, `L2` по умолчанию, `L3`) на `action_pages` и поддерживать фильтрацию по `gate` в `/inbox` и `/api/v1/pages`, при этом уровень `L0` относится к неблокирующим заметкам `status_note`/`decision_note`, которые не попадают во вкладку `scope=waiting`. На странице `/inbox` открытые страницы `L1` в режиме `single` (кроме governance-типов `proposal_approve` и `spec_approve`) SHALL отображать быстрые кнопки ответа, отправляющие `POST /pages/{id}/respond` с cookie, CSRF, точным `page_sha256` и безопасным `return_to=/inbox...`, тогда как страницы `L2` и `L3` MUST требовать перехода на полную страницу `/pages/{id}`. Отправка решения по странице уровня `L3` MUST дополнительно требовать явного подтверждения `confirm_l3=true`, отклоняя попытку без него со статусом `422 Unprocessable Entity`.

#### Scenario: Быстрый ответ на L1 из `/inbox` и блокировка L3 без `confirm_l3`
- **GIVEN** в `/inbox` присутствуют открытая страница `P_L1` (`gate_level=L1`, `mode=single`) и открытая страница `P_L3` (`gate_level=L3`, `mode=confirm`)
- **WHEN** пользователь с валидной cookie-сессией отправляет быстрый ответ по `P_L1` из `/inbox` с `return_to=/inbox?scope=mine`, а затем отправляет `POST /p/{P_L3}/respond` без `confirm_l3`, после чего повторяет с `confirm_l3=true`
- **THEN** `P_L1` переходит в `answered` с редиректом `303 See Other` обратно в `/inbox?scope=mine`, первый запрос по `P_L3` отклоняется с `422 Unprocessable Entity`, а второй с `confirm_l3=true` успешно фиксирует ответ

### Requirement: Формальные решения `/reviews/{id}` и встроенные замечания `annotations[]` с каноническим хешем
Канонический короткий маршрут `GET /reviews/{id}?snapshot=<sha256>` (и обратно совместимый псевдоним `GET /review/{id}?snapshot=<sha256>`) SHALL рендерить ожидающее или закрытое решение `team-task` на чистом Go, проверяя аутентификацию до чтения БД, формат 64-символьного `snapshot`, совпадение SHA снимка, права назначенного ревьюера с ролью `admin` в cookie-сессии и криптографическую подпись `Ed25519` через `POST /api/v1/tasks/{id}/workflow/decision/confirm`. Как `POST /pages/{id}/respond`, так и маршруты подтверждения `/reviews/{id}` и `/workflow/decision` SHALL поддерживать структурированные замечания `annotations[]` (`file_path`, `line_range`, `requirement_ref`, `comment`, не более 50 элементов), валидируя их fail-closed против секретов/PII, абсолютных путей хоста (`/`, `~`, `..`, `\`, `:`), управляющих символов и некорректных диапазонов строк. Функция `store.HashReviewAnnotations` MUST вычислять канонический `SHA-256` нормализованного массива `annotations[]` с `SetEscapeHTML(false)` (совпадающий с браузерным `JSON.stringify` для `<`, `>`, `&`), привязывая замечания к подписи `Ed25519` версии `v2` (`sdd-harness/chat-confirmation/v2` и `sdd-harness/workflow-decision/v2`).

#### Scenario: Канонический хеш `annotations[]` совпадает с браузерным `JSON.stringify` и защищает подпись `v2`
- **GIVEN** ожидающее решение задачи `/reviews/{id}?snapshot=<sha>` и замечание `annotations[]` с `file_path="internal/api/review_page.go"`, `line_range="10-25"`, `requirement_ref="R2"` и комментарием, содержащим символы `<`, `>` и `&`
- **WHEN** ревьюер подписывает полезную нагрузку `sdd-harness/chat-confirmation/v2\n<id>\n<snapshot>\n<HashReviewAnnotations>` ключом `Ed25519`, а затем предпринимается попытка подменить `annotations[]` при той же подписи или передать `file_path="/etc/passwd"`
- **THEN** валидная подпись `v2` принимается с `200 OK` и сохраняет `annotations[]` в `WorkflowEvent`, подмененный набор замечаний отклоняется при проверке подписи, а абсолютный путь хоста отклоняется fail-closed с `422 Unprocessable Entity`

### Requirement: Предупреждение об устаревшей версии и переход к актуальной открытой странице
Если открытая страница действия `/pages/{id}` ссылается на устаревшую версию `version_ref` по сравнению с `latestWorkflowVersion`, либо открытая страница `spec_approve` указывает на устаревшие `target_revision` или `target_sha256` спецификации, `/pages/{id}` и `/inbox` MUST отображать явное предупреждение об устаревшей версии (`StaleVersion=true`) с указанием старой и актуальной версий. При рендере устаревшей версии, устаревшего SHA (`409 Conflict`), закрытой страницы или ошибки `resolveLatestOpenActionPage` SHALL находить самую свежую видимую по ACL открытую страницу того же `kind` и той же задачи (или того же `target_id` для `spec_approve`) и отображать прямую ссылку перехода (`LatestOpenPagePath`) с сохранением безопасного `return_to`, не раскрывая недоступные `restricted`-страницы.

#### Scenario: Устаревшая страница `spec_approve` предупреждает о новой ревизии и дает ссылку на свежую страницу
- **GIVEN** спецификация `auth` обновилась с `rev 1` до `rev 2`, при этом существует старая открытая страница `P1` (`spec_approve`, `target_revision=1`) и новая открытая страница `P2` (`spec_approve`, `target_revision=2`)
- **WHEN** администратор открывает `GET /p/{P1}` и пытается отправить `approve` на `POST /p/{P1}/respond`
- **THEN** `GET /p/{P1}` показывает предупреждение об устаревшей версии (`rev 1` против `rev 2`) и ссылку перехода на `/p/{P2}`, а `POST /p/{P1}/respond` отклоняется с `409 Conflict` без утверждения спецификации

### Requirement: Доставка решений через SSE (`ctx agent page wait`) и закрытие устаревших страниц (`ctx agent page close`)
Создание новой страницы (`POST /api/v1/pages`, `isNew=true`) MUST публиковать в шину `events` metadata-only событие `action_page.created` (`page_path`, `audience`, `gate_level`, `recipient_actor_id`, `task_id` и `visible_actors` для `restricted`) без дублирования при идемпотентном повторе, а запись человеческого ответа (`POST /pages/{id}/respond`) MUST атомарно фиксировать переход в `answered` и metadata-only событие `action_page.responded` в одной транзакции PostgreSQL без сырого текста комментария и без синтетического дубля `reply` в `task_messages`. Команда `ctx agent page wait <id>` SHALL проверять текущий статус сразу при запуске, слушать `recovery.v1` SSE с переподключением и периодически перепроверять статус (`2s`), завершаясь немедленно при переходе в `answered` или `closed` (поддерживая `--timeout 0` для ожидания без ограничения). Эндпоинт `POST /api/v1/pages/{id}/close` (`ctx agent page close <id>`) MUST сначала проверять ACL (возвращая `404` посторонним для `restricted`), разрешать закрытие только создателю страницы или `admin` (`403 Forbidden` для остальных), сканировать `reason` fail-closed, идемпотентно переводить `open -> closed` (отклоняя уже `answered` с `409 Conflict`), убирать закрытую страницу из `scope=mine`/`waiting` и рендерить read-only баннер закрытия на `/pages/{id}`.

#### Scenario: Живой ответ пробуждает `ctx agent page wait` без утечки комментария в SSE
- **GIVEN** агент запустил `ctx agent page wait <id>` для открытой страницы `/pages/{id}`
- **WHEN** человек отвечает через `POST /pages/{id}/respond` с выбранным вариантом и комментарием
- **THEN** в SSE приходит metadata-only событие `action_page.responded` без текста комментария, `ctx agent page wait` немедленно завершается с кодом `0` и JSON-ответом страницы, а в `task_messages` не появляется дублирующий `reply`

#### Scenario: Закрытие устаревшей страницы через `ctx agent page close` завершает ожидание и блокирует ответы
- **GIVEN** открытая страница `P1`, созданная `dev-1`, и уже отвеченная страница `P2`
- **WHEN** `dev-1` выполняет `ctx agent page close <P1> --reason "Подтверждено в чате"`, затем пытается отправить `POST /p/{P1}/respond` и закрыть `P2`
- **THEN** `P1` переходит в `status=closed` (повторный close идемпотентен), `ctx agent page wait <P1>` немедленно завершается со статусом `closed`, `P1` исчезает из `/inbox?scope=mine`, а `POST /p/{P1}/respond` и закрытие `P2` отклоняются с `409 Conflict`

### Requirement: Утверждение командных предложений (`decision`/`note`/`spec_delta`) с публикацией в OpenViking
Предложения командных знаний (`decision`, `note`, `spec_delta`), созданные через `POST /api/v1/proposals` или MCP `sdd_propose_note`, MUST сохраняться в статусе `pending` с полями `author_kind` и `author_agent` и MUST NOT записываться напрямую в `viking://resources/`. Утверждение предложения через `POST /api/v1/proposals/{id}/approve` или Decision Page `/pages/{id}` (`kind=proposal_approve`) MUST требовать `RoleAdmin`, человеческого исполнителя (`human`), точный `expected_sha256` и fail-closed проверку секретов/PII строго до перехода `pending -> publishing` (`BeginPublication`), после чего выполнять публикацию в `viking://resources/team/decisions/...` и `CommitSourceVersion` (с проверкой канонического владения URI) до перевода предложения в `approved` и страницы `/pages/{id}` в `answered`. При временной занятости OpenViking (`409 CONFLICT` / `ResourceBusyError`) или недоступности клиент MUST выполнять ретраи в пределах таймаута записи `30s`, возвращая `503 Service Unavailable` с zero-PII логированием и оставляя страницу `open` и предложение доступным для повтора; зависшие в `publishing` дольше 5 минут предложения отображаются на `/proposals` как `"Публикация прервана"`, а отклонение `POST /api/v1/proposals/{id}/reject` переводит `pending -> rejected` по точному SHA-256 без публикации.

#### Scenario: Утверждение предложения через `/pages/{id}` публикует материал в OpenViking и `CommitSourceVersion`
- **GIVEN** предложение `P1` (`kind=decision`, `status=pending`, `blob_sha256=H1`) и открытая Decision Page `/p/{page_id}` (`kind=proposal_approve`, `target_id=P1`, `target_sha256=H1`)
- **WHEN** `member` или агент с токеном `admin` пытается утвердить `P1`, а затем человек-администратор отправляет `approve` на `POST /p/{page_id}/respond`
- **THEN** попытки `member` и агента отклоняются с `403 Forbidden`, а решение человека-администратора публикует санитизированный Markdown в `viking://resources/team/decisions/...`, фиксирует материал через `CommitSourceVersion`, переводит `P1` в `approved` и страницу в `answered`

#### Scenario: Временная ошибка OpenViking сохраняет страницу открытой и не допускает утечки в поиск
- **GIVEN** предложение `P1` утверждается при временной ошибке OpenViking `409 CONFLICT` (`ResourceBusyError`) или `ErrUnavailable`
- **WHEN** `approveProposalCore` исчерпывает retry-бюджет `30s`
- **THEN** сервер возвращает HTTP `503 Service Unavailable` с zero-PII предупреждением в логах, материал не попадает в активный поиск PostgreSQL, страница `proposal_approve` остается в статусе `open`, и повторное утверждение после восстановления OpenViking проходит успешно

### Requirement: Утверждение спецификаций OpenSpec (`spec_approve`) и витрина `/proposals`
Серверная страница `/proposals` (чистый Go SSR из `embed.FS` с `Content-Security-Policy` и `Cache-Control: no-store`) и эндпоинты создания Decision Pages SHALL отображать ожидающие предложения и черновики спецификаций с дедупликацией открытых страниц по `(kind, target_id)`. Утверждение спецификации через `POST /api/v1/specs/{slug}/approve` или Decision Page `/pages/{id}` (`kind=spec_approve`, `target_sha256`, `target_revision`) MUST требовать `RoleAdmin`, человеческого исполнителя и точное совпадение `current_sha256` и `revision` (`409 Conflict` при расхождении), переводить спецификацию в `approved`, добавлять событие `spec.updated` и запись аудита `spec.approved`. При любом последующем изменении содержимого спецификации через `UpsertSpec` ее статус MUST автоматически сбрасываться из `approved` обратно в `draft`.

#### Scenario: Утверждение спецификации по точному `(sha256, revision)` и автоматический сброс при изменении
- **GIVEN** черновик спецификации `auth` с `current_sha256 = S1` и `revision = 3` и открытая Decision Page `/pages/{id}` (`kind=spec_approve`, `target_id=auth`, `target_sha256=S1`, `target_revision=3`)
- **WHEN** человек-администратор утверждает страницу через `POST /pages/{id}/respond`, а затем синхронизация Git обновляет `openspec/specs/auth/spec.md` новым содержимым `S2` через `UpsertSpec`
- **THEN** после утверждения `auth` переходит в `status=approved` с `approved_sha256=S1` и событием `spec.updated`, а после `UpsertSpec(S2)` ревизия увеличивается до `4` и статус сбрасывается в `draft`

### Requirement: Atomic ActionPage Creation and Participant Subscription Parity
`PGStore.CreateActionPage` SHALL execute parent message lookup and audience inheritance, idempotency and open-page deduplication checks, `InsertActionPage`, and participant `task_subscriptions` upserts (`created_by` and `recipient_actor_id` when `task_id` is set) inside a single `pgx.Tx` using `s.q.WithTx(tx)` without introducing manual DML. If `InsertActionPage` encounters a PostgreSQL unique violation (`23505`), `PGStore.CreateActionPage` MUST roll back the aborted transaction before running fallback idempotency/dedup lookups on the pool. `MemoryStore.CreateActionPage` SHALL auto-subscribe human participants (`created_by` and `recipient_actor_id`) via `ensureHumanTaskSubscriptionLocked` whenever `TaskID` is non-empty, matching `PGStore`.

#### Scenario: CreateActionPage commits page and participant subscriptions atomically and handles concurrent dedup
- **GIVEN** a task `T1` created by `dev-1` and an active recipient `dev-2` in both `PGStore` and `MemoryStore`
- **WHEN** `CreateActionPage` creates a page on `T1` addressed to `dev-2` with an idempotency key, followed by a replay with the same idempotency key and identical content, and a conflicting creation with a nonexistent recipient actor
- **THEN** the committed page and `task_subscriptions` rows for `dev-1@human` and `dev-2@human` are persisted atomically on both backends, `dev-2` gains restricted task visibility via `task_subscriptions`, idempotent replay returns the existing page with `isNew = false`, and a failed insert rolls back without leaving orphan subscriptions

### Requirement: Bidirectional Parent Message and ActionPage Link Resolution Parity
`MemoryStore` and `PGStore` SHALL preserve parity when linking and resolving `action_pages.parent_message_id` and `TaskMessage.ActionPageID`:
- `MemoryStore.SetTaskMessageActionPage` SHALL set `actionPages[actionPageID].ParentMessageID = messageID` (and `MemoryStore.PostTaskMessage` with a non-empty `ActionPageID` SHALL set `actionPages[ActionPageID].ParentMessageID = msg.ID`).
- `MemoryStore.GetTaskMessage` and `MemoryStore.ListTaskMessages` SHALL resolve `ActionPageID` from `m.actionPages` matching `ap.ParentMessageID == msg.ID` (ordered by `CreatedAt DESC, ID ASC`), even when the link was established via `CreateActionPage` with `ParentMessageID`.
- `PGStore.PostTaskMessage` SHALL populate `existing.ActionPageID` via `loadMessageActionPageID` (using the active transaction queryer) on every idempotent replay path so replayed messages match `GetTaskMessage`.

#### Scenario: SetTaskMessageActionPage and idempotent PostTaskMessage resolve ActionPageID across backends
- **GIVEN** a task `T1` with a task message `M1` posted with `idempotency_key = "idem-msg-1"` and an action page `P1` linked to `M1` via `CreateActionPage(ParentMessageID: M1.ID)` or `SetTaskMessageActionPage(M1.ID, P1.ID)`
- **WHEN** `GetTaskMessage(M1.ID)`, `ListTaskMessages(TaskID: T1.ID)`, `GetActionPage(P1.ID)`, and an idempotent replay of `PostTaskMessage` with `idempotency_key = "idem-msg-1"` are executed on `MemoryStore` and `PGStore`
- **THEN** `GetActionPage(P1.ID).ParentMessageID` equals `M1.ID` and `GetTaskMessage`, `ListTaskMessages`, and the idempotent replay of `PostTaskMessage` all return `ActionPageID == P1.ID`
