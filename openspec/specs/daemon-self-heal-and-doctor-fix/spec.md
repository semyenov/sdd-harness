# Capability: daemon-self-heal-and-doctor-fix

## Requirements

### Requirement: Health-check RPC на Unix-сокете ctx daemon
Локальный демон `ctx daemon` MUST поддерживать легковесный read-only RPC-запрос `health` (`event="health"`) на своем Unix-сокете. Ответ MUST содержать версию бинарника демона, PID процесса, время работы (аптайм), статус SSE-подключения к Control Plane, число активных маркеров и ожидающих событий `audit_spool`, а также статистику доставки wake/уведомлений. Обработка `health` RPC MUST NOT записывать события в `audit_spool`, MUST NOT мутировать состояние сессий и MUST NOT включать сырые токены, PII или секреты.

#### Scenario: Запрос health RPC возвращает полную телеметрию демона
- **WHEN** клиент отправляет JSON-запрос `{"event":"health"}` на Unix-сокет работающего `ctx daemon`
- **THEN** демон возвращает `decision="allow"`, `status="ok"` и объект `health` с полями `version`, `pid`, `uptime_seconds`, `sse`, `audit_spool` и `wake`
- **AND** в `audit_spool` не появляется новых записей

#### Scenario: Отображение health RPC в ctx daemon status
- **WHEN** пользователь выполняет `ctx daemon status` (или `ctx daemon status --json`) при работающем демоне
- **THEN** команда опрашивает `health` RPC по Unix-сокету и выводит версию, PID, аптайм, статус SSE, состояние `audit_spool` и статистику wake

#### Scenario: Обнаружение расхождения версий в ctx doctor
- **WHEN** пользователь выполняет `ctx doctor` и версия работающего демона из `health` RPC отличается от версии бинарника `ctx` (при условии, что обе версии не пустые и не равны `dev`)
- **THEN** проверка `harnessd` завершается со статусом `warn`, указывает обе версии и предлагает выполнить `ctx doctor --fix`

### Requirement: Реальный перезапуск ctx daemon в ctx doctor --fix
Команда `ctx doctor --fix` MUST выполнять фактический перезапуск `ctx daemon`, если локальный сокет недоступен, `health` RPC не отвечает или версия работающего демона расходится с текущей версией бинарника `ctx`. После перезапуска команда MUST дождаться готовности нового процесса через `health` RPC перед формированием итогового отчета.

#### Scenario: Перезапуск недоступного демона через ctx doctor --fix
- **WHEN** `ctx daemon` не запущен (сокет отсутствует или недоступен) и пользователь выполняет `ctx doctor --fix`
- **THEN** `ctx doctor --fix` запускает `ctx daemon`, дожидается ответа `health` RPC и в итоговом отчете проверка `harnessd` имеет статус `ok`

#### Scenario: Перезапуск демона со старой версией после ctx upgrade
- **WHEN** `ctx daemon` отвечает на `health` RPC с версией, отличной от версии текущего бинарника `ctx`, и пользователь выполняет `ctx doctor --fix`
- **THEN** `ctx doctor --fix` останавливает старый процесс демона, запускает новый из текущего бинарника `ctx` и подтверждает совпадение версий через `health` RPC

### Requirement: Ограниченный по времени авто-перезапуск в ctx hook
При ошибке подключения к Unix-сокету демона `ctx hook` MUST выполнить не более 1 попытки запуска `ctx daemon` с ожиданием готовности сокета до `500 ms` и одним повторным IPC-вызовом. Если сокет не стал доступен за `500 ms` или повторный вызов завершился ошибкой, `ctx hook` MUST перейти в режим `fail-closed` (`deny`) для блокирующих событий (`pre_tool`, `before_turn`).

#### Scenario: Успешное самовосстановление ctx hook в пределах 500 ms
- **WHEN** `ctx hook --agent codex --event pre_tool` обнаруживает недоступный Unix-сокет, но запущенный в фоне `ctx daemon` открывает сокет быстрее `500 ms`
- **THEN** `ctx hook` повторяет IPC-запрос и возвращает решение от восстановленного демона без ложного `fail-closed`

#### Scenario: Переход в fail-closed при превышении бюджета ожидания 500 ms
- **WHEN** `ctx hook --agent pigo --event pre_tool` не может подключиться к сокету и после 1 попытки запуска сокет не становится доступен в течение `500 ms`
- **THEN** `ctx hook` возвращает `deny` с причиной `ctx daemon unavailable (fail-closed)` и не выполняет бесконечных повторов

### Requirement: Dry-run проверка хуков agy, codex и pigo в ctx doctor
Команда `ctx doctor` MUST выполнять dry-run проверку полного цикла обработки хуков (`ParseRequest` -> IPC к `ctx daemon` с `dry_run=true` -> `FormatResponse`) для всех трех диалектов (`agy`, `codex`, `pigo`) с замером латентности каждого диалекта относительно бюджета `<25 ms`. Выполнение dry-run MUST NOT мутировать состояние демона и MUST NOT писать в `audit_spool`.

#### Scenario: Все три диалекта проходят dry-run в пределах бюджета 25 ms
- **WHEN** пользователь выполняет `ctx doctor` при работающем `ctx daemon` и каждый из диалектов `agy`, `codex`, `pigo` завершает dry-run цикл быстрее `25 ms`
- **THEN** проверка `hooks_ipc` завершается со статусом `ok` и выводит измеренную латентность для `agy`, `codex` и `pigo`

#### Scenario: Превышение бюджета латентности 25 ms дает предупреждение
- **WHEN** при выполнении `ctx doctor` dry-run цикл любого из диалектов (`agy`, `codex` или `pigo`) занимает `25 ms` или более
- **THEN** проверка `hooks_ipc` завершается со статусом `warn` с указанием фактической латентности и порога `<25 ms`

#### Scenario: Ошибка IPC или адаптера при dry-run дает статус fail
- **WHEN** при выполнении `ctx doctor` демон доступен, но dry-run цикл для любого из диалектов завершается ошибкой парсинга, IPC или форматирования
- **THEN** проверка `hooks_ipc` завершается со статусом `fail` и указывает проблемный диалект

### Requirement: Блокировка единственного экземпляра сокета в `harness.Daemon.Start`
`harness.Daemon.Start` SHALL захватывать эксклюзивную неблокирующую рекомендательную блокировку (`flock` на файле `<SocketPath>.lock` с правами `0600` в Unix) до удаления `SocketPath`, привязки Unix-сокета или запуска фоновых циклов (`auditLoop`, `sseLoop`, `leaseLoop`). Если другой работающий демон удерживает блокировку, `Start` MUST немедленно завершиться ошибкой, оборачивающей `ErrDaemonAlreadyRunning`, без удаления или нарушения работы существующего сокета.

#### Scenario: Второй экземпляр демона немедленно завершается ошибкой без нарушения активного сокета
- **GIVEN** запущенный `harness.Daemon`, принимающий подключения на `<tmp>/daemon.sock`
- **WHEN** второй экземпляр `harness.Daemon` вызывает `Start` с тем же `SocketPath`
- **THEN** второй вызов `Start` возвращает ошибку, удовлетворяющую `errors.Is(err, harness.ErrDaemonAlreadyRunning)`
- **AND** Unix-сокет первого демона остается доступным и работоспособным

#### Scenario: Блокировка освобождается при корректном завершении, позволяя перезапуск
- **GIVEN** запущенный `harness.Daemon`, принимающий подключения на `<tmp>/daemon.sock`
- **WHEN** контекст первого демона отменяется и `Start` завершает работу
- **THEN** последующий вызов `harness.Daemon.Start` на том же `SocketPath` захватывает блокировку и запускается без ошибок

### Requirement: Однопоточное логирование через lumberjack при перенаправлении stdout демона в daemon.log
Когда `newDaemonLogger` в `cmd/ctx/daemon_cmd.go` инициализирует JSON-логгер `slog.Logger` для `ctx daemon`, он SHALL сравнивать `os.Stdout` и `ctxpaths.DaemonLogPath()` с помощью `os.Stat` и `os.SameFile`.
Если `os.Stdout` указывает на тот же базовый файл, что и `ctxpaths.DaemonLogPath()` (например, при запуске через LaunchAgent, `ctx doctor --fix`, `ctx hook` или `ctx chat`), `newDaemonLogger` MUST направлять вывод `slog` исключительно в ротатор `lumberjack.Logger` и MUST NOT оборачивать его в `io.MultiWriter(os.Stdout, rotator)`, предотвращая дублирование или перемешивание JSON-строк и утечку неротированного файлового дескриптора после ротации логов.
Когда `os.Stdout` указывает на другую цель (например, интерактивный терминал, pipe или stdout контейнера), `newDaemonLogger` SHALL продолжать писать одновременно в `os.Stdout` и `lumberjack.Logger` через `io.MultiWriter`.

#### Scenario: Перенаправленный в daemon.log stdout демона записывает каждую строку лога ровно один раз только через lumberjack
- **GIVEN** герметичный `CTX_HOME`, где файловый дескриптор `stdout` демона открыт на `ctxpaths.DaemonLogPath()`
- **WHEN** `newDaemonLogger` инициализирует логгер и записывает одну структурированную JSON-запись
- **THEN** `daemon.log` содержит ровно 1 JSON-строку для этой записи без дублирования и перемешивания
- **AND** запись идет исключительно через `lumberjack.Logger`, поэтому ротация логов не оставляет `stdout` пишущим в старый дескриптор

#### Scenario: Направленный в отдельный pipe или терминал stdout демона пишет и в stdout, и в daemon.log
- **GIVEN** герметичный `CTX_HOME`, где `stdout` является отдельным файлом или pipe, отличным от `ctxpaths.DaemonLogPath()`
- **WHEN** `newDaemonLogger` инициализирует логгер и записывает одну структурированную JSON-запись
- **THEN** JSON-запись появляется один раз в `stdout` и один раз в `daemon.log`
