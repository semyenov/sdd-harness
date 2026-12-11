# Delta Spec: team-hub-and-auth

## ADDED Requirements

### Requirement: Поддержка Windows `.exe` артефактов в `GET /downloads/{file}`

Регулярное выражение allowlist `validDownloadFilePattern` в `cmd/ctx-serve/downloads.go` MUST допускать клиентские и серверные бинарники Windows: `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe` и `ctx-serve-windows-amd64.exe` наряду с существующими `checksums.txt`, `ctx-(darwin|linux)-(amd64|arm64)` и `ctx-serve-(linux|darwin)-(amd64|arm64)`, продолжая отклонять path traversal и неразрешенные имена со статусом HTTP `400 Bad Request`.

#### Scenario: Скачивание разрешенных Windows .exe бинарников через /downloads/{file}
- **GIVEN** `CTX_DOWNLOADS_DIR` содержит файлы `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe` и `ctx-serve-windows-amd64.exe`
- **WHEN** клиент запрашивает `GET /downloads/ctx-windows-amd64.exe`, `GET /downloads/ctx-windows-arm64.exe` и `GET /downloads/ctx-serve-windows-amd64.exe`
- **THEN** сервер возвращает HTTP `200 OK` с `Content-Type: application/octet-stream` и заголовком `Content-Disposition: attachment`

#### Scenario: Неразрешенное имя Windows-артефакта отклоняется с HTTP 400
- **GIVEN** настроенный маршрут `/downloads/{file}`
- **WHEN** клиент запрашивает `GET /downloads/ctx-windows-386.exe` или `GET /downloads/ctx-serve-windows-arm64.exe`
- **THEN** сервер отвечает HTTP `400 Bad Request`

### Requirement: Запрет автоутверждения спецификаций в `POST /api/v1/repos/register`

Обработчик `POST /api/v1/repos/register` (`internal/api/repos_api.go`) MUST NOT автоматически вызывать `deps.Repo.ApproveSpecForRepo` при синхронизации массива `in.Body.Specs`. Спецификации MUST сохраняться через `UpsertSpecForRepo` без обхода процедуры утверждения спецификаций человеком-`admin` по SHA-256.

#### Scenario: Синхронизация спецификации через /api/v1/repos/register сохраняет статус draft без автоутверждения
- **GIVEN** аутентифицированный участник с ролью `member` (или агент)
- **WHEN** он вызывает `POST /api/v1/repos/register` с новой спецификацией в `specs[]`
- **THEN** спецификация сохраняется в хранилище со статусом `draft` (`ApprovedSHA256 == ""`) и не переводится автоматически в `approved`

### Requirement: Строгий RBAC и проверка человека-исполнителя в `POST /api/v1/adrs/{id}/approve`

Обработчик `POST /api/v1/adrs/{id}/approve` (`internal/api/routes_adrs.go`) MUST вызывать `requireHumanExecutor(ctx)` и проверять, что аутентифицированный актор имеет роль `contracts.RoleAdmin`, отклоняя с HTTP `403 Forbidden` любые запросы от `member`, `viewer` или `agent`-исполнителя (включая агента с токеном `admin`).

#### Scenario: Агент с токеном admin и обычный участник не могут утвердить ADR
- **GIVEN** существующий ADR в статусе `proposed`
- **WHEN** запрос `POST /api/v1/adrs/{id}/approve` отправляется от участника `member`, а затем от `agent`-исполнителя (`X-Agent-Kind: codex`) с Bearer-токеном `admin`
- **THEN** оба запроса отклоняются со статусом HTTP `403 Forbidden`, а ADR остается неутвержденным

#### Scenario: Человек с ролью admin успешно утверждает ADR
- **GIVEN** существующий ADR в статусе `proposed` и активный человек-`admin`
- **WHEN** человек-`admin` отправляет `POST /api/v1/adrs/{id}/approve`
- **THEN** сервер возвращает HTTP `200 OK` с утвержденным `ApprovedSHA256 == CurrentSHA256`

### Requirement: Изоляция скоупа репозитория и проекта в `approveProposalCore`

Функция `approveProposalCore` (`internal/api/decision_actions.go`) MUST сохранять и пробрасывать `repo_name`, `repo_id` и `project_id` из утверждаемого `ProposalRecord`:
- Формировать скоупированный OpenViking URI (`viking://resources/projects/<project_id>/repos/<repo_id>/decisions/...`, `viking://resources/projects/<project_id>/platform/decisions/...` или `viking://resources/repos/<repo_id>/decisions/...` при наличии `project_id`/`repo_name`, сохраняя `viking://resources/team/decisions/...` только при отсутствии обоих) и валидировать его через `openviking.ValidateResourceURI`.
- Записывать `repo_name`, `repo_id` и `project_id` в `Provenance` публикуемого материала и в `Payload` событий `CommitSourceVersion` и `EventProposalApproved`.
- При автоматическом создании задачи для предложений видов `spec_delta` и `decision` и непустом `repo_name` MUST привязывать созданную задачу к репозиторию через `deps.Repo.SetTaskRepositories(ctx, createdTask.ID, []store.TaskRepositoryLink{{TaskID: createdTask.ID, RepoID: repoName, Role: "primary"}})`.

#### Scenario: Утверждение скоупированного предложения изолирует URI, provenance, события и автосозданную задачу
- **GIVEN** предложение вида `decision` в статусе `pending` с `ProjectID = "payments"` и `RepoName = "acme/billing-api"`
- **WHEN** человек-`admin` утверждает предложение через `approveProposalCore`
- **THEN** ресурс публикуется по скоупированному URI под `viking://resources/projects/payments/repos/acme/billing-api/decisions/`, `Provenance` и `Payload` событий содержат `project_id`, `repo_id` и `repo_name`, а автосозданная задача связана с `"acme/billing-api"` через `SetTaskRepositories`

#### Scenario: Утверждение глобального предложения без project_id и repo_name сохраняет обратную совместимость
- **GIVEN** предложение вида `note` без `ProjectID` и `RepoName`
- **WHEN** человек-`admin` утверждает предложение через `approveProposalCore`
- **THEN** ресурс публикуется под `viking://resources/team/decisions/` без ошибок и с корректным `Provenance`

### Requirement: Защита от OOM DoS в блокировках Action Pages и кэше прочтения UI-уведомлений

Функция `lockActionPageRespond` (`internal/api/action_pages.go`) MUST использовать фиксированный массив striped mutexes `[256]sync.Mutex`, индексируемый хэшем от `pageID`, вместо неограниченной `sync.Map`, гарантируя константное потребление памяти O(1) при произвольном числе уникальных `pageID`.
Структура `uiNotificationReadStore` (`internal/api/ui_notifications.go`) MUST ограничивать потребление памяти через TTL устаревания отметок прочтения, максимальное число отметок на одного актора и максимальное число акторов с детерминированной эвикцией просроченных и самых старых записей.

#### Scenario: Striped locks сериализуют ответы на один pageID без роста памяти на уникальных UUID
- **GIVEN** `lockActionPageRespond` реализован поверх `[256]sync.Mutex`
- **WHEN** обработчик вызывается для 10 000 уникальных `pageID` и одновременно два потока вызывают `lockActionPageRespond` для одного и того же `pageID`
- **THEN** дополнительная куча под карту мьютексов не растет, а одновременные операции для одного `pageID` строго сериализуются

#### Scenario: uiNotificationReadStore вытесняет просроченные и лишние записи по TTL и лимитам
- **GIVEN** `uiNotificationReadStore` с настроенными `TTL`, лимитом записей на актора и лимитом акторов
- **WHEN** актор помечает прочитанными больше элементов, чем позволяет лимит на актора, превышается лимит акторов или истекает `TTL`
- **THEN** число акторов и элементов на актора не превышает заданных лимитов, старейшие/просроченные записи эвиктятся, а `IsRead` возвращает `false` для записей старше `TTL`
