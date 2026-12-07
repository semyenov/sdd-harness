# Design: Понятный контекст на странице задачи `/t/{task_id}` (`task-thread-context`)

## Architecture

### 1. Человекочитаемый текст автозаписи `buildActionPageReplyMessage` (`internal/store/task_mail.go`)
- При формировании текста ответа по `ActionPage` сопоставляем `resp.SelectedIDs` с `page.Options` (`id -> label`):
  - Если у опции найден `Label`, пишем `Label` (например `Принять и слить в main`), иначе сам `id`.
  - Формат: `Ответ по странице «<Title>»: выбрано «<Labels>»` (+ `\n\n<Comment>`, если комментарий не пуст).
- Полностью сохраняются `ActionPageID`, `ParentID`, `Audience`, `RequirementRef`, `VersionRef`, `Capability`.

### 2. Единая хронологическая лента задачи в `buildTaskThreadView` (`internal/api/inbox_page.go`)
- Загружаем:
  1. `task` (`GetTask`), `wf` (`ReadWorkflow`), `actors` (`ListActors` — карта `actorID -> displayName` для человеческих имен и список активных non-viewer адресатов для `<select>`).
  2. Все страницы действий по задаче: `allPages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{TaskID: task.ID, Status: "", Limit: 100})`, фильтруем строго через `canAccessTaskMail`.
  3. Все сообщения по задаче: `msgs, err := deps.Repo.ListTaskMessages(ctx, store.TaskMessageFilter{TaskID: task.ID, Limit: 500})`, фильтруем строго через `canAccessTaskMail`.
- Собираем `visiblePageByID` (карта видимых `ActionPage` задачи) и `hasChildren` (множество `msg.ID`, на которые ссылается чей-то `ParentID`).
- Строим единую хронологию:
  - **Раздел «Документы, чекпоинты и отчеты по задаче» (`TaskPages`):** каждая видимая `ActionPage` (открытая и отвеченная), отсортированная хронологически, содержит:
    - `ID`, `Title`, `Subtitle`, `Path` (`/p/{id}`), `CreatedByName`, `RecipientName`, `CreatedAt`, `Status` (`open`/`answered`), `StatusLabel` (`Ожидает ответа` / `Ответ записан`), `AudienceLabel`, `RefLabel`, `StaleVersion`, `LatestVersion`;
    - `BodyHTML` (полный безопасно отрендеренный Markdown через `renderSafeMarkdown` внутри `<details>`, открытого по умолчанию для единственной/открытой страницы или сворачиваемого с подписью «Показать полное содержание»);
    - `ResponseSummary` (`<Имя> выбрал: <Labels>`), `ResponseComment`, `ResponseTime` (для отвеченных).
  - **Раздел «Переписка задачи» (`Messages`):** дерево `orderThreadMessagesTree(filteredMsgs)`, где:
    - автозаписи `m.ActionPageID != ""` (у которых страница уже показана в `TaskPages` и на которые нет дочерних ответов `!hasChildren[m.ID]`) **скрываются из дублирования**, чтобы не засорять ленту пустыми строками `выбран(ы) A`;
    - у остальных сообщений отображаются русские бейджи (`Участник`/`Агент`/`Система`, `Вопрос`/`Поручение`/`Ответ`/`Решение /review`), имена авторов и адресатов (`Name (id)`), и кнопка «Ответить с цитатой» (для не-системных сообщений, при этом JS устанавливает `recipient_actor_id` в `<select>` только если автор не равен текущему пользователю).
- **Шапка задачи (Cover Letter):** `TaskDescriptionHTML` (рендер `task.Description` через `renderSafeMarkdown`), `TaskStatusLabel` (русский статус), `TaskCreatedByName`, `TaskAssigneeName`, `LatestVersion`, `ReviewPath`, счетчики документов и сообщений.

### 3. Прозрачная адресная отправка и SSE-уведомления от человека (`POST /t/{task_id}/reply`)
- В `handlePostTaskThreadReplyHTML`:
  - Читаем `kind := strings.TrimSpace(req.PostForm.Get("kind"))`: допускаются только `"reply"` (по умолчанию) и `"question"` (или `"handoff"`).
  - Если `kind == store.TaskMessageKindQuestion || kind == store.TaskMessageKindHandoff`, формируем metadata-only событие `contracts.Event{Kind: contracts.EventTaskMessagePosted, ...}` (точно по тому же контракту, что в `POST /api/v1/tasks/{id}/messages`: с `task_id`, `parent_id`, `author_actor_id`, `author_kind: "human"`, `recipient_actor_id`, `kind`, `requirement_ref`, `version_ref`, `audience`, `thread_path`, и `visible_actors` для `restricted` — БЕЗ сырого текста `body`!) и передаем его в `deps.Repo.PostTaskMessage(..., ev)`.
  - Если `kind == store.TaskMessageKindReply`, `ev == nil` (без push-уведомления).
  - Сохраняются все защитные барьеры: cookie-сессия + CSRF + non-viewer + fail-closed `scanTextClean` + проверка активного non-viewer `recipient` + запрет self-addressing + запись в `audit_events`.

## Code Map

- `internal/store/task_mail.go` -- человеческие названия выбранных опций в `buildActionPageReplyMessage`.
- `internal/api/inbox_page.go` -- Cover Letter, карточки всех видимых `ActionPage` с раскрываемым Markdown и ответом, дедупликация авто-реплик, русские бейджи ролей/типов, список адресатов `<select>` и публикация metadata-only SSE `task_message.posted` для `question`/`handoff` от человека в `POST /t/{task_id}/reply`.
- `internal/api/page_templates.go` -- обновленный шаблон `threadPageTmpl` (шапка задачи, секция документов/отчетов с `<details>`, чистая переписка на русском, понятная форма с выбором адресата, режима уведомления и честной подсказкой).
- `internal/api/task_thread_context_test.go` -- автотесты для всех новых сценариев.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->
- 2026-12-07 (review loop #1, `blind+edge`): `intent_gap=0`, `bad_spec=0`, `patch=6 (high: 2, medium: 3, low: 1)`, `defer=0`, `reject=0`.
  - `addressed_findings`:
    - J1 (`blind+edge`, high, patch): автоподстановка `parent.AuthorActorID` в `POST /t/{task_id}/reply` только когда поле `recipient_actor_id` не передано явно и автор активный non-viewer; в JS проверка наличия `<option>` перед установкой, сброс адресата при цитировании себя и кнопка отмены цитирования/сброса `parent_id`.
    - J2 (`blind+edge`, high, patch): канонический `parent.ID` в SSE payload и включение `parent.AuthorActorID`/`parent.RecipientActorID`/`actionPageActorIDs` в `visible_actors` для follow-up `question`/`handoff` на `restricted`-родителе.
    - J3 (`blind+edge`, medium, patch): CSS-переключение текста `<summary>` у `<details class="tg-doc-details">` (`▸ Показать` / `▾ Свернуть`).
    - J4 (`blind+edge`, medium, patch): bottom-up (fixed-point) дедупликация цепочек авто-реплик `ActionPage` и перенос `AnchorMsgID` (`id="msg-..."`) на карточку документа `.tg-doc-card` для сохранения deep-link из `/inbox`.
    - J5 (`blind+edge`, low, patch): `min-width: 0` и `grid-template-columns: minmax(0, 1fr)` от overflow в `.tg-doc-card`/`.tg-mail-item`, `.tg-banner.neutral` в `specDetailPageTmpl`, корректное пустое состояние для `viewer`, `tg-pill-accent` для `handoff`, `tg-pill-ok`/`tg-pill-warn` в `actionPageTmpl` и `TrimSpace` в `buildActionPageReplyMessage`.
    - J6 (`blind+edge`, medium, patch): расширение `task_thread_context_test.go` (проверка неизменности `workflow`, проверка `Payload` SSE, `restricted` parent + `kind=question` без утечки в `/api/v1/events`, `handoff`, `422` на невалидный `kind`, `403` для Bearer/viewer, `audit_events`, и ветка с дочерним ответом на авто-реплику `ActionPage`).

## Verification Strategy

- `go test -race ./internal/store/... ./internal/api/...`:
  - `buildActionPageReplyMessage` записывает человеческое название опции (`Принять и слить в main`), а не только сырой ID;
  - `GET /t/{task_id}` отображает описание задачи (Cover Letter с экранированием `<script>`), карточки всех видимых по ACL страниц действий (и открытых, и отвеченных) с раскрываемым телом и человеческим итогом ответа, скрывает дублирующую голую авто-реплику, не раскрывает чужие `restricted`-страницы `dev-2` и использует русские подписи;
  - `POST /t/{task_id}/reply` с `kind=question` и выбранным адресатом публикует metadata-only `task_message.posted` в SSE (без сырого текста), а с `kind=reply` не эмитит SSE-пробуждение.
- `ctx agent spec validate --dir <wt> --change task-thread-context` и `ctx agent check --dir <wt>`.
