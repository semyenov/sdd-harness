# Capability: operator-tui

## Requirements

### Requirement: Изоляция бинарника harness-hook на уровне стандартной библиотеки
`cmd/harness-hook` SHALL зависеть исключительно от стандартной библиотеки Go и внутренних пакетов адаптеров/протокола (`internal/adapters/*`, `internal/hookwire`) без сторонних модулей, обеспечивая выполнение вызовов хуков быстрее 5 ms.

#### Scenario: Бинарник harness-hook не импортирует внешние модули
- **GIVEN** обновленное дерево зависимостей после очистки legacy TUI и `go mod tidy`
- **WHEN** выполняется проверка `go list -f '{{join .Deps "\n"}}' ./cmd/harness-hook`
- **THEN** список зависимостей не содержит сторонних Go-модулей.
