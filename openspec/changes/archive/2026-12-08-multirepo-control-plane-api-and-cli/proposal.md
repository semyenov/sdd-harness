---
wave: 1
depends_on: []
owned_paths:
  - internal/api/repos_api.go
  - internal/api/repos_api_test.go
  - internal/api/server.go
  - internal/ctxclient/repos.go
  - cmd/ctx/repo_cmd.go
  - cmd/ctx/agent_cmd.go
---

# Proposal: Multi-Repo API в `ctx-serve` (`/api/v1/repos`, `/api/v1/architecture/graph`) и CLI `ctx agent repo` (`multirepo-control-plane-api-and-cli`)

## Why

Фундамент хранения (`repositories`, `repo_dependencies`, `task_repositories`) и локальная проверка C4-манифеста (`openspec/architecture.yaml`) уже в `main` (Wave A). Теперь команде нужен HTTP API в `ctx-serve` и команды CLI `ctx agent repo sync|list|graph`, чтобы регистрировать репозитории воркспейса, строить единый граф C1/C2-зависимостей и получать алерты `CONTRACT DRIFT`.

## What Changes

1. **Huma v2 REST API (`internal/api/repos_api.go`, регистрация в `internal/api/server.go`):**
   - `POST /api/v1/repos/register`: принимает поля `openspec/architecture.yaml` (`repo_id`, `display_name`, `default_branch`, `kind`, `stack`, `remote_urls`, `architecture_json`, `architecture_sha256`, `dependencies[]`), сохраняет в `RepositoryRegistryStore`, обновляет `repo_dependencies` и вычисляет `drifted` для каждого контракта против `approved_sha256` поставщика.
   - `GET /api/v1/repos`: список всех зарегистрированных репозиториев со счетчиками зависимостей и `drifted_count`.
   - `GET /api/v1/architecture/graph`: полный граф C1/C2 (`nodes[]`, `edges[]` с `contract_slug`, `pinned_sha256`, `drifted`, а также готовая Mermaid-диаграмма `flowchart LR`).
2. **Клиент и CLI (`internal/ctxclient/repos.go`, `cmd/ctx/repo_cmd.go`, `cmd/ctx/agent_cmd.go`):**
   - `ctx agent repo sync [--dir .] [--json]`: читает локальный `openspec/architecture.yaml`, вычисляет `CanonicalArchitectureSHA256`, отправляет в `POST /api/v1/repos/register` и выводит статус + предупреждения о `CONTRACT DRIFT`.
   - `ctx agent repo list [--json]`: компактная таблица всех зарегистрированных репозиториев.
   - `ctx agent repo graph [--mermaid] [--json]`: вывод графа зависимостей в Mermaid или JSON.
3. **Тесты (`internal/api/repos_api_test.go`):**
   - Регистрация поставщика и потребителя, обнаружение `CONTRACT DRIFT` и генерация Mermaid-графа.

## Impact

- `internal/api/repos_api.go`, `internal/api/repos_api_test.go`, `internal/api/server.go`
- `internal/ctxclient/repos.go`, `cmd/ctx/repo_cmd.go`, `cmd/ctx/agent_cmd.go`
