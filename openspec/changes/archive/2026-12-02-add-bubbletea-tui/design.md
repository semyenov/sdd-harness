# Проектирование: Bubble Tea TUI CLI (`ctx tui`)

## Архитектура пакетов

- `internal/tui/client.go`: тонкий HTTP + SSE (`tmaxmax/go-sse`) клиент для `control-plane` (`/health`, `/api/v1/me`, `/api/v1/specs`, `/api/v1/proposals`, `/api/v1/search`, `/api/v1/sources/sync`, `/api/v1/events`).
- `internal/tui/model.go`: `tea.Model` в архитектуре Elm, управляющая 4 вкладками (`Specs`, `Proposals`, `Search`, `Live`), адаптивной двухпанельной компоновкой на `lipgloss` (`WindowSizeMsg`), `bubbles/textinput` для поиска и модального окна нового предложения, строкой состояния, всплывающими уведомлениями и передачей управления через `tea.ExecProcess` в `ctx chat`.
- `cmd/ctx/main.go`: добавляет `TuiCmd` (`ctx tui`), вызывающую `tui.Run(...)` и передающую callback, который подготавливает и запускает интерактивный чат агента (`ctx chat`).

## Горячие клавиши

- `1`..`4` / `Tab`: переключение вкладок (`Specs`, `Proposals`, `Search`, `Live`)
- `j`/`k` или `Up`/`Down`: перемещение курсора по списку
- `r`: обновление текущих данных из `control-plane`
- `s`: запуск `POST /api/v1/sources/sync`
- `g`: циклическое переключение целевого агента (`agy` -> `codex` -> `pigo`)
- `a`: утверждение выбранной спецификации или ожидающего предложения по точному SHA-256
- `n`: открытие встроенного модального окна для создания нового командного предложения (на вкладке `Proposals`)
- `w`: подготовка нового worktree в фазе `spec` (на вкладке `Specs` или `Live`)
- `c` / `Enter`: запуск интерактивного чата агента через `tea.ExecProcess` внутри выбранного worktree (или корня репозитория)
- `/` (на вкладке `Search`): фокус на поле ввода поиска; `Enter` выполняет запрос; `Esc` возвращает к навигации по списку
- `q` / `Ctrl+C`: корректный выход (с закрытием SSE-подписки)
