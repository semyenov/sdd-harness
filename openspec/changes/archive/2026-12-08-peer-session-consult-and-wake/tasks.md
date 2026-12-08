# Tasks: peer-session-consult-and-wake

## Phase 1: Хранилище и миграция PostgreSQL 17

- [x] **1.1 Добавить goose-миграцию и поля адресации сессии в `task_messages`**
  - Создать миграцию `internal/store/migrations/20261209030000_peer_session_consult.sql` с колонками `recipient_session_id`, `recipient_worktree_key` и частичным индексом `idx_task_messages_recipient_session` (Up и Down).
  - Расширить `store.TaskMessage`, `canonicalTaskMessageSnapshot`, `Normalize()`, `Validate()` и `ComputeContentSHA256()` в `internal/store/task_mail.go`.
  - Добавить константу `MaxPeerConsultTurns = 4` и ошибку `ErrPeerConsultTurnLimit`.

- [x] **1.2 Реализовать межсессионный `consult` и anti-ping-pong в `MemoryStore` и `PGStore`**
  - Обновить валидацию `consult` в `internal/store/task_mail_memory.go` и `internal/store/task_mail_postgres.go`: разрешать `consult` при разных акторах ИЛИ разных непустых `(author_session, recipient_session_id)`, отклонять self-consult той же сессии с `ErrConsultSelf`.
  - Обновить проверку циклов `consult` с учетом `recipient_session_id` для параллельных сессий одного актора.
  - Реализовать подсчет последовательных агентских `consult`/`reply` в ветке `parent_id` с остановкой на сообщении человека/системы и транзакционной блокировкой в `PGStore`; при достижении лимита 4 возвращать `ErrPeerConsultTurnLimit`.

## Phase 2: REST API, SSE и CLI `ctx agent mail`

- [x] **2.1 Расширить `POST /api/v1/tasks/{id}/messages` и SSE `task_message.posted`**
  - Добавить `recipient_session_id` и `recipient_worktree_key` в `PostTaskMessageInput` (`internal/api/task_mail.go`) и включить их в fail-closed сканирование `scanTextClean`.
  - Добавить маппинг `store.ErrPeerConsultTurnLimit` в `409 Conflict` с кодом `peer_consult_turn_limit_reached`.
  - Включить `recipient_session_id`, `recipient_worktree_key`, `author_session`, `message_id`, `task_id`, `kind` в metadata-only SSE payload `task_message.posted` (без `body_markdown`) для `consult` и для адресного `reply` с `recipient_session_id`.

- [x] **2.2 Добавить `--to-worktree`, `--to-session` и алиас `list` в `ctx agent mail`**
  - Добавить флаги `--to-worktree` и `--to-session` в `AgentMailSendCmd` и `AgentMailReplyCmd` (`cmd/ctx/agent_mail.go`) с резолвингом активного lease через `GET /api/v1/leases?active_only=true`.
  - Добавить алиас `list` на `AgentMailThreadCmd`, чтобы `ctx agent mail list --task-id <id>` работал наравне с `thread`.

## Phase 3: Двухрежимная доставка в `harnessd`

- [x] **3.1 Реализовать маршрутизацию по сессии/worktree и доставку `working` vs `idle`**
  - Обновить обработку `EventTaskMessagePosted` в `internal/harness/recovery_cursor.go`: поддерживать `consult` и адресный `reply` с `recipient_session_id`/`recipient_worktree_key`, исключать `author_session` вместо блокировки одинакового `actor_id`.
  - Добавить поиск целевой сессии по `recipient_session_id` (fallback по `recipient_worktree_key`) в `internal/harness/engine.go` и `internal/harness/engine_sessions.go`.
  - Для `IsBusy == true` (`working`) буферизовать однострочную L0-подсказку `Peer consult [msg=..., task=...] from ... -- read via ctx agent mail list --task-id ...` в `PendingNotices` для инжекции в `BeforeTurn`/`PreInvocation` без вызова `WakeRouter`.
  - Для `IsBusy == false` (`idle`) отправлять zero-PII сигнал `WakeSignal` (`Kind="peer_consult"`, `TaskID`, `EntityID=message_id`) через `WakeRouter` с существующими dedup и rate-limit, сохраняя L0-подсказку в `PendingNotices`.

## Phase 4: Тестирование и верификация

- [x] **4.1 Написать автоматизированные тесты для всех сценариев OpenSpec**
  - Добавить unit и PG17 интеграционные тесты для `internal/store/` (межсессионный `consult`, self-consult, цикл, лимит 4 ходов и сброс человеком).
  - Добавить API и SSE тесты в `internal/api/` (`422` self-consult, `409 peer_consult_turn_limit_reached`, zero-PII SSE, fail-closed скан).
  - Добавить CLI-тесты в `cmd/ctx/` (`--to-worktree`, `--to-session`, `mail list`).
  - Добавить тесты `internal/harness/` (working -> `BeforeTurn`, idle -> `WakeRouter` `peer_consult`, dedup/rate-limit, отсутствие self-delivery и сырого текста).
  - Выполнить `go test -race ./...` и PostgreSQL-тесты, убедиться в прохождении всех проверок.
