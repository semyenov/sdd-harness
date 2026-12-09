# Design: brownfield-init-discovery

## Architecture

Функциональность разделена на три слоя с соблюдением C3-границ `openspec/architecture.yaml`:

1. **Leaf-слой анализа (`internal/openspec/discover.go`):**
   - `DiscoveryStatus` (`needs_discovery`, `partial`, `complete`, `greenfield`) и `DiscoveryState`:
     - `Status string`
     - `HasCode bool`
     - `HasArchitectureManifest bool`
     - `HasAgentsMD bool`
     - `BaselineSpecCount int`
     - `MissingArtifacts []string` (подмножество `openspec/architecture.yaml`, `AGENTS.md`, `openspec/specs/`)
   - `InspectDiscoveryState(rootDir string) (*DiscoveryState, error)`: быстрая read-only проверка наличия исходного кода/манифестов сборки и трех базовых артефактов контекста (`openspec/architecture.yaml`, `AGENTS.md`, `openspec/specs/*/spec.md`). Используется в `ctx init` и `ctx agent brief`.
   - `DiscoverReport` и `DiscoverRepository(ctx context.Context, rootDir string) (*DiscoverReport, error)`: детерминированный обход дерева репозитория с жесткими списками исключений (`.git`, `.worktrees`, `node_modules`, `vendor`, `dist`, `build`, `target`, `.venv`, `__pycache__`, `.ctx`, `.context`, `.harness`) и запретом чтения секретных файлов (`.env*`, `*.pem`, `*.key`, `credentials.json`, `session.json`).
   - Извлекаемые секции `DiscoverReport`:
     - `State DiscoveryState`
     - `Languages []LanguageStat` (язык + число файлов, отсортировано по убыванию)
     - `BuildManifests []string` (`go.mod`, `package.json`, `pyproject.toml`, `pom.xml`, `build.gradle*`, `Cargo.toml`, `Makefile`, `Dockerfile`, `docker-compose*.yml`)
     - `Entrypoints []string` (`cmd/*`, `main.*`, `src/main.*`, `index.*`, `app.*`, `manage.py`)
     - `Modules []ModuleSummary` (верхнеуровневые каталоги кода `internal/*`, `pkg/*`, `src/*`, `app/*`, `services/*`, `libs/*` с числом файлов; лимит вывода для компактности)
     - `DatabaseMigrations []string` (каталоги миграций, `sqlc.yaml`, `prisma/schema.prisma`)
     - `Tests TestSummary` (число тестовых файлов и обнаруженные команды проверки из `Makefile` targets / `package.json` scripts / `go.mod`)
     - `CIConfigs []string` (`.github/workflows/*`, `.gitlab-ci.yml`, `Jenkinsfile`, `.harness/checks.json`)
     - `Integrations []string` (детерминированные подсказки внешних систем по именам зависимостей и конфигов: `postgres`, `redis`, `kafka`, `grpc`, `openapi`, `docker`, `kubernetes`, `openviking`)
   - `FormatDiscoverMarkdown(rep *DiscoverReport) string`: детерминированное компактное Markdown-представление для чтения агентом без пересказа дерева файлов.

2. **Оркестрация CLI и брифинга (`internal/ctxclient/`, `cmd/ctx/`):**
   - `cmd/ctx/discover_cmd.go` + регистрация `Discover AgentDiscoverCmd` в `AgentCmd` (`cmd/ctx/agent_cmd.go`):
     - `ctx agent discover [--dir .] [--json]` вызывает `openspec.DiscoverRepository` и печатает Markdown (по умолчанию) или JSON (`--json`).
   - `internal/ctxclient/setup.go` + `cmd/ctx/init_cmd.go`:
     - `InitRepoResult` дополняется полем `DiscoveryState *openspec.DiscoveryState` (`json:"discovery_state,omitempty"`).
     - `InitRepoHooks` вызывает `openspec.InspectDiscoveryState(absDir)` после записи хуков (и опционального `--arch`).
     - `InitCmd.Run` при `Status == "needs_discovery"` или `"partial"` выводит подсказку с отсутствующими артефактами и рекомендацией выполнить `ctx agent discover --dir .` / `step-00-brownfield-discover.md`.
   - `internal/ctxclient/brief.go` + `cmd/ctx/core_cmd.go`:
     - `BriefSummary` дополняется полем `DiscoveryState *openspec.DiscoveryState` (`json:"discovery_state,omitempty"`).
     - `BuildBrief` вызывает `openspec.InspectDiscoveryState(absDir)`.
     - Если `DiscoveryState.Status == "needs_discovery"` и `len(changes) == 0`, `SkillStep` устанавливается в `"step-00-brownfield-discover.md"` и `NextStep` указывает на запуск Brownfield Context Discovery.
     - В текстовом выводе `ctx agent brief` отображается строка `Discovery: ...` при `needs_discovery` или `partial`.

3. **Слой навыка агента (`.agents/skills/ctx/`):**
   - Новый файл `.agents/skills/ctx/step-00-brownfield-discover.md`:
     - Чтение `ctx agent discover --dir .` (без слепого обхода всех файлов).
     - Точечное чтение ключевых файлов (точки входа, конфиги, существующие README/доки).
     - Подготовка трех артефактов:
       1. `openspec/architecture.yaml` (проверка через `ctx agent arch check --dir <wt>`).
       2. Компактный micro-block `AGENTS.md` (только нетривиальные инварианты, команды проверок, рантайм-ловушки и границы безопасности).
       3. Sharded baseline-спеки в `openspec/specs/<capability>/spec.md` (валидация через `ctx agent spec validate --dir <wt>`).
     - Обязательная остановка на `CHECKPOINT` (`ctx agent checkpoint create` / `ctx agent page create` + фоновый `ctx agent page wait`) перед синхронизацией в `CTX Hub` и `OpenViking`.
   - Обновление `.agents/skills/ctx/SKILL.md` (карта шагов и список read-only команд `ctx agent`) и `.agents/skills/ctx/step-01-brief-and-route.md` (маршрутизация на `step-00-brownfield-discover.md` при `needs_discovery`).

## Code Map

- `internal/openspec/discover.go` -- новый файл: `DiscoveryStatus`, `DiscoveryState`, `DiscoverReport`, `InspectDiscoveryState`, `DiscoverRepository`, `FormatDiscoverMarkdown`.
- `internal/openspec/discover_test.go` -- новый файл: unit-тесты классификации (`needs_discovery`, `partial`, `complete`, `greenfield`), детерминированного сканирования, игнорирования секретов и форматирования Markdown/JSON.
- `cmd/ctx/discover_cmd.go` -- новый файл: подкоманда `ctx agent discover [--dir .] [--json]`.
- `cmd/ctx/agent_cmd.go` -- регистрация `Discover AgentDiscoverCmd` в `AgentCmd`.
- `internal/ctxclient/setup.go` -- добавление `DiscoveryState` в `InitRepoResult` и вызов `openspec.InspectDiscoveryState` в `InitRepoHooks`.
- `cmd/ctx/init_cmd.go` -- вывод подсказки Brownfield Discovery при `needs_discovery`/`partial`.
- `internal/ctxclient/brief.go` -- добавление `DiscoveryState` в `BriefSummary`, вызов `InspectDiscoveryState` и маршрутизация `SkillStep = "step-00-brownfield-discover.md"` при `needs_discovery` и отсутствии активных изменений.
- `cmd/ctx/core_cmd.go` -- вывод статуса `Discovery` в текстовом отчете `ctx agent brief`.
- `cmd/ctx/discover_cli_test.go` (или расширение `cmd/ctx/main_test.go` / `internal/ctxclient/setup_test.go`) -- интеграционные CLI-тесты `ctx init`, `ctx agent discover`, `ctx agent brief`.
- `.agents/skills/ctx/step-00-brownfield-discover.md` -- новый шаг навыка для Brownfield Context Discovery.
- `.agents/skills/ctx/SKILL.md` -- добавление `step-00-brownfield-discover.md` в карту шагов и `ctx agent discover` в список команд.
- `.agents/skills/ctx/step-01-brief-and-route.md` -- авто-маршрутизация на `step-00-brownfield-discover.md` при `needs_discovery`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- Unit-тесты `internal/openspec/discover_test.go`: проверка всех 4 состояний `DiscoveryStatus`, детерминизма вывода, извлечения стека/точек входа/модулей/миграций/тестов/CI/интеграций и fail-safe игнорирования `.env*`, `credentials.json`, `*.key`, `.git`, `node_modules`.
- Unit/интеграционные тесты `internal/ctxclient/setup_test.go` и `internal/ctxclient/brief*`: проверка `InitRepoHooks` с `DiscoveryState` и `BuildBrief` с маршрутизацией `SkillStep = "step-00-brownfield-discover.md"` и сохранением обычного поведения при `complete`/`greenfield`.
- CLI-тесты `cmd/ctx/`: проверка `ctx init`, `ctx agent discover --json`, `ctx agent discover` (Markdown), `ctx agent brief --json`.
- Полная проверка перед коммитом: `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
