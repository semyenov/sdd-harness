# Tasks: harness-race-and-policy-hardening

## 1. Устранение P0 Data Race на `*SessionBinding`

- [x] 1.1 В `internal/harness/engine_hooks.go` снимать value-snapshot полей `SessionBinding` под `e.mu.Lock()` в `handlePreTool` (включая `sess.SpecSHA256`), `handlePostTool` (`WorktreeRoot`) и `handleStop` (все читаемые поля сессии, оставляя блокировку только для `sess.StopRetries++`).
- [x] 1.2 В `internal/harness/engine_guidance.go` снимать value-snapshot под `e.mu.Lock()` в `handleSessionStart` и `handleBeforeTurn` (включая повторный снимок после `checkHubUpdates`) и перевести `detectLocalSpecChange`, `guidanceFingerprint`, `deriveWorkflowStepFile`, `deriveNextStepHint` и `buildGuidanceBlock` на работу со снимком по значению.
- [x] 1.3 В `internal/harness/file_overlap.go` снимать `WorktreeRoot`, `Branch` и `RepoName` под `e.mu.Lock()` в начале `CheckFileOverlapConflict` до любых проверок и вычисления пути.
- [x] 1.4 В `internal/harness/engine.go` снимать `SessionID` и `WorktreeRoot` под `e.mu.Lock()` в начале `matchPendingMarkerOnDisk` (строки 721-746).

## 2. Стабилизация `TestTargetedSessionWakeupForParallelAgents`

- [x] 2.1 В `internal/harness/wake_test.go` устранить зависимость от `rateLimit = 1ms` между шагом 1 и шагом 2 в `TestTargetedSessionWakeupForParallelAgents` (детерминированная синхронизация `Wait()` и сброс/замена `WakeRouter` перед шагом 2).

## 3. Устранение P0 Symlink Escape в `resolveInsideWorktree`

- [x] 3.1 В `internal/harness/policy_paths.go` переписать `resolveInsideWorktree` на покомпонентный обход через `os.Lstat`/`os.Readlink` с лимитом глубины переходов без предварительного лексического `filepath.Clean` через `..`, блокируя dangling symlinks наружу, `symlink/..` побеги и циклические симлинки.

## 4. Устранение P0 Shell Policy Bypass и усиление защиты секретов

- [x] 4.1 В `internal/harness/policy.go` перевести проверки shell-команд в `PhaseReview` и `PhaseSpec` на fail-closed allowlist (`!(pureCtxAgent || readOnlyShell)`) вместо `reMutatingCmd`, заменить `reMutatingCmd` на `isShellCommandMutatingFast` и добавить `rg`, `cut`, `awk`, `base64`, `strings`, `*.key` в `reCredReadCmd`.
- [x] 4.2 В `internal/harness/policy_paths.go` добавить `credentials.json` в `isSensitiveFile` и использовать `isShellCommandMutatingFast` в `isMutatingToolCall`.
- [x] 4.3 В `internal/harness/policy_shell.go` добавить проверку аргументов read-only команд в `isReadOnlySegmentTokens` на чтение чувствительных файлов (`credentials.json`, `*.key`, `.env*`, приватные ключи) с учетом кавычек и без ослабления fail-closed парсера.

## 5. P1 Stop-gate audit redaction и macOS `harness-hook` auto-start

- [x] 5.1 В `internal/harness/engine_hooks.go` и `internal/harness/engine.go` отделить причину аудита в `handleStop`: не записывать сырой `r.Output` до 4 KiB в `contracts.AuditEvent.Reason` (`audit_events`), оставляя только имя чека, exit code и счетчик попыток/circuit breaker (при сохранении локального вывода ошибки в `hookwire.Response.Reason`).
- [x] 5.2 В `cmd/ctx/hook_cmd.go` резолвить `exe` через `filepath.EvalSymlinks` в `defaultStartHookDaemon` до проверки `filepath.Base(exe) != "harnessd"` и запуска дочернего процесса демона.

## 6. Герметичные автоматизированные тесты

- [x] 6.1 Добавить тест `TestEngineSessionBindingNoDataRace` в `internal/harness/` с конкурентными вызовами `Handle` (`SessionStart`, `BeforeTurn`, `PreTool`, `PostTool`, `Stop`), `MarkContextDelta`, `SetDefaultActorID` и `CheckFileOverlapConflict` под `-race`.
- [x] 6.2 Добавить тест `TestResolveInsideWorktreeSymlinkHardening` в `internal/harness/` (dangling symlink наружу, `symlink/..` наружу, циклический симлинк, корректный внутренний симлинк, несуществующий локальный файл, `t.TempDir()`).
- [x] 6.3 Добавить тесты в `internal/harness/policy_shell_test.go` и `internal/harness/policy_fail_closed_test.go` для fail-closed allowlist в `PhaseReview`/`PhaseSpec` (`python3 -c`, `gofmt -w`, `curl`, `>file`, `unlink`, незакрытая кавычка) и чтения секретов (`credentials.json`, `*.key`, `rg`, `cut`, `awk`, `base64`, `strings`, кавычки).
- [x] 6.4 Добавить тест `TestStopGateAuditEventOmitsRawCheckOutput` в `internal/harness/`, проверяющий, что `AuditEvent.Reason` и `AuditSpool` содержат имя чека и exit code, но не содержат маркер секрета/сырой вывод `r.Output`.
- [x] 6.5 Добавить герметичный тест `TestResolveHookDaemonCommandFollowsSymlink` в `cmd/ctx/hook_daemon_test.go` с реальным симлинком `harness-hook -> ctx` в `t.TempDir()`.

## 7. Верификация

- [x] 7.1 Выполнить `go test -race -count=5 ./internal/harness/... ./cmd/ctx/...` и `go test -race -count=20 -run TestTargetedSessionWakeupForParallelAgents ./internal/harness/...`.
- [x] 7.2 Выполнить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.

## Scenario -> Test Mapping

| Scenario | Test Function | File |
| --- | --- | --- |
| Параллельные хуки и обновления метаданных сессии не вызывают data race | `TestEngineSessionBindingNoDataRace` | `internal/harness/engine_race_test.go` |
| Параллельный `CheckFileOverlapConflict` и `matchPendingMarkerOnDisk` не читают `*SessionBinding` без блокировки | `TestEngineSessionBindingNoDataRace` | `internal/harness/engine_race_test.go` |
| Повторные прогоны `TestTargetedSessionWakeupForParallelAgents` стабильно пробуждают `conv-2` и `dev-2` | `TestTargetedSessionWakeupForParallelAgents` | `internal/harness/wake_test.go` |
| Висячий симлинк за пределы worktree отклоняется fail-closed | `TestResolveInsideWorktreeSymlinkHardening` | `internal/harness/policy_paths_test.go` |
| Побег через `symlink/..` до разыменования и цикл симлинков отклоняются fail-closed | `TestResolveInsideWorktreeSymlinkHardening` | `internal/harness/policy_paths_test.go` |
| Корректные новые локальные пути и внутренние симлинки разрешаются внутри worktree | `TestResolveInsideWorktreeSymlinkHardening` | `internal/harness/policy_paths_test.go` |
| Не-allowlist shell-команды без совпадения с `reMutatingCmd` блокируются в `spec` и `review` | `TestReadOnlyShellPolicyFailClosedAllowlist` | `internal/harness/policy_shell_test.go` |
| Чтение `credentials.json` и `*.key` файловыми и shell-инструментами (`rg`, `cut`, `awk`, `base64`, `strings`) блокируется | `TestReadOnlyShellPolicyBlocksSecretReads`, `TestPolicyBlocksSensitiveCredentialsAndKeyFiles` | `internal/harness/policy_shell_test.go`, `internal/harness/policy_fail_closed_test.go` |
| Сбой проверки на `Stop` не записывает сырой `r.Output` в `audit_events` | `TestStopGateAuditEventOmitsRawCheckOutput` | `internal/harness/stop_gate_test.go` |
| Автозапуск демона из симлинка `harness-hook -> ctx` резолвит целевой бинарник `ctx` | `TestResolveHookDaemonCommandFollowsSymlink` | `cmd/ctx/hook_daemon_test.go` |
