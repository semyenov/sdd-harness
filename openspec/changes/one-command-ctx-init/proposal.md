# Proposal: Единый идемпотентный `ctx init` для онбординга любого репозитория

## Why

Сейчас онбординг нового или brownfield-репозитория в `sdd-harness` требует ручной последовательности из нескольких команд и правок:
- `ctx init` создает только переносимые хуки `.agents/hooks.json` и `.codex/hooks.json` (и опционально `openspec/architecture.yaml` только при явном `--arch`);
- `openspec/config.yaml` с `base_branch` и каталоги `openspec/specs/`, `openspec/changes/` приходится создавать вручную;
- правила `.gitignore` для `.env` и `.worktrees/` (проверяемые в `ctx doctor --brownfield`) приходится дописывать вручную;
- предпросмотр индексации, секретов и PII (`gitsource.DryRun`) и регистрация репозитория как Git-источника в `ctx-serve` (`POST /api/v1/sources`) выполняются отдельными командами (`ctx repo add`);
- после инициализации разработчик должен отдельно запускать `ctx doctor --brownfield`, чтобы понять, что еще не готово к SDD.

В результате подключение любого стороннего репозитория занимает лишнее время, подвержено ошибкам конфигурации (например, неверно определенная базовая ветка `develop`/`main`/`master`) и не дает единой детерминированной точки входа.

## What Changes

Мы расширяем существующую команду `ctx init` до единого, идемпотентного, универсального оркестратора онбординга любого Git-репозитория (без какого-либо хардкода под конкретные проекты или стеки):

1. **Автоопределение корня Git-репозитория и базовой ветки**:
   - Проверка, что целевой каталог является валидным Git-репозиторием;
   - Детерминированное определение `base_branch` через `ctxclient.ResolveBaseBranch` (флаг `--base`, существующий `openspec/config.yaml`, `origin/HEAD`, локальные ветки `develop`/`main`/`master`, либо текущая ветка как fallback).
2. **Идемпотентный bootstrap структуры OpenSpec**:
   - Создание `openspec/config.yaml` (`schema: spec-driven`, `base_branch: <detected>`) при отсутствии (перезапись только с `--force`);
   - Создание каталогов `openspec/specs/` и `openspec/changes/`.
3. **Генерация C4-манифеста архитектуры (`openspec/architecture.yaml`) по умолчанию**:
   - Генерация через `openspec.GenerateArchitectureManifest` при отсутствии файла (или с `--force`), с возможностью отключить через `--no-arch` (существующий флаг `--arch` сохраняется для обратной совместимости).
4. **Переносимые хуки агентов и гигиена `.gitignore`**:
   - Идемпотентная запись `.agents/hooks.json` и `.codex/hooks.json` (при `--local` добавление в `.git/info/exclude`);
   - Идемпотентное добавление отсутствующих правил `.env` и `.worktrees/` в `.gitignore` (при `--local` -- в `.git/info/exclude`, без изменения отслеживаемого `.gitignore`; отключаемо через `--no-gitignore`).
5. **Read-only предпросмотр индексации и безопасности (`gitsource.DryRun`)**:
   - Локальный запуск `gitsource.DryRun` для оценки `.md`-файлов, `.ctxignore`, маскирования PII и fail-closed обнаружения секретов;
   - Поддержка режима `--dry-run`, который не изменяет ни одного файла на диске и не обращается к `ctx-serve`, возвращая план действий, отчет `DryRunReport` и текущий аудит `BrownfieldReport`.
6. **Опциональная регистрация в CTX Hub (`--register`, `--sync-now`)**:
   - По умолчанию `ctx init` работает полностью автономно (offline-safe);
   - При передаче `--register` (с опциональными `--name`, `--allowlist`, `--sync-now`) репозиторий регистрируется/обновляется в `ctx-serve` через `Client.UpsertSource` (`POST /api/v1/sources`). Если `DryRun` обнаружил заблокированные секреты, регистрация с `--sync-now` блокируется в режиме fail-closed.
7. **Встроенный pre-flight аудит (`RunBrownfieldDoctor`) и структурированный отчет**:
   - В конце выполнения `ctx init` запускает `ctxclient.RunBrownfieldDoctor` и включает `BrownfieldReport` и статус каждого шага (`created` / `updated` / `unchanged` / `skipped` / `planned`) в человекочитаемый вывод и в `--json`.

## Impact

- **Затрагиваемые пакеты**: `internal/ctxclient/` (расширение `InitRepoOptions`, `InitRepoResult`, `InitRepoHooks` и вспомогательных функций), `cmd/ctx/init_cmd.go` (новые флаги и форматирование вывода), unit- и CLI-тесты в `internal/ctxclient/` и `cmd/ctx/`.
- **Обратная совместимость**: все существующие флаги `ctx init` (`--dir`, `--arch`, `--local`, `--force`, `--json`) и JSON-поля (`agy_hooks_path`, `codex_hooks_path`, `exclude_path`, `arch_path`, `discovery_state`) сохраняются.
- **Безопасность**: никаких сырых секретов или PII в stdout/JSON; fail-closed сканирование секретов через `internal/security`; только `os/exec` с явными срезами аргументов для `git`.
- **Универсальность**: 100% независимость от конкретного репозитория, языка или структуры проекта.
