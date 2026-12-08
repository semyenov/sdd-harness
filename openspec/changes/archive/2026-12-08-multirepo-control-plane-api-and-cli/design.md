# Design: `multirepo-control-plane-api-and-cli`

## Architecture

1. **`internal/api/repos_api.go`**:
   - `POST /api/v1/repos/register` (требует аутентификацию, запрещен для `viewer`):
     - Валидирует `repo_id`, прогоняет текстовые поля через `deps.Scanner` (fail-closed), сохраняет `RepositoryRecord` через `deps.Repo.UpsertRepository`.
     - Если переданы `dependencies`, для каждого поставщика создает placeholder-запись в `repositories` (если поставщик еще не зарегистрирован, чтобы не ломать порядок регистрации!) и сохраняет связи через `ReplaceRepoDependencies`, вычисляя `drifted` по `GetSpecByRepoSlug(provider, slug).ApprovedSHA256`.
   - `GET /api/v1/repos`: возвращает `repositories[]` с `dependency_count` и `drifted_count`.
   - `GET /api/v1/architecture/graph`: собирает `nodes[]` (из `ListRepositories`), `edges[]` (из `ListRepoDependencies`), и генерирует `mermaid` (`flowchart LR`, где `drifted=true` ребра помечаются `-. DRIFT: <slug> .->`, а актуальные `-->|<slug>|`).
2. **`internal/ctxclient/repos.go` + `cmd/ctx/repo_cmd.go`**:
   - `SyncRepoManifest(ctx, cl, dir)` загружает `openspec.LoadArchitecture(dir)`, считает `CanonicalArchitectureSHA256`, собирает `AllDependencies()` и вызывает `POST /api/v1/repos/register`.
   - Подкоманда `AgentRepoCmd` (`sync`, `list`, `graph`) в `AgentCmd`.

## Verification Strategy

- `go test -race -count=1 -run TestRepo ./internal/api/...`
- `go test -count=1 ./cmd/ctx/...`
- `go build ./... && go vet ./...`
