# Capability: extract-web-ui-package

## ADDED Requirements

### Requirement: Изолированный пакет `internal/web` для рендера Markdown и раздачи статики UI
When `control-plane` рендерит Markdown с подсветкой Chroma или отдает встроенные статические ресурсы `/assets/{file}` с `ETag`, логика SHALL находиться в пакете `internal/web` с сохранением идентичного HTML-вывода и HTTP-заголовков в `internal/api`.

#### Scenario: Тесты `internal/web` и `internal/api` проходят с `-race` без регрессий
- **GIVEN** выделенный пакет `internal/web` и делегаты в `internal/api`
- **WHEN** выполняется `go test -race ./internal/web/... ./internal/api/...`
- **THEN** все тесты рендера Markdown, подсветки синтаксиса, `ETag`/`304` и UI-страниц `internal/api` проходят без ошибок
