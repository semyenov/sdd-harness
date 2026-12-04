# Задачи: Упрощенный направляемый UX для Operator TUI и `ctx` CLI

## Фаза 1: Общие настройки, определитель активного изменения и движок направляемого рабочего процесса (`internal/ctxclient`)

- [x] **1.1 Добавить локальные UX-настройки без секретов (`internal/ctxclient/config.go`)**
  - Реализовать `UserConfig` (`default_agent`, `control_plane_url`, `worktree_parent_dir`), загружаемый/сохраняемый по пути `$XDG_CONFIG_HOME/sdd-harness/config.json` (переопределяемому через `SDD_CONFIG_PATH`), с приоритетом `flag > env > config > default` (`http://127.0.0.1:8799`, `agy`) и строгим исключением токенов/секретов.
  - Верификация: `go test -race ./internal/ctxclient/... -run TestUserConfig`
- [x] **1.2 Реализовать определитель активного изменения с учетом ветки, `ComputeNextStep` и 1-шаговый `StartFeature` (`internal/ctxclient/workflow.go`)**
  - Реализовать `ResolveActiveChange` (`SpecSlug` -> совпадение по slug ветки/worktree -> наиболее недавно измененное активное изменение), `ComputeNextStep` (покрывающий `sync_drift`, `start_feature`, `fix_spec`, `write_spec`, `advance_implement`, `launch_agent`, `run_checks`, `commit_changes`, `archive_change`) и `StartFeature` (связанный worktree `feat/<slug>` в `phase=spec` + валидный каркас `openspec/changes/<slug>/`).
  - Верификация: `go test -race ./internal/ctxclient/... -run 'TestResolveActiveChange|TestComputeNextStep|TestStartFeature'`

## Фаза 2: Оптимизированный Operator TUI с 3 рабочими пространствами (`internal/tui`)

- [x] **2.1 Переработать тему, однострочную верхнюю панель, разметку с дисциплиной границ, бесконфликтную раскладку и `tea.MouseModeNone` (`theme.go`, `app.go`, `keymap.go`, `palette.go`, `modals.go`)**
  - Откалибровать 4-уровневую темную/светлую палитру в `theme.go` с левым индикатором фокуса и тонкими разделителями (оставив скругленные рамки только для всплывающих оверлеев).
  - Объединить 6 вкладок и 3-строчный стек заголовка в однострочную верхнюю панель (`[1] Work`, `[2] Team` со счетчиком ожидающих элементов, `[3] System` + компактный статус worktree/фазы/тревоги).
  - Установить `v.MouseMode = tea.MouseModeNone` для чистого копирования-вставки в терминале, сократить нижнюю панель до лаконичных необрезаемых базовых клавиш, отобразить выровненные по правому краю подсказки клавиш в палитре команд `Ctrl+K`, добавить всплывающий Quick Worktree Switcher (`w`), 1-шаговое модальное окно New Feature (`n`), запуск агента по умолчанию одной клавишей `a` и команду `Change Default Agent` в `Ctrl+K`.
  - Верификация: `go test -race ./internal/tui/... -run 'TestThreeWorkspace|TestQuietHeader|TestMouseModeNone|TestWorktreeSwitcher|TestOneKeyAgent'`
- [x] **2.2 Реализовать `[1] Work` с интерактивной панелью Next Step, единый хаб `[2] Team` и диагностику `[3] System` (`tab_work.go`, `tab_team.go`, `tab_system.go`)**
  - Подключить блок Next Step в `[1] Work` (выполнение по `Enter` для синхронизации дрейфа, перехода `spec->implement`, запуска агента, проверок, коммита, архивации) и подпредставления `Tasks / Files / Spec`.
  - Подключить `[2] Team` (`Queue`, `Search`, `Remote Specs`) с сохранением RBAC и модальных окон утверждения/отклонения по SHA-256.
  - Подключить `[3] System` (`Worktrees`, `Checks`, `Admissions`, `Live Events`, `Audit`, `Sources`) с сохранением переподключения SSE по `Last-Event-ID` и устойчивости в офлайне.
  - Верификация: `go test -race ./internal/tui/...`

## Фаза 3: Эргономичные точки входа `ctx` CLI и полная верификация (`cmd/ctx`)

- [x] **3.1 Подключить запуск TUI по умолчанию без аргументов в TTY, `ctx start`, `ctx next`, `ctx go` и единый URL по умолчанию `8799` в `cmd/ctx/main.go`**
  - Добавить `StartCmd`, `NextCmd` (`--run`, `--json`), алиас `GoCmd`, TTY-осведомленную точку входа без аргументов и интеграцию с `UserConfig`, сохраняя обратную совместимость всех существующих подкоманд.
  - Удалить каталог-заглушку `openspec/changes/next/specs/next/`, чтобы в этом изменении осталась только дельта-спецификация `operator-tui`.
  - Верификация: `go test -race ./cmd/ctx/...`
- [x] **3.2 Полная верификация репозитория и проверка stdlib-ограничения**
  - Запустить `make spec-validate`, `make test` и `make build`, подтвердив, что каждый OpenSpec `Scenario:` покрыт автоматическими тестами, а `cmd/harness-hook/stdlib_guard_test.go` проходит без ошибок.
  - Верификация: `make spec-validate && make test && make build`
