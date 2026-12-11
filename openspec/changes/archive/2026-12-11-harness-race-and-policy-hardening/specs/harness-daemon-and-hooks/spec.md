# Delta Spec: harness-daemon-and-hooks

## MODIFIED Requirements

### Requirement: Политики SDD-фаз, CEL-правила и контроль границ worktree на PreToolUse

`PolicyEngine` MUST компилировать и вычислять правила `cel-go` для трех фаз SDD (`spec`, `implement`, `review`): `review-no-write` (строгий режим только чтения в `review`), `spec-only-spec-paths` (разрешает запись в `spec` только в `openspec/`, `specs/` или `docs/`) и `implement-freeze-approved-specs` (запрещает изменять `openspec/specs/` и закрепленный `pinned_spec_path` в `implement`, допуская исключение только для активных файлов конфликта слияния вне фазы `review`). Проверка путей `resolveInsideWorktree` MUST выполнять покомпонентный обход через `os.Lstat` и `os.Readlink` с ограничением глубины переходов БЕЗ предварительного лексического `filepath.Clean` через `..`, блокируя выход за корень worktree по существующим и висячим (dangling) символическим ссылкам, `symlink/..` переходам и циклам симлинков. `isSensitiveFile` MUST блокировать доступ файловых инструментов к `.env`, `.env.*` (кроме `.env.example`), `*.pem`, `*.key`, `id_rsa`, `id_ed25519` и `credentials.json`. `PolicyEngine` MUST блокировать деструктивные shell-команды, чтение учетных данных, попытки агента выполнить человеческие команды утверждения или сверки аудита (`ctx approve`, `reject`, `unlock`, `apply`, `spec approve`, `proposal approve|reject`, `audit reconcile`) и интерактивные TTY-команды (`ctx tui/helper/go/chat/start --open`), при этом разрешая одиночные чистые вызовы `ctx agent ...` без склейки, перенаправлений и подстановок оболочки. Для вложенных worktree `.worktrees/<name>` `Engine` MUST выбирать ближайший `.ctx/session.json`, проверять владение worktree (leases) и пересечения файлов без самоблокировки на собственных `ctx-cli-*` / `agent` takeover leases и поддерживать неисключительные presence-leases `<repo>/<branch>@<agent_kind>` для нескольких агентов на `main`.

#### Scenario: CEL-правила защищают границы фаз spec, implement и review
- **GIVEN** активные сессии в фазах `spec`, `implement` (с закрепленным `pinned_spec_path`) и `review`
- **WHEN** агент пытается записать файл в `internal/app.go` в фазе `spec`, отредактировать `openspec/specs/auth/spec.md` в фазе `implement` или записать любой файл в фазе `review`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` с корректирующей инструкцией переключения фазы или оформления `openspec/changes/`

#### Scenario: Висячие симлинки и переходы `symlink/..` за пределы worktree отклоняются fail-closed
- **GIVEN** worktree с висячим симлинком `dangling -> ../../outside/new.txt`, симлинком `escape -> /tmp/outside/sub` и циклическим симлинком `loopA -> loopB -> loopA`
- **WHEN** `resolveInsideWorktree` или `PolicyEngine.Evaluate` вызывается для путей `dangling`, `escape/../secret.txt` и `loopA`
- **THEN** все три вызова завершаются ошибкой границ worktree и `PolicyEngine.Evaluate` возвращает `DecisionDeny`

#### Scenario: Корректные новые локальные пути и внутренние симлинки разрешаются внутри worktree
- **GIVEN** worktree с каталогом `sub/dir` и внутренним симлинком `link -> sub/dir`
- **WHEN** `resolveInsideWorktree` вызывается для еще не созданного локального пути `newdir/file.go` и для пути `link/../local.go`
- **THEN** возвращаются канонические относительные пути `newdir/file.go` и `sub/local.go` без ошибки

#### Scenario: Файловые инструменты не могут читать `credentials.json` и `*.key`
- **GIVEN** worktree, содержащий файлы `credentials.json` и `certs/tls.key`
- **WHEN** агент вызывает `read_file` для `credentials.json` или `certs/tls.key`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` с причиной блокировки доступа к чувствительному файлу

### Requirement: Quote-aware классификация read-only shell-команд в фазах spec и review

Функция `isReadOnlyShellCommand` в `internal/harness` MUST классифицировать shell-команду через quote-aware разбиение на сегменты (`splitReadOnlyShellSegments`), токенизацию (`tokenizeReadOnlySegment`) и проверку каждого сегмента по строгому allowlist (`isReadOnlySegmentTokens`) без предварительного отклонения сырой строки регулярными выражениями `reMutatingCmd` или `reLeaseMutatingExtra`. При этом `isReadOnlyShellCommand` MUST сохранять fail-closed отклонение для пустых команд, ANSI-C quoting (`$'`), деструктивных шаблонов (`reDestructiveCmd`), чтения учетных данных (`reCredReadCmd` и аргументов, ссылающихся на чувствительные файлы `isSensitiveFile`), подстановок команд (`` `...` ``, `$(...)`), subshell `(...)`, произвольных перенаправлений вывода (кроме `2>&1`, `>/dev/null`, `2>/dev/null`) и незакрытых кавычек. В методе `PolicyEngine.Evaluate` для фаз `spec` и `review` проверка shell-команд MUST действовать как fail-closed allowlist: любая shell-команда, для которой `!(pureCtxAgent || readOnlyShell)`, MUST отклоняться с `DecisionDeny` независимо от совпадения с `reMutatingCmd`, а для классификации мутирующих shell-команд в `policy.go` и `policy_paths.go` SHALL использоваться `isShellCommandMutatingFast`. Защита `reCredReadCmd` MUST охватывать утилиты `cat`, `less`, `head`, `tail`, `grep`, `sed`, `rg`, `cut`, `awk`, `base64`, `strings` и шаблоны чувствительных файлов `.env`, `id_rsa`, `id_ed25519`, `*.pem`, `*.key`, `credentials.json`.

#### Scenario: Read-only поиск с упоминанием мутирующих команд в аргументах разрешен в spec и review
- **GIVEN** активная SDD-сессия в фазе `spec` или `review`
- **WHEN** агент вызывает shell-инструмент с командой `grep -n "git commit" internal/harness/policy.go`, `rg "mkdir" internal/` или `git log --grep="touch" -n 5`
- **THEN** `isReadOnlyShellCommand` возвращает `true` и `PolicyEngine.Evaluate` возвращает `DecisionAllow`

#### Scenario: Пайплайн read-only команд с безопасным перенаправлением разрешен
- **GIVEN** активная SDD-сессия в фазе `review`
- **WHEN** агент вызывает shell-инструмент с командой `grep -rn "mv " internal/ 2>/dev/null | head -n 20`
- **THEN** `isReadOnlyShellCommand` возвращает `true` и `PolicyEngine.Evaluate` возвращает `DecisionAllow`

#### Scenario: Не-allowlist shell-команды без совпадения с `reMutatingCmd` блокируются fail-closed в spec и review
- **GIVEN** активная SDD-сессия в фазе `spec` или `review`
- **WHEN** агент вызывает shell-инструмент с командой `python3 -c "open('x','w').write('1')"`, `gofmt -w a.go`, `curl https://example.com`, `echo x>out.txt`, `unlink a.go` или `grep "foo a.go` (незакрытая кавычка)
- **THEN** `isReadOnlyShellCommand` возвращает `false` и `PolicyEngine.Evaluate` возвращает `DecisionDeny`

#### Scenario: Реальные мутирующие команды и смешанные цепочки блокируются в spec и review
- **GIVEN** активная SDD-сессия в фазе `spec` или `review`
- **WHEN** агент вызывает shell-инструмент с командой `rm tmp.txt`, `git commit -m "wip"` или `grep "foo" a.go && rm b.go`
- **THEN** `isReadOnlyShellCommand` возвращает `false` и `PolicyEngine.Evaluate` возвращает `DecisionDeny`

#### Scenario: Чтение секретов через `rg`, `cut`, `awk`, `base64`, `strings` и файлов `*.key`/`credentials.json` блокируется во всех фазах
- **GIVEN** активная SDD-сессия в фазе `spec`, `implement` или `review`
- **WHEN** агент вызывает shell-инструмент с командой `rg SECRET .env`, `cut -d= -f2 .env`, `awk '{print}' credentials.json`, `base64 server.key`, `strings tls.key` или `cat "cre""dentials.json"`
- **THEN** `isReadOnlyShellCommand` возвращает `false` и `PolicyEngine.Evaluate` возвращает `DecisionDeny`

## ADDED Requirements

### Requirement: Потокобезопасный value-snapshot `*SessionBinding` в обработчиках Engine

Все обработчики жизненного цикла и вспомогательные методы `Engine` (`handlePreTool`, `handlePostTool`, `handleStop`, `handleSessionStart`, `handleBeforeTurn`, функции `engine_guidance.go`, `CheckFileOverlapConflict` в `file_overlap.go` и `matchPendingMarkerOnDisk` в `engine.go`) MUST снимать value-snapshot читаемых скалярных полей `*SessionBinding` (включая `SpecSHA256`, `Phase`, `WorktreeRoot`, `PinnedSpecPath`, `SpecSlug`, `SpecApproved`, `SpecDrifted`, `Branch`, `RepoName`, `SessionID`, `ActorID`, `SpecID`, `MaxStopRetries`, `LastSeenSeq`) строго под `e.mu.Lock()` и MUST NOT читать поля указателя `*SessionBinding` после освобождения блокировки.

#### Scenario: Параллельные события хуков и обновления сессии выполняются без data race
- **GIVEN** экземпляр `Engine` с зарегистрированной сессией worktree и включенным детектором гонок `-race`
- **WHEN** конкурентные горутины одновременно вызывают `Engine.Handle` (`SessionStart`, `BeforeTurn`, `PreTool`, `PostTool`, `Stop`), `MarkContextDelta`, `SetDefaultActorID` и `CheckFileOverlapConflict`
- **THEN** все вызовы завершаются без обнаружения data race со стороны Go race detector и с согласованным состоянием сессии

#### Scenario: `matchPendingMarkerOnDisk` не читает поля сессии вне блокировки
- **GIVEN** активный `AuditSpool` и конкурентное обновление полей `*SessionBinding` под `e.mu.Lock()`
- **WHEN** параллельно вызывается `PostToolUse`, приводящий к `matchPendingMarkerOnDisk`
- **THEN** `SessionID` и `WorktreeRoot` снимаются под `e.mu.Lock()` до обращений к диску и детектор гонок `-race` не фиксирует нарушений

### Requirement: Санитизация причины сбоя Stop-gate в `audit_events` без утечки `r.Output`

При провале шагов проверки в `Engine.handleStop` (`internal/harness/engine_hooks.go`) локальный ответ агенту `hookwire.Response.Reason` SHALL сохранять усеченный вывод ошибки проверки для исправления кода, однако записываемое событие аудита `contracts.AuditEvent.Reason` (отправляемое в `AuditSpool`, `OnAudit` и `audit_events`) MUST NOT содержать сырой `r.Output` проверок (до 4 KiB) и MUST ограничиваться структурированной сводкой с именем упавшей проверки (`r.Name`), кодом выхода (`r.ExitCode`) и счетчиком попыток или срабатыванием circuit breaker.

#### Scenario: Сбой проверки на `Stop` не допускает попадания сырого `r.Output` в `audit_events`
- **GIVEN** worktree в фазе `implement` с шагом `.ctx/checks.json`, который завершается с кодом `1` и печатает в `stdout`/`stderr` чувствительный маркер `SENSITIVE_CHECK_OUTPUT_TOKEN_12345`
- **WHEN** `Engine.Handle` обрабатывает `EventStop` (как до, так и при достижении лимита `max_stop_retries`)
- **THEN** `hookwire.Response.Reason` возвращает локальную диагностику агенту, а записанное `contracts.AuditEvent.Reason` (в `OnAudit` и `AuditSpool`) содержит имя проверки и код выхода `exit 1`, но MUST NOT содержать строку `SENSITIVE_CHECK_OUTPUT_TOKEN_12345`

### Requirement: Разрешение симлинка исполняемого файла при автозапуске демона из `harness-hook`

Функция `defaultStartHookDaemon` в `cmd/ctx/hook_cmd.go` MUST разрешать путь текущего исполняемого файла `os.Executable()` через `filepath.EvalSymlinks` перед проверкой `filepath.Base(exe) != "harnessd"` и запуском фонового процесса `ctx daemon run --sock <sockPath>`, чтобы на macOS запуск через симлинк `harness-hook -> ctx` стартовал именно целевой бинарник `ctx`, а не повторно вызывал fast-path `harness-hook`.

#### Scenario: Автозапуск демона через симлинк `harness-hook -> ctx` резолвит реальный путь `ctx`
- **GIVEN** во временном каталоге создан исполняемый файл `ctx` и символическая ссылка `harness-hook -> ctx`
- **WHEN** разрешается команда автозапуска демона для пути симлинка `harness-hook` и сокета `<tmp>/daemon.sock`
- **THEN** итоговый исполняемый путь указывает на канонический бинарник `ctx` (а не `harness-hook`) с аргументами `["daemon", "run", "--sock", "<tmp>/daemon.sock"]`

#### Scenario: Неразрешимый или прямой путь `harnessd` обрабатывается без потери обратной совместимости
- **GIVEN** прямой путь к бинарнику `harnessd` или недоступный путь симлинка
- **WHEN** разрешается команда автозапуска демона
- **THEN** для `harnessd` аргументы остаются пустыми (совместимость `argv[0]`), а при ошибке `EvalSymlinks` используется исходный путь без паники

### Requirement: Детерминированность теста адресного пробуждения параллельных агентов

Тест `TestTargetedSessionWakeupForParallelAgents` в `internal/harness/wake_test.go` MUST NOT зависеть от истечения wall-clock интервала `rateLimit = 1ms` между шагом 1 (`conv-2`) и шагом 2 (`conv-2` + `dev-2`), гарантируя воспроизводимое прохождение при многократных последовательных запусках с `-race`.

#### Scenario: Многократный прогон `TestTargetedSessionWakeupForParallelAgents` не флакует на быстрых машинах
- **GIVEN** обновленный `TestTargetedSessionWakeupForParallelAgents` с детерминированной синхронизацией и изоляцией состояния `WakeRouter` между шагом 1 и шагом 2
- **WHEN** выполняется `go test -race -count=20 -run TestTargetedSessionWakeupForParallelAgents ./internal/harness/...`
- **THEN** все 20 итераций завершаются успешно с доставкой пробуждения `conv-2` на шаге 1 и паре (`conv-2`, `dev-2`) без `conv-1` на шаге 2
