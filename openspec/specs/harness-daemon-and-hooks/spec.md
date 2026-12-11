# Capability: harness-daemon-and-hooks

Локальный демон политик `ctx daemon` (`internal/harness`) перехватывает события жизненного цикла ИИ-агентов (`agy`, `codex`, `pi-go`) через Unix-сокет и протокол `internal/hookwire` только на стандартной библиотеке Go. Демон применяет CEL-политики фаз SDD, детерминированные ворота `Stop`, проактивное пробуждение агентов, fail-closed аудит с локальным буфером и надежный курсор восстановления SSE, опираясь на безопасные нативные операции Git и `merge-lock`.

## Requirements

### Requirement: Локальный Unix-сокет ctx daemon и адаптеры хуков только на stdlib

Пакеты `internal/hookwire` и `internal/adapters/{agy,codex,pigo}` MUST зависеть исключительно от стандартной библиотеки Go без внешних модулей, нормализуя нативные события `agy` (camelCase JSON), `codex` (snake_case JSON) и `pi-go` (`{"tool","data"}` / `{"event","data"}`) в единый протокол `hookwire.Request` / `hookwire.Response` поверх Unix-сокета `ctx daemon` с правами `0600`. Форматирование ответов SHALL сохранять нативную семантику каждого агента: `agy` получает camelCase JSON с кодом возврата `0` (`decision: "deny"/"continue"`, `terminationBehavior: "terminate"` при отказе `before_turn`, `injectSteps` для контекста и ошибок), а `codex` и `pi-go` получают код возврата `2` с причиной в `stderr` для `deny`, `continue` и `audit_unavailable` и код `0` с `hookSpecificOutput.additionalContext` (`codex`) или текстом в `stdout` (`pi-go`). Фоновые циклы `sseLoop` и `auditLoop` в `Daemon` SHALL использовать экспоненциальный backoff с ограниченным джиттером на базе `github.com/cenkalti/backoff/v5` (`500ms..15s` для SSE и `2s..30s` для аудита) со сбросом после успешной операции.

#### Scenario: Эквивалентные PreToolUse-запросы agy, codex и pi-go получают единый вердикт в нативном формате
- **GIVEN** запущенный `ctx daemon` и эквивалентные события `PreToolUse` от `agy`, `codex` и `pi-go` на запрещенную операцию
- **WHEN** каждый запрос проходит через соответствующий адаптер и `Engine.Handle`
- **THEN** движок выносит идентичное решение `DecisionDeny`, `agy` получает JSON `{"decision":"deny",...}` с кодом выхода `0`, а `codex` и `pi-go` получают код выхода `2` и причину в `stderr`

#### Scenario: Адаптеры и hookwire не импортируют внешние зависимости
- **GIVEN** дерево импортов пакетов `internal/hookwire`, `internal/adapters/agy`, `internal/adapters/codex` и `internal/adapters/pigo`
- **WHEN** выполняется архитектурная проверка зависимостей (`ctx agent arch check` или `go list`)
- **THEN** список транзитивных зависимостей этих пакетов содержит только стандартную библиотеку Go и `internal/hookwire`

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

### Requirement: Контракт ведения SDD, контроль локального спека и доказательства PostToolUse

На `SessionStart` и `BeforeTurn` `Engine` SHALL инжектировать ограниченный по размеру (не более 1800 байт) блок состояния SDD (ветка, чистота Git, фаза, статус спецификации, активные изменения, связанные worktree и следующий шаг) или компактный якорь при неизменном отпечатке состояния, а также накопленные L0-уведомления. На `BeforeTurn` движок MUST блокировать ходы при обнаружении секретов в промпте (fail-closed) или при отсутствии утвержденной спецификации в фазе `implement`, а при изменении локальных файлов `openspec/changes/<slug>/specs/*/spec.md` относительно закрепленного `SpecSHA256` SHALL внедрять предупреждение `LOCAL SPEC CHANGED` с инструкцией `ctx agent spec repin`. На `PostToolUse` для записывающих инструментов движок SHALL вычислять `O_NOFOLLOW` SHA-256 записанного регулярного файла внутри worktree с жестким лимитом 32 МиБ (`CaptureFileEvidence`) и регистрировать измененные пути.

#### Scenario: Изменение локальной спецификации в фазе implement обнаруживается на BeforeTurn
- **GIVEN** сессия в фазе `implement` с закрепленным локальным изменением `demo` и его исходным `SpecSHA256`
- **WHEN** файл `openspec/changes/demo/specs/demo/spec.md` изменен на диске без выполнения `ctx agent spec repin`, и поступает `BeforeTurn`
- **THEN** `Engine` инжектирует предупреждение `LOCAL SPEC CHANGED` с указанием переприкрепить спецификацию

#### Scenario: CaptureFileEvidence безопасно хеширует файл с O_NOFOLLOW и отклоняет симлинки
- **GIVEN** обычный файл размером менее 32 МиБ и символическая ссылка внутри worktree
- **WHEN** после `PostToolUse` вызывается `CaptureFileEvidence` для обоих путей
- **THEN** для регулярного файла возвращается канонический относительный путь и SHA-256, а для симлинка возвращается ошибка (fail-closed)

### Requirement: Детерминированные ворота Stop (OpenSpec validate, go vet, проверки и C3-границы)

В фазе `spec` обработчик `Engine.handleStop` SHALL выполнять `openspec.ValidateAllActive` и при ошибках возвращать `DecisionContinue` до достижения лимита повторов (`max_stop_retries`, по умолчанию 3), однако в неуправляемых каталогах без `SpecSlug`, `.ctx/session.json`, `openspec/config.yaml` и `openspec/changes` MUST пропускать валидацию и возвращать `DecisionAllow` со статусом `unmanaged_workspace`. В фазе `implement` `handleStop` MUST проверять реальное состояние Git (`InspectGit`), убеждаться в отсутствии дрейфа спецификации и незакрепленных локальных правок спека, последовательно выполнять шаги `.harness/checks.json` (например, `go vet ./...` и `go test ./...`) и при наличии `openspec/architecture.yaml` проверку `arch_fitness`. При провале проверки ниже лимита `max_stop_retries` `handleStop` MUST возвращать `DecisionContinue` с усеченным выводом ошибки, при достижении предохранителя возвращать `DecisionAllow` со статусом `checks_failed_limit_reached`, а при полном успехе записывать `.ctx/admission.json` и отправлять `POST /api/v1/admissions`.

#### Scenario: Провал go vet в фазе implement заставляет продолжить работу и срабатывает предохранитель
- **GIVEN** worktree в фазе `implement` с `.harness/checks.json`, содержащим шаг `go vet ./...` и `max_stop_retries = 3`, и сломанным Go-файлом
- **WHEN** поступают последовательные события `EventStop`
- **THEN** первые три попытки возвращают `DecisionContinue` с усеченным выводом `go vet`, а четвертая попытка останавливает цикл со статусом `checks_failed_limit_reached` без записи успешного `admission.json`

#### Scenario: Неуправляемый каталог без OpenSpec и SDD-сессии не блокируется на Stop
- **GIVEN** каталог без `.ctx/session.json`, `openspec/config.yaml` и `openspec/changes`
- **WHEN** `Engine.Handle` получает `EventStop` в фазе `spec`
- **THEN** возвращается `DecisionAllow` со статусом `unmanaged_workspace`

### Requirement: Проактивное пробуждение агентов через WakeRouter и WakeTarget

`WakeRouter` SHALL асинхронно и неблокирующе доставлять строго метаданные `WakeSignal` (`kind`, `event_seq`, `event_kind`, `entity_id`, `task_id`, `selected_ids`, `hint` -- без сырого текста сообщений, промптов, PII или секретов) зарегистрированным свободным сессиям `WakeTarget` через настроенные драйверы: `agy` HTTP (`daemon.wake.agy_url`), `codex resume` (`SDD_WAKE_CODEX_RESUME` / `daemon.wake.codex_resume` и `daemon.wake.codex_bin`) и пользовательский бинарник (`daemon.wake.command`). Дочерние процессы пробуждения MUST запускаться с очищенным окружением без чувствительных переменных (`*_TOKEN`, `*_SECRET`, `*_API_KEY`, `*_PASSWORD`, `*_PRIVATE_KEY`, `*_PAT`, `AUTHORIZATION`). `WakeRouter` MUST использовать ограниченные `expirable.LRU`-кэши (до 2048 записей) для монотонной дедупликации `(target, event_seq)` и rate-limiting (по умолчанию 3с), а также семафор параллелизма (не более 4 одновременных вызовов). При получении `peer_consult` или адресного `reply` занятая сессия (`IsBusy=true`) SHALL получать только L0-подсказку в `PendingNotices` без вызова `WakeRouter`, свободная (`IsBusy=false`) -- L0-подсказку и пробуждение, а исходная сессия (`author_session`) MUST исключаться.

#### Scenario: Свободная сессия Codex пробуждается с дедупликацией и очисткой секретных env
- **GIVEN** свободная сессия `codex` (`IsBusy=false`) и `WakeRouter` с включенным `CodexResumeEnabled` и установленным `CONTROL_PLANE_TOKEN` в окружении демона
- **WHEN** приходит событие `task_message.posted` (`seq=42`, `kind=consult`) для этой сессии, а затем его дубликат с тем же `seq=42`
- **THEN** драйвер пробуждения вызывается ровно один раз с zero-PII `WakeSignal` и без `CONTROL_PLANE_TOKEN` в окружении дочернего процесса, а повтор `seq=42` подавляется

#### Scenario: Занятая сессия получает L0-подсказку без вызова WakeRouter
- **GIVEN** активная занятая сессия (`IsBusy=true`) и настроенный `WakeRouter`
- **WHEN** для этой сессии приходит `peer_consult` от другой сессии того же актора
- **THEN** `WakeRouter` не вызывается, а однострочная L0-подсказка со ссылкой на `ctx agent mail list` инжектируется на следующем `BeforeTurn`

### Requirement: Локальный буфер аудита, маркеры pre-action и fail-closed разблокировка ctx unlock

`AuditSpool` (`<stateDir>/audit_spool/`, права `0700`) MUST хранить стабильный нижнерегистровый UUIDv4 `producer_id`, очередь отредактированных событий (`events/`), маркеры незавершенных действий (`markers/`) и штампы операторской сверки (`reconciled/`). Перед разрешением контролируемого инструмента `Engine` MUST надежно записать `PendingActionMarker` (коррелируя по `tool_call_id` или FIFO-очереди `(session_id, tool_name)` и поддерживая закрытие маркеров вложенных worktree на `PostToolUse`); сбой записи маркера MUST отклонять действие fail-closed. При запуске `ScanUnresolvedMarkers` MUST блокировать затронутые сессии (или все сессии глобально при нечитаемом/поврежденном каталоге маркеров) до операторской сверки через `ctx unlock` / `ctx audit reconcile`, которая записывает событие `audit.reconcile`, удаляет маркеры и снимает блокировку без обязательного перезапуска демона; чистые команды `ctx agent ...` (включая `ctx agent audit explain`) и оркестрационные инструменты субагентов остаются доступными. События в `events/` MUST удерживаться до получения точного подтверждения `audit.v1` по `(producer_id, event_id, payload_hash)`.

#### Scenario: Аварийное завершение после PreToolUse блокирует сессию до выполнения ctx unlock
- **GIVEN** `Engine` записал `PendingActionMarker` перед вызовом записывающего инструмента и демон перезапустился до поступления `PostToolUse`
- **WHEN** агент пытается выполнить новый инструмент на `PreToolUse`, а затем оператор выполняет `ctx unlock` (или `ctx audit reconcile`)
- **THEN** до разблокировки `PreToolUse` отклоняется со статусом `audit_unavailable`, а после операторской сверки маркер удаляется и запущенный `AuditSpool.CheckGateBlocked` снимает блокировку

#### Scenario: Сбой записи пост-аудита сообщает audit_unavailable и блокирует дальнейшие действия
- **GIVEN** инструмент уже выполнился, но `AuditSpool` недоступен для записи события `PostToolUse`
- **WHEN** обрабатывается `PostToolUse`
- **THEN** хук возвращает `audit_unavailable` без ложного утверждения об отмене действия и переводит сессию в fail-closed блокировку до операторской сверки

### Requirement: Надежный курсор восстановления SSE (recovery.v1)

`Daemon` MUST сохранять контрольную точку `sse_cursor.json` (`0600`, с полями `control_plane_url`, `epoch`, `cursor`, `recovery_pending`) и установленный снимок `recovery_snapshot.json` в `StateDir`, продвигая курсор строго после надежного и идемпотентного применения эффектов события. При получении от сервера явной ошибки протокола HTTP `409` (`replay_gap` или `stream_reset`) `Daemon` MUST остановить инкрементальное воспроизведение, загрузить все страницы авторитетного снимка `recovery.v1` в пределах действующей аренды (lease), атомарно установить полный снимок и перейти к воспроизведению с курсора снимка. Истечение аренды, неполный снимок или аварийное завершение во время установки MUST оставлять прежний курсор без продвижения, тогда как обычный числовой скачок `seq` внутри сохраненного окна истории SHALL обрабатываться по порядку без ложного запуска восстановления.

#### Scenario: Пробел воспроизведения 409 replay_gap запускает полную ресинхронизацию по снимку
- **GIVEN** сохраненный в `sse_cursor.json` курсор устарел за границу retention сервера, и сервер возвращает HTTP `409` с кодом `replay_gap`
- **WHEN** `Daemon` переподключается к потоку SSE
- **THEN** инкрементальная обработка останавливается, загружаются все страницы снимка `recovery.v1` под действующей арендой, состояние атомарно сохраняется в `recovery_snapshot.json`, и только после этого курсор продвигается к курсору снимка

#### Scenario: Аварийное завершение до записи курсора безопасно воспроизводит событие повторно
- **GIVEN** идемпотентный эффект события уже применен, но запись `sse_cursor.json` завершилась сбоем
- **WHEN** демон перезапускается с прежним курсором
- **THEN** событие повторно обрабатывается без дублирования логического состояния, после чего контрольная точка курсора успешно сохраняется

### Requirement: Нативный Git через os/exec, --no-optional-locks, merge-lock и жизненный цикл worktree

Пакет `internal/gitops` MUST выполнять все операции Git через нативный бинарник `git` с помощью `os/exec` и явных срезов аргументов (без shell-интерполяции и без `go-git` для worktree или `merge-tree`). Все read-only команды (`status`, `diff`, `rev-parse`, `log`, `merge-tree`, `merge-base`, `show`, `ls-files`, `cat-file`, `worktree list` и read-only `branch`) MUST автоматически получать `--no-optional-locks` первым аргументом `git` и `GIT_OPTIONAL_LOCKS=0` в `cmd.Env`, чтобы прерванные проверки никогда не оставляли `.git/index.lock`, тогда как мутирующие команды (`add`, `commit`, `merge`, `checkout`, `worktree add/remove`, `branch -D`) MUST сохранять стандартную блокировку индекса. Кросс-worktree сериализация слияний MUST использовать `github.com/gofrs/flock` поверх `<git-common-dir>/sdd-merge.lock` (`AcquireRepoMergeLock`, таймаут по умолчанию 30с) и освобождать блокировку через `Unlock()` без удаления файла во избежание POSIX unlink-гонки. Операции жизненного цикла worktree (`PrepareWorktree`, `StartFeature`, `UpdateWorktreePhaseWithSpec`, `SyncWorktreeContext`, `FinishFeature`) SHALL хранить привязку сессии в `.ctx/session.json` (`0600`, добавляя `.ctx/` в `.git/info/exclude`), материализовать контекст и запрещать удаление главного или незакоммиченного worktree без явного разрешения.

#### Scenario: Read-only git отключает опциональные блокировки, а мутирующие команды сохраняют их
- **GIVEN** вызовы `gitops.PrepareCommand` для `status --porcelain`, `rev-parse HEAD` и мутирующих `commit -m "x"`, `worktree add`
- **WHEN** формируются структуры `*exec.Cmd`
- **THEN** для read-only команд `cmd.Args[1] == "--no-optional-locks"` и в `cmd.Env` присутствует `GIT_OPTIONAL_LOCKS=0`, а для мутирующих команд флаг `--no-optional-locks` и принудительный `GIT_OPTIONAL_LOCKS=0` не добавляются

#### Scenario: Кросс-worktree merge-lock сериализует параллельные слияния без удаления lock-файла
- **GIVEN** два связанных worktree одного репозитория с общим `<git-common-dir>`
- **WHEN** первый worktree удерживает `AcquireRepoMergeLock`, второй пытается получить блокировку с коротким таймаутом, а затем первый вызывает `Release()`
- **THEN** второй worktree получает ошибку ожидания блокировки, после `Release()` файл `<git-common-dir>/sdd-merge.lock` остается на диске (без unlink-гонки), и последующий вызов `AcquireRepoMergeLock` немедленно успешен

### Requirement: Daemon-Driven Wakeup for ActionPage Decisions

The harness daemon MUST persist unread human `ActionPage` verdicts in session state when received via `action_page.responded` events or registered via `RecordPageDecision`, inject them into the next hook response's `InjectContext` (`additionalContext`), and mark them delivered so they are not repeated on subsequent hook calls.

#### Scenario: Unread ActionPage decision is delivered once on next hook call

- **GIVEN** an active session registered in the harness engine
- **WHEN** a human verdict is registered via `RecordPageDecision` (or an `action_page.responded` event is applied)
- **AND** the agent invokes the next hook (such as `PreTool`, `PostTool`, or `BeforeTurn`)
- **THEN** the hook response includes the sanitized `ActionPage` verdict in `InjectContext`
- **AND** a subsequent hook call does not include the already-delivered verdict

### Requirement: First-Class Local Mode for Harness Daemon

The harness daemon MUST support an explicit local mode (`DaemonConfig.LocalMode == true` or `DaemonConfig.Mode == "local"`) in which it serves local policy gates over its Unix socket without attempting to connect to CTX Hub SSE or remote Hub APIs and without emitting Hub-unavailability warnings.

#### Scenario: Local mode serves policy gates without connecting to CTX Hub

- **GIVEN** a `Daemon` configured with `LocalMode: true` (or `Mode: "local"`), even if `ControlPlaneURL` is set to an unreachable address
- **WHEN** the daemon starts and handles hook requests over its Unix socket
- **THEN** the daemon makes no outbound HTTP/SSE connections to CTX Hub
- **AND** no Hub-unavailability warnings are logged
- **AND** local policy gates (`PreTool`, `Health`) are evaluated normally

### Requirement: Асинхронная авто-регистрация и продление agent_lease в ctx hook через ctx daemon
При обработке событий хуков `SessionStart`, `PreToolUse` и `Stop` обработчик `ctx hook` / `harness.Engine` MUST асинхронно инициировать регистрацию, продление и освобождение `agent_lease` в CTX Hub через фоновый воркер `ctx daemon` без хардкода URL, токенов, путей или идентификаторов актора.

#### Scenario: Авто-регистрация agent_lease при SessionStart
- **GIVEN** запущен `ctx daemon` с настроенным адресом CTX Hub и токеном, а агент стартует сессию в git worktree
- **WHEN** в `ctx hook` поступает событие `SessionStart`
- **THEN** `ctx daemon` асинхронно отправляет запрос регистрации/upsert `agent_lease` с динамически вычисленными `worktree_key`, `actor_id`, `agent_kind`, `session_id`, `task_id` и `phase`
- **AND** ответ хука `SessionStart` возвращается без ожидания сетевого ответа CTX Hub

#### Scenario: Троттлированное продление agent_lease при PreToolUse
- **GIVEN** для пары `(worktree_key, session_id)` уже зарегистрирован активный `agent_lease`
- **WHEN** в `ctx hook` поступает серия событий `PreToolUse` в течение одного рабочего хода
- **THEN** `ctx daemon` обновляет `activity_summary` и отправляет heartbeat-продление `agent_lease` асинхронно с коалесингом и соблюдением минимального интервала продления
- **AND** высокочастотные вызовы `PreToolUse` не создают шторм сетевых запросов к CTX Hub

#### Scenario: Освобождение agent_lease при Stop
- **GIVEN** у сессии есть активный `agent_lease` в CTX Hub
- **WHEN** в `ctx hook` поступает событие `Stop`
- **THEN** `ctx daemon` асинхронно ставит в очередь освобождение (или перевод в `idle`) соответствующего `agent_lease`

### Requirement: Сохранение fast-path бюджета ctx hook менее 25 мс
Асинхронное управление `agent_lease` MUST NOT нарушать fast-path бюджет `ctx hook` (`<25 ms`) даже при медленном или недоступном CTX Hub.

#### Scenario: Быстрый ответ ctx hook при недоступном или медленном CTX Hub
- **GIVEN** сервер CTX Hub отвечает с задержкой 2 секунды или недоступен
- **WHEN** в `ctx hook` поступают события `SessionStart`, `PreToolUse` или `Stop`
- **THEN** `harness.Engine.Handle` ставит обновление lease в неблокирующую очередь и завершает обработку хука менее чем за 25 мс
- **AND** ошибка доставки lease в CTX Hub не приводит к падению или блокировке хука

### Requirement: Механическая подсказка ctx agent page wait после создания Action Page или Checkpoint
После успешного выполнения `ctx agent page create` или `ctx agent checkpoint create` (без флага `--wait`) система MUST механически выдавать подсказку `ctx agent page wait --id <uuid> --timeout 2h` с UUID созданной страницы в `PostToolUse` (и/или в текстовом выводе CLI).

#### Scenario: Подсказка в текстовом выводе CLI после ctx agent page create и checkpoint create
- **GIVEN** агент выполняет `ctx agent page create` или `ctx agent checkpoint create` без флага `--wait` и без `--json`
- **WHEN** CTX Hub успешно создает страницу с идентификатором `<uuid>`
- **THEN** вывод команды содержит подсказку `ctx agent page wait --id <uuid> --timeout 2h`

#### Scenario: Инъекция подсказки в PostToolUse после создания страницы
- **GIVEN** агент вызывает через shell-инструмент команду `ctx agent page create` или `ctx agent checkpoint create` без `--wait`
- **WHEN** в `harness.Engine` поступает событие `PostToolUse` с выводом, содержащим UUID созданной страницы `<uuid>`
- **THEN** `PostToolUse` добавляет в `InjectContext` подсказку `ctx agent page wait --id <uuid> --timeout 2h`

#### Scenario: Отсутствие лишней подсказки при --wait, ошибке или --json
- **GIVEN** агент вызывает `ctx agent checkpoint create --wait` или `ctx agent page create --json`, либо команда завершается с ошибкой
- **WHEN** завершается команда CLI или обрабатывается `PostToolUse`
- **THEN** формат `--json` остается валидным JSON без постороннего текста
- **AND** при `--wait` или ошибке подсказка `ctx agent page wait` не добавляется

### Requirement: Диагностика и исправление HTTP 403 при audit.v1 spool flush в ctx daemon
`ctx daemon` и `AuditSpool.FlushOnce` MUST корректно аутентифицировать и отправлять пакеты `audit.v1` в `POST /api/v1/audit/batches`, не допуская ложных `HTTP 403`, а при реальном отказе `HTTP 403` MUST возвращать и логировать структурированную диагностическую причину без утечки токенов, PII или сырых payload.

#### Scenario: Успешный spool flush audit.v1 с корректной аутентификацией и подтверждением
- **GIVEN** в локальном буфере `AuditSpool` накоплены записи аудита, а `ctx daemon` настроен на реальный endpoint `POST /api/v1/audit/batches` с валидным токеном участника/агента
- **WHEN** выполняется `AuditSpool.FlushOnce`
- **THEN** сервер принимает пакет с `HTTP 200` и возвращает точное подтверждение `audit.v1`
- **AND** подтвержденные файлы удаляются из локального буфера

#### Scenario: Структурированная диагностика при HTTP 403 без утечки секретов
- **GIVEN** сервер `POST /api/v1/audit/batches` отклоняет пакет с `HTTP 403` (например, роль `viewer`, чужой `actor_id` для `producer_id` или отозванный producer)
- **WHEN** выполняется `AuditSpool.FlushOnce` в `ctx daemon`
- **THEN** возвращаемая ошибка и лог содержат HTTP-статус `403`, санитизированную причину отказа из ответа сервера и `producer_id`
- **AND** неподтвержденные файлы сохраняются в буфере, а bearer-токен и сырые payload не попадают в логи

### Requirement: Герметичность тестов и интеграционная проверка audit.v1
Все автоматизированные тесты для авто-lease, подсказки `page wait` и интеграционный тест `audit.v1` spool flush MUST быть герметичными (`t.TempDir()`, `CTX_HOME`/`HOME`, локальный `httptest.NewServer`) и не обращаться к хостовым `~/.ctx` и `.worktrees/`.

#### Scenario: Герметичный запуск набора тестов
- **GIVEN** запускаются unit- и интеграционные тесты `internal/harness` и `cmd/ctx`
- **WHEN** выполняются тесты `go test -race`
- **THEN** все тесты проходят в изолированных временных каталогах без модификации хостового состояния

### Requirement: Fail-Closed Production Writes in SDD Repositories
`PolicyEngine.Evaluate` MUST deny write tool calls targeting non-test production files under `cmd/` or `internal/` when `EnforceSDDGate` is enabled or `openspec/config.yaml` is present in `WorktreeRoot`, unless the session is in `oneshot` mode or bound to `phase=implement` with a non-empty `SpecSHA256`.

#### Scenario: Production write without session in SDD repo is denied
- **WHEN** `WorktreeRoot` contains `openspec/config.yaml`
- **AND** a write tool targets `cmd/ctx/main.go` with empty phase and empty `SpecSHA256`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny`
- **AND** the denial reason instructs the agent to run `ctx agent start` and obtain `CHECKPOINT 1` approval

#### Scenario: Production write in implement phase with valid SpecSHA256 is allowed
- **WHEN** `WorktreeRoot` contains `openspec/config.yaml`
- **AND** a write tool targets `internal/harness/policy.go` with `Phase=implement` and a non-empty `SpecSHA256`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionAllow`

#### Scenario: Production write in oneshot mode is allowed
- **WHEN** `WorktreeRoot` contains `openspec/config.yaml`
- **AND** a write tool targets `cmd/ctx/main.go` with `Mode="oneshot"`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionAllow`

#### Scenario: Non-production write to openspec is allowed without implement binding
- **WHEN** `WorktreeRoot` contains `openspec/config.yaml`
- **AND** a write tool targets `openspec/changes/demo/proposal.md` with empty phase and empty `SpecSHA256`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionAllow`

### Requirement: Соответствие генерируемого `.agents/hooks.json` официальной схеме Antigravity CLI

Генераторы конфигурации хуков Antigravity CLI (`ctx init` в `internal/ctxclient/init_repo.go` и `WriteWorktreeHooks` в `internal/ctxclient/chat.go`) MUST формировать `.agents/hooks.json` в строгом соответствии с официальной спецификацией Antigravity CLI (`hooks.md`). Для tool-событий `PreToolUse` и `PostToolUse` каждый элемент массива MUST иметь Grouped-формат (`{"matcher": "*", "hooks": [{"type": "command", "command": "...", "timeout": <int>}]}`). Для lifecycle-событий `SessionStart`, `PreInvocation`, `PostInvocation` и `Stop` каждый элемент массива MUST иметь Flat-формат (`{"type": "command", "command": "...", "timeout": <int>}`) без обертки `matcher` и `hooks`. Повторный запуск `ctx init` SHALL автоматически обновлять существующий `.agents/hooks.json`, если его содержимое расходится с канонической схемой, и оставлять файл без изменений (`unchanged`), если схема уже актуальна.

#### Scenario: `ctx init` генерирует `.agents/hooks.json` с Grouped-форматом для tool-событий и Flat-форматом для lifecycle-событий
- **GIVEN** валидный Git-репозиторий без `.agents/hooks.json`
- **WHEN** выполняется `ctx init --dir <repo>`
- **THEN** создается `.agents/hooks.json` с объектом `"sdd-harness"` (`"enabled": true`)
- **AND** массивы `PreToolUse` и `PostToolUse` содержат элементы с `"matcher": "*"` и массивом `"hooks"`, где каждый обработчик имеет `"type": "command"`, непустой `"command"` и `"timeout" > 0`
- **AND** массивы `SessionStart`, `PreInvocation` и `Stop` содержат плоские объекты обработчиков (`"type": "command"`, `"command"`, `"timeout" > 0`) без ключей `"matcher"` и `"hooks"`

#### Scenario: `WriteWorktreeHooks` для `agy` формирует идентичную валидную схему `.agents/hooks.json`
- **GIVEN** временный каталог worktree с Git-репозиторием
- **WHEN** вызывается `WriteWorktreeHooks(workDir, "agy", hookBin, sockPath)`
- **THEN** записанный `.agents/hooks.json` проходит ту же проверку схемы: Grouped-формат для `PreToolUse`/`PostToolUse` и Flat-формат без `matcher`/`hooks` для `SessionStart`/`PreInvocation`/`Stop`

#### Scenario: Устаревший `.agents/hooks.json` с оберткой `matcher`/`hooks` на lifecycle-событиях обновляется при `ctx init`
- **GIVEN** Git-репозиторий с существующим `.agents/hooks.json`, в котором `SessionStart`, `PreInvocation` и `Stop` ошибочно обернуты в `{"matcher": "*", "hooks": [...]}`
- **WHEN** выполняется `ctx init --dir <repo>`
- **THEN** `.agents/hooks.json` перезаписывается валидной схемой (Flat для `SessionStart`/`PreInvocation`/`Stop`, Grouped для `PreToolUse`/`PostToolUse`)
- **AND** повторный запуск `ctx init --dir <repo>` возвращает для шага `agent_hooks` статус `unchanged`

#### Scenario: Валидатор схемы отклоняет нарушенный формат событий `hooks.json` (negative)
- **GIVEN** JSON-документ `.agents/hooks.json`, в котором `SessionStart` (или `PreInvocation`, `PostInvocation`, `Stop`) содержит обертку `matcher`/`hooks`, либо `PreToolUse` (или `PostToolUse`) записан в Flat-формате без `matcher`/`hooks`
- **WHEN** документ проверяется валидатором схемы Antigravity CLI `hooks.json`
- **THEN** валидация завершается ошибкой с указанием имени некорректного события

### Requirement: Modular Harness Policy Organization

The `internal/harness` policy engine SHALL separate core evaluation (`policy.go`), shell read-only allowlist/tokenization (`policy_shell.go`), and path/tool classification (`policy_paths.go`) while preserving identical fail-closed policy decisions.

#### Scenario: All existing harness policy and fail-closed tests pass unchanged
- **GIVEN** the decomposed `policy.go`, `policy_shell.go`, and `policy_paths.go` in `internal/harness/`
- **WHEN** `go test -race ./internal/harness/...` is executed
- **THEN** all policy, fail-closed, shell allowlist, and C3 scope tests pass with zero regressions.

### Requirement: Modular Harness Session Activity and Peer Presence Tracking

`internal/harness` SHALL isolate session ownership, busy-state transitions, and `peerPresence` LRU tracking into `engine_presence.go` while preserving identical concurrency safety and lease-dirty notifications.

#### Scenario: All existing harness engine and lease tests pass under -race
- **GIVEN** `Engine.Handle` delegating activity and presence updates to `engine_presence.go`
- **WHEN** `go test -race ./internal/harness/...` is executed
- **THEN** all engine, lease, peer presence, and race tests pass with zero regressions.

### Requirement: Git Worktree Boundary for Session Root Discovery

`findNearestSessionRoot` in `internal/harness` MUST stop walking upward at a `.git` worktree boundary (file or directory) and MUST NOT attach a worktree without `.ctx/session.json` to an unrelated ancestor directory's session file.

#### Scenario: Isolated worktree under ancestor with .ctx/session.json does not inherit ancestor session
- **GIVEN** a temporary parent directory containing `.ctx/session.json` and a nested git worktree directory containing `.git` without `.ctx/session.json`
- **WHEN** `findNearestSessionRoot` is called on a subdirectory inside the nested worktree
- **THEN** it returns `""` instead of the parent directory.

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

### Requirement: Go 1.26 Lint Compliance for Harness Shell Policy and Release Hardening Tests

`internal/harness/policy_shell.go`, `internal/harness/engine_race_test.go`, and `cmd/ctx/apply_test.go` MUST pass `golangci-lint` (`modernize`) with zero findings while preserving identical shell policy and concurrency test semantics.

#### Scenario: Full ctx agent check passes with zero golangci-lint modernize findings

- **GIVEN** the merged `main` branch containing release-hardening changes in `internal/harness` and `cmd/ctx`
- **WHEN** `ctx agent check --dir .` is executed
- **THEN** `go-vet`, `golangci-lint`, `go-test`, `arch_fitness`, and `arch-c3` SHALL all exit with code 0

### Requirement: Атомарный конкурентный захват локального worktree lease без data race и инверсии времени

При одновременных мутирующих вызовах `PreToolUse` к одному worktree `Engine.CheckAndClaimWorktreeLease` (`internal/harness/leases.go`) и `Engine.updateSessionActivityAndPresence` (`internal/harness/engine_presence.go`) MUST выполнять проверку конфликта владения, переход локального владельца и снятие текущей метки времени (`time.Now().UTC()`) строго внутри одной критической секции `Engine.mu.Lock()`, сохраняя монотонность `SessionBinding.LastActiveAt` (не допуская отката времени назад). Когда `N >= 2` конкурентных мутирующих вызовов `PreToolUse` с валидными `Agent` и `SessionID` поступают на свободный worktree либо на worktree с claim-ready локальным lease (`ctx-cli-*` или generic `agent` takeover), `Engine.Handle` MUST пропустить ровно одного претендента (`DecisionAllow`), атомарно закрепить локальное владение (`LastAgentKind`, `LastHookSessionID`, `IsBusy=true`, `LeaseReleased=false`) за победившей сессией, вызвать callback `OnLeaseDirty` для факта захвата и отклонить все остальные `N-1` вызовов в режиме fail-closed (`DecisionDeny`, `Status="lease_conflict"`) без утечки абсолютного пути ФС хоста. Для исключения гонок данных при параллельной работе `Engine.Handle` MUST читать `e.cb.AuditSpool` строго под `e.mu.Lock()` (согласованно с `Engine.SetAuditSpool`), а `Engine.SessionsSnapshot` MUST обнулять Engine-owned ссылочные поля (`LastHubSpecs`, `LastHubProposals`, `PendingNotices`, `PendingPageDecisions`, `AgentWrittenHashes`, `ObservedFileHashes`, `AgentWriteSeqs`) на возвращаемых копиях `SessionBinding`.

#### Scenario: Конкурентный захват свободного worktree пропускает ровно одного победителя и фиксирует владельца
- **GIVEN** свободный feature worktree в фазе `implement` с `.ctx/session.json` без активного локального владельца и настроенным `OnLeaseDirty`
- **WHEN** `N >= 2` параллельных агентских сессий (`agy`, `codex`, `pi-go`) с различными непустыми `SessionID` одновременно вызывают `Engine.Handle` с мутирующим `EventPreTool` (`edit_file`)
- **THEN** ровно один вызов возвращает `DecisionAllow`, остальные `N-1` вызовов возвращают `DecisionDeny` со статусом `lease_conflict` и подсказкой `ctx agent lease takeover --key` без пути ФС хоста
- **AND** `OnLeaseDirty` вызывается для факта захвата, а активным владельцем в `SessionsSnapshot` закрепляется именно победившая сессия
- **AND** повторный мутирующий вызов победителя возвращает `DecisionAllow`, а повторный вызов любого проигравшего возвращает `DecisionDeny` (`lease_conflict`)

#### Scenario: Конкурентный захват claim-ready CLI lease пропускает ровно одну реальную IDE-сессию
- **GIVEN** worktree в фазе `implement`, локальный владелец которого находится в claim-ready состоянии (`ctx-cli-*` либо generic `agent` takeover с worktree `SessionID`)
- **WHEN** 8 параллельных реальных IDE-сессий с уникальными `SessionID` одновременно выполняют мутирующий `EventPreTool`
- **THEN** ровно одна IDE-сессия перехватывает локальное владение и получает `DecisionAllow`, а остальные 7 сессий отклоняются с `DecisionDeny` (`lease_conflict`)

#### Scenario: Параллельные Handle, SessionsSnapshot, SetAuditSpool, SyncRemoteLeases и HandleRemoteLeaseEvent выполняются без data race
- **GIVEN** экземпляр `Engine` с активной сессией worktree и включенным детектором гонок `-race`
- **WHEN** конкурентные горутины одновременно вызывают `Engine.Handle` (`EventPreTool`), `SessionsSnapshot`, `SetAuditSpool`, `SyncRemoteLeases`, `HandleRemoteLeaseEvent` и атомарно обновляют `.ctx/session.json` на диске
- **THEN** все вызовы завершаются без предупреждений Go race detector и без паник, а копии из `SessionsSnapshot` не разделяют изменяемые map/slice с внутренним состоянием `Engine`

#### Scenario: Конкурентный запрос с пустым SessionID не захватывает lease и отклоняется fail-closed (negative)
- **GIVEN** worktree в фазе `implement`, в котором валидная сессия конкурирует с запросом `EventPreTool` с пустым `SessionID`
- **WHEN** валидная сессия захватывает worktree и поступает мутирующий `EventPreTool` с пустым `SessionID`
- **THEN** запрос с пустым `SessionID` никогда не закрепляет локальное владение и при активном владельце отклоняется fail-closed с `DecisionDeny` (`lease_conflict`)

#### Scenario: Активный удаленный lease другого актора блокирует всех локальных конкурентов (negative)
- **GIVEN** worktree в фазе `implement` без локального владельца и кэшированный через `SyncRemoteLeases` активный неистекший удаленный lease другого актора (`dev-2`) для этого `worktree_key`
- **WHEN** 8 локальных агентских сессий актора `dev-1` одновременно вызывают `Engine.Handle` с мутирующим `EventPreTool`
- **THEN** все 8 вызовов отклоняются с `DecisionDeny` (`status="lease_conflict"`, 0 разрешений) и локальное владение не захватывается ни одной сессией

### Requirement: Детерминированная стресс-проверка конкурентного захвата lease под `-race`

Тест `TestConcurrentMutatingPreToolAutoClaimNoRace` и сопутствующие тесты конкурентного захвата lease в `internal/harness/leases_test.go` MUST быть полностью герметичными (`t.TempDir()`, без обращения к хостовому `~/.ctx` или рабочим `.worktrees/`), MUST NOT использовать `time.Sleep` для маскировки гонок и MUST выполнять многократные барьерно-синхронизированные раунды конкуренции, стабильно проходя серию повторных прогонов `go test -race -count=15` с проверкой пост-инвариантов владения.

#### Scenario: Многократный прогон TestConcurrentMutatingPreToolAutoClaimNoRace под -race стабильно проходит без гонок
- **GIVEN** усиленный многораундовый тест `TestConcurrentMutatingPreToolAutoClaimNoRace` в `internal/harness/leases_test.go`
- **WHEN** выполняется команда `go test -race -count=15 -run TestConcurrentMutatingPreToolAutoClaimNoRace ./internal/harness/...`
- **THEN** все 15 прогонов завершаются с кодом возврата `0`, без предупреждений data race и с выполнением инварианта `allows == 1 && conflicts == 1` на каждом раунде

#### Scenario: Повторный мутирующий вызов проигравшего конкурента отклоняется после завершения гонки (negative)
- **GIVEN** завершенный раунд `TestConcurrentMutatingPreToolAutoClaimNoRace`, в котором одна из двух сессий победила и захватила worktree
- **WHEN** проигравшая сессия немедленно выполняет повторный мутирующий вызов `EventPreTool` (`edit_file`)
- **THEN** движок стабильно возвращает `DecisionDeny` со статусом `lease_conflict` и не перезаписывает владельца worktree

### Requirement: Fail-Closed Multi-File Write-Path Extraction and C3 Scope Error Handling

In `internal/harness/policy_paths.go`, `extractWritePaths(toolName string, args map[string]any) []string` MUST extract every target path from single-path keys (`path`, `Path`, `file_path`, `TargetFile`, `filename`, `file`), slice arguments (`paths`, `files`), `apply_patch` directives (`*** Add File:`, `*** Update File:`, `*** Delete File:`, `*** Move to:`), and unified diff headers (`+++ b/`, `--- a/`, `+++`, `---`, excluding `/dev/null`) in deterministic deduplicated order. In `internal/harness/policy.go`, `PolicyEngine.Evaluate` MUST validate every extracted write path through `checkProtectedPathWrite`, `resolveInsideWorktree`, `EvaluateProductionWriteGuard`, `checkC3WriteScope`, `isSensitiveFile`, and compiled CEL rules (`review-no-write`, `spec-only-spec-paths`, `implement-freeze-approved-specs`, and extra rules), evaluating merge-conflict exemptions per path. When `isWrite == true` and `extractWritePaths` returns zero target paths, `PolicyEngine.Evaluate` MUST fail closed (`DecisionDeny`) whenever `phase != implement` or any path guard (SDD production gate, oversight protected-path guard, or C3 write-scope/freeze guard) is active. When `ResolveC3WriteScope` returns any error other than `os.ErrNotExist` (such as corrupt `openspec/architecture.yaml`), `PolicyEngine.Evaluate` MUST fail closed with `DecisionDeny` (`Status == StatusC3WriteScopeViolation`). In `internal/harness/file_overlap.go`, `Engine.CheckFileOverlapConflict` MUST inspect every extracted write path against active peer feature worktrees in the same repository group.

#### Scenario: Multi-file apply_patch touching a disallowed path is denied (negative)
- **GIVEN** an active session in `spec` phase (or in `implement` phase with a frozen `openspec/specs/` target or `credentials.json`)
- **WHEN** the agent invokes `apply_patch` whose payload edits an allowed file (`openspec/changes/demo/proposal.md`) and also includes `*** Update File: internal/harness/policy.go` or `*** Move to: openspec/specs/auth/spec.md`
- **THEN** `extractWritePaths` returns all target paths from the patch
- **AND** `PolicyEngine.Evaluate` returns `DecisionDeny` because at least one extracted target violates phase, oversight, sensitive-file, or CEL rules

#### Scenario: Multi-file unified diff and slice paths are checked for worktree boundary, C3 scope, and file overlap (negative)
- **GIVEN** an active session in `implement` phase with C3 write-scope limited to `internal/harness` and a peer feature worktree that already touched `internal/harness/engine.go`
- **WHEN** the agent invokes `patch` with a unified diff containing `+++ b/../outside.txt` or `+++ b/cmd/ctx/main.go`, or invokes a write tool with `paths: ["internal/harness/policy.go", "internal/harness/engine.go"]`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` on the worktree escape or C3 out-of-scope target
- **AND** `Engine.CheckFileOverlapConflict` returns a conflict for `internal/harness/engine.go` with logical peer metadata and no host absolute paths

#### Scenario: Write tool with zero extractable target paths fails closed when guards are active (negative)
- **GIVEN** a worktree in `spec` phase, or in `implement` phase with `openspec/config.yaml` (SDD gate), oversight protection, or C3 write-scope active
- **WHEN** the agent invokes `apply_patch` or `edit_file` with empty or unparseable arguments from which `extractWritePaths` extracts zero paths
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` instead of failing open

#### Scenario: Corrupt openspec/architecture.yaml causes C3 write-scope resolution to fail closed (negative)
- **GIVEN** a worktree in `implement` phase with a pinned spec and a syntactically corrupt `openspec/architecture.yaml`
- **WHEN** `PolicyEngine.Evaluate` evaluates a write tool call without pre-populated `AllowedWritePaths`
- **THEN** `ResolveC3WriteScope` returns a non-`os.ErrNotExist` error
- **AND** `PolicyEngine.Evaluate` returns `DecisionDeny` with `Status == "c3_write_scope_violation"` instead of silently ignoring the manifest error

#### Scenario: Valid multi-file apply_patch inside allowed scope passes policy and overlap checks
- **GIVEN** an active session in `implement` phase with valid `SpecSHA256`, C3 write-scope covering `internal/harness`, and no peer overlap
- **WHEN** the agent invokes `apply_patch` updating `internal/harness/policy.go` and `internal/harness/policy_paths.go`
- **THEN** `PolicyEngine.Evaluate` validates both paths and returns `DecisionAllow`
- **AND** `Engine.CheckFileOverlapConflict` returns no conflict

### Requirement: Wrapper-Flag-Aware Sensitive File Shell Read Detection

In `internal/harness/policy_shell.go`, a shared helper `skipShellWrappers(tokens []string) int` MUST advance past leading input redirections, environment assignments (`VAR=val`), and wrapper commands (`env`, `sudo`, `command`, `builtin`) together with their flags and flag arguments (including `env -i`, `env -u VAR`, `command --`, `sudo -n`, `sudo -u USER`, `builtin --`, and chained wrappers). `hasSensitiveFileShellRead` MUST invoke `skipShellWrappers` before classifying the target command so wrapper flags cannot bypass sensitive-file read blocks (`.env`, `.env.*` except `.env.example`, `credentials.json`, `*.key`, `*.pem`, `id_rsa`, `id_ed25519`).

#### Scenario: Sensitive file read behind shell wrappers with flags is denied (negative)
- **GIVEN** an active session in any SDD phase (`spec`, `implement`, or `review`)
- **WHEN** the agent invokes a shell tool with `env -i cat .env`, `env -u HOME rg SECRET credentials.json`, `sudo -n base64 server.key`, `command -- cat id_ed25519`, or `sudo -n env -i -u FOO command -- cat .env`
- **THEN** `skipShellWrappers` resolves the underlying command and `hasSensitiveFileShellRead` returns `true`
- **AND** `PolicyEngine.Evaluate` returns `DecisionDeny` blocking the sensitive-file read

#### Scenario: Benign read-only commands behind wrappers without sensitive targets are not misclassified
- **GIVEN** tokenized shell stages invoking `env -i cat README.md`, `env -u FOO grep -n main cmd/ctx/main.go`, or `command -- ls`
- **WHEN** `hasSensitiveFileShellRead` evaluates those commands
- **THEN** it returns `false` without false-positive sensitive-file blocks

### Requirement: Fail-Closed AuditSpool Reconciliation and Pending-Action Rollback Hygiene

In `internal/harness/audit_spool.go`, `AuditSpool.ReconcileAuditGap` MUST NOT clear `s.globalBlocked` when `sessionID != ""` if unresolved or corrupt markers still exist on disk (`s.hasUnresolvedMarkersLocked("") == true`). `ReconcileAuditGap` MUST propagate errors from `markersRoot.Remove` (other than `os.ErrNotExist`) and from persisting the reconciliation stamp (`os.MkdirAll`, `json.Marshal`, `writeFileDurable`) before clearing any in-memory block state (`s.globalBlocked`, `s.blockedSessions`, `s.blockedSince`, `s.startupMarkerBlocked`). `AuditSpool` MUST clear `s.startupMarkerBlocked` consistently whenever markers are reconciled globally or per session (including on global stamp recovery in `CheckGateBlocked`). `AuditSpool` MUST expose `RemovePendingMarker(actionID string) error` protected by `s.mu.Lock()` using `removeFileInDir(s.markersDir, actionID+".json")` and `syncDir(s.markersDir)` (treating `os.ErrNotExist` as non-fatal). In `internal/harness/engine.go`, `Engine` MUST roll back `EventPreTool` `EnqueueEvent` failures using `spool.RemovePendingMarker(markerActionID)` and `Engine.removePendingActionByID(sessID, markerActionID)` (never removing markers unlocked or popping an unrelated FIFO entry), and `Engine.popPendingForSessionLocked` MUST remove the matched `actionID` from both `pendingByCall` and `pendingByTool`.

#### Scenario: Session-scoped ReconcileAuditGap does not clear globalBlocked while corrupt or foreign markers remain (negative)
- **GIVEN** an `AuditSpool` that entered `globalBlocked == true` due to a corrupt marker file in `markers/` (or an unresolved marker for another session)
- **WHEN** `ReconcileAuditGap("sess-other", "operator-1", "partial reconcile")` is called for a specific session
- **THEN** `s.globalBlocked` remains `true` because `s.hasUnresolvedMarkersLocked("")` is still `true`
- **AND** `CheckGateBlocked("sess-other")` continues to return blocked fail-closed until a full global reconcile succeeds

#### Scenario: ReconcileAuditGap preserves fail-closed lock when marker removal or reconciliation stamp persistence fails (negative)
- **GIVEN** a blocked `AuditSpool` whose `markers/` entry cannot be removed or whose `reconciled/` stamp write fails (for example read-only directory permissions or path collision)
- **WHEN** `ReconcileAuditGap` is called
- **THEN** `ReconcileAuditGap` returns a non-nil error
- **AND** `s.globalBlocked` and `s.blockedSessions` remain intact so `CheckGateBlocked` continues denying gated actions

#### Scenario: Global ReconcileAuditGap clears markers, globalBlocked, and startupMarkerBlocked on success
- **GIVEN** an `AuditSpool` started with both valid and corrupt unresolved markers on disk (`globalBlocked == true` and populated `startupMarkerBlocked`)
- **WHEN** `ReconcileAuditGap("", "operator-1", "full operator unlock")` succeeds
- **THEN** all `.json` marker files (including corrupt ones) are removed from `markers/`, the global reconciliation stamp is durably written, and `globalBlocked`, `blockedSessions`, `blockedSince`, and `startupMarkerBlocked` are all cleared

#### Scenario: PreTool EnqueueEvent failure rolls back exact pending marker and in-memory entry without popping unrelated FIFO entries
- **GIVEN** an active session with an earlier pending action `action-1` queued for tool `edit_file` (empty `toolCallID`) and a second `EventPreTool` call for `edit_file` whose `WritePendingMarker` creates `action-2` but whose `EnqueueEvent` fails
- **WHEN** `Engine.Handle` rolls back the failed `EventPreTool` call
- **THEN** `spool.RemovePendingMarker("action-2")` removes only `action-2.json` under lock and syncs `markers/`
- **AND** `Engine.removePendingActionByID` removes only `action-2` from `pendingByCall` and `pendingByTool`, preserving `action-1` intact for its subsequent `PostToolUse`

#### Scenario: popPendingForSessionLocked cleans both pendingByCall and pendingByTool across call-ID and FIFO pops
- **GIVEN** an `Engine` with a pending action registered under both `pendingByCall` (`call-1 -> action-1`) and `pendingByTool` (`edit_file -> [action-1]`)
- **WHEN** `popPendingForSessionLocked` pops by `toolCallID == "call-1"` (even with `toolName == ""`) OR pops by `toolName == "edit_file"` with empty `toolCallID`
- **THEN** `action-1` is removed from BOTH `pendingByCall` and `pendingByTool` leaving no stale entries in either map
