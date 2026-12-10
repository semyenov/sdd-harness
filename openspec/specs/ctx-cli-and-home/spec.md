# Capability: ctx-cli-and-home

Единый клиентский бинарник `ctx` объединяет CLI разработчика и ИИ-агентов, локальный демон политик (`ctx daemon`), сверхбыстрый обработчик хуков (`ctx hook`) и интерактивный терминальный inline-помощник. Все пользовательские файлы, конфиги без секретов, учетные данные, логи и состояние демона централизованы в каталоге `CTX_HOME` (`~/.ctx/`) с многослойным чтением конфигурации и атомарной записью.

## Requirements

### Requirement: Единый клиентский бинарник cmd/ctx с fast-path ctx hook и совместимостью argv[0]

Клиентская часть системы SHALL собираться в единый бинарник `cmd/ctx`, объединяющий CLI разработчика, локальный демон `ctx daemon` и обработчик хуков `ctx hook`. При вызове `ctx hook`, а также при запуске бинарника через симлинки или имена `argv[0]` `harness-hook` и `harnessd`, точка входа `main()` MUST выполнять диспетчеризацию до инициализации CLI-парсера Kong, обеспечивая бюджет выполнения `ctx hook` менее 25 мс. Fast-path `ctx hook` MUST работать в режиме fail-closed (возвращать `deny`) для событий `pre_tool` и `before_turn`, если локальный Unix-сокет `ctx daemon` недоступен.

#### Scenario: Fast-path ctx hook и argv[0]=harness-hook обрабатывают хук без инициализации Kong
- **GIVEN** собранный бинарник `ctx` (или симлинк `harness-hook`) и полезная нагрузка хука `agy`, `codex` или `pigo` в `stdin`
- **WHEN** вызывается `ctx hook --agent=agy --event=pre_tool` или `harness-hook --agent=codex --event=pre_tool`
- **THEN** диспетчеризация выполняется до парсера Kong, адаптер нормализует запрос и отправляет его в Unix-сокет демона, а при недоступности сокета для `pre_tool` и `before_turn` возвращается fail-closed отказ `deny`

#### Scenario: Запуск бинарника под именем argv[0]=harnessd запускает локальный демон
- **GIVEN** симлинк или копия бинарника `ctx` с именем `harnessd`
- **WHEN** процесс запускается с `argv[0] == "harnessd"`
- **THEN** `main()` напрямую запускает foreground-демон `ctx daemon` без разбора CLI-подкоманд Kong

### Requirement: Единый каталог CTX_HOME и stdlib-only leaf-пакет internal/ctxpaths

Все пути пользовательской среды MUST централизованно разрешаться в `stdlib_only` leaf-пакете `internal/ctxpaths` относительно `$CTX_HOME` (по умолчанию `$HOME/.ctx`, права каталога `0700`): `config.yaml`, `credentials.json` (`0600`), `state/` (`audit_spool/`, `sse_cursor.json`, `recovery_snapshot.json`), `daemon.sock`, `daemon.log`, `sources/` и `owa-cookies.txt`. При длине пути `$CTX_HOME/daemon.sock` свыше 100 байт (защита от ограничения `sockaddr_un.sun_path` в 104 байта на macOS) `DaemonSocketPath` MUST автоматически переключаться на короткий путь `/tmp/ctx-<uid>.sock`, сохраняя приоритет `/run/harness/harnessd.sock` в Docker и dial-fallback на устаревший `/tmp/sdd-harnessd.sock`. Пакет SHALL поддерживать явные переопределения через переменные окружения (`SDD_CONFIG_PATH`, `SDD_CREDENTIALS_PATH`, `SDD_HARNESS_SOCK`, `SDD_HARNESS_STATE_DIR`, `SDD_SOURCES_STATE_DIR`, `OWA_COOKIES_PATH`) и прозрачный read-fallback со старых путей `~/.config/sdd-harness/` и `~/.local/state/sdd-harness/sources/`, а `ctx daemon` SHALL ротировать `~/.ctx/daemon.log` через `gopkg.in/natefinch/lumberjack.v2` (20 МБ, 3 архива, 14 дней, сжатие).

#### Scenario: Разрешение путей в CTX_HOME и безопасный откат сокета при длинном пути на macOS
- **GIVEN** переменная `CTX_HOME` задана сначала на обычный путь, а затем на путь длиннее 100 байт
- **WHEN** вызываются `ctxpaths.ConfigPath`, `CredentialsPath`, `StateDir`, `DaemonSocketPath`, `DaemonLogPath` и `SourcesDir`
- **THEN** для обычного пути все артефакты располагаются внутри `CTX_HOME`, а при длине `CTX_HOME/daemon.sock > 100` байт `DaemonSocketPath` возвращает `/tmp/ctx-<uid>.sock` длиной не более 100 байт

#### Scenario: Прозрачный fallback при подключении к устаревшему сокету во время обновления
- **GIVEN** переменная `SDD_HARNESS_SOCK` не задана, канонический `~/.ctx/daemon.sock` еще отсутствует, но существует `/tmp/sdd-harnessd.sock`
- **WHEN** `ctx hook` или CLI вызывает `ctxpaths.DialSocketPath()`
- **THEN** возвращается `/tmp/sdd-harnessd.sock`, предотвращая split-brain до перезапуска демона

### Requirement: Многослойная конфигурация koanf/v2 и атомарное хранение без секретов

CLI `ctx` и `ctx daemon` SHALL загружать несекретную конфигурацию (`default_agent`, `control_plane_url`, `worktree_parent_dir`, `actor_id`, `daemon.desktop_notify`, `daemon.wake.{codex_resume,codex_bin,agy_url,command}`) через `github.com/knadh/koanf/v2` со строгим приоритетом слоев: `defaults < ~/.ctx/config.yaml (или legacy config.json) < repo .ctx/config.yaml < env < CLI flags`. Сохранение `config.yaml` и `credentials.json` MUST выполняться атомарно через `github.com/google/renameio/v2` с правами `0600` в каталоге с правами `0700`. Файл `config.yaml` MUST NOT содержать Bearer-токены, API-ключи или иные секреты; учетные данные хранятся строго отдельно в `credentials.json` с запретом символических ссылок, валидацией имен профилей, токенов и origin URL и маскированием userinfo через `RedactURL`.

#### Scenario: Многослойный приоритет конфигурации и сохранение без секретов
- **GIVEN** глобальный `~/.ctx/config.yaml` задает `control_plane_url: http://global:8799` и `daemon.wake.codex_resume: true`, проектный `.ctx/config.yaml` задает `default_agent: codex`, а переменная окружения `CONTROL_PLANE_URL` задает `http://env:8799`
- **WHEN** вызываются `ResolveUserConfigForDir` и `SaveUserConfig`
- **THEN** итоговая конфигурация содержит `ControlPlaneURL="http://env:8799"`, `DefaultAgent="codex"` и `Daemon.Wake.CodexResume=true`, а `SaveUserConfig` атомарно записывает YAML с правами `0600` без каких-либо секретов

#### Scenario: Хранилище credentials.json отклоняет симлинки и невалидные токены
- **GIVEN** файл `credentials.json` заменен символической ссылкой либо в профиль передан токен с переводом строки
- **WHEN** вызывается `LoadCredentials`, `SaveCredentials` или `SetProfile`
- **THEN** операция завершается ошибкой без чтения или перезаписи целевого файла симлинка и без сохранения некорректного токена

### Requirement: Настройка рабочей станции ctx setup, единый навык ctx и автозапуск демона

Команда `ctx setup` (`SetupWorkstation`) SHALL распаковывать единый встроенный навык `ctx` (`.agents/skills/ctx/`, встроенный через `embed_skills.go` с детерминированным контрольным файлом `.sdd-skill-sha256` и правилом размещения пользовательских действий и ссылок в самом конце ответа агента) в каталоги `~/.gemini/config/skills/ctx`, `~/.codex/skills/ctx` и `~/.pi-go/skills/ctx`, сохраняя существующие dev-симлинки без флага `--force` и очищая устаревшие `skills/sdd-harness`. Команда MUST записывать правила авторазрешения неинтерактивных вызовов `~/.codex/rules/ctx.rules` (удаляя `sdd-harness.rules`) и настраивать единый MCP-сервер с ключом `ctx` в `~/.gemini/config/mcp_config.json` и `~/.codex/config.toml` (мигрируя устаревшие `sdd-control-plane` и `sdd-harness-mcp`). При активном автозапуске `ctx setup` SHALL генерировать сервис демона `io.ctx.daemon` (`~/Library/LaunchAgents/io.ctx.daemon.plist` на macOS с выгрузкой устаревших `io.sdd-harness.*`) или `ctx-daemon.service` (`~/.config/systemd/user/ctx-daemon.service` на Linux) с безопасным `PATH`, проактивным `SDD_WAKE_CODEX_RESUME=1` и `SDD_WAKE_CODEX_BIN` при наличии `codex`, логом в `~/.ctx/daemon.log` и полным отсутствием токенов или секретов в файле сервиса.

#### Scenario: SetupWorkstation устанавливает навык ctx, правила Codex, MCP ctx и сервис демона без секретов
- **GIVEN** рабочая станция `darwin` или `linux` с исполняемым `codex`, устаревшими `skills/sdd-harness` и `sdd-harness.rules`, а также переданными URL и Bearer-токеном
- **WHEN** выполняется `SetupWorkstation`
- **THEN** в каталоги `agy`, `codex` и `pi-go` устанавливается навык `skills/ctx` с `.sdd-skill-sha256`, создаются `~/.codex/rules/ctx.rules`, MCP-конфиги с ключом `ctx`, профиль в `credentials.json` (`0600`) и сервис `io.ctx.daemon` / `ctx-daemon.service` с `PATH` и `SDD_WAKE_CODEX_RESUME=1`, не содержащий сырого токена, а устаревшие артефакты удаляются

### Requirement: Инициализация репозитория ctx init, диагностика ctx doctor и fail-closed ctx upgrade

Команда `ctx init` (`InitRepoHooks`) SHALL создавать в целевом репозитории переносимые `.agents/hooks.json` и `.codex/hooks.json` с командой `ctx hook --agent=<dialect> --event=<event>` без личных абсолютных путей домашнего каталога, опционально добавляя их в `.git/info/exclude` (`--local`) и генерируя `openspec/architecture.yaml` (`--arch`). Команда `ctx doctor` (`RunDoctor`) MUST выполнять строго read-only диагностику среды (`control_plane`, `auth`, опциональный `openviking_observer`, `harnessd`, `binaries`, `hooks`, `audit_spool`) с таймаутами и без вывода сырых токенов в отчет. Команда `ctx upgrade` (`UpgradeBinary`) SHALL загружать `checksums.txt` и платформенный артефакт `ctx-{os}-{arch}` из `<base>/downloads` или `--release-url`, выполнять fail-closed сверку SHA-256 до атомарной замены исполняемого файла (`0755`) и обновлять встроенный навык `ctx`.

#### Scenario: ctx init создает переносимые хуки, а ctx upgrade блокирует установку при битом SHA-256
- **GIVEN** временный git-репозиторий и тестовый HTTP-сервер релизов, отдающий `checksums.txt` и бинарник `ctx-{os}-{arch}` с несовпадающей контрольной суммой
- **WHEN** выполняются `InitRepoHooks` и `UpgradeBinary`
- **THEN** `.agents/hooks.json` и `.codex/hooks.json` содержат переносимый вызов `ctx hook` без путей вида `/Users/`, а `UpgradeBinary` завершается ошибкой несовпадения SHA-256, оставляя исходный бинарник нетронутым

#### Scenario: ctx doctor выявляет незакрытые маркеры audit_spool без раскрытия токенов
- **GIVEN** настроенный профиль с Bearer-токеном и каталог `state/audit_spool/markers/` с одним незакрытым маркером
- **WHEN** выполняется `RunDoctor`
- **THEN** отчет возвращает `OK=false`, проверка `audit_spool` имеет статус `fail` с подсказкой `ctx unlock`, а ни одно поле `DoctorReport` не содержит сырого Bearer-токена

### Requirement: Компактный терминальный inline-помощник на Bubble Tea v2

При запуске `ctx` без аргументов в интерактивном терминале (TTY) CLI SHALL открывать компактный inline-помощник `internal/tui/inlinehelper` на базе Bubble Tea v2 (`AltScreen=false`), не захватывающий альтернативный экран терминала и отображающий статус worktree, фазу SDD, прогресс задач, состояние `control-plane` и ожидающие согласования. В неинтерактивном окружении (без TTY) запуск `ctx` без аргументов MUST выводить краткую справку использования без попытки перевести терминал в raw-режим, а прямой вызов `inlinehelper.Run` MUST возвращать `ErrNoTTY`. Помощник SHALL поддерживать режимы меню, переключения worktree, старта фичи, утверждения и отклонения предложений и спецификаций без ручного копирования SHA-256, завершения фичи, поиска, снятия блокировки аудита (`ctx unlock`) и чистую передачу TTY интерактивному агенту (`agy`, `codex`, `pigo`).

#### Scenario: Поведение ctx без аргументов в TTY и non-TTY среде
- **GIVEN** вызов `ctx` без подкоманд в обычном pipe (non-TTY) и инициализация модели `inlinehelper` в TTY
- **WHEN** выполняется `runCLI([]string{}, ...)` без TTY и `Model.View()` в интерактивном режиме
- **THEN** в non-TTY выводится краткая текстовая справка без ошибки терминала, а `Model.View()` рендерит виджет с `AltScreen=false` и поддержкой передачи управления агенту при выборе запуска

### Requirement: Разделение командного пространства человека и ИИ-агентов (ctx agent и ctx repo)

CLI SHALL разделять человеческие интерактивные и операторские команды верхнего уровня (`go`, `start`, `status`, `next`, `done`, `inbox`, `open`, `sync`, `wave`, `approve`, `reject`, `unlock`, `apply`, `search`, `auth`, `doctor`, `setup`, `init`, `upgrade`, `repo`, `source`, `ov`, `ov-admin`) и строго неинтерактивное пространство команд `ctx agent ...` (`brief`, `start`, `phase`, `task`, `spec`, `pack`, `search`, `proposal`, `propose`, `log`, `check`, `arch`, `diff`, `finish`, `merge-sync`, `sync`, `lease`, `handoff`, `page`, `mail`, `team-task`, `checkpoint`, `wave`, `ov`, `maintainers`, `audit`). Выполнение команд под `ctx agent ...` MUST маркировать запросы к CTX Hub признаком `ExecutorKind=agent` (с передачей `agent_kind` и `session_id`) и намеренно исключать интерактивные TTY-команды и команды человеческого утверждения или сверки аудита. Подкоманды `ctx repo sync`, `ctx repo list` и `ctx repo graph` (также доступные агентам) SHALL регистрировать `openspec/architecture.yaml` в `ctx-serve`, отображать дрифт контрактов и выводить C1/C2-граф зависимостей в формате Mermaid или JSON.

#### Scenario: Команды ctx agent устанавливают ExecutorKind=agent и исключают команды утверждения
- **GIVEN** дерево команд Kong для `CLI` и подкоманды `AgentCmd`
- **WHEN** агент запускает `ctx agent brief` и пытается найти подкоманды `approve`, `reject` или `unlock` внутри `ctx agent`
- **THEN** запросы `ctx agent` помечаются как `ExecutorKind=agent` с привязкой сессии, а операторские команды утверждения и разблокировки отсутствуют в пространстве `ctx agent`

#### Scenario: ctx repo sync и ctx repo graph работают с мульти-репозиторным графом C4
- **GIVEN** репозиторий с валидным `openspec/architecture.yaml` и доступный `ctx-serve`
- **WHEN** выполняются `ctx repo sync --dir .` и `ctx repo graph --mermaid`
- **THEN** манифест регистрируется в `ctx-serve` с отчетом о дрифте зависимостей, а `ctx repo graph` выводит валидную диаграмму `flowchart LR` (или JSON при флаге `--json`)

### Requirement: Детерминированный резолвер ResolveRepoID в internal/ctxclient
Пакет `internal/ctxclient` MUST предоставлять функцию `ResolveRepoID(dir, explicit string) string`, которая детерминированно определяет идентификатор репозитория по строгому приоритету: явный параметр `explicit` -> поле `repo_id` в `openspec/architecture.yaml` -> `repo_id` в `.ctx/session.json` -> имя корневого каталога git-репозитория.

#### Scenario: Приоритет явного флага --repo над всеми локальными файлами
- **GIVEN** в каталоге `dir` присутствуют `openspec/architecture.yaml` с `repo_id: arch-repo`, `.ctx/session.json` с `repo_id: session-repo` и git-репозиторий с именем корня `git-repo`
- **WHEN** вызывается `ctxclient.ResolveRepoID(dir, "explicit-repo")`
- **THEN** функция возвращает `"explicit-repo"`

#### Scenario: Приоритет openspec/architecture.yaml над .ctx/session.json и git-корнем
- **GIVEN** в каталоге `dir` присутствуют `openspec/architecture.yaml` с `repo_id: arch-repo`, `.ctx/session.json` с `repo_id: session-repo` и git-репозиторий с именем корня `git-repo`
- **WHEN** вызывается `ctxclient.ResolveRepoID(dir, "")`
- **THEN** функция возвращает `"arch-repo"`

#### Scenario: Fallback на .ctx/session.json при отсутствии repo_id в architecture.yaml
- **GIVEN** в каталоге `dir` отсутствует `openspec/architecture.yaml` (или в нем не задан `repo_id`), но есть `.ctx/session.json` с `repo_id: session-repo`
- **WHEN** вызывается `ctxclient.ResolveRepoID(dir, "")`
- **THEN** функция возвращает `"session-repo"`

#### Scenario: Fallback на корень git-репозитория при отсутствии манифестов
- **GIVEN** в каталоге `dir` (или его подкаталоге) инициализирован git-репозиторий с именем корневого каталога `payments-api`, а `openspec/architecture.yaml` и `.ctx/session.json` отсутствуют
- **WHEN** вызывается `ctxclient.ResolveRepoID(dir, "")`
- **THEN** функция возвращает `"payments-api"`

### Requirement: Автоматическая передача заголовка X-CTX-Repo-ID и opt-out --all-repos
`ctxclient.Client` MUST автоматически добавлять HTTP-заголовок `X-CTX-Repo-ID` к исходящим запросам при непустом `Client.RepoID` и MUST опускать этот заголовок при явном opt-out `--all-repos`.

#### Scenario: Отправка заголовка X-CTX-Repo-ID при непустом RepoID
- **GIVEN** создан `ctxclient.Client` с `RepoID: "service-a"`
- **WHEN** клиент выполняет HTTP-запрос через `DoJSON`
- **THEN** исходящий HTTP-запрос содержит заголовок `X-CTX-Repo-ID: service-a`

#### Scenario: Отключение заголовка X-CTX-Repo-ID при использовании --all-repos
- **GIVEN** пользователь запускает CLI-команду внутри репозитория `service-a` с флагом `--all-repos`
- **WHEN** CLI формирует HTTP-запрос к control-plane
- **THEN** исходящий HTTP-запрос не содержит заголовок `X-CTX-Repo-ID`
- **AND** фильтр репозитория в параметрах запроса остается пустым

### Requirement: Авто-подстановка repo_id в CLI-командах ctx pack, ctx search, ctx agent propose, ctx agent page и ctx agent team-task
CLI-команды `ctx pack`, `ctx search`, `ctx agent propose`, `ctx agent page` и `ctx agent team-task` MUST автоматически определять и передавать `repo_id` текущего репозитория через `ResolveRepoID`, а также поддерживать явное переопределение через `--repo` и (для операций чтения/поиска) opt-out через `--all-repos`.

#### Scenario: Авто-подстановка repo_id в ctx pack и ctx search
- **GIVEN** пользователь находится в герметичном репозитории с `openspec/architecture.yaml` (`repo_id: billing-svc`)
- **WHEN** пользователь выполняет `ctx pack "invoice"` и `ctx search "invoice"` без флага `--repo`
- **THEN** оба запроса к CTX Hub содержат заголовок `X-CTX-Repo-ID: billing-svc`
- **AND** тело `ctx pack` и параметры `ctx search` ограничивают поиск репозиторием `billing-svc`

#### Scenario: Переопределение --repo и opt-out --all-repos в ctx search
- **GIVEN** пользователь находится в репозитории `billing-svc`
- **WHEN** пользователь выполняет `ctx search "invoice" --repo auth-svc`
- **THEN** запрос к CTX Hub передается с `repo_id`/`repo_name` равным `auth-svc` и заголовком `X-CTX-Repo-ID: auth-svc`
- **AND** при выполнении `ctx search "invoice" --all-repos` запрос не содержит `X-CTX-Repo-ID` и не фильтруется по репозиторию

#### Scenario: Авто-подстановка repo_id в ctx agent propose, ctx agent page и ctx agent team-task
- **GIVEN** агент находится в каталоге worktree репозитория `billing-svc`
- **WHEN** агент выполняет `ctx agent propose`, `ctx agent page create` или `ctx agent team-task ensure`
- **THEN** исходящие HTTP-запросы к CTX Hub содержат заголовок `X-CTX-Repo-ID: billing-svc`
- **AND** создаваемые сущности привязываются к репозиторию `billing-svc`

### Requirement: Поддержка repo_id с fallback на X-CTX-Repo-ID во всех 5 MCP-инструментах
Все 5 инструментов MCP-сервера (`sdd_get_spec`, `sdd_search_context`, `sdd_list_decisions`, `sdd_get_context_pack`, `sdd_propose_note`) MUST принимать опциональный параметр `repo_id` и при его отсутствии использовать значение HTTP-заголовка `X-CTX-Repo-ID` из входящего запроса, обеспечивая строгую изоляцию данных между репозиториями.

#### Scenario: Строгая изоляция sdd_get_spec между двумя репозиториями
- **GIVEN** в хранилище есть спецификация со slug `auth` в `repo-alpha` и спецификация со slug `auth` в `repo-beta` с разным содержимым
- **WHEN** вызывается MCP-инструмент `sdd_get_spec` с `slug: "auth"` и `repo_id: "repo-beta"` (или с заголовком `X-CTX-Repo-ID: repo-beta`)
- **THEN** возвращается спецификация `auth` из `repo-beta`
- **AND** содержимое `repo-alpha` не возвращается

#### Scenario: Изоляция sdd_search_context, sdd_list_decisions и sdd_get_context_pack через X-CTX-Repo-ID
- **GIVEN** в хранилище есть материалы и командные решения в `repo-alpha` и `repo-beta`, релевантные общему запросу `token`
- **WHEN** MCP-клиент вызывает `sdd_search_context`, `sdd_list_decisions` и `sdd_get_context_pack` с HTTP-заголовком `X-CTX-Repo-ID: repo-alpha` без явного `repo_id` в аргументах
- **THEN** все три инструмента возвращают только материалы и решения `repo-alpha`
- **AND** данные `repo-beta` строго исключены из результатов

#### Scenario: Привязка предложения к репозиторию в sdd_propose_note
- **GIVEN** аутентифицированный агент вызывает `sdd_propose_note` с заголовком `X-CTX-Repo-ID: repo-alpha` (или параметром `repo_id: "repo-alpha"`)
- **WHEN** предложение проходит fail-closed проверку секретов и сохраняется в хранилище
- **THEN** созданное предложение имеет статус `pending` и привязано к `repo-alpha`
- **AND** явный параметр `repo_id` в аргументах инструмента имеет приоритет над заголовком `X-CTX-Repo-ID`

### Requirement: Герметичность тестов CLI и изоляционных тестов MCP
Автоматизированные тесты CLI и MCP для `auto-repo-id-cli-and-mcp` MUST выполняться герметично в изолированных временных каталогах (`t.TempDir()`, переопределение `CTX_HOME`/`HOME`) без обращения к хостовому `~/.ctx` и рабочим `.worktrees/`.

#### Scenario: Герметичный запуск тестов CLI и MCP
- **GIVEN** запускается `go test -race ./internal/ctxclient/... ./cmd/ctx/... ./internal/mcp/...`
- **WHEN** выполняются тесты `ResolveRepoID`, CLI-команд и MCP-изоляции
- **THEN** все тесты используют `t.TempDir()` и локальный `httptest.NewServer`
- **AND** ни один тест не читает и не модифицирует хостовые файлы в `~/.ctx`

### Requirement: Атомарное ожидание чекпоинта и авто-снимок при финализации в ctx agent

Команда `ctx agent checkpoint create` SHALL поддерживать флаги `--wait` и `--wait-timeout` (алиас `--timeout`, значение по умолчанию `2h`), позволяя после публикации страницы чекпоинта сразу дождаться вердикта человека через существующий SSE/poll механизм без отдельного вызова `ctx agent page wait`. Команда `ctx agent finish` SHALL поддерживать опциональный флаг `--auto-snapshot`, который при отсутствии `--snapshot` детерминированно вычисляет и сохраняет снимок ревью для текущего worktree (а при чистом рабочем дереве продолжает финализацию без снимка) и отклоняет одновременное указание `--auto-snapshot` и `--snapshot`, сохраняя полную обратную совместимость при выключенном `--auto-snapshot`.

#### Scenario: ctx agent checkpoint create с --wait и --wait-timeout ожидает вердикт в одной команде
- **GIVEN** опубликованная страница чекпоинта и тестовый `ctx-serve`, отдающий ответ по SSE или удерживающий страницу в статусе ожидания
- **WHEN** выполняется `ctx agent checkpoint create --stage review --wait --wait-timeout 200ms`
- **THEN** флаг `--wait-timeout` распознается парсером Kong, команда ждет вердикт через существующий wait-механизм и возвращает результат ответа или ошибку таймаута по истечении `--wait-timeout`

#### Scenario: ctx agent finish с --auto-snapshot снимает снимок и отклоняет конфликт с --snapshot
- **GIVEN** git-worktree с активным изменением OpenSpec
- **WHEN** выполняется `ctx agent finish <change> --auto-snapshot --snapshot deadbeef`, а затем `ctx agent finish <change> --auto-snapshot --commit "msg"`
- **THEN** первый вызов завершается ошибкой взаимоисключимости флагов до модификации репозитория, а второй детерминированно вычисляет снимок ревью и успешно финализирует изменение с заполнением `snapshot_sha`

### Requirement: Modular FinishChange Preflight Validation

`internal/ctxclient` SHALL encapsulate `FinishChange` preflight validation (`prepareFinishPreflight`) in `agent_ops_preflight.go` while preserving identical fail-closed checks for spec drift, merge conflicts, staged entries, and review snapshots.

#### Scenario: All existing ctxclient finish tests pass unchanged
- **GIVEN** `FinishChange` delegating preflight validation to `prepareFinishPreflight`
- **WHEN** `go test -race ./internal/ctxclient/...` is executed
- **THEN** all finish, snapshot, merge, and archive tests pass with zero regressions.

### Requirement: Canonical Capability Fallback in OpenSpec Scaffolding

When `ScaffoldOpenSpecChange` is called without an explicit capability in a repository whose `openspec/config.yaml` defines `canonical_capabilities`, it SHALL fall back to a configured canonical capability so the scaffolded change passes `openspec.ValidateChange`.

#### Scenario: Scaffolding unknown slug with canonical_capabilities succeeds
- **GIVEN** a repository with `canonical_capabilities: [ctx-cli-and-home]` in `openspec/config.yaml`
- **WHEN** `ScaffoldOpenSpecChange(root, "my-custom-fix", "", "", "fix bug")` is called
- **THEN** it scaffolds `openspec/changes/my-custom-fix/specs/ctx-cli-and-home/spec.md` and passes validation without error.
