# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Неблокирующий Push-Wakeup клиентов из `harnessd` по событиям SSE (`WakeRouter` + `WakeDriver`)
When `harnessd` receives `action_page.responded`, `task_message.posted` (`question` or `handoff`), or `workflow.decision_recorded` over `recovery.v1` SSE, `harnessd` SHALL match active local sessions by `(actor_id, task_id)` (using hook-captured `AgentKind` and `SessionID`/`ConversationID`), deduplicate by `(target, event.Seq)`, rate-limit per session, and asynchronously invoke a configured `WakeDriver` (`AgyHTTPWakeDriver`, opt-in `CodexResumeWakeDriver` via `os/exec` without shell interpolation, or opt-in `CommandWakeDriver`) using a strictly metadata-only `WakeSignal` without blocking SSE cursor commits.

#### Scenario: Пробуждение agy-сессии без PII с дедупликацией по event.Seq
- **GIVEN** в `harnessd` зарегистрирована сессия `AgentAgy` с `SessionID="conv-123"` и `ActorID="dev-1"`, и настроен `AgyHTTPWakeDriver` на loopback endpoint
- **WHEN** приходит событие `action_page.responded` (`seq=42`, `created_by="dev-1"`, `selected_ids=["A"]`), а затем при переподключении SSE приходит повтор того же `seq=42`
- **THEN** `AgyHTTPWakeDriver` вызывается ровно один раз с метаданными `event_seq=42`, `entity_id`, `selected_ids=["A"]` и без сырых комментариев или токенов, а курсор `recovery.v1` продвигается независимо от доступности драйвера.

#### Scenario: Opt-in пробуждение idle-сессии Codex через `codex exec resume`
- **GIVEN** в `harnessd` включен `CodexResumeWakeDriver` и активна idle-сессия `AgentCodex` (`IsBusy=false`, `SessionID="codex-sess-7"`)
- **WHEN** приходит событие `action_page.responded` для этого актора
- **THEN** драйвер запускает настроенный бинарник `codex` с явным срезом аргументов `["exec", "resume", "codex-sess-7", <hint>]` в каталоге worktree без shell-интерполяции; если сессия занята (`IsBusy=true`), повторный `exec resume` не запускается и уведомление доставляется штатно через `PendingNotices` на следующем `BeforeTurn`.

### Requirement: Защита от воскрешения удаленных worktree при синхронизации SSE в `harnessd`
When `harnessd` processes `EventSpecUpdated` or `EventContextUpdated` in `ApplyEventEffectsDurably`, `harnessd` SHALL verify that each cached `SessionBinding.WorktreeRoot` still exists as an active worktree (`.git` or `.ctx/session.json` present) before calling `MaterializeContext`, and SHALL evict deleted worktrees from `Engine` without recreating `.ctx/` directories on disk.

#### Scenario: Удаленный worktree не воскрешается после `POST /api/v1/sources/sync`
- **GIVEN** в памяти `harnessd` зарегистрирована сессия для `.worktrees/feat-old`, а сам каталог worktree удален с диска после `ctx agent finish --cleanup`
- **WHEN** приходит SSE-событие `EventContextUpdated`
- **THEN** `harnessd` удаляет сессию из памяти (`EvictSession`), не вызывает `MaterializeContext` и каталог `.worktrees/feat-old/.ctx/` не создается повторно.
