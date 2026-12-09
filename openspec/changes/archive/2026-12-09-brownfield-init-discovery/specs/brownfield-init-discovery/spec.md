# Capability: brownfield-init-discovery

Процесс **Brownfield Context Discovery** обеспечивает структурированное извлечение базового контекста существующего репозитория сразу после `ctx init`: детерминированное read-only сканирование кодовой базы (`ctx agent discover`), авто-определение состояния готовности контекста в `ctx init` и `ctx agent brief`, и пошаговый сценарий навыка `step-00-brownfield-discover.md` для подготовки `openspec/architecture.yaml`, компактного `AGENTS.md` и базовых спецификаций `openspec/specs/` с утверждением через `CHECKPOINT` до синхронизации в `CTX Hub` и `OpenViking`.

## ADDED Requirements

### Requirement: Детерминированный read-only сканер репозитория и команда ctx agent discover

Пакет `internal/openspec` SHALL предоставлять read-only функции `InspectDiscoveryState` и `DiscoverRepository`, а CLI `cmd/ctx` SHALL предоставлять подкоманду `ctx agent discover [--dir .] [--json]`. Сканер MUST классифицировать состояние контекста репозитория как `greenfield` (нет исходного кода и манифестов сборки), `needs_discovery` (есть код, но отсутствуют `openspec/architecture.yaml`, `AGENTS.md` и `openspec/specs/*/spec.md`), `partial` (есть код и часть артефактов, с перечислением `missing_artifacts`) или `complete` (присутствуют все три артефакта). `DiscoverRepository` SHALL детерминированно собирать языки/стек, манифесты сборки, точки входа, верхнеуровневые модули/пакеты, БД/миграции, тесты и команды проверок, CI-конфигурации и подсказки внешних интеграций. Сканер MUST NOT изменять файлы, вызывать LLM или читать потенциально секретные файлы (`.env*`, `credentials.json`, `session.json`, `*.pem`, `*.key`) и служебные каталоги (`.git`, `.worktrees`, `node_modules`, `vendor`, `.ctx`, `.context`).

#### Scenario: Детерминированное сканирование brownfield-репозитория через ctx agent discover
- **GIVEN** временный git-репозиторий с `go.mod`, `cmd/app/main.go`, `internal/store/migrations/001.sql`, `Makefile` с целью `test`, `.github/workflows/ci.yml` и файлом `.env` с секретным токеном, но без `openspec/architecture.yaml`, `AGENTS.md` и `openspec/specs/`
- **WHEN** выполняется `ctx agent discover --dir <repo>` и `ctx agent discover --dir <repo> --json`
- **THEN** команда завершается успешно без модификации файлов, возвращает `status="needs_discovery"`, перечисляет стек `go`, точку входа `cmd/app/main.go`, миграции, CI-конфиг и цель `test`, а содержимое `.env` нигде не читается и не попадает в вывод

#### Scenario: Классификация состояний greenfield, partial и complete
- **GIVEN** три временных каталога: пустой репозиторий без кода (`greenfield`), репозиторий с кодом и только `openspec/architecture.yaml` (`partial`), и репозиторий с кодом, `openspec/architecture.yaml`, `AGENTS.md` и `openspec/specs/core/spec.md` (`complete`)
- **WHEN** для каждого каталога вызывается `openspec.InspectDiscoveryState`
- **THEN** возвращаются статусы `greenfield`, `partial` (с `missing_artifacts=["AGENTS.md", "openspec/specs/"]`) и `complete` (с пустым `missing_artifacts`)

### Requirement: Подсказка Brownfield Context Discovery в ctx init

Команда `ctx init` (`ctxclient.InitRepoHooks`) SHALL выполнять read-only проверку `openspec.InspectDiscoveryState` после создания переносимых хуков (и опционального `--arch`) и включать поле `discovery_state` в `InitRepoResult` (включая JSON-вывод `--json`). Если репозиторий классифицирован как `needs_discovery` или `partial`, текстовый вывод `ctx init` SHALL выводить понятную подсказку со списком отсутствующих артефактов и рекомендацией выполнить `ctx agent discover --dir .` или запустить шаг `step-00-brownfield-discover.md`. Команда `ctx init` MUST NOT автоматически создавать или перезаписывать `AGENTS.md` и `openspec/specs/`.

#### Scenario: ctx init в brownfield-репозитории выводит подсказку discovery без изменения AGENTS.md
- **GIVEN** brownfield-репозиторий с `go.mod` и исходным кодом, но без `openspec/architecture.yaml`, `AGENTS.md` и `openspec/specs/`
- **WHEN** выполняется `ctx init --dir <repo>` и `ctx init --dir <repo> --json`
- **THEN** создаются `.agents/hooks.json` и `.codex/hooks.json`, в JSON присутствует `discovery_state.status == "needs_discovery"`, текстовый вывод содержит подсказку о запуске `ctx agent discover` / `step-00-brownfield-discover.md`, а `AGENTS.md` и `openspec/specs/` не создаются автоматически

### Requirement: Авто-определение статуса Brownfield Discovery в ctx agent brief

Функция `ctxclient.BuildBrief` и команда `ctx agent brief` SHALL включать `discovery_state` в `BriefSummary`. Если репозиторий находится в состоянии `needs_discovery` и не имеет активных изменений в `openspec/changes/`, `BuildBrief` SHALL устанавливать `SkillStep` равным `step-00-brownfield-discover.md` и указывать в `NextStep` переход к Brownfield Context Discovery. Если состояние равно `partial`, `ctx agent brief` SHALL отображать неблокирующую подсказку об отсутствующих артефактах, сохраняя стандартную маршрутизацию. Для состояний `complete` и `greenfield` поведение маршрутизации `BuildBrief` MUST оставаться неизменным.

#### Scenario: ctx agent brief маршрутизирует новый brownfield-репозиторий на step-00-brownfield-discover.md
- **GIVEN** brownfield-репозиторий с исходным кодом, без `openspec/architecture.yaml`, `AGENTS.md`, `openspec/specs/` и без активных изменений в `openspec/changes/`
- **WHEN** выполняется `ctx agent brief --dir <repo> --json`
- **THEN** отчет содержит `discovery_state.status == "needs_discovery"` и `skill_step == "step-00-brownfield-discover.md"`

#### Scenario: ctx agent brief сохраняет обычный маршрут при complete-контексте или активном изменении
- **GIVEN** репозиторий в состоянии `complete` либо brownfield-репозиторий с уже открытым изменением в `openspec/changes/<slug>/`
- **WHEN** выполняется `ctx agent brief --dir <repo> --json`
- **THEN** `skill_step` определяется стандартными правилами фазы SDD и не перенаправляется на `step-00-brownfield-discover.md`

### Requirement: Пошаговый сценарий навыка step-00-brownfield-discover.md с CHECKPOINT-утверждением

Встроенный навык `.agents/skills/ctx/` SHALL включать шаг `step-00-brownfield-discover.md`, а `SKILL.md` и `step-01-brief-and-route.md` SHALL ссылаться на него и на команду `ctx agent discover`. Сценарий `step-00-brownfield-discover.md` MUST предписывать агенту: (1) начать с read-only `ctx agent discover --dir .`, (2) сформировать черновики `openspec/architecture.yaml`, компактного micro-block `AGENTS.md` (только нетривиальные инварианты, команды проверок и рантайм-ловушки) и sharded baseline-спеков в `openspec/specs/`, (3) провалидировать артефакты через `ctx agent arch check` и `ctx agent spec validate`, (4) опубликовать черновики на утверждение человеку через `CHECKPOINT` (`ctx agent checkpoint create` / `ctx agent page create` + фоновый `ctx agent page wait`) и (5) выполнять синхронизацию в `CTX Hub` и `OpenViking` строго после явного утверждения человеком.

#### Scenario: Встроенный навык ctx содержит шаг step-00-brownfield-discover.md и маршрутизацию из step-01
- **GIVEN** файлы навыка в `.agents/skills/ctx/`
- **WHEN** проверяются `SKILL.md`, `step-01-brief-and-route.md` и `step-00-brownfield-discover.md`
- **THEN** `step-00-brownfield-discover.md` присутствует в каталоге навыка, описывает `ctx agent discover`, генерацию `openspec/architecture.yaml`, micro-block `AGENTS.md`, baseline-спеков `openspec/specs/` и обязательный `CHECKPOINT` до синхронизации, а `SKILL.md` и `step-01-brief-and-route.md` содержат ссылки на этот шаг
