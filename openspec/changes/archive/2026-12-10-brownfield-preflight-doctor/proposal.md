# Proposal: Pre-flight аудит brownfield-репозитория (`ctx doctor --brownfield`)

## Контекст и проблема

При подключении существующего (brownfield) репозитория к Spec-Driven Development в CTX разработчикам и агентам нужно быстро понять, готов ли репозиторий к работе: инициализирован ли OpenSpec, описана ли C4-архитектура в `openspec/architecture.yaml`, укладывается ли `AGENTS.md` в бюджет строк/токенов, настроены ли хуки агентов (`agy`, `codex`, `pi-go`), есть ли распознаваемые точки сборки/тестирования и базовая гигиена `.gitignore`.

Текущая команда `ctx doctor` (`cmd/ctx/auth_doctor.go`, `internal/ctxclient/doctor.go`) ориентирована на диагностику локальной рабочей среды и подключения к CTX Hub (`control_plane`, `auth`, `openviking_observer`, `harnessd`, `binaries`, `hooks`, `hooks_ipc`, `audit_spool`, `mcp_config`). Она требует запущенного CTX Hub и токена авторизации для успешного прохождения (`report.OK == true`) и не выполняет комплексного pre-flight аудита готовности самого репозитория к brownfield SDD.

## Цель

Добавить в CLI `ctx doctor` флаг `--brownfield`, который запускает автономный, строго read-only pre-flight аудит целевого репозитория (без обращения к CTX Hub, PostgreSQL, OpenViking или `ctx daemon`) и выдает структурированный отчет о готовности репозитория к SDD в человекочитаемом и JSON-форматах.

## Что входит в изменение

- Новый флаг `--brownfield` в `DoctorCmd` (`cmd/ctx/auth_doctor.go`), совместимый с `--dir` и `--json`.
- Явный запрет комбинации `--brownfield --fix` (так как pre-flight аудит строго read-only и не модифицирует репозиторий).
- Новый модуль `internal/ctxclient/doctor_brownfield.go` с функцией `RunBrownfieldDoctor(ctx, BrownfieldDoctorOptions) *BrownfieldReport`, выполняющей 7 независимых read-only проверок:
  1. `git_repo` -- валидность git-репозитория (нативный `git` через `os/exec`), корень worktree, состояние рабочего дерева.
  2. `openspec_init` -- наличие `openspec/config.yaml`, базовых спецификаций `openspec/specs/` и результат `openspec.ValidateAllActive`.
  3. `architecture_c4` -- результат `openspec.CheckArchitecture` (валидность `openspec/architecture.yaml`, C3-границы, предупреждения фитнес-функций).
  4. `agents_md` -- наличие `AGENTS.md` и соблюдение бюджета строк/токенов (по умолчанию 150 строк / 1500 токенов или пороги из `openspec/architecture.yaml`).
  5. `agent_hooks` -- наличие локальных конфигураций хуков агентов (`.agents/hooks.json`, `.codex/hooks.json`, `.pi-go/config.json`).
  6. `build_test_tooling` -- обнаружение стандартных манифестов сборки и тестирования (`Makefile`, `go.mod`, `package.json`, `pyproject.toml`, `pom.xml`, `build.gradle`, `Cargo.toml`).
  7. `gitignore_hygiene` -- наличие `.gitignore` и покрытие критичных локальных паттернов (`.env`, `.worktrees/`) без чтения секретов.
- Герметичные unit-тесты в `internal/ctxclient/doctor_brownfield_test.go` и CLI-тесты в `cmd/ctx/auth_doctor_test.go`, покрывающие каждый `Scenario:` спецификации.

## Что не входит в изменение

- Автоматическое исправление репозитория или генерация файлов (для этого существуют `ctx agent discover`, `ctx agent arch init`, `ctx go`).
- Изменение HTTP API, схемы PostgreSQL, OpenViking или поведения стандартного `ctx doctor` без флага `--brownfield`.
- Сканирование содержимого файлов на секреты через gitleaks (для этого есть отдельные governance-проверки; pre-flight проверяет только гигиену `.gitignore`).
