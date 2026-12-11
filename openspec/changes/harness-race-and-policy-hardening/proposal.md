---
owned_paths:
  - internal/harness/
  - cmd/ctx/hook_cmd.go
  - cmd/ctx/hook_cmd_test.go
  - cmd/ctx/hook_daemon_test.go
---

# Proposal: harness-race-and-policy-hardening

## Why

Аудит надежности и безопасности локального движка хуков `internal/harness` и клиентского запуска демона `cmd/ctx/hook_cmd.go` выявил пять критических и высокоприоритетных дефектов:

1. **P0 Data Race на `*SessionBinding`**: при параллельных вызовах `Engine.Handle`, `refreshSessionFromDisk`, `MarkContextDelta`, `SetDefaultActorID` и `checkHubUpdates` поля `*SessionBinding` читаются без удержания `e.mu.Lock()` в `handlePreTool` (`sess.SpecSHA256` на строке 46), `handlePostTool` (`sess.WorktreeRoot`), `handleStop`, `handleSessionStart`, `handleBeforeTurn`, вспомогательных функциях `engine_guidance.go`, `CheckFileOverlapConflict` (`file_overlap.go`) и `matchPendingMarkerOnDisk` (`engine.go:721-724`).
2. **P0 Symlink escape в `resolveInsideWorktree`**: текущий алгоритм вызывает лексический `filepath.Clean` до разыменования симлинков (схлопывая `symlink/..` до перехода по ссылке) и использует `filepath.EvalSymlinks` с подъемом вверх при `ENOENT`, из-за чего висячие симлинки (dangling symlinks), указывающие за пределы worktree, ошибочно воспринимаются как еще не созданные локальные пути.
3. **P0 Shell policy bypass и пробелы защиты секретов**: в `PolicyEngine.Evaluate` для фаз `PhaseReview` и `PhaseSpec` отказ ограничен проверкой `reMutatingCmd.MatchString(cmdText)`, что позволяет обходить режим только чтения произвольными не-allowlist командами (например, `python3 -c`, `gofmt -w`, `curl`, компактными перенаправлениями `>file`, `unlink`, незакрытыми кавычками). Кроме того, защита чтения секретов (`reCredReadCmd`, `isSensitiveFile`, `isReadOnlyShellCommand`) пропускает `credentials.json` в файловых инструментах, `*.key` в shell-правиле и утилиты `rg`, `cut`, `awk`, `base64`, `strings`.
4. **P1 Утечка сырого вывода Stop-gate в `audit_events` и сбой auto-start `harness-hook` на macOS**: `handleStop` (`engine_hooks.go:251-279`) включает до 4 KiB сырого `r.Output` проверок в `resp.Reason`, который далее попадает в `contracts.AuditEvent.Reason` и отправляется в `audit_events`, нарушая запрет логирования сырых данных проверок/PII. В `cmd/ctx/hook_cmd.go:190-203` `defaultStartHookDaemon` не резолвит `os.Executable()` через `filepath.EvalSymlinks`, поэтому на macOS при запуске через симлинк `harness-hook -> ctx` повторно запускается `harness-hook` с флагами `daemon run` и автозапуск демона падает.
5. **P1 Flaky `TestTargetedSessionWakeupForParallelAgents`**: тест в `internal/harness/wake_test.go:397` задает `rateLimit = 1ms` для одного `WakeRouter` на шаги 1 и 2; на быстрых машинах шаг 2 выполняется менее чем через 1 мс после шага 1, и `WakeRouter` подавляет пробуждение `conv-2`.

## What Changes

- **Снятие value-snapshot `*SessionBinding` под `e.mu.Lock()`**:
  - `internal/harness/engine_hooks.go`: снимать снимок полей `SessionBinding` под `e.mu.Lock()` в `handlePreTool` (включая `SpecSHA256`), `handlePostTool` и `handleStop`.
  - `internal/harness/engine_guidance.go`: снимать value-snapshot под `e.mu.Lock()` в `handleSessionStart`, `handleBeforeTurn`, а также перевести `detectLocalSpecChange`, `guidanceFingerprint`, `deriveWorkflowStepFile`, `deriveNextStepHint` и `buildGuidanceBlock` на работу со снимком по значению без чтения указателя `*SessionBinding` вне блокировки.
  - `internal/harness/file_overlap.go`: снимать `WorktreeRoot`, `Branch`, `RepoName` под `e.mu.Lock()` в начале `CheckFileOverlapConflict`.
  - `internal/harness/engine.go`: снимать `SessionID` и `WorktreeRoot` под `e.mu.Lock()` в начале `matchPendingMarkerOnDisk` (строки 721-746).
- **Устранение флаки-теста пробуждения**:
  - `internal/harness/wake_test.go`: убрать зависимость от `rateLimit = 1ms` между шагом 1 и шагом 2 в `TestTargetedSessionWakeupForParallelAgents` (использовать явную синхронизацию `Wait()` и изолированный/сброшенный маршрутизатор между шагами).
- **Покомпонентная защита границ worktree от symlink escape**:
  - `internal/harness/policy_paths.go`: переписать `resolveInsideWorktree` на покомпонентный обход `os.Lstat`/`os.Readlink` с лимитом глубины переходов без предварительного лексического `filepath.Clean` через `..`, блокируя dangling symlinks за пределы worktree, `symlink/..` побеги и циклические симлинки.
- **Fail-closed shell allowlist и расширенная защита секретов**:
  - `internal/harness/policy.go`: в `PhaseReview` и `PhaseSpec` отклонять все shell-команды, не прошедшие allowlist (`!(pureCtxAgent || readOnlyShell)`), заменить прямое использование `reMutatingCmd` в `policy.go` на `isShellCommandMutatingFast`, расширить `reCredReadCmd` командами `rg`, `cut`, `awk`, `base64`, `strings` и шаблоном `*.key`.
  - `internal/harness/policy_paths.go`: добавить `credentials.json` в `isSensitiveFile` (наряду с `*.key`, `*.pem`, `.env*`, `id_rsa`, `id_ed25519`) и использовать `isShellCommandMutatingFast` в `isMutatingToolCall`.
  - `internal/harness/policy_shell.go`: усилить проверку аргументов read-only shell-команд на чтение чувствительных файлов (`credentials.json`, `*.key` и др.) с учетом quote-aware токенизации и сохранением fail-closed поведения `isReadOnlyShellCommand`.
- **Защита `audit_events` от утечки вывода Stop-gate и исправление macOS auto-start**:
  - `internal/harness/engine_hooks.go` и `internal/harness/engine.go`: отделить причину для `audit_events` от сырого `r.Output` в `handleStop` — в `AuditEvent.Reason` записывать только краткую сводку (имя проверки, код возврата, счетчик попыток/circuit breaker) без сырого вывода команд до 4 KiB, сохраняя локальный вывод для агента в `hookwire.Response.Reason`.
  - `cmd/ctx/hook_cmd.go`: в `defaultStartHookDaemon` резолвить путь `exe` через `filepath.EvalSymlinks` перед проверкой `filepath.Base(exe) != "harnessd"` и запуском дочернего процесса демона.

## Boundaries & Constraints

- Чистый Go 1.26+, единый `go.mod`, без добавления новых внешних зависимостей.
- Сохраняется архитектура двух бинарников (`cmd/ctx` и `cmd/ctx-serve`), fast-path бюджет `ctx hook` (`<25 ms`), stdlib-only инвариант `internal/hookwire` и адаптеров.
- Границы изменений строго ограничены доменом `internal/harness/*` и `cmd/ctx/hook_cmd*.go` (C3-компоненты `harness` и `cmd-ctx` в `openspec/architecture.yaml`).
- Все новые и обновленные тесты обязаны быть герметичными (`t.TempDir()`, `CTX_HOME`/`HOME`) и не трогать хостовый `~/.ctx` или `.worktrees/`.
- OpenViking (AGPL-3.0), HTTP API, PostgreSQL и Web UI не затрагиваются.

## Non-Goals

- Изменение wire-протокола `internal/hookwire`, адаптеров `internal/adapters/*`, схемы PostgreSQL, REST API или Web UI.
- Расширение списка разрешенных read-only утилит в `policy_shell.go` за пределы текущего allowlist.
- Рефакторинг остальных файлов вне `internal/harness/*` и `cmd/ctx/hook_cmd*.go`.
- Изменение логики `RunChecks` или формата `.ctx/admission.json`.
