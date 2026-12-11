# Delta Spec: ctx-cli-and-home

## ADDED Requirements

### Requirement: Ограничение проверки свежести бинарников binaries в ctx doctor репозиторием исходников ctx

Функция проверки свежести бинарников (`checkBinaryFreshness` в `internal/ctxclient/doctor.go`) MUST выполнять сравнение времени модификации (`mtime`) исполняемых файлов `ctx` и `harnessd` с последним коммитом `HEAD` исключительно тогда, когда целевой каталог `dir` принадлежит git-репозиторию исходников `ctx`. Репозиторий исходников `ctx` MUST определяться детерминированно по корню git-репозитория (`git -C <dir> rev-parse --show-toplevel`) при одновременном выполнении двух условий: файл `go.mod` в корне репозитория объявляет директиву `module github.com/sdd-harness/sdd-harness` (исключая строки `require` и комментарии) и в корне репозитория существует обычный файл `cmd/ctx/main.go`. В consumer-репозиториях (любых git-репозиториях, не удовлетворяющих этим условиям) проверка `binaries` MUST NOT вызывать `git log`, MUST NOT возвращать статус `warn` и MUST NOT выдавать подсказку `make reload-cp && make install-local`, а MUST возвращать статус `ok` с понятным описанием пропуска для consumer-репозитория и пустым полем `Hint`. Вне git-репозитория, а также в репозитории исходников `ctx` без коммитов, проверка `binaries` MUST возвращать статус `ok` с описанием пропуска.

#### Scenario: Consumer-репозиторий со старым бинарником ctx не получает ложный WARN
- **GIVEN** временный consumer git-репозиторий (без `go.mod` или с `go.mod` вида `module example.internal/consumer-svc`), содержащий свежий коммит, и тестовый бинарник `ctx` со временем модификации на 2 часа раньше `HEAD`
- **WHEN** выполняется `ctxclient.RunDoctor` (или `ctx doctor --json`) для этого consumer-репозитория или его вложенного подкаталога
- **THEN** проверка `binaries` возвращает статус `ok` с сообщением о пропуске для consumer-репозитория и пустым полем `Hint`
- **AND** отчет не содержит ложного предупреждения `WARN` и не содержит подсказки `make reload-cp && make install-local`

#### Scenario: Consumer Go-репозиторий с зависимостью require на sdd-harness не считается репозиторием исходников ctx
- **GIVEN** временный Go consumer-репозиторий с файлом `go.mod`, объявляющим `module example.internal/riskint-service` и содержащим блок `require github.com/sdd-harness/sdd-harness v0.1.0`, свежим коммитом и бинарником `ctx` старше `HEAD`
- **WHEN** выполняется `ctxclient.RunDoctor` для этого репозитория
- **THEN** детектор репозитория исходников `ctx` возвращает `false`
- **AND** проверка `binaries` возвращает статус `ok` без предупреждения `warn`

#### Scenario: Репозиторий исходников ctx с устаревшим бинарником сохраняет статус WARN
- **GIVEN** временный git-репозиторий исходников `ctx`, содержащий в корне `go.mod` с `module github.com/sdd-harness/sdd-harness` и файл `cmd/ctx/main.go`, свежий коммит и бинарник `ctx` (либо `harnessd` в `PATH`) со временем модификации старше `HEAD`
- **WHEN** выполняется `ctxclient.RunDoctor` из корня репозитория или из его вложенного подкаталога
- **THEN** проверка `binaries` возвращает статус `warn` с указанием устаревшего бинарника и подсказкой `make reload-cp && make install-local`
- **AND** при свежем времени модификации обоих бинарников проверка `binaries` возвращает статус `ok`

#### Scenario: Не-git каталог и репозиторий исходников ctx без коммитов не дают ошибок
- **GIVEN** обычный каталог вне git, а также инициализированный репозиторий исходников `ctx` (`go.mod` + `cmd/ctx/main.go`) без единого коммита
- **WHEN** выполняется `ctxclient.RunDoctor` для каждого из этих каталогов
- **THEN** в обоих случаях проверка `binaries` возвращает статус `ok` с сообщением о пропуске и пустым полем `Hint`

### Requirement: Параллельное выполнение независимых проверок в RunDoctor с детерминированным порядком отчета

Функция `RunDoctor` (`internal/ctxclient/doctor.go`) MUST выполнять независимые read-only проверки среды (`control_plane`, `auth`, `harnessd`, `hooks_ipc`, git-группу `binaries`/`hooks`, `audit_spool` и `mcp_config`) параллельно с использованием средств стандартной библиотеки Go и без гонок данных под `go test -race`. Зависимая проверка `openviking_observer` MUST запускаться сразу после завершения `control_plane` и `auth` только при условии `control_plane.Status != "fail"`, `auth.Status != "fail"` и `actor != nil`, не блокируя и не дожидаясь завершения независимых локальных, сокетных и git-проверок. При любой очередности завершения горутин итоговый срез `DoctorReport.Checks` MUST сохранять строгий детерминированный канонический порядок (`control_plane`, опциональный `postgres_backup`, `auth`, опциональный `openviking_observer`, `harnessd`, `binaries`, `hooks`, `hooks_ipc`, `audit_spool`, опциональный `mcp_config`). Функция `RunDoctor` MUST сохранять строго read-only поведение, корректно обрабатывать отмену переданного `context.Context` без утечки горутин и MUST NOT раскрывать сырые токены или учетные данные ни в одном поле `DoctorReport`.

#### Scenario: Независимые проверки RunDoctor выполняются параллельно и сокращают суммарное время
- **GIVEN** тестовый HTTP-сервер CTX Hub с искусственной задержкой 150 мс на `GET /health` и 150 мс на `GET /api/v1/me`, а также тестовый `HooksDryRunFn` с задержкой 150 мс
- **WHEN** выполняется `ctxclient.RunDoctor` под детектором гонок (`-race`)
- **THEN** запросы `/health`, `/api/v1/me` и `HooksDryRunFn` перекрываются во времени и общее время выполнения `RunDoctor` существенно меньше последовательной суммы задержек (менее 380 мс вместо >= 450 мс)
- **AND** все проверки завершаются без гонок данных и с корректными статусами

#### Scenario: Порядок проверок в DoctorReport.Checks детерминирован при разной длительности ответов
- **GIVEN** тестовый CTX Hub с включенным `backup_enabled=true` и активным `openviking_observer`, намеренно задерживающий `/health` дольше `/api/v1/me`, и `HooksDryRunFn`, завершающийся быстрее и медленнее сетевых проверок в повторных запусках, а также устаревший MCP-алиас в изолированном `HOME`
- **WHEN** `ctxclient.RunDoctor` вызывается многократно
- **THEN** в каждом отчете имена проверок в `DoctorReport.Checks` строго следуют в каноническом порядке: `control_plane`, `postgres_backup`, `auth`, `openviking_observer`, `harnessd`, `binaries`, `hooks`, `hooks_ipc`, `audit_spool`, `mcp_config`

#### Scenario: Зависимая проверка openviking_observer пропускается при отказе control_plane или auth
- **GIVEN** тестовый HTTP-сервер CTX Hub, подсчитывающий обращения к `/api/v1/openviking/status`, в двух конфигурациях: `postgres_ok=false` на `/health` и HTTP `401` на `/api/v1/me` при переданном тестовом токене
- **WHEN** выполняется `ctxclient.RunDoctor` для каждой конфигурации
- **THEN** эндпоинт `/api/v1/openviking/status` не вызывается ни разу, проверка `openviking_observer` отсутствует в `DoctorReport.Checks`, `DoctorReport.OK` равен `false`
- **AND** сериализованный `DoctorReport` не содержит переданного сырого токена

#### Scenario: Отмена контекста корректно прерывает параллельные проверки без утечки горутин и записи на диск
- **GIVEN** контекст с коротким таймаутом (или уже отмененный контекст), медленный тестовый HTTP-сервер CTX Hub и пустой каталог `stateDir`
- **WHEN** вызывается `ctxclient.RunDoctor` с этим контекстом
- **THEN** все параллельные проверки корректно завершаются по отмене контекста без паник и гонок данных, `DoctorReport.OK` равен `false`
- **AND** каталог `stateDir/audit_spool` не создается (read-only гарантия сохранена)
