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

### Requirement: Пробуждение по решениям ActionPage на стороне демона

Демон harness MUST сохранять непрочитанные вердикты человека по `ActionPage` в состоянии сессии при их получении через события `action_page.responded` или регистрации через `RecordPageDecision`, инжектировать их в `InjectContext` (`additionalContext`) следующего ответа хука и помечать доставленными, чтобы они не повторялись при последующих вызовах хуков.

#### Scenario: Непрочитанное решение ActionPage доставляется один раз при следующем вызове хука

- **GIVEN** активная сессия, зарегистрированная в движке harness
- **WHEN** вердикт человека регистрируется через `RecordPageDecision` (или применяется событие `action_page.responded`)
- **AND** агент вызывает следующий хук (например, `PreTool`, `PostTool` или `BeforeTurn`)
- **THEN** ответ хука включает санитизированный вердикт `ActionPage` в `InjectContext`
- **AND** последующий вызов хука не включает уже доставленный вердикт

### Requirement: Полноценный локальный режим демона harness

Демон harness MUST поддерживать явный локальный режим (`DaemonConfig.LocalMode == true` или `DaemonConfig.Mode == "local"`), в котором он обслуживает локальные ворота политик через свой Unix-сокет без попыток подключения к SSE CTX Hub или удаленным API Hub и без вывода предупреждений о недоступности Hub.

#### Scenario: Локальный режим обслуживает ворота политик без подключения к CTX Hub

- **GIVEN** экземпляр `Daemon`, настроенный с `LocalMode: true` (или `Mode: "local"`), даже если `ControlPlaneURL` указывает на недоступный адрес
- **WHEN** демон запускается и обрабатывает запросы хуков через свой Unix-сокет
- **THEN** демон не устанавливает исходящих HTTP/SSE-соединений с CTX Hub
- **AND** в лог не выводятся предупреждения о недоступности Hub
- **AND** локальные ворота политик (`PreTool`, `Health`) вычисляются штатно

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

### Requirement: Защита production-записи в режиме fail-closed в SDD-репозиториях
Метод `PolicyEngine.Evaluate` MUST отклонять вызовы записывающих инструментов, затрагивающие нетестовые production-файлы в каталогах `cmd/` или `internal/`, когда включен `EnforceSDDGate` или в `WorktreeRoot` присутствует `openspec/config.yaml`, если только сессия не находится в режиме `oneshot` или не привязана к `phase=implement` с непустым `SpecSHA256`.

#### Scenario: Запись в production-код без сессии в SDD-репозитории отклоняется
- **WHEN** `WorktreeRoot` содержит `openspec/config.yaml`
- **AND** записывающий инструмент нацелен на `cmd/ctx/main.go` при пустой фазе и пустом `SpecSHA256`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny`
- **AND** причина отказа инструктирует агента выполнить `ctx agent start` и получить утверждение `CHECKPOINT 1`

#### Scenario: Запись в production-код в фазе implement с валидным SpecSHA256 разрешается
- **WHEN** `WorktreeRoot` содержит `openspec/config.yaml`
- **AND** записывающий инструмент нацелен на `internal/harness/policy.go` при `Phase=implement` и непустом `SpecSHA256`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionAllow`

#### Scenario: Запись в production-код в режиме oneshot разрешается
- **WHEN** `WorktreeRoot` содержит `openspec/config.yaml`
- **AND** записывающий инструмент нацелен на `cmd/ctx/main.go` с `Mode="oneshot"`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionAllow`

#### Scenario: Не-production запись в openspec разрешается без привязки к implement
- **WHEN** `WorktreeRoot` содержит `openspec/config.yaml`
- **AND** записывающий инструмент нацелен на `openspec/changes/demo/proposal.md` при пустой фазе и пустом `SpecSHA256`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionAllow`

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

#### Scenario: Валидатор схемы отклоняет нарушенный формат событий `hooks.json` (негативный сценарий)
- **GIVEN** JSON-документ `.agents/hooks.json`, в котором `SessionStart` (или `PreInvocation`, `PostInvocation`, `Stop`) содержит обертку `matcher`/`hooks`, либо `PreToolUse` (или `PostToolUse`) записан в Flat-формате без `matcher`/`hooks`
- **WHEN** документ проверяется валидатором схемы Antigravity CLI `hooks.json`
- **THEN** валидация завершается ошибкой с указанием имени некорректного события

### Requirement: Модульная организация политик harness

Движок политик `internal/harness` SHALL разделять базовую оценку (`policy.go`), allowlist и токенизацию read-only shell-команд (`policy_shell.go`) и классификацию путей и инструментов (`policy_paths.go`), сохраняя идентичные fail-closed решения политик.

#### Scenario: Все существующие тесты политик harness и fail-closed проходят без изменений
- **GIVEN** декомпозированные файлы `policy.go`, `policy_shell.go` и `policy_paths.go` в `internal/harness/`
- **WHEN** выполняется команда `go test -race ./internal/harness/...`
- **THEN** все тесты политик, fail-closed, shell allowlist и C3-области проходят без единой регрессии.

### Requirement: Модульное отслеживание активности сессий и присутствия коллег в harness

Пакет `internal/harness` SHALL изолировать владение сессиями, переходы состояния занятости и LRU-отслеживание `peerPresence` в файле `engine_presence.go`, сохраняя идентичную потокобезопасность и уведомления об изменении lease.

#### Scenario: Все существующие тесты движка harness и lease проходят под -race
- **GIVEN** метод `Engine.Handle` делегирует обновления активности и присутствия в `engine_presence.go`
- **WHEN** выполняется команда `go test -race ./internal/harness/...`
- **THEN** все тесты движка, lease, присутствия коллег и гонок проходят без единой регрессии.

### Requirement: Граница git worktree при поиске корня сессии

Функция `findNearestSessionRoot` в `internal/harness` MUST останавливать обход вверх по дереву каталогов на границе git worktree `.git` (файл или каталог) и MUST NOT привязывать worktree без `.ctx/session.json` к файлу сессии несвязанного родительского каталога.

#### Scenario: Изолированный worktree под родительским каталогом с .ctx/session.json не наследует родительскую сессию
- **GIVEN** временный родительский каталог с `.ctx/session.json` и вложенный каталог git worktree, содержащий `.git` без `.ctx/session.json`
- **WHEN** функция `findNearestSessionRoot` вызывается для подкаталога внутри вложенного worktree
- **THEN** она возвращает `""` вместо родительского каталога.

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

### Requirement: Соответствие линтеру Go 1.26 для shell-политик harness и тестов релизного укрепления

Файлы `internal/harness/policy_shell.go`, `internal/harness/engine_race_test.go` и `cmd/ctx/apply_test.go` MUST проходить проверку `golangci-lint` (`modernize`) с нулевым числом замечаний, сохраняя идентичную семантику shell-политик и тестов конкурентности.

#### Scenario: Полная проверка ctx agent check проходит с нулевым числом замечаний golangci-lint modernize

- **GIVEN** объединенная ветка `main`, содержащая изменения релизного укрепления в `internal/harness` и `cmd/ctx`
- **WHEN** выполняется команда `ctx agent check --dir .`
- **THEN** проверки `go-vet`, `golangci-lint`, `go-test`, `arch_fitness` и `arch-c3` SHALL завершаться с кодом `0`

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

#### Scenario: Конкурентный запрос с пустым SessionID не захватывает lease и отклоняется fail-closed (негативный сценарий)
- **GIVEN** worktree в фазе `implement`, в котором валидная сессия конкурирует с запросом `EventPreTool` с пустым `SessionID`
- **WHEN** валидная сессия захватывает worktree и поступает мутирующий `EventPreTool` с пустым `SessionID`
- **THEN** запрос с пустым `SessionID` никогда не закрепляет локальное владение и при активном владельце отклоняется fail-closed с `DecisionDeny` (`lease_conflict`)

#### Scenario: Активный удаленный lease другого актора блокирует всех локальных конкурентов (негативный сценарий)
- **GIVEN** worktree в фазе `implement` без локального владельца и кэшированный через `SyncRemoteLeases` активный неистекший удаленный lease другого актора (`dev-2`) для этого `worktree_key`
- **WHEN** 8 локальных агентских сессий актора `dev-1` одновременно вызывают `Engine.Handle` с мутирующим `EventPreTool`
- **THEN** все 8 вызовов отклоняются с `DecisionDeny` (`status="lease_conflict"`, 0 разрешений) и локальное владение не захватывается ни одной сессией

### Requirement: Детерминированная стресс-проверка конкурентного захвата lease под `-race`

Тест `TestConcurrentMutatingPreToolAutoClaimNoRace` и сопутствующие тесты конкурентного захвата lease в `internal/harness/leases_test.go` MUST быть полностью герметичными (`t.TempDir()`, без обращения к хостовому `~/.ctx` или рабочим `.worktrees/`), MUST NOT использовать `time.Sleep` для маскировки гонок и MUST выполнять многократные барьерно-синхронизированные раунды конкуренции, стабильно проходя серию повторных прогонов `go test -race -count=15` с проверкой пост-инвариантов владения.

#### Scenario: Многократный прогон TestConcurrentMutatingPreToolAutoClaimNoRace под -race стабильно проходит без гонок
- **GIVEN** усиленный многораундовый тест `TestConcurrentMutatingPreToolAutoClaimNoRace` в `internal/harness/leases_test.go`
- **WHEN** выполняется команда `go test -race -count=15 -run TestConcurrentMutatingPreToolAutoClaimNoRace ./internal/harness/...`
- **THEN** все 15 прогонов завершаются с кодом возврата `0`, без предупреждений data race и с выполнением инварианта `allows == 1 && conflicts == 1` на каждом раунде

#### Scenario: Повторный мутирующий вызов проигравшего конкурента отклоняется после завершения гонки (негативный сценарий)
- **GIVEN** завершенный раунд `TestConcurrentMutatingPreToolAutoClaimNoRace`, в котором одна из двух сессий победила и захватила worktree
- **WHEN** проигравшая сессия немедленно выполняет повторный мутирующий вызов `EventPreTool` (`edit_file`)
- **THEN** движок стабильно возвращает `DecisionDeny` со статусом `lease_conflict` и не перезаписывает владельца worktree

### Requirement: Fail-closed извлечение множественных путей записи и обработка ошибок области C3

В `internal/harness/policy_paths.go` функция `extractWritePaths(toolName string, args map[string]any) []string` MUST извлекать каждый целевой путь из ключей одиночного пути (`path`, `Path`, `file_path`, `TargetFile`, `filename`, `file`), аргументов-срезов (`paths`, `files`), директив `apply_patch` (`*** Add File:`, `*** Update File:`, `*** Delete File:`, `*** Move to:`) и заголовков unified diff (`+++ b/`, `--- a/`, `+++`, `---`, исключая `/dev/null`) в детерминированном дедуплицированном порядке. В `internal/harness/policy.go` метод `PolicyEngine.Evaluate` MUST проверять каждый извлеченный путь записи через `checkProtectedPathWrite`, `resolveInsideWorktree`, `EvaluateProductionWriteGuard`, `checkC3WriteScope`, `isSensitiveFile` и скомпилированные правила CEL (`review-no-write`, `spec-only-spec-paths`, `implement-freeze-approved-specs` и дополнительные правила), оценивая исключения конфликта слияния отдельно для каждого пути. Когда `isWrite == true` и `extractWritePaths` возвращает ноль целевых путей, `PolicyEngine.Evaluate` MUST работать в режиме fail-closed (`DecisionDeny`) всякий раз, когда `phase != implement` или активен любой защитник путей (SDD production gate, защита защищенных путей oversight или ограничение/заморозка области записи C3). Когда `ResolveC3WriteScope` возвращает любую ошибку, отличную от `os.ErrNotExist` (например, поврежденный `openspec/architecture.yaml`), `PolicyEngine.Evaluate` MUST отказывать в режиме fail-closed с `DecisionDeny` (`Status == StatusC3WriteScopeViolation`). В `internal/harness/file_overlap.go` метод `Engine.CheckFileOverlapConflict` MUST проверять каждый извлеченный путь записи на пересечение с активными соседними feature worktree в той же группе репозитория.

#### Scenario: Многофайловый apply_patch, затрагивающий запрещенный путь, отклоняется (негативный сценарий)
- **GIVEN** активная сессия в фазе `spec` (или в фазе `implement` с замороженным целевым путем в `openspec/specs/` или `credentials.json`)
- **WHEN** агент вызывает `apply_patch`, полезная нагрузка которого редактирует разрешенный файл (`openspec/changes/demo/proposal.md`), но также содержит `*** Update File: internal/harness/policy.go` или `*** Move to: openspec/specs/auth/spec.md`
- **THEN** `extractWritePaths` возвращает все целевые пути из патча
- **AND** `PolicyEngine.Evaluate` возвращает `DecisionDeny`, поскольку как минимум один извлеченный целевой путь нарушает правила фазы, oversight, чувствительных файлов или CEL

#### Scenario: Многофайловый unified diff и пути в срезах проверяются на границы worktree, область C3 и пересечение файлов (негативный сценарий)
- **GIVEN** активная сессия в фазе `implement` с областью записи C3, ограниченной `internal/harness`, и соседний feature worktree, который уже затронул `internal/harness/engine.go`
- **WHEN** агент вызывает `patch` с unified diff, содержащим `+++ b/../outside.txt` или `+++ b/cmd/ctx/main.go`, либо вызывает записывающий инструмент с `paths: ["internal/harness/policy.go", "internal/harness/engine.go"]`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` при выходе за границы worktree или за пределы области C3
- **AND** `Engine.CheckFileOverlapConflict` возвращает конфликт для `internal/harness/engine.go` с логическими метаданными соседнего worktree без абсолютных путей хоста

#### Scenario: Записывающий инструмент с нулем извлекаемых целевых путей отклоняется fail-closed при активных защитах (негативный сценарий)
- **GIVEN** worktree в фазе `spec` или в фазе `implement` с активным `openspec/config.yaml` (SDD gate), защитой oversight или областью записи C3
- **WHEN** агент вызывает `apply_patch` или `edit_file` с пустыми или неразбираемыми аргументами, из которых `extractWritePaths` извлекает ноль путей
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` вместо пропуска fail-open

#### Scenario: Поврежденный openspec/architecture.yaml приводит к fail-closed отказу при разрешении области записи C3 (негативный сценарий)
- **GIVEN** worktree в фазе `implement` с закрепленной спецификацией и синтаксически поврежденным `openspec/architecture.yaml`
- **WHEN** `PolicyEngine.Evaluate` проверяет вызов записывающего инструмента без предварительно заполненного `AllowedWritePaths`
- **THEN** `ResolveC3WriteScope` возвращает ошибку, отличную от `os.ErrNotExist`
- **AND** `PolicyEngine.Evaluate` возвращает `DecisionDeny` со статусом `Status == "c3_write_scope_violation"` вместо молчаливого игнорирования ошибки манифеста

#### Scenario: Валидный многофайловый apply_patch внутри разрешенной области проходит проверки политик и пересечений
- **GIVEN** активная сессия в фазе `implement` с валидным `SpecSHA256`, областью записи C3, покрывающей `internal/harness`, и отсутствием пересечений с соседями
- **WHEN** агент вызывает `apply_patch`, обновляющий `internal/harness/policy.go` и `internal/harness/policy_paths.go`
- **THEN** `PolicyEngine.Evaluate` проверяет оба пути и возвращает `DecisionAllow`
- **AND** `Engine.CheckFileOverlapConflict` не возвращает конфликта

### Requirement: Обнаружение shell-чтения чувствительных файлов с учетом флагов оберток

В `internal/harness/policy_shell.go` общая вспомогательная функция `skipShellWrappers(tokens []string) int` MUST пропускать ведущие перенаправления ввода, присваивания переменных окружения (`VAR=val`) и команды-обертки (`env`, `sudo`, `command`, `builtin`) вместе с их флагами и аргументами флагов (включая `env -i`, `env -u VAR`, `command --`, `sudo -n`, `sudo -u USER`, `builtin --` и цепочки оберток). Функция `hasSensitiveFileShellRead` MUST вызывать `skipShellWrappers` до классификации целевой команды, чтобы флаги оберток не могли обойти блокировку чтения чувствительных файлов (`.env`, `.env.*` кроме `.env.example`, `credentials.json`, `*.key`, `*.pem`, `id_rsa`, `id_ed25519`).

#### Scenario: Чтение чувствительного файла за shell-обертками с флагами отклоняется (негативный сценарий)
- **GIVEN** активная сессия в любой фазе SDD (`spec`, `implement` или `review`)
- **WHEN** агент вызывает shell-инструмент с командой `env -i cat .env`, `env -u HOME rg SECRET credentials.json`, `sudo -n base64 server.key`, `command -- cat id_ed25519` или `sudo -n env -i -u FOO command -- cat .env`
- **THEN** `skipShellWrappers` разрешает базовую команду, а `hasSensitiveFileShellRead` возвращает `true`
- **AND** `PolicyEngine.Evaluate` возвращает `DecisionDeny`, блокируя чтение чувствительного файла

#### Scenario: Безопасные read-only команды за обертками без чувствительных целей не классифицируются ошибочно
- **GIVEN** токенизированные этапы shell, вызывающие `env -i cat README.md`, `env -u FOO grep -n main cmd/ctx/main.go` или `command -- ls`
- **WHEN** `hasSensitiveFileShellRead` оценивает эти команды
- **THEN** функция возвращает `false` без ложноположительных блокировок чувствительных файлов

### Requirement: Fail-closed сверка AuditSpool и гигиена отката незавершенных действий

В `internal/harness/audit_spool.go` метод `AuditSpool.ReconcileAuditGap` MUST NOT сбрасывать `s.globalBlocked` при `sessionID != ""`, если на диске все еще присутствуют неразрешенные или поврежденные маркеры (`s.hasUnresolvedMarkersLocked("") == true`). Метод `ReconcileAuditGap` MUST пробрасывать ошибки от `markersRoot.Remove` (отличные от `os.ErrNotExist`) и от сохранения штампа сверки (`os.MkdirAll`, `json.Marshal`, `writeFileDurable`) до сброса любого состояния блокировки в памяти (`s.globalBlocked`, `s.blockedSessions`, `s.blockedSince`, `s.startupMarkerBlocked`). `AuditSpool` MUST согласованно очищать `s.startupMarkerBlocked` всякий раз, когда маркеры сверяются глобально или по сессии (включая восстановление по глобальному штампу в `CheckGateBlocked`). `AuditSpool` MUST предоставлять метод `RemovePendingMarker(actionID string) error`, защищенный `s.mu.Lock()`, с использованием `removeFileInDir(s.markersDir, actionID+".json")` и `syncDir(s.markersDir)` (рассматривая `os.ErrNotExist` как нефатальную ошибку). В `internal/harness/engine.go` движок `Engine` MUST откатывать сбои `EnqueueEvent` на `EventPreTool` через `spool.RemovePendingMarker(markerActionID)` и `Engine.removePendingActionByID(sessID, markerActionID)` (никогда не удаляя маркеры без блокировки и не извлекая несвязанную FIFO-запись), а `Engine.popPendingForSessionLocked` MUST удалять совпавший `actionID` из обеих карт `pendingByCall` и `pendingByTool`.

#### Scenario: Сверка ReconcileAuditGap в рамках сессии не сбрасывает globalBlocked при наличии поврежденных или чужих маркеров (негативный сценарий)
- **GIVEN** экземпляр `AuditSpool`, перешедший в состояние `globalBlocked == true` из-за поврежденного файла маркера в `markers/` (или неразрешенного маркера другой сессии)
- **WHEN** вызывается `ReconcileAuditGap("sess-other", "operator-1", "partial reconcile")` для конкретной сессии
- **THEN** `s.globalBlocked` остается `true`, поскольку `s.hasUnresolvedMarkersLocked("")` по-прежнему равно `true`
- **AND** `CheckGateBlocked("sess-other")` продолжает возвращать fail-closed блокировку до успешного выполнения полной глобальной сверки

#### Scenario: ReconcileAuditGap сохраняет fail-closed блокировку при сбое удаления маркера или записи штампа сверки (негативный сценарий)
- **GIVEN** заблокированный `AuditSpool`, чья запись в `markers/` не может быть удалена или запись штампа в `reconciled/` завершается сбоем (например, права каталога только для чтения или коллизия пути)
- **WHEN** вызывается `ReconcileAuditGap`
- **THEN** `ReconcileAuditGap` возвращает ненулевую ошибку
- **AND** `s.globalBlocked` и `s.blockedSessions` остаются без изменений, так что `CheckGateBlocked` продолжает отклонять защищенные действия

#### Scenario: Глобальный ReconcileAuditGap при успехе очищает маркеры, globalBlocked и startupMarkerBlocked
- **GIVEN** экземпляр `AuditSpool`, запущенный как с валидными, так и с поврежденными неразрешенными маркерами на диске (`globalBlocked == true` и заполненная `startupMarkerBlocked`)
- **WHEN** вызов `ReconcileAuditGap("", "operator-1", "full operator unlock")` завершается успешно
- **THEN** все файлы маркеров `.json` (включая поврежденные) удаляются из `markers/`, глобальный штамп сверки надежно записывается на диск, а `globalBlocked`, `blockedSessions`, `blockedSince` и `startupMarkerBlocked` полностью очищаются

#### Scenario: Сбой EnqueueEvent на PreTool откатывает точный маркер ожидания и запись в памяти без извлечения несвязанных FIFO-записей
- **GIVEN** активная сессия с более ранним ожидающим действием `action-1` в очереди для инструмента `edit_file` (пустой `toolCallID`) и второй вызов `EventPreTool` для `edit_file`, в котором `WritePendingMarker` создает `action-2`, но `EnqueueEvent` завершается сбоем
- **WHEN** `Engine.Handle` откатывает неудавшийся вызов `EventPreTool`
- **THEN** `spool.RemovePendingMarker("action-2")` удаляет под блокировкой только `action-2.json` и синхронизирует `markers/`
- **AND** `Engine.removePendingActionByID` удаляет только `action-2` из `pendingByCall` и `pendingByTool`, сохраняя `action-1` нетронутым для последующего `PostToolUse`

#### Scenario: popPendingForSessionLocked очищает обе карты pendingByCall и pendingByTool при извлечении по call-ID и FIFO
- **GIVEN** экземпляр `Engine` с ожидающим действием, зарегистрированным одновременно в `pendingByCall` (`call-1 -> action-1`) и `pendingByTool` (`edit_file -> [action-1]`)
- **WHEN** `popPendingForSessionLocked` извлекает запись по `toolCallID == "call-1"` (даже при `toolName == ""`) ИЛИ по `toolName == "edit_file"` при пустом `toolCallID`
- **THEN** `action-1` удаляется из ОБЕИХ карт `pendingByCall` и `pendingByTool`, не оставляя устаревших записей ни в одной из карт
