# Capability: action-pages

## ADDED Requirements

### Requirement: Публикация безопасных SSE-событий при ответе на странице действия и подтверждении решения
When a human response is recorded via `POST /p/{id}/respond` or a workflow decision is recorded via `POST /api/v1/tasks/{id}/workflow/decision/confirm` or `POST /api/v1/tasks/{id}/workflow/decision`, `control-plane` SHALL append a metadata-only event (`action_page.responded` or `workflow.decision_recorded`) to the `recovery.v1` SSE stream without including raw user comments, secrets, or PII.

#### Scenario: Ответ на странице действия публикует событие action_page.responded в SSE
- **GIVEN** открытая страница `ActionPage` и клиент, подписанный на `GET /api/v1/events` с заголовком `Recovery-Version: recovery.v1`
- **WHEN** человек отправляет валидный ответ на `POST /p/{id}/respond` с выбранным вариантом и комментарием
- **THEN** в потоке SSE немедленно приходит событие `action_page.responded` с `entity_id == id`, `actor_id`, `selected_ids` и `page_sha256`, и его `summary`/`payload` не содержат сырого текста комментария.

#### Scenario: Подтверждение решения team-task публикует событие workflow.decision_recorded
- **GIVEN** задача с ожидающим решением `workflow.Pending`
- **WHEN** принимающий подтверждает решение через `POST /api/v1/tasks/{id}/workflow/decision/confirm`
- **THEN** в потоке SSE публикуется событие `workflow.decision_recorded` с `entity_id == task_id`, новой ревизией и `digest`.
