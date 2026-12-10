# Tasks: Самовосстановление ctx daemon, health-check RPC и реальный ctx doctor --fix с проверкой хуков

## 1. Протокол `hookwire` и телеметрия `ctx daemon`

- [ ] 1.1. Добавить `EventHealth`, поле `DryRun` в `hookwire.Request` и структуры `HealthStatus`, `SSEHealth`, `AuditSpoolHealth`, `WakeHealth` в `internal/hookwire/wire.go`.
- [ ] 1.2. Добавить потокобезопасный учет состояния SSE (`connected`/`reconnecting`/`disabled`, `last_event_seq`, `last_connected_at`, санитизированный `last_error`), `startedAt` и `Version` в `internal/harness/daemon.go`.
- [ ] 1.3. Добавить счетчики статистики доставки (`attempted`, `succeeded`, `failed`, `skipped`, `last_wake_at`) и метод `Stats()` в `internal/harness/wake.go`.
- [ ] 1.4. Реализовать `Daemon.HealthStatus()` и fast-path обработку `EventHealth` и `DryRun` в `Daemon.handleConn` (без записи в `audit_spool` и без мутации состояния сессий).
- [ ] 1.5. Пробросить `Version` бинарника `ctx` в `harness.DaemonConfig` в `cmd/ctx/daemon_cmd.go`.

## 2. `ctx daemon status` и `ctx doctor` (health + расхождение версий)

- [ ] 2.1. Реализовать `ctxclient.QueryDaemonHealth(ctx, sockPath)` в `internal/ctxclient/`.
- [ ] 2.2. Обновить `ctx daemon status` в `cmd/ctx/daemon_cmd.go`: опрос `health` RPC, человекочитаемый вывод (версия, PID, аптайм, SSE, `audit_spool`, wake) и поддержка флага `--json`.
- [ ] 2.3. Обновить `checkHarnessDaemon` в `internal/ctxclient/doctor.go`: отображение данных `health` RPC и выдача `warn` при расхождении версии работающего демона и бинарника `ctx`.

## 3. Реальный перезапуск `ctx daemon` в `ctx doctor --fix`

- [ ] 3.1. Реализовать `ctxclient.RestartHarnessDaemon` (поддержка перезапуска через LaunchAgent/systemd при наличии юнита, а также fallback на SIGTERM по PID + `EnsureHarnessDaemon` с ожиданием готовности `health` RPC).
- [ ] 3.2. Подключить `RestartHarnessDaemon` в `cmd/ctx/auth_doctor.go` при передаче `--fix` (триггер: недоступный сокет, ошибка `health` RPC или расхождение версий бинарника и демона).

## 4. Авто-перезапуск в `ctx hook`

- [ ] 4.1. Добавить в `cmd/ctx/hook_cmd.go` ограниченный по времени авто-перезапуск при ошибке подключения к сокету: 1 попытка запуска `ctx daemon` с ожиданием сокета до `500 ms` и 1 повторный IPC-вызов перед переходом в `fail-closed`.
- [ ] 4.2. Гарантировать нулевой оверхед на здоровом пути и отсутствие утечки дочерних процессов/файловых дескрипторов.

## 5. Dry-run проверка хуков `agy`, `codex`, `pigo` в `ctx doctor`

- [ ] 5.1. Реализовать проверку `hooks_ipc` в `internal/ctxclient/doctor.go`: dry-run цикл `ParseRequest` -> Unix-сокет (`DryRun: true`) -> `FormatResponse` для `agy`, `codex` и `pigo` с замером латентности каждого диалекта относительно бюджета `<25 ms`.
- [ ] 5.2. Убедиться, что dry-run проверка не создает записей в `audit_spool` и не меняет состояние сессий/лизов.

## 6. Тестирование и верификация

- [ ] 6.1. Написать герметичные unit/integration тесты для `health` RPC, `dry_run`, счетчиков SSE/wake/`audit_spool` в `internal/harness/`.
- [ ] 6.2. Написать тесты для `ctx daemon status` (`--json` и текст), `ctx doctor` (версия демона, `hooks_ipc` в пределах и сверх `25 ms`), `ctx doctor --fix` (перезапуск упавшего демона и демона со старой версией) в `internal/ctxclient/` и `cmd/ctx/`.
- [ ] 6.3. Написать тесты для `ctx hook`: успешный авто-перезапуск в пределах `500 ms` и переход в `fail-closed` для `pre_tool`/`before_turn` при таймауте/недоступности демона.
- [ ] 6.4. Выполнить `make check` и `ctx agent arch check --dir .`.
