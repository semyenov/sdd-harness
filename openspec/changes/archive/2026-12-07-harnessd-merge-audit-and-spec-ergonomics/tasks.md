# Tasks: harnessd-merge-audit-and-spec-ergonomics

## Phase 1: Read-only audit isolation

- [x] **1.1 Реализовать классификатор read-only вызовов в PolicyEngine**
  - Файл: `internal/harness/policy.go`.
  - Добавить `isReadOnlyTool`, консервативный allowlist `isReadOnlyShellCommand` (с защитой от подстановок, перенаправлений и мутирующих флагов) и `isReadOnlyAuditExemptCall`.
- [x] **1.2 Исключить read-only вызовы из создания crash-блокирующих PendingActionMarker**
  - Файл: `internal/harness/engine.go`.
  - В `Engine.Handle` (`EventPreTool` и `EventPostTool`) пропускать `WritePendingMarker`/`ResolvePendingMarker` для `isReadOnlyAuditExemptCall`, сохраняя оценку `PolicyEngine`, `CheckGateBlocked` и обязательную запись `AuditEvent` через `spool.EnqueueEvent`.
- [x] **1.3 Покрыть read-only audit isolation тестами**
  - Файл: `internal/harness/harness_test.go`.
  - Проверить отсутствие маркеров для `read_file` (внутри worktree и разрешенного метафайла), `docker ps`, `git status`, `grep` при отмене без `PostToolUse`, и сохранение fail-closed маркеров для `edit_file`, `git commit`, `go test`, `docker ps > out.txt`, `echo $(id)`.

## Phase 2: Lease takeover без самоблокировки

- [x] **2.1 Устранить генерацию синтетических `cli-*` сессий в `ctx agent lease takeover`**
  - Файл: `cmd/ctx/agent_lease.go`.
  - Считывать реальный `session_id` из `--session-id`, `SDD_SESSION_ID`, `AGY_CONVERSATION_ID`, `CODEX_SESSION_ID`, `PI_SESSION_ID`; при отсутствии выполнять claim-ready release (`POST /api/v1/leases/release`, fail-closed при `403`, допуская `404`) и очищать `AgentConversationID`/`AgentConversationOwner` в `.ctx/session.json`.
- [x] **2.2 Добавить немедленный захват свободного worktree при мутирующем `PreToolUse` в `harnessd`**
  - Файл: `internal/harness/engine.go`.
  - При `EventPreTool` с `isMutatingToolCall`, отсутствии активного владельца (`!hasActiveOwner`) и непустых `req.Agent`/`req.SessionID` закреплять локальное владение за вызывающей сессией и инициировать `OnLeaseDirty`.
- [x] **2.3 Покрыть lease takeover без самоблокировки тестами**
  - Файлы: `cmd/ctx/agent_lease_test.go`, `internal/harness/leases_test.go`.
  - Проверить режимы с явным/env `session_id`, без `session_id` (claim-ready без `cli-*`), отказ `403`, а также немедленный `edit_file` вызывающей сессии и блокировку конкурирующего агента.

## Phase 3: Семантический 3-way merge для `openspec/specs/*/spec.md`

- [x] **3.1 Реализовать `MergeBaselineSpec3Way` в `internal/openspec/`**
  - Файл: `internal/openspec/merge.go`.
  - Реализовать 3-way слияние по `heading`, `preamble` и блокам `### Requirement:` с нормализованным ключом, детерминированным порядком, дедупликацией идентичных добавлений, fail-closed конфликтами на одинаковом требовании и проверкой `ValidateSpecMarkdown`.
- [x] **3.2 Интегрировать семантическое слияние OpenSpec в `ctx agent finish --merge`**
  - Файл: `internal/ctxclient/agent_ops.go`.
  - Внутри `AcquireRepoMergeLock` при конфликтах `GitMergeTreeCheckRefs` строго в файлах `openspec/specs/*/spec.md` выполнять 3-way merge через `MergeBaselineSpec3Way`, безопасно завершать merge-коммит в `mainRoot` и откатывать через `git merge --abort` при любом сбое.
- [x] **3.3 Покрыть семантический merge OpenSpec unit- и git-тестами**
  - Файлы: `internal/openspec/openspec_test.go`, `internal/ctxclient/agent_ops_test.go`.
  - Проверить автослияние независимых `ADDED` требований, объединение разных `MODIFIED`, fail-closed остановку на конфликте одного и того же `### Requirement:` (с чистым `mainRoot`).

## Phase 4: Безопасное разрешение merge-конфликтов в `feat/*`

- [x] **4.1 Добавить `ctx agent merge-sync` (`--base`, `--continue`, `--abort`, `--json`)**
  - Файлы: `internal/ctxclient/merge_sync.go`, `cmd/ctx/agent_cmd.go`.
  - Реализовать запрет запуска в `main`/`master`, запуск `git merge --no-commit --no-ff <base>`, авторазрешение `openspec/specs/*/spec.md` через `MergeBaselineSpec3Way`, проверку маркеров конфликта и коммит в `--continue`, откат в `--abort`.
- [x] **4.2 Разрешить в `PolicyEngine` правку строго unmerged-файлов при активном `MERGE_HEAD` в `feat/*`**
  - Файлы: `internal/harness/leases.go`, `internal/harness/policy.go`, `internal/harness/engine.go`.
  - Добавить быструю проверку `MERGE_HEAD` и получение unmerged-путей в `handlePreTool` строго для не-`main` веток и `phase != review`, и точечно пропускать `spec-only-spec-paths`/`implement-freeze-approved-specs` только для файлов из `MergeConflictPaths`.
- [x] **4.3 Покрыть `merge-sync` и `MERGE_HEAD`-политику тестами**
  - Файлы: `internal/ctxclient/agent_ops_test.go`, `internal/harness/harness_test.go`.
  - Проверить полный цикл `finish` без `--merge` -> `merge-sync` -> `edit_file` только в конфликтном файле -> `merge-sync --continue` -> `finish --merge`, а также отказы в `main`, в `phase=review`, на неконфликтном файле и при оставшихся маркерах `<<<<<<<`.

## Phase 5: Верификация

- [x] **5.1 Выполнить полный набор проверок**
  - Запустить `go vet ./...`, `go test -race ./internal/harness/... ./internal/openspec/... ./internal/ctxclient/... ./cmd/ctx/...`, `./bin/ctx agent spec validate --dir .`.
