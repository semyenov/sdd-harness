# Задачи: Интерактивный операторский TUI полного жизненного цикла (`ctx tui`) на Charm v2

## Фаза 1: Дополнения в API и хранилище `control-plane`

- [x] **1.1 Добавить `EventProposalRejected`, `RejectProposal`, `ListAdmissions` и `ListAuditEvents` в контракты и хранилище**
  - Обновить `internal/contracts/contracts.go` (`EventProposalRejected`), `internal/store/interface.go`, `internal/store/memory.go` и `internal/store/postgres.go`.
  - Проверка: `go test -race ./internal/store/...`
- [x] **1.2 Опубликовать `POST /api/v1/proposals/{id}/reject`, `GET /api/v1/admissions` и `GET /api/v1/audit` через Huma v2**
  - Зарегистрировать операции в `internal/api/server.go` с проверкой токен-аутентификации, RBAC роли `admin` для отклонения предложений, защитой `409 Conflict` по точному SHA-256 и выводом только отредактированных записей аудита.
  - Проверка: `go test -race ./internal/api/...` с покрытием успешного отклонения, 403 для не-`admin`, 409 при устаревшем хеше, фильтрации admissions и фильтрации аудита.

## Фаза 2: Общий пакет `ctxclient` (REST, SSE, Git, OpenSpec, Worktree, Agent)

- [x] **2.1 Выделить типизированный HTTP-клиент и переподключаемый SSE-клиент в `internal/ctxclient/`**
  - Реализовать типизированные обертки для `/health`, `/api/v1/me`, спецификаций (list/get/approve), предложений (list/create/approve/reject), поиска, источников/синхронизации, admissions (list/record), аудита и потока `go-sse` с `Last-Event-ID` и экспоненциальной задержкой.
  - Перевести существующие подкоманды `cmd/ctx/main.go` на переиспользование `internal/ctxclient` с сохранением полной совместимости вывода CLI.
  - Проверка: `go test -race ./internal/ctxclient/...`
- [x] **2.2 Реализовать нативный Git, жизненный цикл Worktree, генерацию каркаса/задач OpenSpec и сборщик команд агента в `internal/ctxclient/`**
  - Реализовать `ListWorktrees`, `PrepareWorktree`, `UpdateWorktreePhase`, `SyncWorktreeContext`, `RemoveWorktree` (с защитой основного и грязного worktree), `GitStatus`/`GitDiff`/`GitCommit`/`GitMergeTreeCheck`, `ScaffoldOpenSpecChange`, `ParseTasks`/`ToggleTask` и `BuildAgentCommand` (автозапуск `harnessd` + запись исключенных из git хуков + `*exec.Cmd`).
  - Добавить удобную подкоманду `ctx worktree phase` наряду с существующей `ctx worktree prepare`.
  - Проверка: `go test -race ./internal/ctxclient/...` с использованием временного git-репозитория и связанного worktree.

## Фаза 3: Операторский TUI полного жизненного цикла на Charm v2 (`charm.land`) (`internal/tui` + `ctx tui`)

- [x] **3.1 Добавить зависимости Charm v2 и каркас TUI (`app.go`, `theme.go`, `markdown.go`, `keymap.go`, `palette.go`, `modals.go`)**
  - Добавить `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/glamour/v2` и `charm.land/huh/v2` в `go.mod`.
  - Собрать корневую `tea.Model` (v2) с адаптивной темной/светлой палитрой через `tea.BackgroundColorMsg`, рендерером Glamour v2, шапкой с индикаторами состояния/актора/SSE/worktree, 6 вкладками, адаптивной разделенной/вертикальной компоновкой, композитными плавающими модальными окнами на Lip Gloss v2 и палитрой команд `Ctrl+K`, оверлеем справки `?`, офлайн/деградированным режимом и проверкой TTY в `ctx tui`.
  - Проверка: `go test -race ./internal/tui/... ./cmd/harness-hook/...` (с подтверждением, что `stdlib_guard_test.go` остается зеленым).
- [x] **3.2 Реализовать вкладку `[1] Workbench` (степпер конвейера SDD, чек-лист `tasks.md`, Git Status/Diff/Commit/Merge-tree, смена фазы, синхронизация дрейфа)**
  - Подключить вычисление состояния конвейера полного жизненного цикла, интерактивный прогресс-бар и переключение чекбоксов `tasks.md`, просмотрщик нативного `git diff`, мастер коммита на Huh v2, проверку конфликтов `merge-tree`, переключатель фаз, синхронизацию дрейфа и триггер передачи управления агенту.
  - Проверка: `go test -race ./internal/tui/... -run TestWorkbench`
- [x] **3.3 Реализовать вкладки `[2] Specs` и `[3] Proposals` с Glamour v2, генерацией/архивированием OpenSpec, мастером создания предложений и модальными окнами SHA-256**
  - Добавить локальный мастер создания каркаса OpenSpec, предпросмотр Glamour, валидацию/архивирование; список/предпросмотр/закрепление удаленных спецификаций + административное утверждение по SHA-256 с автоматической перезагрузкой при `409 Conflict`; фильтр предложений + мастер Create Proposal на Huh v2 (с обработкой `422` сканера секретов) + административные модальные окна утверждения/отклонения по SHA-256 с соблюдением RBAC.
  - Проверка: `go test -race ./internal/tui/... -run 'TestSpecs|TestProposals'`
- [x] **3.4 Реализовать вкладки `[4] Verify & Live`, `[5] Search & Sync` и `[6] Worktrees`**
  - Подключить асинхронный запуск локальных проверок `.harness/checks.json` + запись admission, таблицу/детали Admissions, живой цикл SSE-событий с `Last-Event-ID` и целевым автообновлением, таблицу/фильтр отредактированного аудита, поиск по контексту + фрагменты Glamour + синхронизацию/перепубликацию источников, а также подготовку/смену фазы/безопасное удаление Worktrees + передачу управления агенту через `tea.ExecProcess` (`agy`/`codex`/`pigo`).
  - Проверка: `go test -race ./internal/tui/... -run 'TestVerify|TestSearch|TestWorktrees'`

## Фаза 4: Сквозная верификация

- [x] **4.1 Полное тестирование репозитория, сборка и валидация OpenSpec**
  - Выполнить `make spec-validate`, `make test` и `make build`, подтвердив чистую компиляцию всех бинарных файлов и автоматизированное тестовое покрытие для каждого `Scenario:` в `openspec/changes/ctx-operator-tui/specs/`.
  - Проверка: `make spec-validate && make test && make build`
