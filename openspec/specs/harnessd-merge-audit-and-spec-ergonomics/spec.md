# Capability: harnessd-merge-audit-and-spec-ergonomics

## Requirements

### Requirement: harnessd-merge-audit-and-spec-ergonomics
The system SHALL implement harnessd-merge-audit-and-spec-ergonomics as specified in this change.

#### Scenario: Primary workflow succeeds
- **GIVEN** the required inputs are configured
- **WHEN** the harnessd-merge-audit-and-spec-ergonomics workflow is executed
- **THEN** the system produces the expected verified result

### Requirement: Read-only git invocations disable optional index locks
All read-only `git` invocations in `internal/harness/` (`stop_gate.go`, `coedit.go`, `file_overlap.go`, `leases.go`, `engine_guidance.go`) and `internal/gitops/` (`git.go`, `diff_report.go`, `merge_lock.go`) -- including `status`, `diff`, `rev-parse`, `log`, `worktree list`, `merge-tree`, `merge-base`, `show`, `ls-files`, `cat-file`, and read-only `branch` -- SHALL pass `--no-optional-locks` as the first argument to `git` (before `-C`, `--literal-pathspecs`, `-c`, and the subcommand) AND set `GIT_OPTIONAL_LOCKS=0` in `cmd.Env`, so that timed-out or interrupted read-only processes never create or leave behind a stale `.git/index.lock`.

#### Scenario: Read-only command builder places --no-optional-locks first and sets GIT_OPTIONAL_LOCKS=0
- **GIVEN** a read-only `git` invocation with leading global flags such as `-C <dir>` or `--literal-pathspecs` and a process environment that may already contain `GIT_OPTIONAL_LOCKS=1`
- **WHEN** the command is prepared via `gitops.NewReadOnlyCommand` or `gitops.PrepareCommand`
- **THEN** `--no-optional-locks` is placed at `cmd.Args[1]` before `-C` / `--literal-pathspecs` and the subcommand without duplication, and `cmd.Env` contains `GIT_OPTIONAL_LOCKS=0`

#### Scenario: Read-only git status and harness inspection do not create or block on .git/index.lock
- **GIVEN** a real git repository whose tracked file mtime has changed (triggering index stat refresh under default git behavior)
- **WHEN** `gitops.Status`, `harness.InspectGit`, `scanWorktreeDirtyHashes`, `scanWorktreeTouchedFiles`, and `listGitUnmergedPaths` are executed (both with no `.git/index.lock` and with a pre-existing `.git/index.lock`)
- **THEN** each read-only helper succeeds without creating or overwriting `.git/index.lock`

### Requirement: Mutating git commands preserve standard index locking
Mutating `git` commands executed via `internal/gitops/` (`add`, `commit`, `merge`, `checkout`, `worktree add`, `worktree remove`, `stash`, `branch -D`, and any non-allowlisted command) SHALL NOT receive `--no-optional-locks` or forced `GIT_OPTIONAL_LOCKS=0`, preserving Git's standard index locking guarantees.

#### Scenario: Mutating git commands keep default locking behavior
- **GIVEN** a mutating `git` command invocation (`add`, `commit`, `merge`, `checkout`, `worktree add`, `worktree remove`, `stash`, `branch -D`) passed to `gitops.PrepareCommand` or `gitops.Run`
- **WHEN** the command arguments and environment are prepared
- **THEN** `IsReadOnlyGitArgs` returns `false`, `--no-optional-locks` is NOT added to `cmd.Args`, and `GIT_OPTIONAL_LOCKS=0` is NOT injected into `cmd.Env`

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

### Requirement: Пропуск OpenSpec Stop-валидации в неуправляемых каталогах без OpenSpec и SDD-сессии
In `PhaseSpec`, `Engine.handleStop` SHALL skip `openspec.ValidateAllActive` and return `DecisionAllow` (`status="unmanaged_workspace"`) when the workspace has no `SpecSlug`, no `.ctx/session.json` session file, no `openspec/config.yaml`, and no `openspec/changes` directory (such as `$HOME` or a non-OpenSpec repository). When any of those markers is present, `handleStop` SHALL continue enforcing `openspec.ValidateAllActive` strictly.

#### Scenario: Агент в домашнем или неуправляемом каталоге не блокируется Stop-хуком
- **GIVEN** агент (`codex`, `agy` или `pi-go`) запущен в каталоге без `.git`, `.ctx/session.json`, `openspec/config.yaml` и `openspec/changes`
- **WHEN** `Engine.Handle` получает событие `EventStop`
- **THEN** `handleStop` возвращает `DecisionAllow` со статусом `unmanaged_workspace` и не требует `openspec/config.yaml`.

#### Scenario: Управляемый SDD-каталог с отсутствующим `openspec/config.yaml` по-прежнему блокируется
- **GIVEN** в каталоге присутствует `.ctx/session.json` (или каталог `openspec/changes`), но отсутствует `openspec/config.yaml`
- **WHEN** `Engine.Handle` получает событие `EventStop` в `PhaseSpec`
- **THEN** `handleStop` возвращает `DecisionContinue` с ошибкой `missing openspec/config.yaml`.

### Requirement: Исключение самоблокировки агента собственным CLI/takeover lease
`Engine.CheckWorktreeLeaseConflict` and `Engine.CheckAndClaimWorktreeLease` SHALL NOT treat synthetic CLI leases (`session_id` with prefix `ctx-cli-` belonging to the same actor) or claim-ready generic `agent` takeover leases (matching the worktree's `.ctx/session.json` `SessionID`) as a conflict against an incoming IDE agent session (`codex`, `agy`, `pi-go`), and SHALL allow the incoming agent session to claim local ownership. Conflicts with leases owned by a different actor or a different active IDE agent session SHALL continue to be blocked fail-closed.

#### Scenario: Агент Codex не блокируется собственным `ctx-cli-*` lease и `agent` takeover lease
- **GIVEN** в кэше удаленных leases присутствует активный lease того же актора `dev-1` с `session_id="ctx-cli-sdd-harness-feat-demo"` или локальный владелец имеет `agent_kind="agent"` и `session_id == sess.SessionID`
- **WHEN** `codex` вызывает инструмент в этом worktree (`PreToolUse` / `CheckAndClaimWorktreeLease`)
- **THEN** конфликт не возвращается, и локальное владение закрепляется за реальной сессией `codex`.

#### Scenario: Конфликт с чужим актором или другим активным агентом по-прежнему блокируется
- **GIVEN** worktree занят активной сессией `agy` (`session="agy-sess-1"`) или удаленным lease другого актора `dev-2`
- **WHEN** `codex` (`session="codex-sess-2"`) вызывает инструмент в этом worktree
- **THEN** `CheckAndClaimWorktreeLease` возвращает конфликт и блокирует инструмент.
