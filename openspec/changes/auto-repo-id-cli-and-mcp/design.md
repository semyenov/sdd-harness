# Design: auto-repo-id-cli-and-mcp

## Overview

Изменение закрывает сквозную передачу и авто-определение идентификатора репозитория (`repo_id`) на клиентской стороне (`internal/ctxclient`, `cmd/ctx`) и на стороне MCP-сервера (`internal/mcp`).

## Architecture & Component Changes

### 1. Детерминированный резолвер `internal/ctxclient/repo_id.go`

Добавляется экспортируемая функция:

```go
func ResolveRepoID(dir, explicit string) string
```

Порядок определения (первое непустое значение выигрывает, значения очищаются через `strings.TrimSpace`):
1. `explicit` -- явно переданное значение (например, флаг `--repo`).
2. `openspec/architecture.yaml` -- чтение `repo_id` из манифеста архитектуры относительно корня репозитория (или `dir`, если git-корень не найден).
3. `.ctx/session.json` -- чтение `repo_id` из локального файла сессии worktree (если поле присутствует и непусто).
4. Корень git-репозитория -- определение через нативный `git rev-parse --show-toplevel` (через `os/exec` без shell-интерполяции) и извлечение базового имени каталога (`filepath.Base`). Для linked worktree при необходимости учитывается common git dir / имя основного репозитория, чтобы worktree не давал ложный `repo_id` по имени ветки, если `architecture.yaml` отсутствует.
5. Если ни один источник не дал непустого значения, возвращается `""`.

### 2. Заголовок `X-CTX-Repo-ID` в `internal/ctxclient/client.go`

- В структуру `ctxclient.Client` добавляется поле `RepoID string`.
- В `applyIdentityHeaders(req *http.Request)` (вызывается из `DoJSON` и SSE-клиента):
  - если `strings.TrimSpace(c.RepoID) != ""`, устанавливается заголовок `X-CTX-Repo-ID: <repo_id>`.
  - если `c.RepoID == ""` (в том числе при opt-out `--all-repos`), заголовок `X-CTX-Repo-ID` не устанавливается.
- В `cmd/ctx` фабрика `cli.clientForDir(dir)` автоматически заполняет `client.RepoID = ctxclient.ResolveRepoID(dir, "")`, если не запрошен режим `--all-repos`.

### 3. CLI-команды (`cmd/ctx/`)

- `ctx pack` (`cmd/ctx/core_cmd.go`):
  - Добавить флаг `--all-repos` (`name:"all-repos"`).
  - Если `--all-repos` установлен, `RepoName` в `contextpack.Request` остается пустым, а клиент не отправляет `X-CTX-Repo-ID`.
  - Иначе `repoID := ctxclient.ResolveRepoID(".", c.Repo)` подставляется и в `contextpack.Request.RepoName`, и в `client.RepoID`.
- `ctx search` (`cmd/ctx/core_cmd.go`):
  - Добавить флаги `--repo` (`name:"repo"`) и `--all-repos` (`name:"all-repos"`).
  - Добавить `RepoName string` в `ctxclient.SearchParams` и передачу query-параметра `repo_name` / `repo_id` в `SearchWithOptions`.
  - Если `--all-repos` не задан, использовать `ctxclient.ResolveRepoID(".", c.Repo)`.
- `ctx agent propose` (`cmd/ctx/agent_journal.go`) и `ctx proposal create` (`cmd/ctx/spec_proposal_cmd.go`):
  - Добавить опциональные флаги `--repo` и `--all-repos` (где применимо).
  - Передавать `RepoID` в `CreateProposalRequest` и заголовок `X-CTX-Repo-ID` через `cli.clientForDir(c.Dir)`.
- `ctx agent page` (`cmd/ctx/agent_page.go`):
  - В `AgentPageCreateCmd` и `AgentPageListCmd` поддержать авто-подстановку `repo_id` из `c.Dir` (с возможностью переопределения `--repo` или opt-out `--all-repos` для `list`) и передачу `X-CTX-Repo-ID`.
- `ctx agent team-task` (`cmd/ctx/team_task.go`):
  - Перевести вызовы `cli.client()` на `cli.clientForDir(...)` с поддержкой `--repo` / `--all-repos` (для `mine`, `open`, `ensure` и др.) и авто-подстановкой `repo_id` в заголовке `X-CTX-Repo-ID` и payload `ensure`.

### 4. MCP-сервер (`internal/mcp/server.go`)

- В HTTP-обертке `NewHandler` (или middleware) извлекать заголовок `X-CTX-Repo-ID` из входящего `*http.Request` и сохранять его в `context.Context` через `WithRepoID(ctx, repoID)` / `repoIDFromContext(ctx)`.
- Вспомогательная функция `effectiveRepoID(ctx context.Context, explicit string) string`: возвращает `strings.TrimSpace(explicit)`, если непусто, иначе `repoIDFromContext(ctx)`.
- Обновить все 5 инструментов:
  1. `sdd_get_spec`: добавить `RepoID string` в `getSpecIn`. Если `effectiveRepoID` непусто, вызывать repo-scoped поиск спецификации (`GetSpecByRepoAndSlug` / `ListSpecs` с фильтром по репозиторию), иначе сохранять обратную совместимость `GetSpecBySlug`.
  2. `sdd_search_context`: добавить `RepoID string` в `searchIn` (наряду с существующим `RepoName`). Эффективный фильтр репозитория вычисляется как `firstNonEmpty(in.RepoID, in.RepoName, repoIDFromContext(ctx))` и передается в `contextpack.HybridSearch`.
  3. `sdd_list_decisions`: добавить `RepoID string` в `listDecisionsIn`. При непустом `effectiveRepoID` фильтровать возвращаемые командные материалы по принадлежности репозиторию (`repo_name` / URI `viking://resources/repos/<repo_id>/...` или метаданные материала).
  4. `sdd_get_context_pack`: использовать `effectiveRepoID(ctx, firstNonEmpty(in.RepoID, in.RepoName))` и подставлять его в `contextpack.Request.RepoName` перед вызовом `contextpack.Assemble`.
  5. `sdd_propose_note`: добавить `RepoID string` в `proposeNoteIn`. При непустом `effectiveRepoID` прикреплять `repo_id` к контексту/запросу создания предложения (`store.WithProposalRepoID` или параметр создания) и записывать его в событие аудита/ленты.

## Security & Privacy

- `X-CTX-Repo-ID` является идентификатором репозитория (не секретом и не PII), валидируется/санитизируется от управляющих символов и пробелов.
- Fail-closed сканирование секретов в `sdd_propose_note` сохраняется без изменений.

## Testing Strategy

1. **Unit-тесты `internal/ctxclient/repo_id_test.go`**:
   - Проверка всех 4 уровней приоритета `ResolveRepoID` в герметичных `t.TempDir()` каталогах.
   - Проверка установки и отсутствия заголовка `X-CTX-Repo-ID` в `Client.DoJSON`.
2. **Герметичные CLI-тесты (`cmd/ctx/`)**:
   - Использование `t.TempDir()`, `t.Setenv("CTX_HOME", ...)`, `httptest.NewServer`.
   - Проверка `ctx pack`, `ctx search`, `ctx agent propose`, `ctx agent page`, `ctx agent team-task` с авто-определением `repo_id`, явным `--repo` и opt-out `--all-repos`.
3. **Изоляционные тесты MCP (`internal/mcp/`)**:
   - Инициализация хранилища с двумя репозиториями (`repo-alpha` и `repo-beta`), содержащими одноименные спецификации (`auth`), материалы и решения.
   - Проверка всех 5 инструментов (`sdd_get_spec`, `sdd_search_context`, `sdd_list_decisions`, `sdd_get_context_pack`, `sdd_propose_note`) как с явным аргументом `repo_id`, так и через HTTP-заголовок `X-CTX-Repo-ID`.
   - Подтверждение строгой изоляции: данные `repo-beta` никогда не утекают в ответы для `repo-alpha`.
