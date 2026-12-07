# Capability: action-pages

## ADDED Requirements

### Requirement: Контекстная страница задачи `/t/{task_id}` с описанием задачи, карточками писем/отчетов и прозрачной адресной отправкой
When an authenticated user opens `GET /t/{task_id}` or submits a message via `POST /t/{task_id}/reply`, `control-plane` SHALL render the task cover letter (safe Markdown description, status, creator/assignee names), display all ACL-visible `open` and `answered` `ActionPage` documents for the task inline with expandable safe Markdown bodies and human-readable selected option labels (without duplicating bare auto-reply stubs that have no child replies), use localized Russian role/kind labels, and allow human browser users to select a recipient and choose between a silent thread reply (`kind=reply`) and an addressed notification (`kind=question` or `handoff`) that emits a metadata-only `task_message.posted` SSE event without leaking raw body text.

#### Scenario: Страница задачи `/t/{task_id}` показывает Cover Letter, карточки отчетов с раскрытием и человеческий итог ответа с соблюдением ACL
- **GIVEN** командная задача с описанием (содержащим `<script>alert(1)</script>`), опубликованная и уже отвеченная командная страница `ActionPage` (с опцией `A: "Принять и слить в main"`) и `restricted`-страница, недоступная `dev-2`
- **WHEN** `admin-1` и `dev-2` открывают `GET /t/{task_id}` с валидной cookie-сессией
- **THEN** страница рендерит описание задачи с экранированным `<script>`, показывает карточку командной страницы с раскрываемым Markdown и человеческим итогом «Принять и слить в main» (без сырого `выбран(ы) A` и без дублирования голой авто-реплики), использует русские подписи вместо `human`/`reply`, а `dev-2` не видит чужую `restricted`-страницу.

#### Scenario: Человек отправляет адресный вопрос из веб-формы `/t/{task_id}/reply` с metadata-only SSE-уведомлением
- **GIVEN** авторизованный по `sdd_session` cookie участник `admin-1` открыл `GET /t/{task_id}`
- **WHEN** `admin-1` выбирает адресата `dev-1`, режим `kind=question` и отправляет валидную форму `POST /t/{task_id}/reply` с CSRF-токеном (а также отдельно отправляет `kind=reply`)
- **THEN** форма с `kind=question` сохраняет сообщение и публикует metadata-only событие `task_message.posted` в SSE для `dev-1` без сырого текста сообщения, форма с `kind=reply` сохраняет сообщение без пробуждающего SSE-события, а статус `workflow` задачи не изменяется.
