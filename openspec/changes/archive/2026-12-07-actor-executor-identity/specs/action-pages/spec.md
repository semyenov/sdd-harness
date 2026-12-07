# Delta: action-pages

## ADDED Requirements

### Requirement: Двойная идентичность Principal и Executor в action_pages, task_messages и Go SSR UI
When an authenticated principal or agent creates an `ActionPage` via `POST /api/v1/pages`, posts a message via `POST /api/v1/tasks/{id}/messages`, or views `/inbox`, `/t/{id}`, `/p/{id}`, or `/proposals`, `control-plane` SHALL persist the resolved `ExecutorIdentity` (`created_by_kind`, `created_by_agent`, `created_by_session` on `action_pages`; `author_kind`, `author_agent`, `author_session` on `task_messages`), record real `agent_kind` and `session_id` in `audit_events`, and render resolved actor display names with explicit Russian executor badges (`Участник`, `Агент · <agent>`, `Система`) across `/inbox`, `/t/{id}`, `/p/{id}`, and `/proposals` while escaping all untrusted header values.

#### Scenario: Страница действия и сообщение от агента отображают бейдж агента в UI и реальный аудит
- **GIVEN** аутентифицированный участник `dev-1` с именем `Developer 1` отправляет `POST /api/v1/pages` и `POST /api/v1/tasks/{id}/messages` с заголовками `X-Executor-Kind: agent`, `X-Agent-Kind: agy` и `X-Agent-Session: sess-wave-1`
- **WHEN** участник открывает `/inbox`, `/t/{id}` и `/p/{id}` в браузере и запрашивает `GET /api/v1/audit`
- **THEN** сохраненные записи содержат `created_by_kind=agent`/`author_kind=agent`, `agent=agy` и `session=sess-wave-1`, все три HTML-страницы отображают имя `Developer 1` с бейджем `Агент · agy`, а в `audit_events` записаны `agent_kind=agy` и `session_id=sess-wave-1` вместо заглушки `api`.

#### Scenario: Cookie-сессия всегда фиксируется как человек независимо от заголовков агента
- **GIVEN** браузерный пользователь с валидной cookie `sdd_session` и CSRF-токеном отправляет `POST /t/{id}/reply` или `POST /p/{id}/respond` с подставленными заголовками `X-Executor-Kind: agent` и `X-Agent-Kind: codex`
- **WHEN** `control-plane` обрабатывает запрос
- **THEN** middleware игнорирует агентские заголовки для cookie-сессии, фиксирует `executor.Kind = human`, `agent_kind = web` и `session_id = web_session.id`, и рендерит бейдж `Участник`.
