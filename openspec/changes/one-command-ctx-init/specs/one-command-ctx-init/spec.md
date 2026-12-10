# Capability: one-command-ctx-init

## ADDED Requirements

### Requirement: Универсальный однокомандный bootstrap любого Git-репозитория
Команда `ctx init` SHALL выполнять полный, универсальный и идемпотентный онбординг любого валидного Git-репозитория без хардкода под конкретный проект или стек: проверять корень Git-репозитория, определять `base_branch`, создавать `openspec/config.yaml` и базовые каталоги OpenSpec, генерировать `openspec/architecture.yaml`, записывать переносимые хуки агентов, обеспечивать гигиену `.gitignore` и выполнять итоговый read-only аудит `RunBrownfieldDoctor`.

#### Scenario: Первичная инициализация обычного Git-репозитория одной командой
- **GIVEN** валидный Git-репозиторий с веткой `main` без файлов `openspec/`, `.agents/hooks.json`, `.codex/hooks.json` и `.gitignore`
- **WHEN** пользователь выполняет `ctx init --dir <repo>`
- **THEN** команда завершается успешно (exit code 0)
- **AND** создаются `openspec/config.yaml` (`schema: spec-driven`, `base_branch: main`), каталоги `openspec/specs/` и `openspec/changes/`, `openspec/architecture.yaml`, `.agents/hooks.json`, `.codex/hooks.json` и `.gitignore` с правилами `.env` и `.worktrees/`
- **AND** результат содержит итоговый отчет `BrownfieldReport` от `RunBrownfieldDoctor`

#### Scenario: Отказ при запуске вне Git-репозитория
- **GIVEN** обычный каталог, не являющийся Git-репозиторием
- **WHEN** пользователь выполняет `ctx init --dir <non-git-dir>`
- **THEN** команда завершается с ошибкой, указывающей что каталог не является Git-репозиторием
- **AND** никакие файлы в каталоге не создаются

### Requirement: Идемпотентность повторного запуска и защита существующих файлов
Повторный запуск `ctx init` в уже инициализированном репозитории SHALL быть полностью идемпотентным: существующие `openspec/config.yaml` и `openspec/architecture.yaml` не перезаписываются без флага `--force`, а правила в `.gitignore` и хуках не дублируются.

#### Scenario: Повторный запуск `ctx init` не вносит лишних изменений
- **GIVEN** репозиторий, в котором ранее уже выполнен `ctx init`
- **WHEN** пользователь повторно выполняет `ctx init --dir <repo> --json`
- **THEN** шаги `openspec_config`, `architecture_c4`, `agent_hooks` и `gitignore_hygiene` имеют статус `unchanged`
- **AND** содержимое файлов на диске не изменяется

#### Scenario: Явная перезапись существующих манифестов с флагом `--force`
- **GIVEN** репозиторий с существующими `openspec/config.yaml` и `openspec/architecture.yaml`
- **WHEN** пользователь выполняет `ctx init --dir <repo> --force`
- **THEN** `openspec/config.yaml` и `openspec/architecture.yaml` обновляются актуальными значениями

### Requirement: Детерминированное определение базовой ветки
`ctx init` SHALL определять `base_branch` через `ctxclient.ResolveBaseBranch` (с приоритетом явного флага `--base`, существующего `openspec/config.yaml`, `origin/HEAD`, веток `develop`/`main`/`master`) и корректно обрабатывать пустые репозитории без коммитов.

#### Scenario: Использование явного флага `--base`
- **GIVEN** Git-репозиторий с ветками `main` и `develop`
- **WHEN** пользователь выполняет `ctx init --dir <repo> --base develop`
- **THEN** в `openspec/config.yaml` записывается `base_branch: develop`

#### Scenario: Автоопределение в пустом Git-репозитории без коммитов
- **GIVEN** только что созданный `git init` репозиторий без коммитов
- **WHEN** пользователь выполняет `ctx init --dir <repo>`
- **THEN** команда завершается успешно, записывая текущую ветку HEAD (или `main`) в `openspec/config.yaml`
- **AND** шаг `index_preview` получает статус `skipped` без ошибки

### Requirement: Локальный режим `--local` и отключаемые шаги
`ctx init` SHALL поддерживать режим `--local`, при котором переносимые хуки и `.worktrees/` добавляются в `.git/info/exclude` без изменения отслеживаемого `.gitignore`, а также флаги `--no-arch` и `--no-gitignore`.

#### Scenario: Инициализация с `--local` не модифицирует `.gitignore`
- **GIVEN** Git-репозиторий с существующим `.gitignore`
- **WHEN** пользователь выполняет `ctx init --dir <repo> --local`
- **THEN** `.agents/hooks.json`, `.codex/hooks.json` и `.worktrees/` добавляются в `.git/info/exclude`
- **AND** файл `.gitignore` остается нетронутым

### Requirement: Read-only режим `--dry-run` и предпросмотр индексации
`ctx init --dry-run` SHALL выполнять полный анализ репозитория, планирование шагов, предпросмотр индексации/секретов/PII (`gitsource.DryRun`) и аудит `RunBrownfieldDoctor` без создания или изменения каких-либо файлов и без сетевых запросов к `ctx-serve`.

#### Scenario: `--dry-run` не изменяет файловую систему
- **GIVEN** чистый Git-репозиторий без артефактов `openspec/` и хуков
- **WHEN** пользователь выполняет `ctx init --dir <repo> --dry-run --json`
- **THEN** команда завершается успешно и возвращает JSON со статусами `planned` для планируемых файлов, отчетом `index_preview` и отчетом `brownfield`
- **AND** ни один файл в репозитории не создается и не изменяется

### Requirement: Опциональная регистрация в CTX Hub с fail-closed проверкой секретов
По умолчанию `ctx init` SHALL работать полностью автономно (без обращения к `ctx-serve`). При указании флага `--register` команда SHALL регистрировать репозиторий через `POST /api/v1/sources` (`Client.UpsertSource`), а при сочетании `--register --sync-now` SHALL блокировать отправку в режиме fail-closed, если `gitsource.DryRun` обнаружил секреты.

#### Scenario: Успешная регистрация чистого репозитория с `--register`
- **GIVEN** валидный Git-репозиторий без секретов и доступный `ctx-serve`
- **WHEN** пользователь выполняет `ctx init --dir <repo> --register --name demo-repo`
- **THEN** отправляется запрос `POST /api/v1/sources` с `kind: "git"` и `name: "demo-repo"`
- **AND** в результате `source_registered` равен `true`

#### Scenario: Fail-closed блокировка `--register --sync-now` при обнаружении секрета
- **GIVEN** Git-репозиторий, содержащий `.md`-файл с секретом (например, приватным ключом или токеном), попадающий под allowlist
- **WHEN** пользователь выполняет `ctx init --dir <repo> --register --sync-now`
- **THEN** команда завершается с ошибкой до обращения к `POST /api/v1/sources`
- **AND** сообщение об ошибке указывает путь к заблокированному файлу без раскрытия сырого значения секрета
