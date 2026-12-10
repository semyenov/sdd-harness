# Tasks: auto-repo-id-cli-and-mcp

- [x] 1. Реализовать `ResolveRepoID(dir, explicit string) string` в `internal/ctxclient/repo_id.go` с приоритетом `explicit -> openspec/architecture.yaml -> .ctx/session.json -> git root` и unit-тестами в `internal/ctxclient/repo_id_test.go`.
- [x] 2. Добавить поле `RepoID` в `ctxclient.Client` (`internal/ctxclient/client.go`), автоматическую отправку заголовка `X-CTX-Repo-ID` при непустом `RepoID` и поддержку `RepoName`/`RepoID` в `SearchParams`/`SearchWithOptions`.
- [x] 3. Обновить CLI-команды в `cmd/ctx/`:
  - [x] 3.1. `ctx pack` и `ctx search` (`cmd/ctx/core_cmd.go`): авто-подстановка `repo_id`, флаги `--repo` и `--all-repos`.
  - [x] 3.2. `ctx agent propose` (`cmd/ctx/agent_journal.go`) и `ctx proposal create` (`cmd/ctx/spec_proposal_cmd.go`): авто-подстановка `repo_id` и передача `X-CTX-Repo-ID`.
  - [x] 3.3. `ctx agent page` (`cmd/ctx/agent_page.go`): авто-подстановка `repo_id`, флаги `--repo` / `--all-repos` и передача `X-CTX-Repo-ID`.
  - [x] 3.4. `ctx agent team-task` (`cmd/ctx/team_task.go`): авто-подстановка `repo_id`, флаги `--repo` / `--all-repos` и передача `X-CTX-Repo-ID`.
- [x] 4. Обновить MCP-сервер (`internal/mcp/server.go`):
  - [x] 4.1. Извлечение заголовка `X-CTX-Repo-ID` из HTTP-запроса в `context.Context`.
  - [x] 4.2. Поддержка `repo_id` с fallback на `X-CTX-Repo-ID` в `sdd_get_spec`, `sdd_search_context`, `sdd_list_decisions`, `sdd_get_context_pack`, `sdd_propose_note`.
- [x] 5. Написать герметичные тесты CLI (`t.TempDir()`, `httptest.NewServer`) для всех затронутых команд и опции `--all-repos`.
- [x] 6. Написать тесты MCP на строгую изоляцию двух репозиториев для всех 5 инструментов (как через параметр `repo_id`, так и через заголовок `X-CTX-Repo-ID`).
- [x] 7. Выполнить верификацию: `make check` и `ctx agent arch check --dir .`.
