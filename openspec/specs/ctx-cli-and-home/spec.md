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

### Requirement: Модульная предварительная валидация FinishChange

Пакет `internal/ctxclient` SHALL инкапсулировать предварительную валидацию `FinishChange` (`prepareFinishPreflight`) в файле `agent_ops_preflight.go`, сохраняя идентичные fail-closed проверки дрейфа спецификации, конфликтов слияния, индексированных изменений (staged entries) и снимков ревью.

#### Scenario: Все существующие тесты завершения ctxclient проходят без изменений
- **GIVEN** функция `FinishChange` делегирует предварительную валидацию функции `prepareFinishPreflight`
- **WHEN** выполняется команда `go test -race ./internal/ctxclient/...`
- **THEN** все тесты завершения, снимков ревью, слияния и архивации проходят без единой регрессии.

### Requirement: Откат к канонической возможности при генерации каркаса OpenSpec

Когда функция `ScaffoldOpenSpecChange` вызывается без явного указания возможности в репозитории, где `openspec/config.yaml` задает `canonical_capabilities`, она SHALL выполнять откат к настроенной канонической возможности, чтобы сгенерированное изменение проходило проверку `openspec.ValidateChange`.

#### Scenario: Генерация каркаса для неизвестного slug с заданным canonical_capabilities завершается успешно
- **GIVEN** репозиторий с параметром `canonical_capabilities: [ctx-cli-and-home]` в `openspec/config.yaml`
- **WHEN** вызывается `ScaffoldOpenSpecChange(root, "my-custom-fix", "", "", "fix bug")`
- **THEN** создается каркас `openspec/changes/my-custom-fix/specs/ctx-cli-and-home/spec.md`, и он проходит валидацию без ошибок.

### Requirement: Безопасный старт фичи с canonical_capabilities и откатом ветки при ошибке

Функция `StartFeature` (`internal/ctxclient/workflow.go`, команды `ctx start` и `ctx agent start`) MUST передавать пустую строку `""` в качестве `rawCapability` при вызове `ScaffoldOpenSpecChange`, позволяя детерминированному резолверу выбрать существующую возможность или каноническую возможность из `openspec/config.yaml` (`canonical_capabilities`) вместо принудительного использования сырого slug изменения. При любой ошибке создания каркаса OpenSpec или записи wave frontmatter после `PrepareWorktree`, `StartFeature` MUST откатывать не только рабочий каталог worktree (`RemoveWorktree`), но и созданную локальную ветку `feat/<slug>` через нативный вызов `git branch -D`.

#### Scenario: StartFeature создает валидный каркас при заданных canonical_capabilities
- **GIVEN** git-репозиторий с `openspec/config.yaml`, в котором задан список `canonical_capabilities: [ctx-cli-and-home, openspec-governance]`, и отсутствует каталог `openspec/specs/my-new-feature`
- **WHEN** вызывается `StartFeature` с `Name: "my-new-feature"`
- **THEN** `ScaffoldOpenSpecChange` получает пустую `rawCapability`, создает дельту внутри канонической возможности из `canonical_capabilities` и `StartFeature` завершается без ошибки валидации OpenSpec

#### Scenario: Откат StartFeature удаляет worktree и ветку feat/<slug> при ошибке каркаса
- **GIVEN** git-репозиторий, в котором уже существует каталог `openspec/changes/dup-slug` (или запись frontmatter завершается ошибкой)
- **WHEN** вызывается `StartFeature` с `Name: "dup-slug"`
- **THEN** `StartFeature` возвращает ошибку, созданный worktree удален с диска и локальная ветка `feat/dup-slug` отсутствует в `git branch --list`

### Requirement: Рекурсивное встраивание, хэширование и установка каталога навыка ctx

Пакет `embed_skills.go` MUST встраивать через `//go:embed` не только корневые Markdown-файлы `.agents/skills/ctx/*.md`, но и справочные файлы подкаталога `.agents/skills/ctx/references/*.md` (включая `references/cli-and-ops.md`). Функция `EmbeddedSkillSHA256` MUST вычислять детерминированный SHA-256 рекурсивно по всем встроенным файлам в отсортированном порядке POSIX-путей, а `InstallEmbeddedSkills` (`internal/ctxclient/setup.go`) MUST рекурсивно создавать подкаталоги и распаковывать все встроенные файлы (включая `references/cli-and-ops.md`) в целевые каталоги `agy`, `codex` и `pi-go`, сохраняя существующие dev-симлинки без флага `--force`.

#### Scenario: EmbeddedSkillFS и EmbeddedSkillSHA256 рекурсивно включают references/cli-and-ops.md
- **GIVEN** встроенная файловая система `sddharness.EmbeddedSkillFS()`
- **WHEN** читается файл `references/cli-and-ops.md` и вычисляется `sddharness.EmbeddedSkillSHA256()`
- **THEN** файл `references/cli-and-ops.md` доступен и непуст, а `EmbeddedSkillSHA256()` возвращает детерминированный 64-символьный hex-дайджест, учитывающий файлы в подкаталогах

#### Scenario: InstallEmbeddedSkills рекурсивно распаковывает references/cli-and-ops.md и сохраняет dev-симлинки
- **GIVEN** изолированный `HOME` с dev-симлинком в `~/.codex/skills/ctx` и обычными каталогами для `agy` и `pi-go`
- **WHEN** выполняется `InstallEmbeddedSkills(homeDir, false)`
- **THEN** в `~/.gemini/config/skills/ctx/references/cli-and-ops.md` и `~/.pi-go/skills/ctx/references/cli-and-ops.md` записан актуальный справочник, записаны файлы `.sdd-skill-sha256`, а dev-симлинк `~/.codex/skills/ctx` остается нетронутым

### Requirement: Актуальная классификация целей и чистый JSON-вывод в ctx apply

Функция `PlanApplyActions` (`cmd/ctx/apply_cmd.go`) MUST сопоставлять изменения в `cmd/ctx-serve/` (вместо устаревшего `cmd/control-plane/`), `internal/mcp/`, `internal/security/`, `internal/service/`, `internal/web/` и `internal/openspec/` с целью `reload-cp`, а изменения в `embed_skills.go`, `.agents/skills/ctx/` и `internal/security/` с целью `install-local`. При запуске `ctx apply --json` (без `--dry-run`) команда MUST NOT выводить человекочитаемый план и stdout дочерних процессов `make` в `cli.stdout()`; вывод `make` MUST перенаправляться в `cli.stderr()`, а `cli.stdout()` MUST содержать исключительно валидный JSON-объект результата.

#### Scenario: PlanApplyActions классифицирует cmd/ctx-serve, пакеты control-plane и встроенный навык
- **GIVEN** списки измененных файлов по отдельности для `cmd/ctx-serve/main.go`, `internal/mcp/server.go`, `internal/service/proposals.go`, `internal/web/render.go`, `internal/openspec/openspec.go`, `internal/security/scanner.go`, `embed_skills.go` и `.agents/skills/ctx/references/cli-and-ops.md`
- **WHEN** для каждого пути вызывается `PlanApplyActions([]string{path}, false)`
- **THEN** пути `cmd/ctx-serve/`, `internal/mcp/`, `internal/service/`, `internal/web/`, `internal/openspec/` и `internal/security/` устанавливают `NeedReloadCP=true`, а пути `embed_skills.go`, `.agents/skills/ctx/...` и `internal/security/` устанавливают `NeedInstallLocal=true`

#### Scenario: ctx apply --json выводит в stdout только валидный JSON при выполнении make
- **GIVEN** изолированный git-репозиторий с тестовым `Makefile`, в котором цель `install-local` печатает диагностическую строку в stdout, и измененным файлом `embed_skills.go`
- **WHEN** выполняется `ctx apply --dir <repo> --force --json`
- **THEN** `cli.stdout()` полностью разбирается через `json.Unmarshal` со статусом `"applied"` и `executed: ["install-local"]`, а текстовый вывод `make` попадает в `cli.stderr()` и отсутствует в `cli.stdout()`

### Requirement: Поддержка Windows-артефактов .exe и эффективного URL в ctx upgrade

Функция `UpgradeBinary` (`internal/ctxclient/upgrade.go`) MUST формировать имя платформенного артефакта `ctx-windows-<arch>.exe` при `GOOS == "windows"` и `ctx-<os>-<arch>` на остальных платформах, сохраняя fail-closed сверку SHA-256 по `checksums.txt`. Команда `UpgradeCmd.Run` (`cmd/ctx/upgrade_cmd.go`) MUST определять базовый URL сервера через `cli.effectiveURL()`, соблюдая приоритет флага `--url`, переменной окружения `CONTROL_PLANE_URL`, активного профиля и `config.yaml`.

#### Scenario: UpgradeBinary скачивает и проверяет артефакт с расширением .exe для windows
- **GIVEN** тестовый HTTP-сервер релизов с `checksums.txt` и бинарником `ctx-windows-amd64.exe`
- **WHEN** вызывается `UpgradeBinary` с `GOOS: "windows"`, `GOARCH: "amd64"` и `ReleaseURL`
- **THEN** запрашивается артефакт `ctx-windows-amd64.exe`, сверяется его SHA-256 и в `UpgradeResult.AssetName` возвращается `"ctx-windows-amd64.exe"`

#### Scenario: ctx upgrade использует cli.effectiveURL() с приоритетом --url и активного профиля
- **GIVEN** герметичный `CTX_HOME` с другим URL в `config.yaml` и локальный тестовый сервер релизов, переданный через `--url` (или активный профиль `credentials.json`)
- **WHEN** выполняется `ctx upgrade --url <test-server> --json`
- **THEN** запрос `/api/v1/version` и `/downloads/checksums.txt` отправляется на `<test-server>`, определенный через `cli.effectiveURL()`

### Requirement: Корректное определение корня репозитория и измененных файлов в ctx agent close

Команда `AgentCloseCmd.Run` (`cmd/ctx/agent_close.go`) MUST определять корень git-репозитория через `git -C <repo> rev-parse --show-toplevel` до поиска и архивации `openspec/changes/<change>`, чтобы вызов `ctx agent close --change <slug>` корректно работал из любого подкаталога репозитория. Функция `collectGitCommitReport` MUST вызывать `git diff-tree --no-commit-id --name-only -r -m --first-parent --root <sha>` для полного извлечения списка измененных файлов как для обычных коммитов, так и для root-коммита и merge-коммита.

#### Scenario: ctx agent close --change находит и архивирует изменение при запуске из подкаталога
- **GIVEN** git-репозиторий с валидным активным изменением `openspec/changes/demo-change/` и подкаталогом `sub/dir`
- **WHEN** выполняется `ctx agent close --task <id> --summary "Done" --repo <repo>/sub/dir --change demo-change`
- **THEN** корень репозитория определяется через `git rev-parse --show-toplevel`, изменение `demo-change` архивируется в `openspec/changes/archive/` и задача закрывается в CTX Hub

#### Scenario: collectGitCommitReport извлекает список файлов для root-коммита и merge-коммита
- **GIVEN** временный git-репозиторий, содержащий начальный root-коммит с файлом `init.txt` и последующий merge-коммит (`--no-ff`), добавляющий `feature.go`
- **WHEN** вызывается `collectGitCommitReport` для SHA root-коммита и для SHA merge-коммита
- **THEN** для root-коммита возвращается `["init.txt"]`, а для merge-коммита возвращается `["feature.go"]`

### Requirement: Приоритетное разрешение session_id при синхронизации lease worktree

Функция `SyncWorktreeLeaseState` (`internal/ctxclient/lease_sync.go`) MUST определять локальный `session_id` агента (с санитизацией через `contracts.SanitizeAgentSession`) в строгом порядке приоритета: `SDD_SESSION_ID` -> `AGY_CONVERSATION_ID` -> `CODEX_SESSION_ID` -> `PI_SESSION_ID` -> `binding.AgentConversationID` (из `.ctx/session.json`), вместо чтения несуществующей переменной `SDD_AGENT_SESSION_ID`, сохраняя последующее переиспользование `session_id` существующего активного lease на сервере и fallback `ctx-cli-<worktree>`.

#### Scenario: SyncWorktreeLeaseState выбирает session_id по приоритету переменных окружения и session.json
- **GIVEN** worktree с `.ctx/session.json`, содержащим `agent_conversation_id: "conv-from-binding"`, и тестовый HTTP-сервер CTX Hub без активного lease для этого worktree
- **WHEN** `SyncWorktreeLeaseState` вызывается сначала при пустых переменных окружения, затем с `AGY_CONVERSATION_ID="agy-42"`, а затем с `SDD_SESSION_ID="sdd-99"` и `AGY_CONVERSATION_ID="agy-42"`
- **THEN** в payload `POST /api/v1/leases/heartbeat` передается `"conv-from-binding"`, затем `"agy-42"`, и затем `"sdd-99"` соответственно

### Requirement: Релизная готовность и переносимость Docker-манифестов локального и быстрого контуров

Файлы развертывания в `deploy/docker/` MUST соответствовать инвариантам стека и не содержать конфликтующих сетевых алиасов или персональных путей хоста:
- `deploy/docker/docker-compose.local.yml` MUST использовать образ `postgres:17-alpine` с томом `/var/lib/postgresql/data` и MUST NOT назначать сервису `postgres` сетевые алиасы `sdd-control-plane` или `control-plane`.
- `deploy/docker/Dockerfile.control-plane.local` MUST устанавливать пакеты `git`, `ca-certificates` и `postgresql17-client`.
- `deploy/docker/Dockerfile.control-plane.fast` MUST устанавливать `postgresql17-client` и создавать каталог `/var/lib/sdd/backups` с владельцем `sdd:sdd`.
- `deploy/docker/Dockerfile.control-plane` MUST объявлять `ARG VERSION=dev` и передавать `-ldflags="-s -w -X main.Version=${VERSION}"` в команду `go build`.
- `deploy/docker/docker-compose.fast.yml` MUST NOT содержать активные личные host-маунты (`../../../ri-adapter-bki-formats`, `../../../rint-docs`, `../../../analytics`) в секции `volumes` (допускается только закомментированный пример) и MUST указывать `.runtime/linux-bin/ctx-serve` в заголовке комментария.

#### Scenario: docker-compose.local.yml использует postgres:17-alpine без конфликтующих алиасов на postgres
- **GIVEN** файл `deploy/docker/docker-compose.local.yml`
- **WHEN** проверяется конфигурация сервисов `postgres` и `ctx-serve`
- **THEN** сервис `postgres` использует `postgres:17-alpine` с томом `/var/lib/postgresql/data` и подключен к `sdd-net` без алиасов `sdd-control-plane` и `control-plane`, которые остаются только на `ctx-serve`

#### Scenario: Dockerfile-образы control-plane устанавливают зависимости, каталог бэкапов и версию
- **GIVEN** файлы `deploy/docker/Dockerfile.control-plane`, `deploy/docker/Dockerfile.control-plane.fast` и `deploy/docker/Dockerfile.control-plane.local`
- **WHEN** инспектируются инструкции сборки этих образов
- **THEN** `Dockerfile.control-plane` содержит `ARG VERSION=dev` и `-X main.Version=${VERSION}`, `Dockerfile.control-plane.fast` устанавливает `postgresql17-client` и создает `/var/lib/sdd/backups` с `chown sdd:sdd`, а `Dockerfile.control-plane.local` устанавливает `git`, `ca-certificates` и `postgresql17-client`

#### Scenario: docker-compose.fast.yml переносим и не содержит активных личных host-маунтов
- **GIVEN** файл `deploy/docker/docker-compose.fast.yml`
- **WHEN** разбирается YAML-структура сервиса `ctx-serve` и его шапка
- **THEN** активные `volumes` сервиса `ctx-serve` не содержат путей `../../../ri-adapter-bki-formats`, `../../../rint-docs` или `../../../analytics`, а заголовочный комментарий ссылается на `.runtime/linux-bin/ctx-serve`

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

### Requirement: Fail-fast проверка утвержденной спецификации при переходе в phase implement

Команды `ctx agent phase implement` и `ctx worktree phase implement` (`WorktreePhaseCmd.Run` в `cmd/ctx/worktree_audit_cmd.go`) MUST выполнять переход в фазу `implement` через строгий режим `ctxclient.UpdateWorktreePhaseWithOptions` с флагом `RequireApprovedSpec: true` (`internal/ctxclient/worktree.go`). При `phase == implement` и `RequireApprovedSpec == true` функция MUST проверять наличие утвержденной привязки спецификации (`SpecApproved == true`, непустой `SpecSlug` и непустой `SpecSHA256`) **до** материализации `.ctx/brief.md` и записи `.ctx/session.json`. Если утвержденная привязка отсутствует (нет валидного активного изменения OpenSpec, указанное или ранее привязанное изменение не проходит валидацию, либо в сессии отсутствует утвержденный дайджест `SpecSHA256`), команда MUST завершиться с ненулевым кодом возврата и понятным диагностическим сообщением с инструкцией по исправлению (`--spec <change>`, `ctx agent spec validate`, `ctx worktree sync` или `ctx worktree prepare`), MUST NOT изменять `.ctx/session.json` и `.ctx/brief.md` на диске и MUST NOT выполнять побочные вызовы синхронизации этапа задачи, lease heartbeat или публикации L0-заметки в CTX Hub. Команда MUST NOT предоставлять флаг обхода данной проверки. Переходы в фазы `spec` и `review` MUST сохранять работу без требования утвержденной спецификации.

#### Scenario: ctx agent phase implement без утвержденной спецификации отклоняется fail-fast без изменения состояния
- **GIVEN** герметичный git-worktree в фазе `spec` без активных валидных изменений в `openspec/changes/` и с `SpecApproved=false` в `.ctx/session.json`, а также тестовый HTTP-сервер CTX Hub для отслеживания вызовов синхронизации
- **WHEN** выполняется `ctx agent phase implement --dir <worktree>` (или `ctx worktree phase implement --dir <worktree>`)
- **THEN** команда завершается с ошибкой (ненулевой код возврата), сообщение об ошибке указывает на отсутствие утвержденной спецификации и предлагает `--spec <change>` или `ctx worktree prepare`, файл `.ctx/session.json` остается в `phase=spec`, и на сервер CTX Hub не отправляются запросы обновления задачи, lease heartbeat или L0-заметки

#### Scenario: ctx agent phase implement с невалидным локальным изменением OpenSpec отклоняется fail-fast
- **GIVEN** герметичный git-worktree в фазе `spec` с `SpecSlug="broken-spec"` (`SpecApproved=false`), где каталог `openspec/changes/broken-spec/` содержит невалидную спецификацию OpenSpec (например, отсутствует `specs/` или `tasks.md`)
- **WHEN** выполняется `ctx agent phase implement --dir <worktree>` без флага `--spec`
- **THEN** команда завершается с ошибкой до записи `.ctx/session.json`, диагностика ссылается на проблемное изменение и проверку `ctx agent spec validate`, а фаза в `.ctx/session.json` остается `spec`

#### Scenario: ctx agent phase implement с валидным локальным изменением OpenSpec завершается успешно
- **GIVEN** герметичный git-worktree в фазе `spec` с валидным активным изменением `openspec/changes/valid-change/`
- **WHEN** выполняется `ctx agent phase implement --dir <worktree> --spec valid-change` (либо без `--spec`, если это единственное валидное активное изменение)
- **THEN** команда завершается с кодом `0`, закрепляет `SpecSlug="valid-change"`, `SpecApproved=true` и непустой `SpecSHA256` в `.ctx/session.json`, материализует `.ctx/spec.md` и `.ctx/brief.md` и выводит подтверждение обновления фазы в `stdout`

#### Scenario: ctx agent phase implement сохраняет и принимает уже утвержденную привязку из CTX Hub
- **GIVEN** герметичный git-worktree в фазе `spec`, в `.ctx/session.json` которого уже сохранена утвержденная серверная привязка (`SpecSlug="hub-spec"`, `SpecApproved=true`, непустой `SpecSHA256`), при отсутствии локального каталога `openspec/changes/hub-spec/`
- **WHEN** выполняется `ctx agent phase implement --dir <worktree>`
- **THEN** команда завершается с кодом `0`, переводит `.ctx/session.json` в `phase=implement` и сохраняет исходные `SpecSlug="hub-spec"`, `SpecApproved=true` и `SpecSHA256`

#### Scenario: ctx agent phase spec и review не требуют утвержденной спецификации
- **GIVEN** герметичный git-worktree без активных изменений OpenSpec и с `SpecApproved=false`
- **WHEN** последовательно выполняются `ctx agent phase review --dir <worktree>` и `ctx agent phase spec --dir <worktree>`
- **THEN** обе команды завершаются с кодом `0` и корректно обновляют фазу в `.ctx/session.json`

### Requirement: Устранение тихих ошибок синхронизации задач с CTX Hub в StartFeature

Функция `StartFeature` (`internal/ctxclient/workflow.go`, команды `ctx agent start` и `ctx start`) MUST NOT молча отбрасывать ошибки вызовов CTX Hub при создании или обновлении серверной задачи:
- При явном указании `opts.Ticket != ""` (`--ticket`) отсутствие настроенного `client` с непустым `BaseURL`, а также любая ошибка или пустой идентификатор от `ResolveProjectTask`, `GetTask` или `PatchTask` MUST приводить к fail-fast отказу: `StartFeature` MUST выполнить откат созданного worktree и локальной ветки `feat/<slug>` через `rollbackStart()` и вернуть диагностическую ошибку с указанием неудавшейся операции (`ResolveProjectTask`, `GetTask` или `PatchTask`).
- В ветке без `opts.Ticket` (`ticket == ""`), если `ListTasksByChangeSlug` завершился успешно и активная незакрытая задача с совпадающим `ChangeSlug` не найдена, любая ошибка вызова `CreateTask` или пустой идентификатор созданной задачи MUST приводить к fail-fast отказу: `StartFeature` MUST выполнить откат worktree и локальной ветки `feat/<slug>` через `rollbackStart()` и вернуть диагностическую ошибку с указанием операции `CreateTask`.
- В ветке без `opts.Ticket`, если `client != nil && BaseURL != ""` и запрос `ListTasksByChangeSlug` завершился ошибкой (офлайн-режим или недоступность CTX Hub), `StartFeature` SHOULD сохранить локальное создание worktree и каркаса OpenSpec, но MUST записать санитизированное описание ошибки в `StartFeatureResult.SyncError` (`json:"sync_error,omitempty"`). Команды `AgentStartCmd.Run` (`cmd/ctx/agent_cmd.go`) и `StartCmd.Run` (`cmd/ctx/core_cmd.go`) MUST выводить предупреждение в `cli.stderr()` при непустом `res.SyncError`.
- Диагностические ошибки и `SyncError` MUST NOT содержать сырые PII, учетные данные или bearer-токены.

#### Scenario: StartFeature откатывает worktree и ветку при ошибке CreateTask
- **GIVEN** герметичный git-репозиторий и тестовый HTTP-сервер CTX Hub, на котором `GET /api/v1/tasks` (`ListTasksByChangeSlug`) возвращает пустой список с HTTP `200`, а `POST /api/v1/tasks` (`CreateTask`) возвращает ошибку HTTP `500` (или `403`)
- **WHEN** вызывается `StartFeature` (или `ctx agent start fail-create --why "Проверка CreateTask" --repo <repo>`)
- **THEN** вызов завершается с ошибкой, содержащей `CreateTask` и причину отказа, созданный каталог worktree удален с диска, а локальная ветка `feat/fail-create` отсутствует в `git branch --list`

#### Scenario: StartFeature с --ticket откатывает worktree и ветку при ошибке PatchTask
- **GIVEN** герметичный git-репозиторий и тестовый HTTP-сервер CTX Hub, на котором `ResolveProjectTask` и `GET /api/v1/tasks/{id}` завершаются успешно для задачи со статусом `todo` (требующей обновления через `PatchTask`), а `PATCH /api/v1/tasks/{id}` возвращает HTTP `409` (или `500`)
- **WHEN** вызывается `StartFeature` с `Ticket: "SDD-77"` (или `ctx agent start fail-patch --ticket SDD-77 --why "Проверка PatchTask" --repo <repo>`)
- **THEN** вызов завершается с ошибкой, содержащей `PatchTask` и идентификатор задачи, созданный worktree удален с диска, а локальная ветка `feat/fail-patch` отсутствует в `git branch --list`

#### Scenario: StartFeature с --ticket откатывает worktree и ветку при ошибке ResolveProjectTask, GetTask или отсутствии URL CTX Hub
- **GIVEN** герметичный git-репозиторий и тестовый HTTP-сервер CTX Hub, возвращающий HTTP `500` на `ResolveProjectTask` или `GetTask` (либо вызов `StartFeature` с `client == nil` и `Ticket: "SDD-88"`)
- **WHEN** вызывается `StartFeature` с `Ticket: "SDD-88"`
- **THEN** вызов завершается с явной ошибкой привязки тикета, worktree удален с диска, а ветка `feat/<slug>` отсутствует в `git branch --list`

#### Scenario: StartFeature успешно создает или обновляет задачу в CTX Hub без ошибок синхронизации
- **GIVEN** герметичный git-репозиторий и тестовый HTTP-сервер CTX Hub с рабочими обработчиками `ListTasksByChangeSlug`, `CreateTask`, `ResolveProjectTask`, `GetTask` и `PatchTask`
- **WHEN** вызывается `ctx agent start ok-feat --why "Успешный старт" --repo <repo>` (и отдельно вариант с `--ticket`)
- **THEN** команда завершается с кодом `0`, возвращает непустой `TaskID`, оставляет `StartFeatureResult.SyncError == ""`, сохраняет `TaskID` в `.ctx/session.json` и `.task-id` и не выводит предупреждений синхронизации в `stderr`

#### Scenario: StartFeature без --ticket сохраняет офлайн-старт и сообщает о недоступности CTX Hub в SyncError и stderr
- **GIVEN** герметичный git-репозиторий и настроенный клиент с недоступным URL CTX Hub (ошибка соединения или HTTP `503`/`404` на `ListTasksByChangeSlug`), без флага `--ticket`
- **WHEN** выполняется `ctx agent start offline-warn --why "Проверка офлайн-предупреждения" --repo <repo>` (или прямой вызов `StartFeature`)
- **THEN** worktree и валидный каркас OpenSpec успешно создаются (`TaskID == ""`), поле `StartFeatureResult.SyncError` содержит диагностику сбоя синхронизации, а `cli.stderr()` содержит строку предупреждения `ПРЕДУПРЕЖДЕНИЕ:` без раскрытия токенов или PII

### Requirement: Компактный вывод по умолчанию для `ctx agent page wait`
Команда `ctx agent page wait` SHALL исключать `page.body_markdown` (устанавливать пустую строку) из своего JSON-вывода по умолчанию, чтобы решения по чекпоинтам не инжектировали повторно многокилобайтные тексты OpenSpec в контекст агента, сохраняя при этом все поля решения (`page.id`, `page.status`, `page.response`, `page_url`). Передача флага `--full` SHALL сохранять полное содержимое `page.body_markdown`.

#### Scenario: Вызов page wait по умолчанию очищает body_markdown, сохраняя поля ответа
- **GIVEN** страница действия с полученным ответом и объемным полем `body_markdown`
- **WHEN** агент запускает `ctx agent page wait --id <uuid>` без флага `--full`
- **THEN** JSON-вывод содержит `page.status == "answered"`, `page.response.selected_ids`, `page.response.comment` и `page_url`
- **AND** поле `page.body_markdown` является пустым

#### Scenario: Вызов page wait с флагом --full сохраняет body_markdown
- **GIVEN** страница действия с полученным ответом и непустым полем `body_markdown`
- **WHEN** агент запускает `ctx agent page wait --id <uuid> --full`
- **THEN** JSON-вывод сохраняет исходное значение `page.body_markdown`

### Requirement: Быстрый и компактный `ctx agent brief` с подсказками для агентов
Команда `ctx agent brief` SHALL поддерживать флаг `--full` (по умолчанию `false`). Когда флаги `--full` и `--json` не заданы, `ctx agent brief` SHALL пропускать попарные межworktree-сканирования `merge-tree` сложности `O(N^2)` и мультиworktree-сканирования волн, ограничивать выводимый список связанных worktree 5 приоритетными записями с подсказкой о переполнении, сводить `WavePlan` к одной компактной строке и выдавать команды `ctx agent ...` в подсказках `NextStep` и подсказках по дрейфу вместо команд, предназначенных только для человека.

#### Scenario: Агентский brief выводит подсказки агентского CLI и компактную сводку волн
- **GIVEN** репозиторий с активными изменениями и без флага `--full`
- **WHEN** агент запускает `ctx agent brief --dir .`
- **THEN** подсказка `Следующий:` ссылается на `ctx agent start <slug> --why "..."` (а не на `ctx start <slug>`)
- **AND** связанные worktree сверх 5 и полные списки волн сворачиваются компактно с командами-указателями

### Requirement: Явный флаг `--capability` в `ctx agent start`
Команда `ctx agent start` SHALL принимать опциональный флаг `--capability` (алиас `--cap`) и передавать его в `ScaffoldOpenSpecChange`, чтобы исходная дельта-спецификация создавалась непосредственно в `specs/<capability>/spec.md`. При отсутствии флага SHALL сохраняться существующее поведение отката к канонической возможности.

#### Scenario: Команда start создает каркас непосредственно в запрошенной возможности
- **GIVEN** репозиторий с `canonical_capabilities`, содержащим `ctx-cli-and-home` и `context-pack`
- **WHEN** агент запускает `ctx agent start my-pack-fix --why "Fix pack" --capability context-pack`
- **THEN** создается файл `openspec/changes/my-pack-fix/specs/context-pack/spec.md`
- **AND** лишняя заглушка `specs/ctx-cli-and-home/spec.md` не создается

### Requirement: Согласованный вывод по умолчанию в `maintainers list` и алиасы флагов `--task`/`--task-id`
Команда `ctx agent maintainers list` SHALL выводить компактный текст, удобный для человека и агента, по умолчанию и чистый JSON без `$schema` при передаче `--json`. Подкоманды `ctx agent`, принимающие идентификатор задачи (`page create`, `mail`, `close`, `lease register`, `handoff`, `maintainers resolve`), SHALL принимать как `--task`, так и `--task-id`.

#### Scenario: Команда maintainers list по умолчанию выводит компактный текст и удаляет схему в JSON
- **GIVEN** настроенный мейнтейнер возможности в CTX Hub
- **WHEN** агент запускает `ctx agent maintainers list` без флага `--json`
- **THEN** выводится компактный текст со списком `capability -> reviewer`
- **AND** с флагом `--json` выводится валидный JSON без `$schema`

#### Scenario: Алиасы флага задачи принимаются во всех агентских командах
- **GIVEN** агент вызывает `ctx agent page create --task <uuid>` или `ctx agent close --task-id <uuid>`
- **WHEN** CLI разбирает аргументы
- **THEN** оба флага `--task` и `--task-id` привязываются к идентификатору задачи без ошибок неизвестного флага

### Requirement: Ограниченный таймаут заголовков ответа SSE и чтение тела ошибок non-200
Когда `Client.StreamEvents` (`internal/ctxclient/sse.go`) открывает SSE-поток, он MUST использовать клонированный `*http.Transport` с ограниченным `ResponseHeaderTimeout` (по умолчанию `15s`, переопределяется через `SSEOptions.ResponseHeaderTimeout`) без мутации `http.DefaultTransport` или `Client.HTTP.Transport` вызывающей стороны, чтобы зависшие серверы, принимающие TCP без отправки HTTP-заголовков, срабатывали по таймауту и переподключались вместо бесконечного ожидания.
Когда `streamOnce` или `ListEventsOnce` получает HTTP-ответ не 200 (или `>= 400`), он SHALL прочитать ограниченное тело ошибки (до `4096` байт), вычитать небольшой остаток в пределах безопасного лимита перед закрытием `resp.Body` для переиспользования соединения и заполнить `*APIError.Body` обрезанным непустым текстом ответа (с откатом к `resp.Status`).

#### Scenario: Зависшие заголовки SSE-ответа вызывают таймаут и переподключение
- **GIVEN** сервер `httptest.Server`, первый запрос которого к `/api/v1/events` блокируется до отправки заголовков ответа, а второй запрос отдает валидное SSE-событие
- **WHEN** `Client.StreamEvents` запускается с короткими `ResponseHeaderTimeout` и `InitialBackoff`
- **THEN** первая попытка завершается по таймауту и порождает `SSEReconnecting`
- **AND** вторая попытка подключается и доставляет SSE-событие

#### Scenario: Ответ SSE с кодом non-200 вычитывает ограниченное тело и возвращает текст ошибки
- **GIVEN** сервер `httptest.Server`, возвращающий HTTP `503` с телом `backend overloaded` на `/api/v1/events`
- **WHEN** `streamOnce` или `ListEventsOnce` обращается к `/api/v1/events`
- **THEN** возвращенный `*APIError` имеет `StatusCode == 503` и `Body`, содержащий `backend overloaded`
- **AND** тело ответа вычитывается и закрывается в пределах ограниченного лимита чтения

### Requirement: Параллельные запросы к CTX Hub после проверки health в BuildBrief
Когда `BuildBriefWithOptions` (`internal/ctxclient/brief.go`) получает успешный ответ от `client.Health`, он SHALL выполнять три независимых последующих запроса к Hub (`client.ListProposals` для ожидающих предложений, `GET /api/v1/inbox?scope=mine` и `GET /api/v1/leases?active_only=true`) параллельно с помощью `sync.WaitGroup`.
Каждая горутина MUST применять собственный ограниченный таймаут на вызов (`1500ms`), производный от `ctx`, и MUST писать исключительно в собственную локальную переменную, присваивая результаты в `cpSummary` и `activeLeases` только после завершения `Wait()`, чтобы выполнение было свободно от гонок под `go test -race`.

#### Scenario: BuildBrief выполняет post-health запросы к Hub конкурентно без гонок данных
- **GIVEN** сервер `httptest.Server`, на котором `/api/v1/proposals`, `/api/v1/inbox` и `/api/v1/leases` задерживаются на `150ms` перед возвратом валидного JSON
- **WHEN** `BuildBrief` выполняется против этого сервера под `-race`
- **THEN** `PendingProposals`, `OpenInboxCount` и `ActiveLeases` заполняются точно
- **AND** суммарное время post-health запросов существенно меньше суммы всех трех последовательных задержек

### Requirement: Read-only предпроверка конфликтов merge-tree до архивации OpenSpec в FinishChange

Когда `FinishChange` (`internal/ctxclient/agent_ops.go`) вызывается с `opts.Merge == true` и `HEAD` worktree фичи еще не является предком целевой базовой ветки (`AlreadyMerged`), `FinishChange` MUST выполнить read-only предпроверку конфликтов `git merge-tree --write-tree` (`preflightFinishMergeConflicts` в `internal/ctxclient/agent_finish_paths.go`, <= 120 LOC), сравнивая целевую базовую ветку в `mainRoot` с текущим `HEAD` worktree ДО вызова `ArchiveChange` и создания каких-либо коммитов.

Если `merge-tree` обнаруживает конфликт, который невозможно чисто разрешить семантическим 3-way слиянием спецификаций OpenSpec (`tryResolveSemanticSpecMergeForRefs`), либо `git merge-tree` завершается неожиданной ошибкой выполнения, `FinishChange` MUST немедленно завершиться fail-fast до архивации. При fail-fast отклонении `FinishChange` MUST оставить `openspec/changes/<slug>/`, `openspec/specs/`, `.ctx/session.json` (`phase`, `spec_slug` и `spec_sha256`), `HEAD` ветки фичи и `mainRoot` полностью нетронутыми и MUST вернуть понятную ошибку со списком конфликтующих путей и инструкцией выполнить `ctx agent merge-sync --dir <worktree>`.

При `opts.Merge == false` функция `FinishChange` MUST NOT выполнять `preflightFinishMergeConflicts`. При `opts.Merge == true` и успешной предпроверке `FinishChange` MUST сохранять проверку `GitMergeTreeCheckRefs` после коммита внутри блокировки слияния перед `git merge` в качестве дополнительной линии защиты.

#### Scenario: Конфликт production-файла прерывает FinishChange до архивации и сохраняет сессию
- **GIVEN** связанный worktree фичи на `feat/<slug>` в `phase=implement` или `phase=review` с активным `openspec/changes/<slug>/`, закрепленным `.ctx/session.json` и закоммиченной правкой production-файла (например, `internal/app.go`), конфликтующей с более новым коммитом на целевой базовой ветке `main`
- **WHEN** `FinishChange` вызывается с `Merge: true`
- **THEN** `preflightFinishMergeConflicts` обнаруживает конфликт через read-only `git merge-tree --write-tree` и завершается fail-fast ДО запуска `ArchiveChange`
- **AND** `openspec/changes/<slug>/` остается неархивированным, `.ctx/session.json` сохраняет исходные `phase`, `spec_slug` и `spec_sha256`, `HEAD` ветки фичи и `main` остаются чистыми и неизменными (без `MERGE_HEAD`), а ошибка перечисляет `internal/app.go` и указывает выполнить `ctx agent merge-sync --dir <worktree>`

#### Scenario: Чистая разошедшаяся ветка фичи проходит предпроверку и сливается чисто
- **GIVEN** связанный worktree фичи на `feat/<slug>` с закоммиченным неконфликтующим изменением, разошедшимся с `main`, и активным валидным `openspec/changes/<slug>/`
- **WHEN** `FinishChange` вызывается с `CommitMessage` и `Merge: true`
- **THEN** `preflightFinishMergeConflicts` завершается успешно без изменения `main` или worktree фичи
- **AND** `FinishChange` архивирует OpenSpec, коммитит архив и чисто сливает `feat/<slug>` в `main` (`Merged == true`)

#### Scenario: Уже слитая ветка пропускает отказ предпроверки и завершается идемпотентно
- **GIVEN** связанный worktree фичи, чей `HEAD` уже является предком `main` и чье изменение уже архивировано
- **WHEN** `FinishChange` вызывается с `Merge: true`
- **THEN** `preflightFinishMergeConflicts` распознает отношение предка и возвращает `nil`
- **AND** `FinishChange` завершается идемпотентно с `Merged == true` и `AlreadyMerged == true`

#### Scenario: Семантически разрешимые конфликты спецификаций допускают слияние, а реальные конфликты спецификаций отклоняются до архивации
- **GIVEN** связанный worktree фичи, чей закоммиченный `HEAD` конфликтует с `main` исключительно в `openspec/specs/<cap>/spec.md`
- **WHEN** `FinishChange` вызывается с `Merge: true` для (a) непересекающихся требований, чисто разрешаемых через `tryResolveSemanticSpecMergeForRefs`, и (b) пересекающихся правок одного требования, не проходящих семантическое 3-way слияние
- **THEN** случай (a) проходит `preflightFinishMergeConflicts` и чисто завершает семантическое слияние
- **AND** случай (b) завершается fail-fast до `ArchiveChange`, оставляя `openspec/changes/<slug>/` и `.ctx/session.json` нетронутыми с ошибкой, указывающей конфликтующее требование и `ctx agent merge-sync --dir <worktree>`

#### Scenario: FinishChange без Merge пропускает предпроверку merge-tree
- **GIVEN** связанный worktree фичи с закоммиченным production-файлом, конфликтующим с `main`, и активным `openspec/changes/<slug>/`
- **WHEN** `FinishChange` вызывается с `CommitMessage` и `Merge: false`
- **THEN** `preflightFinishMergeConflicts` пропускается, а `FinishChange` архивирует и коммитит изменение в ветке фичи без ошибки конфликта слияния

#### Scenario: Проверка merge-tree после коммита продолжает защищать от конфликтов архивации или незакоммиченных правок
- **GIVEN** связанный worktree фичи, чей `HEAD` чист относительно `main`, но коммит архивации или новая правка рабочей копии вносит конфликт с `main`
- **WHEN** `FinishChange` вызывается с `CommitMessage` и `Merge: true`
- **THEN** проверка `GitMergeTreeCheckRefs` после коммита внутри `sdd-merge.lock` перехватывает конфликт перед `git merge`
- **AND** `FinishChange` возвращает ошибку конфликта слияния с инструкцией `ctx agent merge-sync --dir <worktree>`, оставляя `main` чистым на прежнем `HEAD`

### Requirement: Выбор языка спецификаций при инициализации репозитория (ctx init --lang)
Команда `ctx init` SHALL поддерживать необязательный флаг `--lang` (алиас `--language`) со значениями `ru` или `en`. При указании флага команда MUST валидировать значение до внесения изменений на диск и записывать `language: <lang>` в `openspec/config.yaml` как при создании нового файла, так и при обновлении существующего `openspec/config.yaml` без перезаписи остальных секций.

#### Scenario: Инициализация нового репозитория с флагом --lang ru
- **GIVEN** новый Git-репозиторий без каталога `openspec/`
- **WHEN** разработчик запускает `ctx init --dir <repo> --lang ru`
- **THEN** создается `openspec/config.yaml` с полем `language: ru`, а `InitRepoResult.Language` содержит `"ru"`

#### Scenario: Обновление языка в существующем репозитории без --force
- **GIVEN** Git-репозиторий с существующим `openspec/config.yaml`, содержащим `canonical_capabilities` и `rules`
- **WHEN** разработчик запускает `ctx init --dir <repo> --lang ru`
- **THEN** в `openspec/config.yaml` добавляется или обновляется `language: ru` без потери существующих секций, а шаг `openspec_config` получает статус `updated`

#### Scenario: Неподдерживаемое значение --lang отклоняется до записи файлов
- **GIVEN** Git-репозиторий
- **WHEN** разработчик запускает `ctx init --dir <repo> --lang fr`
- **THEN** команда завершается с ненулевым кодом возврата и понятным сообщением об ошибке, не создавая и не изменяя файлы

### Requirement: Просмотр и переключение языка спецификаций (ctx spec lang / ctx agent spec lang)
Команды `ctx spec lang` и `ctx agent spec lang` SHALL позволять просмотреть текущий настроенный и эффективный язык из `openspec/config.yaml` (без позиционного аргумента) либо переключить его на `ru` или `en` (с позиционным аргументом).

#### Scenario: Просмотр текущего языка спецификаций
- **GIVEN** репозиторий с `openspec/config.yaml`, где задано `language: ru`
- **WHEN** выполняется `ctx agent spec lang --dir <repo>`
- **THEN** команда выводит текущий язык `ru` и завершается с кодом 0

#### Scenario: Переключение языка спецификаций командой spec lang
- **GIVEN** репозиторий с `openspec/config.yaml`
- **WHEN** выполняется `ctx spec lang en --dir <repo>`
- **THEN** поле `language` в `openspec/config.yaml` обновляется на `en`, а все остальные секции конфигурации сохраняются

### Requirement: Переопределение языка каркаса в ctx agent start и локализация черновика AGENTS.md
Команда `ctx agent start` SHALL поддерживать необязательный флаг `--lang` (алиас `--language`) для явного выбора языка создаваемого каркаса OpenSpec поверх значения в `openspec/config.yaml`. Генератор черновиков `openspec.GenerateDiscoverDrafts` SHOULD формировать стартовый `AGENTS.md` на языке `cfg.EffectiveLanguage()`.

#### Scenario: Запуск ctx agent start с явным --lang ru
- **GIVEN** репозиторий без поля `language` в `openspec/config.yaml`
- **WHEN** агент запускает `ctx agent start demo-feature --why "Тест" --lang ru`
- **THEN** каркас изменения в `openspec/changes/demo-feature/` создается на русском языке и проходит `ctx agent spec validate`

#### Scenario: Генерация черновика AGENTS.md учитывает language=ru
- **GIVEN** репозиторий с `openspec/config.yaml`, содержащим `language: ru`
- **WHEN** вызывается `openspec.GenerateDiscoverDrafts`
- **THEN** созданный `AGENTS.md` содержит русскоязычные заголовки и инструкции верификации

### Requirement: Короткая операторская команда `ctx apply --bundle` для переноса комплектов в защищенные пути
Операторская команда `ctx apply` SHALL поддерживать флаг `--bundle` (и опциональный `--change <slug>`), позволяющий человеку одной короткой строкой (`ctx apply --bundle`) безопасно перенести подготовленный агентом комплект из `<wt>/openspec/changes/<slug>/bundle/` в целевые файлы соответствующего worktree без длинных многострочных команд `rsync`/`rm`:
- поиск ожидающих каталогов `openspec/changes/*/bundle/` выполняется в текущем каталоге и во всех связанных git worktree (`git worktree list --porcelain`);
- при наличии более одного комплекта без `--change` команда завершается fail-closed ошибкой со списком найденных `<slug>`;
- команда отклоняет symlinks и любые пути, выходящие за пределы границ целевого worktree (`..` или абсолютные пути);
- при `--dry-run` (и/или `--json`) выводится точный план копирования без изменения файлов;
- после успешного переноса каталог `bundle/` и сопутствующий `apply.sh` (при наличии) автоматически удаляются, а стандартный режим `ctx apply` без `--bundle` не изменяется.

#### Scenario: Оператор применяет комплект из корня репозитория одной короткой командой
- **GIVEN** связанный worktree содержит `openspec/changes/demo-skill/proposal.md` (`owned_paths: [.agents/skills/ctx]`), `bundle/SKILL.md` и вспомогательный `apply.sh`
- **WHEN** оператор запускает `ctx apply --bundle` из корня основного репозитория
- **THEN** файл `SKILL.md` копируется в `<wt>/.agents/skills/ctx/SKILL.md`
- **AND** каталоги/файлы `bundle/` и `apply.sh` удаляются, а в stdout выводится краткий итог переноса

#### Scenario: Fail-closed защита при нескольких комплектах, symlinks или path traversal
- **GIVEN** каталог `bundle/` содержит символическую ссылку или найдено два разных активных комплекта `bundle/` без флага `--change`
- **WHEN** оператор запускает `ctx apply --bundle`
- **THEN** команда завершается ненулевым кодом с понятной диагностикой и не изменяет ни один целевой файл

### Requirement: Декларативная очередь типизированных операторских действий (internal/ctxclient)

Пакет `internal/ctxclient` MUST предоставлять декларативную очередь типизированных операторских действий (`OperatorAction`, `LoadOperatorQueue`, `EnqueueOperatorAction`, `RemoveOperatorAction`, `ClearOperatorQueue`, `ValidateOperatorAction`), хранящуюся в не отслеживаемом Git файле `<git-common-dir>/sdd-operator-queue.json` с правами `0600` и атомарной записью через `github.com/google/renameio/v2`.

Очередь MUST поддерживать исключительно строгий allowlist из пяти типов действий: `apply_bundle`, `prune_worktree`, `commit_paths`, `rebuild` (цели из множества `auto`, `install-local`, `reload-cp`) и `git_push`. Произвольные shell-команды MUST NOT допускаться.

При загрузке, добавлении и повторной валидации перед исполнением очередь MUST работать в режиме fail-closed:
- отклонять символические ссылки по пути файла очереди (`os.Lstat`);
- отклонять любые параметры с ведущим дефисом `-`, символами NUL, path traversal (`..`), абсолютными путями в `commit_paths` и защищенными путями учетных данных (`.env`, `credentials.json`, `.git/`);
- выполнять fail-closed сканирование `Reason` и `CommitMessage` через `internal/security` и отклонять запись при обнаружении секретов;
- дедуплицировать повторное добавление идентичного действия по его каноническому ключу без создания дублей.

#### Scenario: Атомарная постановка, дедупликация и очистка очереди в общем каталоге Git
- **GIVEN** временный git-репозиторий со связанным worktree `.worktrees/feat-demo`
- **WHEN** `EnqueueOperatorAction` вызывается дважды из связанного worktree с тем же действием `rebuild` (`install-local`) и разным `Reason`, а затем вызывается `LoadOperatorQueue` из корня основного репозитория
- **THEN** файл `<git-common-dir>/sdd-operator-queue.json` имеет права `0600`, не отображается в `git status`, содержит ровно одну обновленную запись, а вызов `RemoveOperatorAction` удаляет ее и сохраняет пустую очередь

#### Scenario: Fail-closed отклонение произвольных типов, секретов, симлинков и инъекций аргументов
- **GIVEN** временный git-репозиторий
- **WHEN** предпринимаются попытки добавить действие с неизвестным типом, `Reason`/`CommitMessage` с тестовым секретом, путем `../secret` или `.env` в `commit_paths`, `Branch` начинающимся с `-`, либо прочитать очередь, замененную символической ссылкой
- **THEN** каждая такая операция завершается ошибкой и не модифицирует состояние очереди или целевых файлов

### Requirement: Неинтерактивные команды агента ctx agent ops и видимость очереди в ctx brief / ctx status

Пространство команд `ctx agent` SHALL предоставлять подкоманду `ctx agent ops` (`add`, `list`, `clear`) для постановки, просмотра (включая `--json`) и очистки типизированных операторских действий без возможности их выполнения. Сводка `BriefSummary` (`internal/ctxclient/brief.go`) SHALL включать поле `PendingOperatorActions`, а команды `ctx brief` и `ctx status` SHALL выводить подсказку с количеством ожидающих действий и рекомендацией выполнить `ctx apply`, если очередь не пуста.

#### Scenario: Агент ставит и просматривает действия через ctx agent ops, а ctx status показывает подсказку
- **GIVEN** временный git-репозиторий с чистой очередью
- **WHEN** выполняется `ctx agent ops add rebuild --dir <repo> --target install-local --reason "Пересобрать CLI"`, затем `ctx agent ops list --dir <repo> --json` и `ctx status --dir <repo>`
- **THEN** `ops list --json` возвращает 1 запись с типом `rebuild` и целью `install-local`, `ctx status` выводит уведомление о 1 ожидающем действии оператора и команде `ctx apply`, а `ctx agent ops` не содержит подкоманд исполнения очереди

### Requirement: Единое исполнение очереди, комплектов и пересборки в ctx apply с актуальными префиксами пакетов

Функция `PlanApplyActions` (`cmd/ctx/apply_cmd.go`) MUST дополнительно классифицировать:
- `internal/backup/`, `internal/contracts/`, `internal/ctxpaths/`, `internal/gitops/`, `internal/hubclient/`, `internal/tui/`, `internal/adrparser/` как требующие `install-local`;
- `internal/backup/`, `internal/notify/`, `internal/adrparser/`, `internal/ctxpaths/` как требующие `reload-cp`.

Команда `ctx apply` SHALL поддерживать флаг `--yes` (`-y`) и объединять в едином плане `ApplyPlan` ожидающие элементы очереди (`QueuedActions`), автообнаруженные комплекты `bundle/` (`PendingBundles`) и вычисленные цели пересборки (`install-local`, `reload-cp`):
- при `--dry-run` (и `--dry-run --json`) команда MUST выводить полный объединенный план без мутации репозитория, очереди и маркера `sdd-last-applied-sha`;
- при наличии мутирующих действий очереди (`apply_bundle`, `prune_worktree`, `commit_paths`, `git_push`) без `--yes` в неинтерактивной среде команда MUST завершиться fail-closed ошибкой с подсказкой передать `--yes`, не выполняя ни одного шага;
- при выполнении (`--yes` или подтверждение `[y/N]` в TTY) команда MUST исполнять шаги в детерминированном порядке `apply_bundle` -> `prune_worktree` -> `commit_paths` -> `rebuild` -> `git_push` строго через нативные вызовы `git`/`make` с явными срезами аргументов, проверяя для `prune_worktree`, что путь является связанным worktree (а не корнем репозитория) и не имеет активного `working` lease без `--force`;
- после каждого успешно выполненного шага элемент очереди MUST немедленно удаляться из `sdd-operator-queue.json`, а при сбое одного из шагов уже выполненные элементы не должны оставаться в очереди и повторно выполняться.

#### Scenario: PlanApplyActions учитывает все добавленные пакеты internal/
- **GIVEN** измененные пути `internal/backup/manager.go`, `internal/notify/dispatcher.go`, `internal/tui/inlinehelper/model.go`, `internal/adrparser/parser.go`, `internal/ctxpaths/paths.go`, `internal/gitops/git.go` и `internal/hubclient/client.go`
- **WHEN** для каждого пути вызывается `PlanApplyActions([]string{path}, false)`
- **THEN** `backup`, `adrparser` и `ctxpaths` включают обе цели (`NeedInstallLocal=true` и `NeedReloadCP=true`), `notify` включает `NeedReloadCP=true`, а `tui`, `gitops` и `hubclient` включают `NeedInstallLocal=true`

#### Scenario: Единый ctx apply выполняет commit_paths, prune_worktree и rebuild с пошаговой очисткой очереди
- **GIVEN** временный git-репозиторий с `Makefile` (цель `install-local`), связанным worktree `.worktrees/feat-stale`, измененным файлом `openspec/specs/demo/spec.md` и поставленными через `ctx agent ops add` действиями `prune_worktree`, `commit_paths` и `rebuild`
- **WHEN** сначала выполняется `ctx apply --dir <repo> --dry-run --json`, затем `ctx apply --dir <repo>` без `--yes` в non-TTY, а затем `ctx apply --dir <repo> --yes --json`
- **THEN** `--dry-run --json` показывает все 3 действия без мутаций; запуск без `--yes` в non-TTY отклоняется fail-closed; запуск с `--yes --json` удаляет `.worktrees/feat-stale`, коммитит только `openspec/specs/demo/spec.md`, выполняет `install-local`, обновляет `sdd-last-applied-sha` на новый HEAD и полностью очищает `sdd-operator-queue.json`

#### Scenario: Частичный сбой при исполнении очереди сохраняет прогресс уже выполненных шагов
- **GIVEN** временный git-репозиторий с очередью из `commit_paths` (валидный) и `git_push` (на несуществующий remote `missing-remote`)
- **WHEN** выполняется `ctx apply --dir <repo> --yes`
- **THEN** шаг `commit_paths` успешно коммитится и удаляется из очереди, шаг `git_push` возвращает ошибку и остается единственным невыполненным элементом в `sdd-operator-queue.json`

### Requirement: Параллельное обогащение worktree и быстрый компактный `ctx agent brief`
Функции `ListWorktrees` (`internal/ctxclient/worktree.go`) и `collectLinkedWorktreeBriefsWithOptions` (`internal/ctxclient/brief.go`) SHALL оставаться отзывчивыми при большом числе связанных worktree:
- `ListWorktrees` выполняет обогащение записей параллельно в ограниченном пуле воркеров с сохранением детерминированного порядка `git worktree list --porcelain`;
- чтение прогресса задач (`DoneTasks`/`TotalTasks`) в связанных worktree при построении `BriefSummary` выполняется через легкий разбор каталога `openspec/changes/` и `tasks.md` без полного `openspec.ValidateChange` и рекурсивного обхода файлов;
- в компактном режиме (`!full`) `BriefSummary` приоритизирует локальные `.worktrees/` и активные фазы (`implement`/`review`) перед внешними субагентными worktree и ограничивает запуск `git status` на хвосте внешних worktree, сохраняя полный счетчик `len(LinkedWorktrees)` и полную информацию при `--full`.

#### Scenario: Параллельный ListWorktrees и приоритет локальных worktree в компактном brief
- **GIVEN** репозиторий с локальным worktree внутри `.worktrees/feat-active` (`phase=implement`, 1/2 задач в `tasks.md`) и внешним worktree в `phase=spec`
- **WHEN** вызываются `ListWorktrees` и компактный `BuildBriefSummaryWithOptions(..., BriefOptions{Full: false})`
- **THEN** локальный активный worktree возвращается раньше внешнего с точным прогрессом `1/2` и числом `DirtyCount`
- **AND** полный список связанных worktree сохраняет оба элемента без потери записей и без гонок под `-race`

### Requirement: Единые канонические браузерные адреса в CLI, ctxclient и TUI inlinehelper
Клиентские команды `cmd/ctx` (`ctx agent page`, `ctx agent mail`, `ctx agent handoff`, `ctx agent propose`, `ctx proposal create`, `ctx agent spec get`, `ctx spec get`, `ctx team decision`, `ctx open`, `ctx status`), клиент `internal/ctxclient` и интерактивный помощник `internal/tui/inlinehelper` MUST формировать и выводить единые канонические браузерные URL через `internal/contracts` (`JoinBaseURL` и канонические пути от CTX Hub), точно совпадающие с адресом кнопки "Скопировать ссылку" (`data-copy-url`) в Web UI:
- команды `ctx agent page`, `ctx agent mail`, `ctx agent handoff` и `ctx agent propose` MUST объединять `client.BaseURL` с каноническим путем, полученным от CTX Hub (или построенным через `internal/contracts` с безопасным глобальным fallback для legacy-записей без `project_id`);
- команды `ctx agent spec get <slug>` и `ctx spec get <slug>` MUST включать канонический браузерный адрес в поле `spec_url` в режиме `--json` и в строку `Ссылка: <spec_url>` в текстовом выводе;
- команда `ctx open [section]` MUST поддерживать глобальные разделы (`inbox`, `projects`, `team`, всегда в корне) и scoped-разделы (`tasks`, `specs`, `proposals`, `adrs`, `architecture`, `agents`, `events`, `timeline`), учитывая флаги `--project`, `--repo`, `--all-repos` и локальный контекст `ctxclient.ResolveRepoID` (для `timeline` -- проектный путь `/<project>/timeline`, при отсутствии валидного локального контекста -- безопасный откат к корневому разделу `/<section>`);
- TUI `internal/tui/inlinehelper` MUST формировать ссылки на спецификации, предложения, задачи и страницы действий через канонические адреса `internal/contracts` / ответы API с безопасным fallback для legacy-записей.

#### Scenario: Команды ctx agent page, mail, handoff, propose и spec get выводят канонический URL, совпадающий с Web UI
- **GIVEN** настроенный профиль `CTX_HOME` в `t.TempDir()` с базовым URL `https://hub.internal` и тестовый CTX Hub, возвращающий канонические пути для проекта `payments` и репозитория `payments/ledger`
- **WHEN** выполняются `ctx agent page create`, `ctx agent mail send`, `ctx agent handoff create`, `ctx agent propose` и `ctx agent spec get checkout-api --json`
- **THEN** каждая команда выводит полный канонический браузерный URL (`https://hub.internal/payments/pages/<id>`, `https://hub.internal/payments/tasks/SDD-25#msg-<id>`, `https://hub.internal/payments/tasks/SDD-25#handoff-<id>`, `https://hub.internal/payments/proposals/<id>`, а в `spec get --json` поле `spec_url = "https://hub.internal/payments/ledger/specs/checkout-api"`), полностью совпадающий с `data-copy-url` в Web UI.

#### Scenario: Команда ctx open учитывает активный локальный проект или репозиторий и сохраняет глобальные разделы
- **GIVEN** временный репозиторий в `t.TempDir()` с `openspec/architecture.yaml` (`repo_id: payments/ledger`) и профилем `https://hub.internal`
- **WHEN** выполняются `ctx open tasks --print-only`, `ctx open timeline --print-only`, `ctx open inbox --print-only`, `ctx open projects --print-only`, `ctx open specs --project payments --print-only` и `ctx open tasks --all-repos --print-only`
- **THEN** команды выводят `https://hub.internal/payments/ledger/tasks`, `https://hub.internal/payments/timeline`, `https://hub.internal/inbox`, `https://hub.internal/projects`, `https://hub.internal/payments/specs` и `https://hub.internal/tasks` соответственно.

#### Scenario: TUI inlinehelper формирует канонические ссылки ресурсов с безопасным fallback для legacy-записей
- **GIVEN** модель `inlinehelper.Model` с базовым URL `https://hub.internal`, репозиторной спецификацией `payments/ledger` (`checkout-api`), предложением в проекте `payments` и legacy-предложением без `project_id`
- **WHEN** вычисляются браузерные ссылки карточек через `canonicalReviewURL`
- **THEN** репозиторная спецификация получает `https://hub.internal/payments/ledger/specs/checkout-api`, проектное предложение получает `https://hub.internal/payments/proposals/<id>`, а legacy-предложение без проекта безопасно получает `https://hub.internal/proposals/<legacy-id>` без паники и битых `//` путей.

### Requirement: Поле web_url в инструментах Streamable HTTP MCP и fail-closed валидация базового URL
Сервер `ctx-serve` (`cmd/ctx-serve/main.go`) и Streamable HTTP MCP-сервер (`internal/mcp/server.go`) MUST поддерживать необязательную настройку публичного базового URL хаба (`CTX_PUBLIC_URL` / `sddmcp.Options{PublicBaseURL}`) и включать каноническое поле `web_url` в структурированные ответы MCP-инструментов, сформированное строго через `internal/contracts` и `contracts.JoinBaseURL`:
- `sdd_get_spec` MUST возвращать `web_url` для репозиторной (`/<project>/<repo>/specs/<slug>`) или глобальной (`/specs/<slug>`) спецификации;
- `sdd_get_adr` и `sdd_list_adrs` MUST возвращать `web_url` для платформенного (`/<project>/adrs/<id>`) и сервисного (`/<project>/<repo>/adrs/<id>`) ADR;
- `sdd_get_context_pack` и `sdd_search_context` MUST заполнять `web_url` у возвращаемой спецификации, ADR и сопоставленных элементов материалов/поиска при наличии валидного сопоставления в хранилище;
- при заданном `CTX_PUBLIC_URL` `web_url` MUST быть абсолютным URL (`https://<host><canonical_path>`), а при пустом `CTX_PUBLIC_URL` -- валидным каноническим относительным путем (`<canonical_path>`);
- `contracts.JoinBaseURL`, CLI `ctx open` и конфигурация `CTX_PUBLIC_URL` / MCP MUST в режиме fail-closed отклонять невалидный базовый URL (схемы кроме `http`/`https`, наличие userinfo, пустой host, непустые query/fragment) и невалидные пути (`//evil`, `..`, `\`, управляющие символы), никогда не допуская open-redirect или утечки учетных данных в URL.

#### Scenario: Инструменты MCP возвращают каноническое поле web_url с учетом CTX_PUBLIC_URL
- **GIVEN** экземпляр MCP-сервера `sddmcp.NewHandlerWithOptions` с `PublicBaseURL = "https://hub.internal"` (и отдельно с пустым `PublicBaseURL`), зарегистрированным репозиторием `payments/ledger`, спецификацией `checkout-api`, платформенным ADR и сервисным ADR
- **WHEN** авторизованный клиент вызывает `sdd_get_spec`, `sdd_get_adr`, `sdd_list_adrs`, `sdd_get_context_pack` и `sdd_search_context`
- **THEN** при заданном `PublicBaseURL` ответы содержат абсолютные канонические `web_url` (`https://hub.internal/payments/ledger/specs/checkout-api`, `https://hub.internal/payments/adrs/<plat-id>`, `https://hub.internal/payments/ledger/adrs/<svc-id>`), совпадающие с Web UI и CLI, а при пустом `PublicBaseURL` -- соответствующие канонические относительные пути без ведущих двойных слэшей.

#### Scenario: JoinBaseURL, ctx open и MCP отклоняют невалидный базовый URL, userinfo и попытки open-redirect
- **GIVEN** некорректные входные данные: `baseURL = "https://user:pass-token/hub"` (userinfo в URL), `baseURL = "javascript:alert(1)"`, `baseURL = "ftp://hub.internal"`, `canonicalPath = "//evil.example/tasks"`, `canonicalPath = "/payments/../secret"` и неизвестный раздел в `ctx open`
- **WHEN** вызываются `contracts.JoinBaseURL`, `ctx open --print-only` и валидация `CTX_PUBLIC_URL` в `ctx-serve` / `sddmcp`
- **THEN** каждая некорректная комбинация завершается явной ошибкой fail-closed, не формирует битый или внешний URL и не раскрывает переданные учетные данные.
