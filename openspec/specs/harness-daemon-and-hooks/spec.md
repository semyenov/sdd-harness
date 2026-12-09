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

`PolicyEngine` MUST компилировать и вычислять правила `cel-go` для трех фаз SDD (`spec`, `implement`, `review`): `review-no-write` (строгий режим только чтения в `review`), `spec-only-spec-paths` (разрешает запись в `spec` только в `openspec/`, `specs/` или `docs/`) и `implement-freeze-approved-specs` (запрещает изменять `openspec/specs/` и закрепленный `pinned_spec_path` в `implement`, допуская исключение только для активных файлов конфликта слияния вне фазы `review`). Проверка путей MUST разрешать символические ссылки через `filepath.EvalSymlinks` (включая несуществующие конечные файлы) для блокировки выхода за корень worktree и доступа к чувствительным файлам. `PolicyEngine` MUST блокировать деструктивные shell-команды, чтение учетных данных, попытки агента выполнить человеческие команды утверждения или сверки аудита (`ctx approve`, `reject`, `unlock`, `apply`, `spec approve`, `proposal approve|reject`, `audit reconcile`) и интерактивные TTY-команды (`ctx tui/helper/go/chat/start --open`), при этом разрешая одиночные чистые вызовы `ctx agent ...` без склейки, перенаправлений и подстановок оболочки. Для вложенных worktree `.worktrees/<name>` `Engine` MUST выбирать ближайший `.ctx/session.json`, проверять владение worktree (leases) и пересечения файлов без самоблокировки на собственных `ctx-cli-*` / `agent` takeover leases и поддерживать неисключительные presence-leases `<repo>/<branch>@<agent_kind>` для нескольких агентов на `main`.

#### Scenario: CEL-правила защищают границы фаз spec, implement и review
- **GIVEN** активные сессии в фазах `spec`, `implement` (с закрепленным `pinned_spec_path`) и `review`
- **WHEN** агент пытается записать файл в `internal/app.go` в фазе `spec`, отредактировать `openspec/specs/auth/spec.md` в фазе `implement` или записать любой файл в фазе `review`
- **THEN** `PolicyEngine.Evaluate` возвращает `DecisionDeny` с корректирующей инструкцией переключения фазы или оформления `openspec/changes/`

#### Scenario: Блокируются выход по симлинку за пределы worktree и обход человеческого утверждения
- **GIVEN** симлинк внутри worktree, указывающий на `/etc/passwd`, и shell-вызов `ctx spec approve demo --sha abc --rev 1`
- **WHEN** агент вызывает файловый инструмент по симлинку и shell-команду утверждения на `PreToolUse`
- **THEN** оба вызова отклоняются с `DecisionDeny` до выполнения инструмента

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
