# Design: Самовосстановление ctx daemon, health-check RPC и реальный ctx doctor --fix с проверкой хуков

## Архитектурный обзор

Изменение затрагивает четыре пакета клиентского бинарника `ctx`:
- `internal/hookwire` -- расширение контракта Unix-сокета (`EventHealth`, `DryRun`, `HealthStatus`).
- `internal/harness` -- сбор телеметрии состояния демона (`Daemon`, `WakeRouter`, `AuditSpool`) и fast-path обработка `EventHealth` и `DryRun` в `Daemon.handleConn`.
- `internal/ctxclient` -- клиентский вызов `health` RPC, логика перезапуска демона, обнаружение расхождения версий и dry-run проверка хуков `agy`/`codex`/`pigo` в `RunDoctor`.
- `cmd/ctx` -- интеграция в `daemon_cmd.go` (`ctx daemon status`, передача `Version` в `DaemonConfig`), `auth_doctor.go` (`ctx doctor --fix`) и `hook_cmd.go` (авто-перезапуск с бюджетом ожидания до 500 ms).

## 1. Протокол `health` RPC и `dry_run` (`internal/hookwire/wire.go`)

В `internal/hookwire/wire.go` добавляются:
- Константа `EventHealth EventKind = "health"`.
- Поле `DryRun bool \`json:"dry_run,omitempty"\`` в `hookwire.Request`.
- Поле `Health *HealthStatus \`json:"health,omitempty"\`` в `hookwire.Response`.
- Структуры:
  ```go
  type HealthStatus struct {
      Version       string           `json:"version"`
      PID           int              `json:"pid"`
      StartedAt     string           `json:"started_at"`
      UptimeSeconds int64            `json:"uptime_seconds"`
      SSE           SSEHealth        `json:"sse"`
      AuditSpool    AuditSpoolHealth `json:"audit_spool"`
      Wake          WakeHealth       `json:"wake"`
  }

  type SSEHealth struct {
      State           string `json:"state"` // connected | reconnecting | disabled
      Connected       bool   `json:"connected"`
      LastEventSeq    int64  `json:"last_event_seq"`
      LastConnectedAt string `json:"last_connected_at,omitempty"`
      LastError       string `json:"last_error,omitempty"`
  }

  type AuditSpoolHealth struct {
      ActiveMarkers int  `json:"active_markers"`
      PendingEvents int  `json:"pending_events"`
      Blocked       bool `json:"blocked"`
  }

  type WakeHealth struct {
      Attempted  int64  `json:"attempted"`
      Succeeded  int64  `json:"succeeded"`
      Failed     int64  `json:"failed"`
      Skipped    int64  `json:"skipped"`
      LastWakeAt string `json:"last_wake_at,omitempty"`
  }
  ```

Безопасность: `LastError` санитизируется (без URL-параметров, токенов и сырых заголовков). Никакие секреты, токены, промпты или PII не включаются в `HealthStatus`.

## 2. Сбор телеметрии и обработка в `internal/harness`

### `Daemon` (`internal/harness/daemon.go`)
- В `DaemonConfig` добавляется поле `Version string`, которое заполняется из `cmd/ctx` (`Version`).
- В `Daemon` добавляются поля `startedAt time.Time` и потокобезопасное состояние SSE (`sseState`, `sseConnected`, `sseLastConnectedAt`, `sseLastError`), обновляемое в `sseLoop` и `consumeSSEOnce` (при пустом `ControlPlaneURL` состояние `disabled`).
- В `WakeRouter` (`internal/harness/wake.go`) добавляются атомарные счетчики `attempted`, `succeeded`, `failed`, `skipped` и timestamp последнего пробуждения `lastWakeAt`, доступные через метод `Stats() hookwire.WakeHealth`.
- В `AuditSpool` (`internal/harness/audit_spool.go`) используется read-only снимок состояния (число активных маркеров блокировки и ожидающих событий в spool).
- Метод `Daemon.HealthStatus() *hookwire.HealthStatus` собирает снимок без блокирующих сетевых операций.

### Fast-path в `Daemon.handleConn`
1. Если `req.Event == hookwire.EventHealth`:
   - `d.engine.Handle` не вызывается.
   - Немедленно возвращается `hookwire.Response{Decision: hookwire.DecisionAllow, Status: "ok", Health: d.HealthStatus()}`.
2. Если `req.DryRun`:
   - `d.engine.Handle` не вызывается (нет записи в `audit_spool`, нет мутации сессий и лизов, нет обращений к Control Plane).
   - Немедленно возвращается `hookwire.Response{Decision: hookwire.DecisionAllow, Status: "dry_run_ok"}`.

## 3. Отображение в `ctx daemon status` и `ctx doctor`

- `ctxclient.QueryDaemonHealth(ctx, sockPath)` выполняет однострочный JSON RPC (`EventHealth`) по Unix-сокету с таймаутом `1s`.
- `ctx daemon status` (`cmd/ctx/daemon_cmd.go`) получает флаг `--json`.
  - В текстовом режиме выводит: путь к сокету, версию, PID, аптайм, статус SSE (`connected`/`reconnecting`/`disabled` и `last_event_seq`), состояние `audit_spool` (активные маркеры, очередь), статистику wake (`attempted`/`succeeded`/`failed`/`skipped`).
  - В режиме `--json` выводит сериализованный `hookwire.HealthStatus`.
- `checkHarnessDaemon(sockPath, expectedVersion)` в `internal/ctxclient/doctor.go`:
  - Вызывает `QueryDaemonHealth`.
  - Если сокет недоступен -- статус `warn`, подсказка `ctx doctor --fix`.
  - Если демон отвечает, но `expectedVersion != "" && expectedVersion != "dev" && health.Version != "" && health.Version != "dev" && health.Version != expectedVersion` -- статус `warn` с явным указанием расхождения версий (`daemon=<v1>, cli=<v2>`) и подсказкой `ctx doctor --fix`.
  - Если демон доступен и версии совместимы -- статус `ok` со сводкой версии, PID, аптайма, SSE, `audit_spool` и wake.

## 4. Реальный перезапуск `ctx daemon` в `ctx doctor --fix`

В `internal/ctxclient/` добавляется функция `RestartHarnessDaemon(ctx, opts)` (и вспомогательный предикат `NeedsDaemonRestart(health, expectedVersion)`):
1. Перед перезапуском `ctx doctor --fix` проверяет текущее состояние демона через `QueryDaemonHealth`.
2. Перезапуск выполняется, если:
   - сокет недоступен или `health` RPC вернул ошибку; ИЛИ
   - версия работающего демона расходится с текущей версией бинарника `ctx` (после `ctx upgrade`).
3. Стратегия перезапуска:
   - **Управляемый сервис ОС:** если обнаружен установленный LaunchAgent (`~/Library/LaunchAgents/io.ctx.daemon.plist` на macOS) или systemd user unit (`~/.config/systemd/user/ctx-daemon.service` на Linux) и используется стандартный путь сокета, выполняется перезапуск через `exec.Command` без shell-интерполяции (`launchctl kickstart -k gui/<uid>/io.ctx.daemon` с fallback на `bootout`+`bootstrap`, либо `systemctl --user restart ctx-daemon.service`).
   - **Прямой фоновый процесс (fallback и герметичные тесты):** если сервис ОС не установлен или задан нестандартный `--sock`, при известном PID из `health` RPC отправляется `SIGTERM` процессу с ожиданием завершения до `2s`, удаляется протухший сокет и вызывается `EnsureHarnessDaemon` с текущим бинарником `os.Executable()`.
4. После перезапуска функция ждет готовности `health` RPC до `3s` и возвращает результат (`restarted`, `reason`, `pid`, `version`).
5. В `cmd/ctx/auth_doctor.go` при `c.Fix == true` вызывается `RestartHarnessDaemon` до финального `RunDoctor`, чтобы отчет диагностики отражал уже восстановленное состояние.

## 5. Авто-перезапуск в `ctx hook` (`cmd/ctx/hook_cmd.go`)

В `runHook`:
1. Первая попытка: `callDaemonSock(sockPath, req, timeout)` без дополнительных проверок (оверхед 0 ms на здоровом пути).
2. Если `callDaemonSock` вернул ошибку подключения (сокет отсутствует, `ECONNREFUSED`, `ENOENT`):
   - Выполняется **ровно 1 попытка** фонового запуска текущего бинарника `ctx daemon run --sock <sockPath>` (только если не отключено через внутренний тестовый хук/переменную `CTX_HOOK_NO_AUTOSTART=1`).
   - Ожидание готовности сокета ограничено жестким бюджетом **500 ms** (поллинг `net.DialTimeout` каждые `20-25 ms`).
   - Если сокет стал доступен в пределах `500 ms`, выполняется 1 повторный вызов `callDaemonSock`.
3. Если сокет не поднялся за `500 ms` или повторный вызов завершился ошибкой:
   - Для `EventPreTool` и `EventBeforeTurn` возвращается `DecisionDeny` (`fail-closed`) с диагностическим сообщением.
   - Для остальных событий (`session_start`, `post_tool`, `stop`) выводится предупреждение в stderr и возвращается `DecisionAllow`.

## 6. Dry-run проверка хуков в `ctx doctor`

В `internal/ctxclient/doctor.go` добавляется независимая проверка `hooks_ipc`:
1. Если сокет демона недоступен, возвращается `DoctorStatusWarn` с пояснением, что dry-run проверка хуков пропущена из-за недоступного демона.
2. Для каждого из трех диалектов (`agy`, `codex`, `pigo`):
   - Формируется минимальный валидный входной JSON-payload события `pre_tool` (чтение безопасного файла).
   - Запускается таймер `time.Now()`.
   - Выполняется `ParseRequest` соответствующего адаптера (`internal/adapters/agy`, `codex`, `pigo`), устанавливается `req.DryRun = true`.
   - Выполняется реальный IPC-вызов к `sockPath` с таймаутом `1s`.
   - Выполняется `FormatResponse` соответствующего адаптера и проверяется, что решение `allow` и код возврата `0`.
   - Фиксируется латентность `time.Since(start)`.
3. Критерии оценки:
   - Если любой диалект завершился ошибкой парсинга, IPC или форматирования -- `DoctorStatusFail`.
   - Если все диалекты успешны, но хотя бы один превысил бюджет `>= 25 ms` -- `DoctorStatusWarn` с выводом латентности каждого диалекта (`agy=Xms, codex=Yms, pigo=Zms; бюджет <25ms`).
   - Если все три диалекта успешны и каждый уложился в `<25 ms` -- `DoctorStatusOK` с выводом латентности каждого диалекта.
