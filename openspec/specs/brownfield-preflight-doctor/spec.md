# Спецификация: предпусковая диагностика brownfield-репозитория

## Requirements

### Requirement: Автономный read-only pre-flight аудит через `ctx doctor --brownfield`
Команда `ctx doctor --brownfield` SHALL выполнять автономный, строго read-only pre-flight аудит целевого репозитория (`--dir`, по умолчанию `.`) без сетевых запросов к CTX Hub, PostgreSQL, OpenViking и без обращения к локальному `ctx daemon`.

#### Scenario: Успешный pre-flight аудит полностью подготовленного репозитория
- **GIVEN** временный git-репозиторий с чистым рабочим деревом, валидными `openspec/config.yaml`, базовой спецификацией в `openspec/specs/`, валидным `openspec/architecture.yaml` без нарушений C3, файлом `AGENTS.md` в пределах бюджета строк и токенов, хотя бы одной конфигурацией хуков (`.agents/hooks.json`), файлом `go.mod` и `.gitignore`, содержащим `.env` и `.worktrees/`
- **WHEN** выполняется `ctx doctor --brownfield --dir <repo>` без запущенного CTX Hub и без токена авторизации
- **THEN** команда завершается с кодом возврата 0
- **AND** отчет содержит 7 проверок (`git_repo`, `openspec_init`, `architecture_c4`, `agents_md`, `agent_hooks`, `build_test_tooling`, `gitignore_hygiene`) со статусом `ok`
- **AND** файлы в целевом репозитории не изменяются.

#### Scenario: Несовместимость флагов `--brownfield` и `--fix`
- **GIVEN** любой каталог репозитория
- **WHEN** выполняется `ctx doctor --brownfield --fix --dir <repo>`
- **THEN** команда завершается с ненулевым кодом возврата и сообщением о том, что `--brownfield` и `--fix` несовместимы, так как pre-flight аудит строго read-only.

### Requirement: Валидация критических блокеров готовности репозитория
Pre-flight аудит SHALL завершаться с `ok=false` и ненулевым кодом возврата, если обнаружены критические блокеры (`status="fail"`): целевой каталог не является git-репозиторием, отсутствует `openspec/config.yaml`, активные OpenSpec-изменения не проходят `ValidateAllActive` или `openspec/architecture.yaml` невалиден либо содержит нарушения C3.

#### Scenario: Целевой каталог не является git-репозиторием
- **GIVEN** временный каталог без `.git`
- **WHEN** выполняется `ctx doctor --brownfield --dir <dir>`
- **THEN** проверка `git_repo` имеет статус `fail` с подсказкой
- **AND** итоговый отчет имеет `ok=false` и команда завершается с ненулевым кодом возврата.

#### Scenario: Отсутствует `openspec/config.yaml` или невалидна активная спецификация
- **GIVEN** git-репозиторий без `openspec/config.yaml` или с невалидным изменением в `openspec/changes/`
- **WHEN** выполняется `ctx doctor --brownfield --dir <repo>`
- **THEN** проверка `openspec_init` имеет статус `fail` с подсказкой
- **AND** итоговый отчет имеет `ok=false` и команда завершается с ненулевым кодом возврата.

#### Scenario: Невалидный `openspec/architecture.yaml` или нарушение C3-границ
- **GIVEN** git-репозиторий с синтаксически некорректным `openspec/architecture.yaml` или нарушением правил `allowed_imports`
- **WHEN** выполняется `ctx doctor --brownfield --dir <repo>`
- **THEN** проверка `architecture_c4` имеет статус `fail` с подсказкой выполнить `ctx agent arch check --dir .`
- **AND** итоговый отчет имеет `ok=false` и команда завершается с ненулевым кодом возврата.

### Requirement: Предупреждения по бюджету `AGENTS.md`, C4, хукам, сборке и `.gitignore`
Pre-flight аудит SHALL сообщать неблокирующие предупреждения (`status="warn"`, не переводящие `ok` в `false`) с конкретной подсказкой, если в репозитории отсутствуют необязательные для старта артефакты или превышен бюджет `AGENTS.md`.

#### Scenario: Превышение бюджета строк или токенов в `AGENTS.md`
- **GIVEN** git-репозиторий с валидным `openspec/config.yaml` и файлом `AGENTS.md`, превышающим 150 строк или 1500 оценочных токенов (либо пороги из `openspec/architecture.yaml`)
- **WHEN** выполняется `ctx doctor --brownfield --dir <repo>`
- **THEN** проверка `agents_md` имеет статус `warn` и подсказку сократить `AGENTS.md`
- **AND** при отсутствии других `fail`-проверок итоговый отчет имеет `ok=true` и `counts.warn >= 1`.

#### Scenario: Отсутствуют `openspec/architecture.yaml`, хуки, манифест сборки и правила `.gitignore`
- **GIVEN** минимальный git-репозиторий с валидным `openspec/config.yaml`, но без `openspec/architecture.yaml`, без `AGENTS.md`, без хуков агентов, без манифестов сборки и без `.gitignore`
- **WHEN** выполняется `ctx doctor --brownfield --dir <repo>`
- **THEN** проверки `architecture_c4`, `agents_md`, `agent_hooks`, `build_test_tooling` и `gitignore_hygiene` имеют статус `warn` с рекомендациями по следующему шагу
- **AND** итоговый отчет имеет `ok=true` и команда завершается с кодом возврата 0.

### Requirement: Структурированный JSON-вывод без утечки секретов
При передаче флага `--json` команда `ctx doctor --brownfield --json` SHALL выводить валидный JSON-объект `BrownfieldReport` с полями `ok`, `repo_root`, `counts` (`ok`, `warn`, `fail`) и массивом `checks`, не читая и не включая в вывод содержимое `.env`, токены или PII.

#### Scenario: Машиночитаемый вывод `ctx doctor --brownfield --json`
- **GIVEN** git-репозиторий, содержащий файл `.env` с тестовым секретом и валидный `openspec/config.yaml`
- **WHEN** выполняется `ctx doctor --brownfield --json --dir <repo>`
- **THEN** stdout содержит валидный JSON с полями `ok`, `repo_root`, `counts` и 7 элементами в `checks`
- **AND** вывод не содержит значения из файла `.env`.
