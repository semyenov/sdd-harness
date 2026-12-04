# Задачи: Bubble Tea TUI CLI (`ctx tui`)

- [x] **1.1 Добавить OpenSpec-изменение и выполнить строгую валидацию**
  - Подготовить `proposal.md`, `design.md`, `tasks.md` и `specs/tui-cli/spec.md`.
  - Проверка: `./bin/ctx spec validate --change add-bubbletea-tui` завершается успешно.
- [x] **1.2 Реализовать HTTP/SSE-клиент и модель Bubble Tea в `internal/tui`**
  - Созданы `internal/tui/client.go` и `internal/tui/model.go` с использованием `bubbletea`, `bubbles/textinput`, `lipgloss` и `tmaxmax/go-sse`.
- [x] **1.3 Подключить `ctx tui` в `cmd/ctx/main.go` и `Makefile`**
  - Добавлена подкоманда `ctx tui` и цель `make tui` с бесшовной передачей управления в `ctx chat` через `tea.ExecProcess`.
- [x] **1.4 Добавить модульные тесты Bubble Tea и проверить полный набор тестов**
  - Протестированы переключение вкладок, переключение агента, передача управления через `tea.ExecProcess`, утверждение предложения по SHA-256 и поиск в `internal/tui/tui_test.go`.
