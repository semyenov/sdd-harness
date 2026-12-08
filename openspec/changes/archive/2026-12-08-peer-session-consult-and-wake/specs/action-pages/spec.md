# Capability: action-pages

## ADDED Requirements

### Requirement: Межсессионная адресация `consult` и адресного `reply` по `recipient_session_id` и `recipient_worktree_key`
When an authenticated non-viewer agent posts a message via `POST /api/v1/tasks/{id}/messages`, `control-plane` SHALL accept optional `recipient_session_id` and `recipient_worktree_key` fields, scan all text and addressing fields fail-closed through `Scanner.SanitizeForIngestion`, and persist both fields in `task_messages` (PostgreSQL 17 via goose migration and `MemoryStore`). For `kind=consult`, `control-plane` SHALL allow the message when `recipient_actor_id != author_actor_id` OR when both `author_session` and `recipient_session_id` are non-empty and `recipient_session_id != author_session`, while rejecting self-consult targeting the same session (`recipient_session_id == author_session`) or missing a distinct target with `422 Unprocessable Entity`. In `ctx agent mail send` and `ctx agent mail reply`, the CLI SHALL support `--to-worktree <branch-or-key>` and `--to-session <session-id>` flags that resolve an active lease via `GET /api/v1/leases?active_only=true` (populating `recipient_actor_id`, `recipient_session_id`, `recipient_worktree_key`, and fallback `task_id` when unset), and `ctx agent mail list` SHALL act as an alias for `ctx agent mail thread`.

#### Scenario: Параллельные сессии одного актора отправляют `consult` через `--to-worktree` и `--to-session`, а self-consult отклоняется
- **GIVEN** у актора `dev-1` активны две агентские сессии в разных worktree: `sess-a` (`feat/a`) и `sess-b` (`feat/b`), зарегистрированные в `GET /api/v1/leases?active_only=true`
- **WHEN** `sess-a` отправляет `ctx agent mail send --kind consult --to-worktree feat/b --body "Проверь схему API"` и отдельно пытается отправить `consult` с `recipient_session_id=sess-a`
- **THEN** первый запрос резолвит lease `feat/b`, сохраняет сообщение в `task_messages` с `recipient_actor_id=dev-1`, `recipient_session_id=sess-b` и `recipient_worktree_key`, а попытка self-consult в `sess-a` отклоняется с `422 Unprocessable Entity`

#### Scenario: Fail-closed блокировка секретов и PII в полях межсессионного `consult`
- **GIVEN** аутентифицированная агентская сессия `sess-a` отправляет `POST /api/v1/tasks/{id}/messages` с `kind=consult` и `recipient_session_id=sess-b`
- **WHEN** `body_markdown` или адресное поле содержит секрет или несанитизированные PII
- **THEN** `control-plane` отклоняет запрос с `422 Unprocessable Entity`, не сохраняет сообщение и не публикует SSE-событие

### Requirement: Anti-ping-pong лимит агентских ходов (`max_peer_turns = 4`) и metadata-only SSE для межсессионных консультаций
When an agent (`author_kind == "agent"`) posts a `consult` or `reply` message referencing `parent_id`, `control-plane` SHALL count consecutive agent `consult`/`reply` messages walking up the `parent_id` chain until the first message from a `human` or `system` author (or root of the thread); if the count has already reached `max_peer_turns = 4` without human participation, `control-plane` SHALL reject the 5th consecutive agent message fail-closed with `409 Conflict` (`peer_consult_turn_limit_reached`) recommending human escalation, while a human reply in the branch SHALL reset the consecutive counter. For accepted `consult` messages and for `reply` messages with a non-empty `recipient_session_id` differing from `author_session`, `control-plane` SHALL publish a strictly metadata-only `task_message.posted` SSE event containing `message_id`, `task_id`, `kind`, `recipient_session_id`, `recipient_worktree_key`, and `author_session` without raw `body_markdown`, secrets, or PII, while plain `reply` messages without `recipient_session_id` SHALL continue not to emit waking SSE events.

#### Scenario: Пятая последовательная агентская реплика отклоняется с `409 Conflict`, а ответ человека сбрасывает счетчик
- **GIVEN** в треде задачи агенты `sess-a` и `sess-b` обменялись 4 последовательными репликами `consult`/`reply` в одной цепочке `parent_id` без участия человека
- **WHEN** `sess-a` пытается отправить 5-ю агентскую реплику `reply` в эту же цепочку, затем человек (`author_kind=human`) публикует ответ в ветку, после чего `sess-a` отправляет новую агентскую реплику
- **THEN** 5-я агентская реплика отклоняется с `409 Conflict` и кодом `peer_consult_turn_limit_reached` без сохранения и без SSE-события, а после ответа человека новая агентская реплика принимается и сохраняется

#### Scenario: Metadata-only SSE `task_message.posted` содержит поля адресации сессии без сырого текста
- **GIVEN** агент `sess-a` отправляет `consult` для `sess-b`, а `sess-b` отвечает адресным `reply` с `recipient_session_id=sess-a` и непустым `body_markdown`
- **WHEN** подписчик `recovery.v1` получает оба SSE-события `task_message.posted`
- **THEN** оба события содержат `message_id`, `task_id`, `kind`, `recipient_session_id`, `recipient_worktree_key` и `author_session`, при этом ни `summary`, ни `payload` не содержат сырого текста `body_markdown`
