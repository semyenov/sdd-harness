# Design: jira-readonly-connector

## Architecture

Пакет `internal/sources/jira` следует паттерну серверных read-only коннекторов `internal/sources/owa/server_ingest.go` и `internal/sources/achat/server_ingest.go`:

1. **HTTP-клиент (`client.go`)**:
   - Использует стандартный `net/http` с `tls.Config{MinVersion: tls.VersionTLS12}` и опциональным корпоративным CA (`CAPEMPath`).
   - Поддерживает `Authorization: Bearer <token>` (PAT) и `Basic` auth (`Username`/`Password`). Поля учетных данных помечены `json:"-"`.
   - Реализует только read-only методы:
     - `GetIssue(ctx, key)` -> `GET /rest/api/{version}/issue/{key}`
     - `SearchIssues(ctx, jql, maxResults)` -> `GET /rest/api/{version}/search?jql=...&maxResults=...`
   - Ограничивает размер ответа (`8 MiB`) и возвращает ошибку при HTTP `>= 400`.

2. **Нормализация и безопасность (`ingest.go`)**:
   - `FormatIssueMarkdown` формирует Markdown-документ с блоком provenance (`trust_level: external_evidence`, `ticket_key: <KEY>`, `source: jira`), заголовком, статусом, описанием и комментариями.
   - `IngestIssue` и `IngestJQL` прогоняют сформированный Markdown через `security.Scanner.SanitizeForIngestion` в режиме fail-closed: при обнаружении секретов возвращается `ErrSecretBlocked`.
   - `ServerTriggerIngest` предоставляет единую точку входа для `internal/jobs/connectors_worker.go` (по списку ключей `TargetIDs` или JQL-запросу).

3. **Интеграция в воркер (`internal/jobs/connectors_worker.go`)**:
   - В `ConnectorRuntime` добавляется поле `Jira jira.ServerConfig`.
   - В `Status` и `RunConnectorTriggerIngest` добавляется ветка для `jira`, использующая существующий fail-closed цикл сканирования секретов и создания предложений в `repo.CreateProposal`.
