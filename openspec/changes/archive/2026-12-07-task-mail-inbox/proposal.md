# Proposal: Асинхронная почта задач и единый Inbox (`task-mail-inbox`)

## Why

Сегодня страницы действий (`/p/{id}`) и страницы согласования (`/review/{id}`) работают как разрозненные одноразовые формы без адресации, истории переписки и единого входящего списка:
- когда агент задает человеку или коллеге вопрос по конкретному требованию (например `R3/v1`), ответ не связывается в цепочку треда задачи и не виден следующей сессии агента, если SSE отключался;
- в текущем коде [action_pages.go](internal/api/action_pages.go) нет единой проверки аудитории/доступа при чтении и списке страниц, а `RecordActionPageResponse` и `AppendEvent` выполняются раздельно (при сбое `AppendEvent` ответ сохраняется без уведомления в SSE);
- человеку и агентам приходится отдельно проверять страницы `/p/{id}`, ожидающие `/review/{id}` и поручения по задаче;
- без явного ограничения на дубликаты и правила «обычная реплика не будит чужого агента» асинхронная переписка с агентами рискует превратиться в спам или бесконечные циклы переписки.

По итогам архитектурного разбора с Codex мы объединяем прагматичную модель переписки вокруг задач (`task_messages` + существующий `/review/{id}` для формальных решений) с лучшими практиками рассылок Linux (`lore.kernel.org` — постоянные ссылки и дерево `parent_id`, `b4` — привязка к конкретной версии требования `R3/v1` с подсветкой устаревания при `v2`, `MAINTAINERS` — автоподстановка адресата по `capability`).

## What Changes

1. **Хранилище и транзакционная целостность (`00009_task_mail_inbox.sql`, `internal/store/`):**
   - Добавить таблицу `task_messages` (привязка к `task_id`, `parent_id`, `author_actor_id`, `author_kind` `human|agent`, `recipient_actor_id`, `audience` `team|restricted`, `kind` `question|reply|handoff|decision_note`, `requirement_ref`, `version_ref`, `action_page_id`, `decision_id`, `idempotency_key`, `body_markdown`, `content_sha256`, `created_at`) и таблицу/правила маршрутизации `capability_maintainers` (или конфигурацию маршрутизации `capability -> actor_id`).
   - Расширить `action_pages` необязательными полями адресации и контекста (`recipient_actor_id`, `audience`, `requirement_ref`, `version_ref`, `capability`, `parent_message_id`) с полной обратной совместимостью существующих вызовов `POST /api/v1/pages`.
   - Выполнять `RecordActionPageResponse` и публикацию сообщения/события (`action_page.responded` / `task_message.posted`) **в одной транзакции PostgreSQL** (`appendEventTx`), гарантируя отсутствие рассинхрона между БД, тредом и SSE.
   - Обеспечить дедупликацию открытых запросов (не более 1 открытого запроса на `(task_id, recipient_actor_id, version_ref, kind)` с возвратом существующей записи) и квоту на агента/адресата.
2. **Единый доступ, чистый Go SSR `/inbox` и треды (`internal/api/`):**
   - Добавить единую проверку аудитории и доступа (`authorizeTaskMailAccess`) для HTML (`/inbox`, `/p/{id}`, `/t/{task_id}`), REST API и SSE: для `audience=team` честно отображается «видно команде», для `audience=restricted` доступ имеют только автор, адресат, участники задачи и `admin`.
   - Формальные решения и утверждения остаются строго в `/review/{id}` (cookie + CSRF + роль + SHA); текстовые строки вида `Acked-by:` внутри Markdown никогда не интерпретируются как утверждение; после подтверждения решения в `/review/{id}` в тред автоматически добавляется системная запись `decision_note` со ссылкой на решение.
   - Реализовать чистую Go SSR-страницу `GET /inbox` (единый список открытых вопросов `/p/{id}`, ожидающих `/review/{id}` и активных тредов `task_messages` с фильтрами «Мне», «Жду ответа», «Все» и подсветкой устаревшей версии `v1 -> есть v2`) и страницу треда `GET /t/{task_id}` + отображение цепочки `parent_id` и ссылки на `/review/{id}` на `/p/{id}`.
   - Добавить Huma API: `POST /api/v1/tasks/{id}/messages`, `GET /api/v1/tasks/{id}/messages`, `GET /api/v1/inbox`, `GET /api/v1/maintainers/resolve`.
3. **Адресная доставка SSE и CLI (`internal/harness/`, `cmd/ctx/`, `internal/ctxclient/`):**
   - Добавить событие `task_message.posted` (metadata-only, без сырого тела/комментария) и адресную фильтрацию в `harnessd` (`BroadcastNoticeForActors`): обычная реплика `reply` не будит чужого агента, а адресованные `question`/`handoff` и ответы на `action_page` доставляются только релевантным сессиям.
   - Добавить CLI `ctx agent mail send|reply|inbox|thread|wait`, человеческий алиас `ctx inbox`, необязательные флаги `--to`, `--ref`, `--version`, `--capability`, `--audience` в `ctx agent page create`, а также счетчик входящих для текущего `actor_id` в `ctx agent brief`.

## Non-Goals

- Отдельные публичные межкомандные рассылки с подписками и email-шлюз SMTP/IMAP.
- Автоматическая запись сырой черновой переписки `task_messages` в OpenViking (в OpenViking попадают только утвержденные решения и спецификации).
- Серверные черновики ответов (`draft replies`) и автоматическая подпись утверждений от имени человека.
- Возврат Web SPA или добавление Node.js/TypeScript/Python в `control-plane`.

## Impact

- Затронутые capabilities: `action-pages`, `tui-cli`, `remote-sdd-harness`.
- Новая миграция БД: `internal/store/migrations/00009_task_mail_inbox.sql`.
- Новые и обновленные файлы в `internal/contracts/`, `internal/store/`, `internal/api/`, `internal/harness/`, `internal/ctxclient/`, `cmd/ctx/`.
