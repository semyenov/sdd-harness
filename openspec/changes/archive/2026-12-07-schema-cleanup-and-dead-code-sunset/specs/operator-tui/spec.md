# Capability: operator-tui

## REMOVED Requirements

### Requirement: Интерактивная TUI-среда Charm v2, адаптивная стилизация и Command Palette
Полноэкранный Operator TUI (`ctx tui`, `internal/tui/workbench`, `internal/workspacebridge`, `ui/opentui`) MUST NOT присутствовать в репозитории после вывода из эксплуатации (`SDD-11`).

#### Scenario: Полноэкранный Operator TUI удален из сборки
- **GIVEN** завершена очистка Волны 4
- **WHEN** выполняется сборка `go build ./...` и `make check`
- **THEN** пакеты `internal/tui/workbench`, `internal/workspacebridge` и каталог `ui/opentui` отсутствуют, а сборка проходит на чистом Go.

### Requirement: Сквозной пайплайн SDD Workbench, трекинг задач и нативные элементы управления Git
Устаревшая вкладка `Workbench` MUST NOT поддерживаться; операции worktree и git выполняются через `ctx status`, `ctx next`, `ctx done` и `ctx agent ...`.

#### Scenario: Операции SDD работают без вкладки Workbench
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** разработчик вызывает `ctx status` и `ctx next`
- **THEN** состояние worktree и рекомендации отображаются без ошибок.

### Requirement: Локальное создание, валидация и архивирование OpenSpec и удаленное подтверждение спецификаций по SHA-256
Устаревшая вкладка `Specs` в `ctx tui` MUST NOT поддерживаться; работа со спецификациями ведется через `ctx start`, `ctx agent spec`, `/specs` и `/s/{slug}`.

#### Scenario: Управление спецификациями работает через CLI и Go SSR
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** выполняется `ctx agent spec validate` и просмотр `/specs`
- **THEN** валидация и отображение спецификаций работают штатно.

### Requirement: Создание, ревью и одобрение или отклонение командных предложений по SHA-256
Устаревшая вкладка `Proposals` в `ctx tui` MUST NOT поддерживаться; предложения согласуются через Go SSR `/proposals` -> `/p/{id}` и `ctx approve`/`ctx reject`.

#### Scenario: Предложения согласуются без legacy TUI
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** администратор открывает `/proposals` или запускает `ctx approve`
- **THEN** согласование предложений по SHA-256 работает штатно.

### Requirement: Локальный запуск проверок, допуски (Admissions), живой поток SSE и редактированный аудит
Устаревшая вкладка `Verify` в `ctx tui` MUST NOT поддерживаться; проверки запускаются через `ctx agent check`, а аудит и допуски доступны через REST API.

#### Scenario: Проверки и аудит доступны без вкладки Verify
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** выполняются `ctx agent check` и `GET /api/v1/audit`
- **THEN** проверки и чтение аудита работают штатно.

### Requirement: Интерактивный поиск по контексту и синхронизация источников
Устаревшая вкладка `Search` в `ctx tui` MUST NOT поддерживаться; поиск и синхронизация выполняются через `ctx search`, `ctx sync` и `/inbox?q=...`.

#### Scenario: Поиск и синхронизация работают через CLI и веб-портал
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** пользователь запускает `ctx search` и `ctx sync`
- **THEN** операции поиска и синхронизации работают штатно.

### Requirement: Жизненный цикл Git Worktree, безопасная очистка и интерактивная передача сессии агенту
Устаревшая вкладка `Worktrees` в `ctx tui` MUST NOT поддерживаться; worktree управляются через `ctx start`, `ctx go`, `ctx done` и `ctx agent finish`.

#### Scenario: Жизненный цикл worktree работает без legacy TUI
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** разработчик использует `ctx start` и `ctx agent finish --merge --cleanup`
- **THEN** создание, слияние и очистка worktree выполняются штатно.

### Requirement: Встроенный агентский чат в TUI без переключения во внешний терминал
Встроенный чат в TUI (`internal/ctxclient/chat_stream*.go`, `internal/workspacebridge`, `ui/opentui`) MUST NOT поддерживаться.

#### Scenario: Стриминговый мост встроенного чата удален
- **GIVEN** Волна 4 завершена
- **WHEN** проверяется дерево пакетов `internal/ctxclient`
- **THEN** файлы `chat_stream*.go` и `tasks_multi*.go` отсутствуют, а `chat.go` для `ctx go` сохранен.

### Requirement: Управляемый портфель нескольких репозиториев, привязка задач и создание задач
Мультирепозиторный TUI-сканер (`internal/ctxclient/tasks_multi.go`, `ManagedRepo`) MUST NOT поддерживаться; задачи ведутся в `control-plane`.

#### Scenario: Конфигурация пользователя сохраняет обратную совместимость
- **GIVEN** существующий `~/.config/sdd-harness/config.json` содержит устаревшее поле `managed_repos`
- **WHEN** `ctxclient.LoadUserConfig()` читает этот файл
- **THEN** загрузка проходит без ошибок и сохраняет `default_agent`, `control_plane_url` и `worktree_parent_dir`.

### Requirement: Направляемый переход от задачи аналитики/архитектуры к реализации в коде
Локальный мультирепозиторный переход в `internal/ctxclient/tasks_multi.go` MUST NOT поддерживаться; переходы задач выполняются через `control-plane` и `ctx start`.

#### Scenario: Запуск фичи из control-plane работает штатно
- **GIVEN** `internal/ctxclient/tasks_multi.go` удален
- **WHEN** разработчик вызывает `ctx start`
- **THEN** worktree и задача в `control-plane` создаются штатно.

### Requirement: Направляемая панель следующего шага и определение активного изменения с учетом ветки
Панель следующего шага внутри legacy `ctx tui` MUST NOT поддерживаться; вместо нее используется `ctx next` и `inlinehelper`.

#### Scenario: Следующий шаг доступен через ctx next
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** пользователь вызывает `ctx next`
- **THEN** рекомендуемое действие выводится через CLI.

### Requirement: Запуск фичи в один шаг и быстрый переключатель Worktree
Переключатель worktree внутри legacy `ctx tui` MUST NOT поддерживаться; используется `ctx start` и `inlinehelper`.

#### Scenario: Запуск фичи работает через ctx start
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** пользователь вызывает `ctx start <slug>`
- **THEN** создается worktree и OpenSpec-изменение.

### Requirement: Запуск агента по умолчанию одной клавишей и несекретные локальные UX-настройки
Запуск агента одной клавишей внутри legacy `ctx tui` MUST NOT поддерживаться; несекретные настройки `UserConfig` обслуживают `ctx go` и `inlinehelper`.

#### Scenario: UserConfig обслуживает ctx go без legacy TUI
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** `ctxclient.ResolveUserConfig` читает настройки
- **THEN** возвращаются `default_agent`, `control_plane_url` и `worktree_parent_dir`.

### Requirement: Унифицированные рабочие пространства Team и System с эргономичными точками входа CLI
Экраны `Team` и `System` внутри legacy `ctx tui` MUST NOT поддерживаться; командная работа ведется в Go SSR портале и CLI `ctx`.

#### Scenario: Командная работа доступна в Go SSR портале
- **GIVEN** legacy `ctx tui` удален
- **WHEN** пользователь открывает `/inbox`, `/tasks`, `/proposals`, `/specs`
- **THEN** командные экраны доступны напрямую в браузере.

### Requirement: Задаче-ориентированный стартовый экран, пайплайн стадий и предсказуемая навигация
Стартовый экран legacy Go TUI MUST NOT поддерживаться; список задач отображается в `/tasks` и `ctx status`.

#### Scenario: Обзор задач работает через /tasks и ctx status
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** пользователь открывает `/tasks` или вызывает `ctx status`
- **THEN** актуальный статус задач отображается без legacy TUI.

### Requirement: Рабочее пространство задач и команды
Рабочее пространство задач и команды в OpenTUI (`ui/opentui`) MUST NOT поддерживаться.

#### Scenario: Каталог ui/opentui отсутствует
- **GIVEN** завершена Волна 4
- **WHEN** проверяется дерево репозитория
- **THEN** `ui/opentui` и `internal/workspacebridge` удалены.

### Requirement: Независимые окна чтения
Окна чтения OpenTUI (`ui/opentui`) MUST NOT поддерживаться.

#### Scenario: Окна чтения OpenTUI удалены
- **GIVEN** `ui/opentui` удален
- **WHEN** выполняется `make check`
- **THEN** проверки проходят только на чистом Go.

### Requirement: Опциональное задачное рабочее пространство OpenTUI
Клиент OpenTUI (`ui/opentui`, `internal/workspacebridge`, `ctx tui --opentui`) MUST NOT присутствовать в репозитории.

#### Scenario: Флаг --opentui и OpenTUI удалены
- **GIVEN** `ui/opentui` и `cmd/ctx/opentui.go` удалены
- **WHEN** выполняется `go build ./...`
- **THEN** сборка не требует Bun или TypeScript.

### Requirement: Ходы агента в контексте задачи
Стриминг ходов агента через `workspacebridge` и `chat_stream.go` MUST NOT поддерживаться.

#### Scenario: Мост workspacebridge и chat_stream удалены
- **GIVEN** `internal/workspacebridge` и `internal/ctxclient/chat_stream*.go` удалены
- **WHEN** проверяется `internal/ctxclient`
- **THEN** остается только запуск внешних агентов `chat.go`.

### Requirement: Результаты перехода и проверок в контексте задачи
Панель переходов и проверок в OpenTUI MUST NOT поддерживаться; проверки выполняются через `ctx agent check`.

#### Scenario: Проверки выполняются через ctx agent check
- **GIVEN** `ui/opentui` удален
- **WHEN** запускается `ctx agent check`
- **THEN** шаги `.harness/checks.json` выполняются штатно.

### Requirement: Обнаруживаемые и восстановимые действия Go TUI
Действия и хоткеи legacy Go TUI (`internal/tui/workbench`) MUST NOT поддерживаться.

#### Scenario: Пакет internal/tui/workbench удален
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** собирается `cmd/ctx`
- **THEN** пакет `internal/tui/workbench` не импортируется.

### Requirement: Адаптивное и доступное представление для оператора
Полноэкранная раскладка legacy Go TUI MUST NOT поддерживаться; вместо нее используется компактный `inlinehelper` и Go SSR.

#### Scenario: Компактный inlinehelper остается доступным
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** запускается `ctx` в TTY
- **THEN** используется `internal/tui/inlinehelper`.

### Requirement: Обратная связь по операциям в контексте задачи
Уведомления операций внутри OpenTUI/workbench MUST NOT поддерживаться.

#### Scenario: Статус операций возвращается CLI и Go SSR
- **GIVEN** legacy TUI удален
- **WHEN** операции выполняются через `ctx` или Go SSR
- **THEN** результат отображается напрямую без TUI-оверлеев.

### Requirement: Сохранение безопасности offline-режима и управления
Оффлайн-режим полноэкранного Go TUI MUST NOT поддерживаться; локальные команды `ctx` работают автономно.

#### Scenario: Локальные команды ctx работают без control-plane
- **GIVEN** legacy TUI удален
- **WHEN** выполняется `ctx agent spec validate`
- **THEN** валидация выполняется локально без сервера.

### Requirement: Независимая реализация UX
Раздельная реализация UX для Go TUI и OpenTUI MUST NOT поддерживаться.

#### Scenario: Единый UX обеспечивается Go SSR и CLI
- **GIVEN** `ui/opentui` и `internal/tui/workbench` удалены
- **WHEN** пользователь работает с системой
- **THEN** все сценарии покрыты Go SSR порталом и `ctx`.

### Requirement: Независимая Go-среда задач по умолчанию
Запуск `internal/tui/workbench` по умолчанию MUST NOT поддерживаться; `ctx` без аргументов в TTY открывает `inlinehelper`.

#### Scenario: По умолчанию в TTY запускается inlinehelper
- **GIVEN** `TuiCmd` удален из `cmd/ctx`
- **WHEN** проверяется `cmd/ctx/main.go`
- **THEN** интерактивный `ctx` маршрутизируется в `helper`.

### Requirement: Проверенная передача управления локальному терминалу
Передача управления из legacy Go TUI MUST NOT поддерживаться; запуск агентов выполняется через `ctx go` и `inlinehelper`.

#### Scenario: Запуск агентов работает через ctx go
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** запускается `ctx go`
- **THEN** агент запускается с хуками `harnessd`.

### Requirement: Обратимое переключение без миграции данных чата
Переключение между Go TUI и OpenTUI MUST NOT поддерживаться после удаления обоих клиентов.

#### Scenario: Оба устаревших TUI-клиента удалены
- **GIVEN** завершена Волна 4
- **WHEN** вызывается `ctx tui`
- **THEN** CLI отклоняет удаленную команду.

### Requirement: Локализация пользовательского интерфейса Go Workbench и OpenTUI на русский язык
Локализация удаленных Go Workbench и OpenTUI MUST NOT поддерживаться; русский интерфейс поддерживается в Go SSR портале, CLI `ctx` и `inlinehelper`.

#### Scenario: Русский интерфейс сохранен в CLI и Go SSR
- **GIVEN** Go Workbench и OpenTUI удалены
- **WHEN** пользователь открывает `/inbox` или вызывает `ctx --help`
- **THEN** интерфейс отображается на русском языке.

## MODIFIED Requirements

### Requirement: Изоляция бинарника harness-hook на уровне стандартной библиотеки
`cmd/harness-hook` SHALL зависеть исключительно от стандартной библиотеки Go и внутренних пакетов адаптеров/протокола (`internal/adapters/*`, `internal/hookwire`) без сторонних модулей, обеспечивая выполнение вызовов хуков быстрее 5 ms.

#### Scenario: Бинарник harness-hook не импортирует внешние модули
- **GIVEN** обновленное дерево зависимостей после очистки legacy TUI и `go mod tidy`
- **WHEN** выполняется проверка `go list -f '{{join .Deps "\n"}}' ./cmd/harness-hook`
- **THEN** список зависимостей не содержит сторонних Go-модулей.
