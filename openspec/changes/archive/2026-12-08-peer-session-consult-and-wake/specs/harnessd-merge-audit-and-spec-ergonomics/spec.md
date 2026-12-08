# Capability: harnessd-merge-audit-and-spec-ergonomics

## ADDED Requirements

### Requirement: Двухрежимная доставка межсессионных консультаций в `harnessd` (`working` vs `idle`)
When `harnessd` receives a metadata-only `task_message.posted` SSE event with `kind=consult` or an addressed `kind=reply` carrying `recipient_session_id` (or `recipient_worktree_key`), `harnessd` SHALL match the target local session by exact `recipient_session_id` (falling back to `recipient_worktree_key` when `recipient_session_id` is empty) even when `recipient_actor_id == author_actor_id`, while strictly excluding the originating session (`author_session`) to prevent self-delivery. For a matched local session that is currently `working` (`IsBusy == true`), `harnessd` SHALL buffer a compact single-line zero-PII L0 notice (`Peer consult [msg=<message_id>, task=<task_id>] from <source> -- read via ctx agent mail list --task-id <task_id>`) in `PendingNotices` for injection on the next `BeforeTurn` / `PreInvocation` hook without invoking `WakeRouter`. For a matched local session that is `idle` (`IsBusy == false`), `harnessd` SHALL buffer the L0 notice in `PendingNotices` and dispatch a strictly metadata-only `WakeSignal` (`kind="peer_consult"`, `task_id`, `entity_id=<message_id>`, `event_seq`) through `WakeRouter`, preserving per-session deduplication by `(target, event.Seq)` and rate-limiting without leaking raw message text, PII, or host paths.

#### Scenario: Активная (`working`) целевая сессия получает L0-подсказку в `BeforeTurn` без вызова `WakeRouter`
- **GIVEN** в `harnessd` зарегистрированы две локальные сессии одного актора `dev-1`: `sess-a` (`feat/a`) и занятая сессия `sess-b` (`feat/b`, `IsBusy=true`), а также настроен `WakeRouter`
- **WHEN** приходит SSE-событие `task_message.posted` с `kind=consult`, `author_actor_id=dev-1`, `author_session=sess-a`, `recipient_actor_id=dev-1`, `recipient_session_id=sess-b`, `message_id=msg-1`, `task_id=task-1`
- **THEN** `harnessd` не доставляет уведомление в `sess-a`, не вызывает `WakeRouter` для занятой `sess-b`, а при следующем `BeforeTurn` / `PreInvocation` сессии `sess-b` инжектит однострочную L0-подсказку `Peer consult [msg=msg-1, task=task-1]` с командой `ctx agent mail list --task-id task-1` без сырого текста сообщения

#### Scenario: Свободная (`idle`) целевая сессия пробуждается через `WakeRouter` с `kind="peer_consult"` и дедупликацией
- **GIVEN** в `harnessd` зарегистрирована свободная сессия `sess-b` (`IsBusy=false`) и настроен `WakeRouter` с драйвером пробуждения
- **WHEN** приходит SSE-событие `task_message.posted` (`seq=77`, `kind=consult`, `recipient_session_id=sess-b`, `message_id=msg-2`, `task_id=task-2`), а затем при переподключении SSE приходит повтор того же `seq=77`
- **THEN** `WakeRouter` вызывается ровно один раз с zero-PII сигналом (`kind="peer_consult"`, `task_id=task-2`, `entity_id=msg-2`, `event_seq=77`), не содержит сырого текста сообщения или секретов, а повторное событие `seq=77` отбрасывается дедупликацией
