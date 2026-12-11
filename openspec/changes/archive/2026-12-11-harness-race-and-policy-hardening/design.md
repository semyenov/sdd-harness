# Design: harness-race-and-policy-hardening

## Architecture

Изменение ограничено C3-компонентами `harness` (`internal/harness`) и `cmd-ctx` (`cmd/ctx/hook_cmd.go`) из `openspec/architecture.yaml`. Новые зависимости между компонентами не вводятся, внешние wire/HTTP/MCP-контракты и граница OpenViking AGPL-3.0 (немодифицированный контейнер, доступ только по HTTP/MCP, запись в `viking://resources/` только через governance-слой `ctx-serve`) не затрагиваются.

### 1. Потокобезопасный value-snapshot `*SessionBinding` (P0 Data Race)

`Engine.sessions` хранит разделяемые указатели `*SessionBinding`, чьи поля конкурентно обновляются под `e.mu.Lock()` в `refreshSessionFromDisk`, `MarkContextDelta`, `SetDefaultActorID`, `checkHubUpdates`, `updateSessionActivityAndPresence` и `handleStop` (`StopRetries++`).

Решение:
- Ввести внутреннюю структуру-снимок только скалярных полей `sessionSnapshot` (или метод `e.snapshotSession(sess)` / `snapshotSessionLocked(sess)`), копирующую `SessionID`, `ActorID`, `RepoName`, `WorktreeRoot`, `Branch`, `Phase`, `SpecID`, `SpecSlug`, `SpecSHA256`, `SpecApproved`, `PinnedSpecPath`, `SpecDrifted`, `LastSeenSeq`, `MaxStopRetries`, `TaskID` строго под `e.mu.Lock()`. Ссылочные поля (`LastHubSpecs`, `PendingNotices`, `AgentWrittenHashes` и др.) в снимок не включаются, что исключает случайную гонку при чтении карт и срезов вне мьютекса.
- `handlePreTool` (`engine_hooks.go`): копирует `Phase`, `WorktreeRoot`, `PinnedSpecPath` и `SpecSHA256` под `e.mu.Lock()` и передает локальные значения в `e.policy.Evaluate(ToolCheckInput{...})`.
- `handlePostTool` (`engine_hooks.go`): копирует `WorktreeRoot` под `e.mu.Lock()` до вызова `CaptureFileEvidence` / `resolveInsideWorktree`.
- `handleStop` (`engine_hooks.go`): в начале снимает `sessionSnapshot` под `e.mu.Lock()`, использует его для проверок фазы, `SpecDrifted`, `detectLocalSpecChange`, `InspectGit`, `LoadChecksPlan`, `RunChecks`, формирования `contracts.Admission` и `WriteAdmission`; мьютекс повторно берется только для инкремента `sess.StopRetries++`.
- `handleSessionStart` и `handleBeforeTurn` (`engine_guidance.go`): снимают `sessionSnapshot` под `e.mu.Lock()` на входе, обновляют снимок после `checkHubUpdates` (поскольку `checkHubUpdates` может выставить `SpecDrifted`) и в секции `e.mu.Lock()` `handleBeforeTurn`. Функции `detectLocalSpecChange`, `guidanceFingerprint`, `deriveWorkflowStepFile`, `deriveNextStepHint` и `buildGuidanceBlock` принимают `sessionSnapshot` по значению и никогда не разыменовывают `*SessionBinding` без мьютекса.
- `CheckFileOverlapConflict` (`file_overlap.go`): снимает `WorktreeRoot`, `Branch` и `RepoName` под `e.mu.Lock()` перед проверкой `isMainWorktreeBranch` и разрешением пути, используя локальные значения до повторного входа под `e.mu.Lock()`.
- `matchPendingMarkerOnDisk` (`engine.go:717-747`): снимает `sessID := sess.SessionID` и `worktreeRoot := sess.WorktreeRoot` под `e.mu.Lock()` до обращения к `spool.MatchPendingMarker` и `spool.MatchPendingMarkerInSubtree`, исключая чтение `sess` без блокировки на строках 721-724 и 746.

### 2. Детерминированный `TestTargetedSessionWakeupForParallelAgents` (P1 Flaky)

В `internal/harness/wake_test.go:397` один экземпляр `WakeRouter` с `rateLimit = 1ms` используется последовательно для шага 1 (`Seq: 42`, `conv-2`) и шага 2 (`Seq: 43`, `conv-2` + `dev-2`). Если шаг 1 завершается быстрее 1 мс, rate-limiter отбрасывает доставку `Seq: 43` в `conv-2`.

Решение:
- После завершения шага 1 дождаться завершения фоновых горутин маршрутизатора (`router.Wait()`), очистить буфер `woken` и установить свежий `WakeRouter` (например, с явным `rateLimit` и без унаследованного `lastWake` состояния от шага 1) перед шагом 2, а также использовать `router.Wait()` для детерминированной синхронизации доставки вместо опоры на случайное истечение `1ms`.

### 3. Покомпонентная проверка симлинков в `resolveInsideWorktree` (P0 Symlink Escape)

Текущий `resolveInsideWorktree` (`internal/harness/policy_paths.go:13-66`) выполняет `filepath.Clean(candidate)` до раскрытия симлинков и затем поднимается вверх через `resolvePathWithMissingLeaf` при ошибке `filepath.EvalSymlinks`. Это создает два класса побегов:
1. Лексическое схлопывание `link/..` до перехода по `link` скрывает выход наружу, когда `link` указывает на каталог вне worktree (например, `/etc` или `/tmp/outside/sub`).
2. Висячий симлинк (dangling symlink) `worktree/out -> /etc/newfile` или `worktree/out -> ../../outside/newfile` вызывает `ENOENT` в `filepath.EvalSymlinks`, трактуется как отсутствующий локальный файл и пропускается проверкой.

Решение:
- Сначала резолвить `realRoot` через `filepath.Abs(root)` и `filepath.EvalSymlinks(absRoot)`.
- Отклонять пустой `target` или пути с NUL-байтом (`\x00`).
- Разбить `target` на упорядоченный список компонентов по разделителю пути БЕЗ вызова `filepath.Clean`, сохраняя все сегменты `..` и опуская пустые сегменты и `.`.
- Для абсолютного `target` стартовать обход с корня тома/ФС (`vol + separator`), для относительного -- с `realRoot`.
- Выполнять итеративный покомпонентный обход очереди компонентов с ограничением глубины симлинков (`maxSymlinkHops = 40`, fail-closed при превышении):
  - `comp == ".."` -> `cur = filepath.Dir(cur)`.
  - Иначе `next := filepath.Join(cur, comp)` и `fi, err := os.Lstat(next)`:
    - Если `err == nil` и `fi.Mode()&os.ModeSymlink != 0`: увеличить счетчик переходов, прочитать цель `os.Readlink(next)` (ошибка -> fail-closed), разбить цель симлинка на компоненты без `filepath.Clean`; если цель абсолютная, сбросить `cur` в корень ФС, иначе оставить `cur` каталогом ссылки; поместить компоненты цели в начало очереди перед оставшимися компонентами.
    - Если `err == nil` (не симлинк): `cur = next`.
    - Если `errors.Is(err, os.ErrNotExist)`: `cur = next` (несуществующий путь продолжается покомпонентно; если далее встретится `..`, обход вернется в родителя и продолжит проверять `os.Lstat`, а если путь был построен через dangling symlink, цель ссылки уже была раскрыта на предыдущем шаге).
    - Любая другая ошибка `os.Lstat` (например, `ENOTDIR`, `EACCES`) -> немедленный fail-closed возврат ошибки.
- После исчерпания очереди вычислить `rel, err := filepath.Rel(realRoot, filepath.Clean(cur))` и отклонить путь, если `err != nil`, `rel == ".."`, `strings.HasPrefix(rel, ".."+sep)` или `filepath.IsAbs(rel)`.

### 4. Fail-closed shell allowlist и защита чтения секретов (P0 Shell Policy Bypass)

Текущий `PolicyEngine.Evaluate` (`internal/harness/policy.go:254-267`) отклоняет команды в `PhaseReview` и `PhaseSpec` только если дополнительно совпал `reMutatingCmd.MatchString(cmdText)`. В результате любые не-allowlist команды, не попавшие в `reMutatingCmd` (`python3 -c`, `gofmt -w`, `curl`, `>file` без пробелов, `unlink`, `shred`, `truncate`, незакрытые кавычки без мутирующих ключевых слов), проходят в `review` и `spec`.

Решение:
- В `PolicyEngine.Evaluate` для `PhaseReview` и `PhaseSpec` использовать строгий fail-closed allowlist: при `!(pureCtxAgent || readOnlyShell)` всегда возвращать `DecisionDeny`.
- Заменить прямое обращение к `reMutatingCmd` в `policy.go` (и дублирующую проверку в `isMutatingToolCall` в `policy_paths.go`) на `isShellCommandMutatingFast(cmdText)` для классификации мутирующих команд (в частности, для выбора уточненной причины отказа в `PhaseReview`/`PhaseSpec` и определения мутирующих вызовов для leases/file-overlap).
- Расширить защиту от чтения секретов в трех файлах:
  - `policy.go`: в `reCredReadCmd` добавить утилиты `rg`, `cut`, `awk`, `base64`, `strings` и шаблон `\.key\b` (в дополнение к `cat`, `less`, `head`, `tail`, `grep`, `sed`, `\.env\b`, `id_rsa`, `id_ed25519`, `\.pem\b`, `credentials\.json`).
  - `policy_paths.go`: добавить `credentials.json` в `isSensitiveFile` (рядом с `.env`, `.env.*` кроме `.env.example`, `*.pem`, `*.key`, `id_rsa`, `id_ed25519`).
  - `policy_shell.go`: в `isReadOnlySegmentTokens` (после quote-aware токенизации) проверять аргументы read-only утилит на обращение к чувствительным файлам через `isSensitiveFile` (блокируя в том числе обход через кавычки вроде `cat "cre""dentials.json"`, `rg token server.key`, `cut -d= -f2 .env`, `base64 id_rsa`, `strings tls.key`, `jq . credentials.json`).

### 5. Исключение сырого `r.Output` из `audit_events` и `EvalSymlinks` для macOS `harness-hook` (P1)

1. **Stop-gate audit leak (`engine_hooks.go:251-279`, `engine.go:552,578`)**:
   - `handleStop` возвращает `(resp hookwire.Response, auditReason string)`.
   - Для `resp.Reason` (локальный ответ агенту в CLI/IDE) сохраняется усеченный вывод проверок, чтобы агент видел ошибку компиляции/теста.
   - Для `auditReason` (записывается в `contracts.AuditEvent.Reason` -> `AuditSpool` -> `audit_events`) формируется строго санитизированная сводка, содержащая только статус (attempt/circuit breaker), имя упавшей проверки (`r.Name`) и ее код возврата (`r.ExitCode`), без сырого `r.Output`.
2. **macOS `harness-hook` auto-start (`cmd/ctx/hook_cmd.go:190-203`)**:
   - В `defaultStartHookDaemon` выделить чистый helper `resolveHookDaemonCommand(rawExe, sockPath string) (string, []string)` (или выполнить разрешение прямо с testable helper), который резолвит `exe` через `filepath.EvalSymlinks(exe)` (при ошибке или пустом результате откатывается к `exe`) перед проверкой `filepath.Base(exe) != "harnessd"`.
   - На macOS `_NSGetExecutablePath()` возвращает путь симлинка `/.../harness-hook`; `EvalSymlinks` преобразует его в реальный путь `/.../ctx`, благодаря чему автозапуск передает `daemon run --sock <sockPath>` именно бинарнику `ctx`, а не `harness-hook` fast-path.

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/harness/engine.go` | Снятие value-snapshot в `matchPendingMarkerOnDisk`; запись санитизированного `auditReason` из `handleStop` в `contracts.AuditEvent.Reason` |
| `internal/harness/engine_hooks.go` | Value-snapshot `*SessionBinding` в `handlePreTool` (включая `SpecSHA256`), `handlePostTool`, `handleStop`; формирование отдельного `auditReason` без сырого `r.Output` |
| `internal/harness/engine_guidance.go` | Value-snapshot `*SessionBinding` в `handleSessionStart` и `handleBeforeTurn`; перевод вспомогательных функций guidance на снимок по значению |
| `internal/harness/file_overlap.go` | Value-snapshot `WorktreeRoot`, `Branch`, `RepoName` под `e.mu.Lock()` в начале `CheckFileOverlapConflict` |
| `internal/harness/policy.go` | Fail-closed allowlist `!(pureCtxAgent || readOnlyShell)` в `PhaseReview`/`PhaseSpec`, замена `reMutatingCmd` на `isShellCommandMutatingFast`, расширение `reCredReadCmd` (`rg`, `cut`, `awk`, `base64`, `strings`, `*.key`) |
| `internal/harness/policy_paths.go` | Покомпонентный `resolveInsideWorktree` через `os.Lstat`/`os.Readlink` без предварительного `filepath.Clean` через `..`; `credentials.json` в `isSensitiveFile`; `isShellCommandMutatingFast` в `isMutatingToolCall` |
| `internal/harness/policy_shell.go` | Quote-aware защита аргументов read-only команд от чтения чувствительных файлов (`credentials.json`, `*.key`, `.env`, приватные ключи) |
| `internal/harness/wake_test.go` | Детерминированный `TestTargetedSessionWakeupForParallelAgents` без зависимости от `rateLimit = 1ms` между шагом 1 и шагом 2 |
| `cmd/ctx/hook_cmd.go` | Разрешение `exe` через `filepath.EvalSymlinks` в `defaultStartHookDaemon` для macOS `harness-hook -> ctx` |
| `internal/harness/*_test.go`, `cmd/ctx/hook_daemon_test.go` | Герметичные регрессионные тесты (race, symlink escape, shell bypass, secret read, stop-gate audit redaction, symlink auto-start) |

## Verification Strategy

| Scenario | Task | Verification |
| --- | --- | --- |
| Параллельные вызовы `Handle`, `refreshSessionFromDisk`, `MarkContextDelta` и `CheckFileOverlapConflict` без data race | 1.1-1.4, 6.1 | `go test -race -count=5 ./internal/harness/...` + новый конкурентный тест `TestEngineSessionBindingNoDataRace` |
| Детерминированное пробуждение в `TestTargetedSessionWakeupForParallelAgents` без флаков от `1ms` | 2.1 | `go test -race -count=20 -run TestTargetedSessionWakeupForParallelAgents ./internal/harness/...` |
| Блокировка dangling symlinks, `symlink/..` и циклов симлинков в `resolveInsideWorktree` при разрешении корректных локальных путей | 3.1, 6.2 | Новые unit-тесты `TestResolveInsideWorktreeSymlinkHardening` в `internal/harness/` |
| Fail-closed allowlist в `PhaseReview`/`PhaseSpec` и защита чтения `credentials.json`, `*.key`, `rg`, `cut`, `awk`, `base64`, `strings` | 4.1-4.3, 6.3 | Расширение `internal/harness/policy_shell_test.go` и `internal/harness/policy_fail_closed_test.go` |
| Отсутствие сырого `r.Output` в `audit_events` при сохранении имени чека и exit code | 5.1, 6.4 | Новый тест `TestStopGateAuditEventOmitsRawCheckOutput` в `internal/harness/` |
| Автозапуск `ctx daemon` из симлинка `harness-hook -> ctx` на macOS | 5.2, 6.5 | Новый герметичный тест `TestResolveHookDaemonCommandFollowsSymlink` в `cmd/ctx/hook_daemon_test.go` |
| Полная верификация репозитория и C3-границ | 7.1-7.2 | `make check` и `ctx agent arch check --dir .` |

## Spec Change Log

<!-- Заполняется при уточнениях спецификации в ходе реализации -->

## Review Triage Log

- 2026-12-11. Self-review / Blind Hunter audit. `intent_gap=0`, `bad_spec=0`, `patch=2` (1 medium, 1 low), `defer=0`, `reject=0`.
  - Patched (medium): leading shell input redirections targeting sensitive files (e.g., `<.env cat`, `< credentials.json base64`) bypassed `hasSensitiveFileShellRead` when the redirection token preceded the command name; fixed in `internal/harness/policy_shell.go` and covered in `TestReadOnlyShellPolicyBlocksSecretReads`.
  - Patched (low): unsynchronized `sess.WorktreeRoot` reads in `internal/harness/coedit.go` (`seedCoEditBaseline`, `recordAgentDirtySnapshot`, `detectHumanEdits`, `detectMainBranchAdvance`) and reference-field clearing on `sessCopy` in `checkHubUpdates` (`internal/harness/engine_guidance.go`); also added regression coverage for internal dangling symlink pointing to `.env` in `TestResolveInsideWorktreeSymlinkHardening`.
  - Verified: `go vet ./internal/harness/... ./cmd/ctx/...`, `go test -race -count=20 -run TestTargetedSessionWakeupForParallelAgents ./internal/harness/...`, `go test -race -count=5 ./internal/harness/...`, `go test -race ./cmd/ctx/...`, `ctx agent arch check --dir .` (`checked_packages=44, violations=0`), and `ctx agent spec validate --dir . --change harness-race-and-policy-hardening` (`openspec validation OK`).
