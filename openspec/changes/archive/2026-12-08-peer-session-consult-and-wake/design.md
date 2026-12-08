# Design: peer-session-consult-and-wake

## Architecture

Решение расширяет существующий контур `task_messages` + `recovery.v1` SSE + `harnessd` (`Engine` + `WakeRouter`) + `ctx agent mail` для безопасных межсессионных консультаций между параллельными агентами (в том числе одного `actor_id` в разных worktree):

```
Agent A (session S1, wt A)
  |  ctx agent mail send --kind consult --to-worktree feat/b --body "..."
  |  1) GET /api/v1/leases?active_only=true -> resolve (actor, S2, worktree_key)
  |  2) POST /api/v1/tasks/{id}/messages (recipient_session_id=S2, recipient_worktree_key=...)
  v
control-plane (Huma v2 + Scanner + Store PG17/Memory)
  - Scanner.SanitizeForIngestion (fail-closed)
  - Self-consult check: allow if actor differs OR (recipient_session_id != "" && author_session != "" && recipient_session_id != author_session)
  - Anti-ping-pong check: count consecutive agent consult/reply in parent_id chain since last human/system message; deny 5th turn (409 peer_consult_turn_limit_reached)
  - Persist task_messages row + append metadata-only SSE event task_message.posted (zero-PII)
  v
harnessd (SSE recovery.v1 -> ApplyEventEffectsDurably)
  - Match local session by recipient_session_id (fallback recipient_worktree_key), exclude author_session
  - If target session is working (IsBusy=true):
      queue 1-line L0 notice in PendingNotices -> injected on next BeforeTurn / PreInvocation
  - If target session is idle (IsBusy=false):
      queue L0 notice in PendingNotices AND dispatch zero-PII WakeSignal(kind="peer_consult") via WakeRouter (dedup + rate-limit)
```

### 1. Persistence & Schema (PostgreSQL 17 + MemoryStore)

- Новая goose-миграция `internal/store/migrations/20261209030000_peer_session_consult.sql`:
  - `ALTER TABLE task_messages ADD COLUMN IF NOT EXISTS recipient_session_id text NOT NULL DEFAULT '';`
  - `ALTER TABLE task_messages ADD COLUMN IF NOT EXISTS recipient_worktree_key text NOT NULL DEFAULT '';`
  - `CREATE INDEX IF NOT EXISTS idx_task_messages_recipient_session ON task_messages (recipient_session_id, created_at DESC) WHERE recipient_session_id <> '';`
  - В `-- +goose Down`: удаление индекса и обеих колонок.
- В `store.TaskMessage` и `canonicalTaskMessageSnapshot` добавляются:
  - `RecipientSessionID string` (`json:"recipient_session_id,omitempty"`)
  - `RecipientWorktreeKey string` (`json:"recipient_worktree_key,omitempty"`)
- Нормализация в `TaskMessage.Normalize()`:
  - `RecipientSessionID` очищается через `contracts.SanitizeAgentSession` (длина <= 128).
  - `RecipientWorktreeKey` очищается через `contracts.SanitizeWorktreeKey` (логический ключ без абсолютных путей ФС хоста, длина <= 128).
- Константы и ошибки в `internal/store/task_mail.go`:
  - `MaxPeerConsultTurns = 4`
  - `ErrPeerConsultTurnLimit = errors.New("peer consult turn limit reached")`

### 2. Validation Rules & Anti-Ping-Pong

1. **Валидация `consult` (self-consult & cycle):**
   - Для `kind == "consult"` адресация считается валидной, если:
     - `RecipientActorID != "" && RecipientActorID != AuthorActorID`, ИЛИ
     - `RecipientSessionID != "" && AuthorSession != "" && RecipientSessionID != AuthorSession`.
   - Иначе возвращается `ErrConsultSelf` (`422 Unprocessable Entity`).
   - Проверка цикла (`ErrConsultCycle`) при `RecipientSessionID != ""` сравнивает целевую пару `(recipient_actor_id, recipient_session_id)` с уже участвовавшими в цепочке `consult` сессиями (`author_session`, `recipient_session_id`), чтобы разрешить `S1 -> S2` в рамках одного `actor_id`, но по-прежнему блокировать `S1 -> S2 -> S1`.
   - Проверка `max_hops = 2` и часовая квота `consult` (`10/hour`) сохраняются без изменений.
2. **Anti-ping-pong лимит (`MaxPeerConsultTurns = 4`):**
   - Применяется в `PostTaskMessage` (и в `MemoryStore`, и в `PGStore`), когда `msg.AuthorKind == "agent"`, `msg.Kind` является `"consult"` или `"reply"`, и `msg.ParentID != ""`.
   - Проходим вверх по цепочке `parent_id` (до 64 шагов):
     - Если предок имеет `author_kind == "human"` или `author_kind == "system"`, обход счетчика останавливается (участие человека сбрасывает лимит).
     - Если предок имеет `author_kind == "agent"` и `kind` in `{"consult", "reply"}`, увеличиваем `consecutiveAgentTurns`.
   - В `PGStore` проверка выполняется в транзакции под `pg_advisory_xact_lock` (ключ по корню ветки/задачи) для защиты от гонок при одновременных запросах.
   - Если `consecutiveAgentTurns >= MaxPeerConsultTurns`, возвращается `ErrPeerConsultTurnLimit`, а REST API отвечает `409 Conflict` с кодом/текстом `peer_consult_turn_limit_reached` и рекомендацией эскалировать вопрос человеку (`ctx agent page create` или `question`).

### 3. REST API & Metadata-Only SSE

- `POST /api/v1/tasks/{id}/messages` (`PostTaskMessageInput.Body`):
  - Добавляются поля `recipient_session_id` (`maxLength:"128"`) и `recipient_worktree_key` (`maxLength:"128"`).
  - Все строковые поля, включая `recipient_session_id` и `recipient_worktree_key`, проходят `scanTextClean(deps.Scanner, ...)` в fail-closed режиме.
  - Если `recipient_actor_id` не указан, но указан `recipient_session_id` или `recipient_worktree_key`, контроллер может подставить `recipient_actor_id` из активного lease в `deps.Repo.ListAgentLeases(ActiveOnly: true)`.
- Событие `task_message.posted` (строго metadata-only, без `body_markdown`):
  - Публикуется для `question`, `handoff`, `consult`, `draft_answer` (после создания L2 ActionPage), а также для `reply`, если задан `recipient_session_id != ""` (и он не равен `author_session`). Обычный `reply` без `recipient_session_id` не публикует SSE.
  - Поля `payload`: `message_id`, `task_id`, `parent_id`, `kind`, `author_actor_id`, `author_kind`, `author_session`, `recipient_actor_id`, `recipient_session_id`, `recipient_worktree_key`, `requirement_ref`, `version_ref`, `audience`, `thread_path` (и `visible_actors` для `restricted`).

### 4. CLI (`ctx agent mail`)

- В `AgentMailSendCmd` и `AgentMailReplyCmd` (`cmd/ctx/agent_mail.go`) добавляются флаги:
  - `--to-worktree` -- логический ключ (`repo/feat/b`) или имя ветки (`feat/b`).
  - `--to-session` -- идентификатор сессии целевого агента.
- Резолвинг через `GET /api/v1/leases?active_only=true`:
  - По `--to-session` выполняется точный поиск по `lease.SessionID`.
  - По `--to-worktree` выполняется поиск по точному совпадению `WorktreeKey` или `Branch` (либо по нормализованному суффиксу `/<branch>`); при 0 совпадений или неоднозначном совпадении (>1 lease) команда возвращает ошибку без отправки.
  - Найденный lease заполняет `recipient_actor_id` (если не задан `--to`), `recipient_session_id`, `recipient_worktree_key`, а если `--task-id` не передан и локальный `.ctx/session.json` не содержит `task_id` -- подставляет `lease.TaskID`.
- В `AgentMailCmd` команде `Thread` добавляется алиас `list` (`aliases:"list"`), чтобы и `ctx agent mail list --task-id <id>`, и `ctx agent mail thread --task-id <id>` работали идентично.

### 5. Dual-Mode Delivery in `harnessd`

- В `internal/harness/recovery_cursor.go` (`ApplyEventEffectsDurably` для `EventTaskMessagePosted`):
  - Принимает `consult` и адресный `reply` (когда `recipient_session_id != ""` или `recipient_worktree_key != ""`).
  - Когда указан `recipient_session_id` (или `recipient_worktree_key`):
    - Не отбрасывает событие при `recipient_actor_id == author_actor_id`; вместо этого защищается от self-delivery сравнением `recipient_session_id == author_session`.
    - Формирует однострочную zero-PII L0-подсказку:
      `Peer consult [msg=<message_id>, task=<task_id>] from <source> -- read via ctx agent mail list --task-id <task_id>`
      (где `<source>` -- безопасный идентификатор `author_worktree_key` или `author_actor_id` без путей хоста и сырого текста).
    - Находит локальные целевые сессии в `Engine` по `recipient_session_id` (fallback по `recipient_worktree_key`, исключая `author_session`).
    - Для каждой найденной сессии:
      - Добавляет L0-подсказку в `PendingNotices` (инжектится в следующий `BeforeTurn` / `PreInvocation` в рамках бюджета 700 байт).
      - Если сессия `working` (`IsBusy == true`), `WakeRouter` НЕ вызывается.
      - Если сессия `idle` (`IsBusy == false`), вызывает `WakeRouter.Dispatch` с zero-PII `WakeSignal` (`Kind: "peer_consult"`, `EventSeq`, `EventKind`, `EntityID` = `message_id`, `TaskID`, `Hint`).
- В `internal/harness/wake.go`:
  - `WakeSignal` дополняется опциональным полем `Kind string` (`json:"kind,omitempty"`), устанавливаемым в `"peer_consult"` для peer-consult/peer-reply сигналов (без сырого текста, PII или секретов).
  - Существующие dedup по `(target, event.Seq)`, rate-limit (`3s`) и таймауты `WakeRouter` сохраняются без изменений.

## Code Map

- `internal/store/migrations/20261209030000_peer_session_consult.sql` -- goose-миграция: колонки `recipient_session_id`, `recipient_worktree_key` и индекс в `task_messages`.
- `internal/store/task_mail.go` -- поля `RecipientSessionID`, `RecipientWorktreeKey`, константа `MaxPeerConsultTurns = 4`, ошибка `ErrPeerConsultTurnLimit`, `Normalize`/`Validate`/`ComputeContentSHA256`.
- `internal/store/task_mail_memory.go` -- валидация межсессионного `consult`, цикл по сессиям, подсчет последовательных агентских ходов (`MaxPeerConsultTurns`) в `MemoryStore`.
- `internal/store/task_mail_postgres.go` -- SQL-запросы с новыми колонками, рекурсивный подсчет ходов с `pg_advisory_xact_lock`, валидация межсессионного `consult` в `PGStore`.
- `internal/api/task_mail.go` -- расширение `PostTaskMessageInput`, fail-closed сканирование, резолвинг lease при необходимости, маппинг `ErrPeerConsultTurnLimit` -> `409 Conflict` (`peer_consult_turn_limit_reached`), расширение metadata-only SSE payload `task_message.posted` для `consult` и адресного `reply`.
- `cmd/ctx/agent_mail.go` -- флаги `--to-worktree` и `--to-session` в `mail send`/`mail reply`, резолвинг через `GET /api/v1/leases?active_only=true`, алиас `list` для `mail thread`.
- `internal/harness/recovery_cursor.go` -- маршрутизация `task_message.posted` по `recipient_session_id`/`recipient_worktree_key`, L0-форматирование `Peer consult [...]`, разделение `working` vs `idle`.
- `internal/harness/engine.go`, `internal/harness/engine_sessions.go` -- точный поиск сессий по `recipient_session_id`/`recipient_worktree_key` с исключением `author_session` и фильтрацией `IsBusy` для wake.
- `internal/harness/wake.go` -- поле `Kind` (`"peer_consult"`) в `WakeSignal` и `buildWakeSignal` без сырого текста.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- **Pass 1 (Blind Hunter + Edge Case Hunter):** `intent_gap=0`, `bad_spec=0`, `patch=8`, `defer=1`, `reject=0`.
  - `patch` (8): добавлены PG17-интеграционные тесты `PGStore` (`internal/store/peer_session_consult_pg_test.go`); добавлена проверка `recipient_actor_id` и пропуск `LeaseReleased` в `DeliverPeerConsultNotice`; добавлена строгая валидация `recipient_session_id`/`recipient_worktree_key` и фильтрация active leases по `recipient_actor_id` в `internal/api/task_mail.go`; добавлена фильтрация по `--to` и точное сообщение о неоднозначности `--to-session` в `cmd/ctx/agent_mail.go`; закрыт смешанный цикл actor-level -> session-level в `MemoryStore` и `PGStore`; выровнен лимит длины `recipient_worktree_key` до 180; добавлен fallback `ctx agent mail inbox` в `buildWakeSignal` при пустом `task_id`.
  - `defer` (1): шаблонный `specs/peer-session-consult-and-wake/spec.md` оставлен без удаления для сохранения утвержденного `SpecSHA256`.

## Verification Strategy

- Unit-тесты `internal/store/` (`MemoryStore`) и интеграционные тесты PostgreSQL 17 (`PGStore` + goose up/down миграция) для межсессионного `consult`, отклонения self-consult, цикла `S1 -> S2 -> S1`, лимита 4 агентских реплик и сброса лимита после ответа человека.
- HTTP API тесты `internal/api/` для `POST /api/v1/tasks/{id}/messages` (`422` self-consult, `409` `peer_consult_turn_limit_reached`, `422` при секретах/PII, metadata-only SSE `task_message.posted` без сырого текста).
- CLI-тесты `cmd/ctx/` для `ctx agent mail send --to-worktree` / `--to-session` и `ctx agent mail list --task-id`.
- Тесты `internal/harness/` для двухрежимной доставки (`working` -> `BeforeTurn` `PendingNotices` без `WakeRouter`; `idle` -> `WakeRouter` с `kind="peer_consult"` + dedup/rate-limit; отсутствие self-delivery и отсутствие сырого текста).
- Прогон `go test -race ./...` и PostgreSQL-интеграционных тестов.
