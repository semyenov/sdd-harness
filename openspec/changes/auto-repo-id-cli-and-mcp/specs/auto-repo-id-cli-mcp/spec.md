# Specification: Auto Repo ID in CLI and MCP

## ADDED Requirements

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
