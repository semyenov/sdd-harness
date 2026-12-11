# Спецификация: декомпозиция god-файлов и модульная организация harness

## Requirements

### Requirement: Сборка встроенного JS-бандла на чистом Go
Скрипт улучшения веб-интерфейса MUST разрабатываться в виде модульных файлов на чистом JavaScript в каталоге `internal/api/templates/ui/` и детерминированно собираться в ресурс `/assets/ui_enhance.<hash>.js` на чистом Go с использованием `go:embed`, без Node.js, внешних сборщиков или SPA-фреймворков.

#### Scenario: Детерминированная сборка бандла и раздача с адресацией по содержимому
- **WHEN** сервер инициализирует ресурсы веб-интерфейса через `go:embed`
- **THEN** все модули в `internal/api/templates/ui/` объединяются в детерминированном порядке в единый JavaScript-ресурс `ui_enhance`
- **AND** ресурс отдается по пути `/assets/ui_enhance.<sha256-prefix>.js` с заголовком `Content-Type: application/javascript; charset=utf-8`
- **AND** собранный бандл не содержит присваиваний `innerHTML` и сохраняет все существующие поведения DOM, SSE, командной палитры (Command Palette), разбора входящих (Inbox Triage), встроенных аннотаций (Inline Annotation) и центра уведомлений (Notification Center).

#### Scenario: Каждый JS-модуль остается ограниченным по размеру
- **WHEN** измеряется количество строк в файлах каталога `internal/api/templates/ui/`
- **THEN** каждый `.js`-модуль содержит строго менее 1000 строк.

### Requirement: Декомпозиция перегруженных production-файлов Go
Написанные вручную production-файлы Go в пакетах `internal/api/`, `internal/contextpack/` и `internal/harness/`, ранее превышавшие 1000 строк (`thread_page.go`, `decision_actions.go`, `server.go`, `pack.go`, `recovery_cursor.go`), MUST быть разделены на связные файлы с единой ответственностью внутри соответствующих пакетов без изменения внешних контрактов HTTP, CLI или Go API.

#### Scenario: Ни один написанный вручную production-файл не превышает 1000 строк
- **WHEN** измеряется количество строк в негенерируемых нетестовых файлах `.go` и `.js` в `cmd/` и `internal/`
- **THEN** ни один из декомпозированных файлов (`thread_page*.go`, `decision_*.go`, `proposals_page.go`, `server.go`, `routes_*.go`, `pack*.go`, `recovery_*.go`, `templates/ui/*.js`) не превышает 1000 строк.

#### Scenario: Полный поведенческий паритет по всем декомпозированным пакетам
- **WHEN** выполняется `go test -race ./internal/api/... ./internal/contextpack/... ./internal/harness/...`
- **THEN** все существующие модульные и интеграционные тесты проходят без ослабления проверок и без изменения внешних контрактов API.

### Requirement: Модульные подпакеты в internal/harness
Чистые самодостаточные компоненты внутри `internal/harness` (форматирование и санитизация уведомлений о событиях, а также сохранение курсора восстановления и снимков состояния) MUST быть выделены в отдельные внутренние подпакеты (`internal/harness/notice` и `internal/harness/cursor`) с сохранением полной обратной совместимости API пакета `internal/harness`.

#### Scenario: Форматирование уведомлений и сохранение курсора тестируются независимо
- **WHEN** выполняется `go test -race ./internal/harness/notice/... ./internal/harness/cursor/...`
- **THEN** модульные тесты форматирования/санитизации уведомлений и атомарного сохранения контрольных точек курсора проходят без необходимости запуска экземпляра `Daemon`.

#### Scenario: Архитектурные границы остаются валидными
- **WHEN** после модуляризации выполняется `ctx agent arch check --dir .`
- **THEN** архитектурная проверка завершается с нулем ошибок и без циклических импортов.

### Requirement: Decomposition of Oversized C4 Trace Engine in internal/openspec
The oversized production file `internal/openspec/c4_trace.go` (2,314 lines) MUST be decomposed into four cohesive, single-responsibility files within package `openspec` -- `c4_trace.go` (public DTOs, validators, entrypoints), `c4_trace_snapshot.go` (worktree and Git revision snapshot loaders), `c4_trace_index.go` (Go AST index, symbol/route/DI lookups, ownership resolution), and `c4_trace_graph.go` (C1-to-C4 trace graph builder and AST helpers) -- with zero exported API or runtime behavioral changes. Every resulting `c4_trace*.go` file MUST contain strictly fewer than 1000 lines, and every newly created or decomposed helper function MUST contain at most 120 lines.

#### Scenario: All decomposed c4_trace files stay below 1000 lines and helpers stay within 120 lines
- **GIVEN** the decomposed production files `internal/openspec/c4_trace.go`, `internal/openspec/c4_trace_snapshot.go`, `internal/openspec/c4_trace_index.go`, and `internal/openspec/c4_trace_graph.go`
- **WHEN** line counts of each file and of each newly created or decomposed helper function are measured via Go AST/line inspection
- **THEN** every `c4_trace*.go` file has strictly fewer than 1000 lines
- **AND** every newly created or decomposed helper function has at most 120 lines

#### Scenario: Full behavioral and architectural parity after c4_trace decomposition
- **GIVEN** the existing `internal/openspec/c4_trace_test.go` test suite and `openspec/architecture.yaml` C3 boundary manifest
- **WHEN** `go test -race ./internal/openspec/...` and `ctx agent arch check --dir .` are executed
- **THEN** all existing tests pass without weakening assertions or changing exported signatures
- **AND** `ctx agent arch check --dir .` passes with zero violations and no cyclic imports
