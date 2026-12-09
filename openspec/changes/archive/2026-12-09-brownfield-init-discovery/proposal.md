# Proposal: brownfield-init-discovery

## Why

При подключении существующего (brownfield) репозитория к CTX команда `ctx init` сейчас создает только переносимые хуки (`.agents/hooks.json`, `.codex/hooks.json`) и опционально шаблонный `openspec/architecture.yaml`. В результате первый же агент в таком репозитории начинает работу без архитектурной карты, без базовых спецификаций в `openspec/specs/` и без компактного `AGENTS.md` с инвариантами и командами проверок, что приводит к повторному перечитыванию всего дерева файлов и дрейфу решений.

Нужен структурированный процесс **Brownfield Context Discovery** сразу после `ctx init` (по модели BMAD `document-project` + `bmad-project-context`): детерминированное read-only сканирование кодовой базы в чистом Go (`ctx agent discover`), авто-детект готовности контекста в `ctx init` и `ctx agent brief`, и пошаговый сценарий навыка `step-00-brownfield-discover.md` для подготовки черновиков `openspec/architecture.yaml`, micro-block `AGENTS.md` и sharded baseline-спеков с обязательным утверждением через `CHECKPOINT` до синхронизации в `CTX Hub` и `OpenViking`.

## What Changes

- Добавить в `internal/openspec` детерминированный read-only сканер репозитория (`InspectDiscoveryState`, `DiscoverRepository`) без вызова LLM и без чтения секретов:
  - классификация состояния brownfield-контекста (`needs_discovery`, `partial`, `complete`, `greenfield`) и список отсутствующих артефактов;
  - сбор структурной сводки: языки/стек и манифесты сборки, точки входа, верхнеуровневые пакеты/модули, БД/миграции, тесты и команды верификации, CI-конфиги и внешние интеграции.
- Добавить read-only CLI-подкоманду `ctx agent discover [--dir .] [--json]` для вывода компактной Markdown- или JSON-сводки сканирования.
- Интегрировать проверку brownfield-состояния в `ctx init` (`InitRepoHooks`): возвращать `discovery_state` в JSON-ответе и выводить понятную подсказку о запуске discovery, если репозиторий содержит код, но не имеет базового контекста.
- Интегрировать авто-определение состояния discovery в `ctx agent brief` (`BuildBrief`): добавлять `discovery_state` в `BriefSummary`, рекомендовать `SkillStep = "step-00-brownfield-discover.md"` для brownfield-репозитория в состоянии `needs_discovery` без активных изменений и показывать неблокирующую подсказку при состоянии `partial`.
- Добавить пошаговый файл навыка `.agents/skills/ctx/step-00-brownfield-discover.md` и обновить `.agents/skills/ctx/SKILL.md` и `.agents/skills/ctx/step-01-brief-and-route.md`:
  - подготовка черновиков `openspec/architecture.yaml`, компактного micro-block `AGENTS.md` и sharded baseline-спеков в `openspec/specs/`;
  - обязательная публикация на утверждение через `CHECKPOINT` перед синхронизацией в `CTX Hub` и `OpenViking`.

## Boundaries & Constraints

- **Always:**
  - Реализовывать сканер и CLI исключительно на чистом Go (`go 1.26+`, без Node.js/Python/внешних рантаймов).
  - Соблюдать C3-границы `openspec/architecture.yaml` (`internal/openspec` остается leaf-пакетом без новых запрещенных импортов).
  - Выполнять сканирование строго в read-only режиме с игнорированием секретных файлов (`.env*`, `credentials.json`, `.ctx/session.json`, `*.pem`, `*.key`) и служебных каталогов (`.git`, `.worktrees`, `node_modules`, `vendor`, `.ctx`, `.context`).
  - Проверять все сценарии автоматическими герметичными тестами (`t.TempDir()`, без обращения к хостовому `~/.ctx`).
- **Ask First:**
  - Любое изменение публичного HTTP API `ctx-serve` или схемы БД PostgreSQL (в текущем скоупе не требуется).
  - Автоматическая запись/перезапись `AGENTS.md` или `openspec/specs/` командой `ctx init` без явного утверждения человека.
- **Never:**
  - Не читать и не выводить содержимое `.env*`, секретов, токенов, учетных данных или промптов в отчет `ctx agent discover`.
  - Не отправлять черновики brownfield discovery в `CTX Hub` или `OpenViking` до явного утверждения человеком на `CHECKPOINT`.
  - Не ломать обратную совместимость существующих флагов `ctx init` и формата `ctx agent brief`.

## Non-Goals

- Вызов LLM или генерация текстов спецификаций внутри бинарника `cmd/ctx` (генерацию черновиков выполняет агент по `step-00-brownfield-discover.md` поверх детерминированного отчета `ctx agent discover`).
- Изменение серверного API `cmd/ctx-serve`, миграций PostgreSQL или протокола `CTX Daemon`.
- Глубокий AST-анализ всех языков программирования (достаточно детерминированного анализа файловой структуры и безопасных структурных ключей манифестов).
