# Proposal: peer-session-consult-and-wake

## Why

В `sdd-harness` параллельные агентские сессии одного разработчика (один `actor_id`, разные `session_id` и worktree под `.worktrees/`) сейчас не могут консультироваться друг с другом через `task_messages`:

1. `PostTaskMessage` отклоняет `kind=consult` с `ErrConsultSelf` (`422 Unprocessable Entity`), если `recipient_actor_id == author_actor_id`, даже когда отправитель и получатель -- разные активные агентские сессии в разных worktree.
2. В `task_messages` и `POST /api/v1/tasks/{id}/messages` нет полей `recipient_session_id` и `recipient_worktree_key`, а в `ctx agent mail send` нет удобного резолвинга целевой сессии по worktree или `session_id` через `GET /api/v1/leases`.
3. В `harnessd` обработчик SSE `task_message.posted` отбрасывает события с `recipient_actor_id == author_actor_id`, не различает режимы `working` и `idle` для адресного peer-consult и не доставляет адресный ответ `reply` обратно целевой сессии.
4. Без ограничения на последовательные агентские реплики в ветке двусторонний межсессионный обмен может уйти в бесконечный ping-pong цикл без участия человека.

## What Changes

- **Адресация `consult` и адресного `reply` по сессии/worktree (`specs/action-pages/spec.md`):**
  - Добавить опциональные колонки `recipient_session_id` и `recipient_worktree_key` в таблицу `task_messages` (новая goose-миграция PostgreSQL 17, `MemoryStore`, `PGStore`) и поля `recipient_session_id`, `recipient_worktree_key` в `POST /api/v1/tasks/{id}/messages` (`PostTaskMessageInput`).
  - Разрешить `kind=consult`, если `recipient_actor_id != author_actor_id` ИЛИ (`recipient_session_id != ""` и `author_session != ""` и `recipient_session_id != author_session`); self-consult той же самой сессии по-прежнему отклонять с `422 Unprocessable Entity`.
  - Добавить в `ctx agent mail send` (и `ctx agent mail reply`) флаги `--to-worktree <branch-or-key>` и `--to-session <session-id>` с резолвингом активного lease через `GET /api/v1/leases?active_only=true`, а также алиас `list` для `ctx agent mail thread`.
- **Anti-ping-pong защита (`max_peer_turns = 4`) и zero-PII SSE (`specs/action-pages/spec.md`):**
  - Ограничить длину цепочки последовательных агентских сообщений (`author_kind == "agent"`, `kind` in `{"consult", "reply"}`) в ветке `parent_id` до 4 реплик без участия человека; 5-ю агентскую реплику отклонять fail-closed с `409 Conflict` (`peer_consult_turn_limit_reached`) и рекомендацией эскалировать человеку; ответ человека (`author_kind == "human"`) сбрасывает счетчик.
  - Сохранить fail-closed сканирование всех текстовых и адресных полей через `Scanner.SanitizeForIngestion` и публиковать строго metadata-only SSE-событие `task_message.posted` (с `message_id`, `task_id`, `kind`, `recipient_session_id`, `recipient_worktree_key`, `author_session`, без сырого `body_markdown`) для `consult` и для адресного `reply` с `recipient_session_id`.
- **Двухрежимная доставка в `harnessd` (`specs/harnessd-merge-audit-and-spec-ergonomics/spec.md`):**
  - Маршрутизировать входящий `task_message.posted` (`consult` и адресный `reply`) по `recipient_session_id` (с fallback по `recipient_worktree_key`) с защитой от self-delivery по `author_session` вместо блокировки одинакового `actor_id`.
  - Для занятой сессии (`IsBusy == true`, состояние `working`) буферизовать компактную однострочную L0-подсказку в `PendingNotices` для инжекции в следующий `BeforeTurn` / `PreInvocation` хук.
  - Для свободной сессии (`IsBusy == false`, состояние `idle`) отправлять zero-PII сигнал `kind="peer_consult"` в существующий `WakeRouter` (с сохранением dedup по `(target, event.Seq)` и rate-limit) и сохранять fallback-подсказку в `PendingNotices`.

## Boundaries & Constraints

- **Always:** Сохранять обратную совместимость существующего меж-акторного `consult`, fail-closed сканирование секретов/PII, отсутствие сырого текста сообщений в SSE/логах/wake-сигналах, а также чистый Go стек (`go 1.26+`, `huma/v2`, PostgreSQL 17 + `goose`, `MemoryStore`).
- **Ask First:** Изменение политики `max_peer_turns`, расширение wake-драйверов на новые внешние транспорты или изменение ACL `restricted`-сообщений.
- **Never:** Передавать сырой `body_markdown`, PII или секреты в SSE payload, `WakeSignal`, `PendingNotices` или `audit_events`; обходить SDD-гейты или квоты `consult`.

## Non-Goals

- Прямой RPC между процессами агентов в обход `control-plane` и `task_messages`.
- Изменение формальных правил утверждения `/review/{id}` или `L2` `signoff` (`draft_answer`).
- Передача владения worktree lease при `consult` (для этого остается `handoff`).
