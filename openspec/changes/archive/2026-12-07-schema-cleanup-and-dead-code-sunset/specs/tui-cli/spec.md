# Capability: tui-cli

## REMOVED Requirements

### Requirement: Многовкладочный терминальный интерфейс на Bubble Tea
CLI `ctx` MUST NOT содержать подкоманду `ctx tui` и полноэкранный legacy workbench (`internal/tui/workbench`, `internal/workspacebridge`, `ui/opentui`).

#### Scenario: Вызов удаленной подкоманды ctx tui отклоняется CLI
- **GIVEN** бинарник `ctx` собран после вывода из эксплуатации legacy TUI
- **WHEN** пользователь запускает `ctx tui`
- **THEN** CLI завершается с ошибкой неизвестной команды, а `ctx --help` показывает только актуальные команды.

### Requirement: Обнаружение локальных и worktree-спецификаций OpenSpec
Legacy Go TUI (`internal/tui/workbench`) MUST NOT поддерживаться; работа с worktree и OpenSpec ведется через `ctx status`, `ctx next`, `ctx agent brief` и `inlinehelper`.

#### Scenario: Работа с worktree продолжается через CLI и inlinehelper
- **GIVEN** в репозитории удалены `internal/tui/workbench` и `internal/ctxclient/tasks_multi.go`
- **WHEN** разработчик вызывает `ctx status` или `ctx agent brief`
- **THEN** список worktree и статус OpenSpec отображаются штатно без зависимостей на legacy TUI.

### Requirement: Интерактивное утверждение по SHA-256 и создание предложений
Устаревшие вкладки `Proposals`/`Specs` полноэкранного `ctx tui` MUST NOT поддерживаться; утверждение ведется через Go SSR `/proposals`, `/s/{slug}` -> `/p/{id}` и `ctx approve`/`ctx reject`.

#### Scenario: Утверждение работает через CLI и Go SSR без ctx tui
- **GIVEN** `ctx tui` удален из бинарника `ctx`
- **WHEN** администратор использует `ctx approve` или Go SSR `/proposals`
- **THEN** утверждение по SHA-256 выполняется штатно.

### Requirement: Интерактивный поиск и поток SSE-событий в реальном времени
Устаревшие вкладки `Search`/`Live Events` полноэкранного `ctx tui` MUST NOT поддерживаться; поиск ведется через `ctx search` и `/inbox?q=...`.

#### Scenario: Поиск работает через ctx search и /inbox
- **GIVEN** `internal/tui/workbench` удален
- **WHEN** пользователь вызывает `ctx search` или `/inbox?q=...`
- **THEN** поиск по материалам и переписке работает штатно.

### Requirement: Бесшовная передача управления в интерактивный чат агента
Передача управления из legacy Go TUI и OpenTUI MUST NOT поддерживаться; запуск агентов выполняется через `ctx go` и `inlinehelper`.

#### Scenario: Запуск агента выполняется через ctx go
- **GIVEN** `internal/tui/workbench` и `ui/opentui` удалены
- **WHEN** разработчик запускает `ctx go`
- **THEN** интерактивный клиент запускается через `internal/ctxclient/chat.go`.

### Requirement: Сохранение локального обнаружения и передачи управления агенту
Полноэкранный Go TUI и OpenTUI MUST NOT сохраняться в репозитории после вывода из эксплуатации в Волне 4.

#### Scenario: Репозиторий не содержит OpenTUI и workspacebridge
- **GIVEN** Волна 4 завершена
- **WHEN** выполняется проверка структуры репозитория и `make check`
- **THEN** каталоги `ui/opentui`, `internal/workspacebridge` и `internal/tui/workbench` отсутствуют.

### Requirement: Безопасные границы передачи управления локальному клиенту
Границы сессий и worktree SHALL обеспечиваться `harnessd` и `ctx` без legacy Go TUI / OpenTUI.

#### Scenario: Границы сессий сохраняются в harnessd и ctx
- **GIVEN** legacy TUI удален
- **WHEN** разработчик работает через `ctx start` и `ctx go`
- **THEN** привязка сессии и фазы OpenSpec контролируются `harnessd`.

### Requirement: Сохранение ссылок на переписки Go TUI
Экспорт транскриптов legacy Go TUI MUST NOT поддерживаться; поля `agent_conversation_id` и `agent_conversation_owner` в `.ctx/session.json` сохраняются для `harnessd` Push-Wakeup.

#### Scenario: Метаданные сессии в .ctx/session.json сохраняются
- **GIVEN** worktree содержит `.ctx/session.json` с `agent_conversation_id`
- **WHEN** работает `harnessd`
- **THEN** метаданные сессии читаются и используются без участия legacy TUI.

## MODIFIED Requirements

### Requirement: Локализация справки и человекочитаемого вывода CLI на русский язык
Справка (`ctx --help`), сообщения об ошибках и человекочитаемый вывод команд `ctx` и `inlinehelper` SHALL отображаться на русском языке без упоминаний удаленной команды `ctx tui`.

#### Scenario: Справка CLI выводится на русском языке без ctx tui
- **GIVEN** бинарник `ctx` собран после удаления `TuiCmd`
- **WHEN** оператор запускает `ctx --help`
- **THEN** справка выводится на русском языке и не содержит подкоманду `tui`.

### Requirement: Единая архивация с очисткой привязки и синхронизацией общего контекста
Архивация OpenSpec (`ctx done`, `ctx agent finish`, `ctx spec archive`) SHALL структурно сливать дельты в `openspec/specs/`, очищать архивную привязку в `.ctx/session.json` и синхронизировать `control-plane` без участия удаленного `ctx tui`.

#### Scenario: Единая архивация работает через CLI без ctx tui
- **GIVEN** активное изменение OpenSpec готово к финализации
- **WHEN** выполняется `ctx agent finish` или `ctx done`
- **THEN** изменение архивируется, дельты сливаются, привязка очищается и синхронизация запускается штатно.

### Requirement: Simplified Human CLI Verbs and Clean Help Output
CLI `ctx` SHALL предоставлять простые повседневные глаголы (`go`, `start`, `status`, `next`, `done`, `inbox`, `sync`, `approve`, `reject`, `unlock`, `search`) и неймспейс `ctx agent`, скрывая низкоуровневые служебные команды (`brief`, `pack`, `check`, `spec`, `proposal`, `worktree`, `audit`, `chat`, `helper`) из базового `ctx --help`. Удаленные команды `tui` и `web` MUST NOT присутствовать в CLI.

#### Scenario: Справка ctx --help чиста и не содержит tui или web
- **GIVEN** бинарник `ctx` собран в Волне 4
- **WHEN** пользователь запускает `ctx --help`, `ctx tui` или `ctx web`
- **THEN** `ctx --help` показывает компактный список глаголов, а `ctx tui` и `ctx web` отклоняются как неизвестные команды.

### Requirement: Default Inline Terminal Helper for Interactive ctx
При запуске `ctx` без аргументов в интерактивном TTY система SHALL открывать компактный `internal/tui/inlinehelper`, а в неинтерактивном режиме печатать справку по командам. Пакет `internal/tui/inlinehelper` SHALL предоставлять проверку `IsTerminal` без зависимости от удаленного `internal/tui/workbench`, а бинарник `ctx` MUST NOT содержать подкоманду `ctx tui` или зависимости на OpenTUI/Bun.

#### Scenario: Интерактивный ctx запускает inlinehelper без workbench и OpenTUI
- **GIVEN** репозиторий собран как 100% чистый Go-стек без `internal/tui/workbench`, `internal/workspacebridge` и `ui/opentui`
- **WHEN** пользователь запускает `ctx --help` или использует `inlinehelper.IsTerminal` / `inlinehelper.RenderMarkdown`
- **THEN** подкоманда `tui` отсутствует в CLI, `inlinehelper` работает штатно, а `make check` проходит только на Go (`go vet`, `go test -race`, `spec validate`).
