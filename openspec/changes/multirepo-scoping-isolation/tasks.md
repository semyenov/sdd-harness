# Tasks: Изоляция мультирепозиторности в /specs, /architecture и contextpack

## 1. Слой хранения (`internal/store`)
- [ ] Добавить `ListAllSpecs(ctx context.Context) ([]SpecRecord, error)` в `SpecProposalStore` (`internal/store/interface.go`).
- [ ] Реализовать `ListAllSpecs` в `MemoryStore` (`internal/store/multirepo_memory.go`) и `PGStore` (`internal/store/multirepo_postgres.go`, `sqlc` запрос при необходимости).
- [ ] Добавить unit-тесты для `ListAllSpecs` и `GetSpecByRepoSlug` в `internal/store/`.

## 2. Web UI `/specs` и `/specs/{slug}` (`internal/api`, `internal/api/views`)
- [ ] Обновить `handleGetSpecsHTML` в `internal/api/specs_page.go`: поддержка `?repo=`, использование `ListAllSpecs` / `ListSpecsByRepo`, сохранение `repo` во всех URL фильтров и поиске, заполнение списка репозиториев и `RepoName` в `SpecOverviewItem`.
- [ ] Обновить `handleGetSpecHTML` в `internal/api/specs_page.go`: поддержка `?repo=`, вызов `GetSpecByRepoSlug` при заданном `repo`, безопасный fallback при пустом `repo`.
- [ ] Обновить `internal/api/views/specs.templ` и `internal/api/views/spec_detail.templ` (и перегенерировать `*_templ.go`): UI-фильтр репозиториев, бейдж `RepoName`, сохранение `repo` в форме поиска и обратных ссылках.
- [ ] Написать тесты на `/specs?repo=...` и `/specs/{slug}?repo=...` (включая одинаковые `slug` в разных репозиториях).

## 3. Web UI `/architecture` (`internal/api`, `internal/api/views`)
- [ ] Обновить `registerArchitecturePageRoutes` в `internal/api/architecture_page.go`: полноценный скоупинг по `?repo=`, сохранение `repo` в `stack`/`drifted`/`view` URL, формирование ссылок на `/specs?repo=...`.
- [ ] Обновить `internal/api/views/architecture.templ` (и перегенерировать `architecture_templ.go`): переключатель репозиториев, ссылки с карточек репозиториев на `/architecture?repo=...` и `/specs?repo=...`.
- [ ] Обновить и дополнить `internal/api/architecture_page_test.go` тестами на `?repo=` скоупинг и ссылки на `/specs?repo=`.

## 4. `contextpack`, API, MCP и CLI (`internal/contextpack`, `cmd/ctx`, `internal/api`, `internal/mcp`, `internal/ctxclient`)
- [ ] Добавить `RepoName` в `contextpack.Request` (`internal/contextpack/pack.go`) и `contextpack.SearchOptions` (`internal/contextpack/search.go`).
- [ ] Реализовать универсальную функцию `materialRepoName(m store.MaterialRecord) string` и фильтрацию материалов по `repo_name` в `Assemble` и `HybridSearch`.
- [ ] Обновить разрешение `SpecSlug` в `Assemble` (через `GetSpecByRepoSlug` при заданном `repo_name`) и вывод `repoName` из `task.RepoName` при заданном `TaskID`.
- [ ] Обновить `buildC4L1ArchitectureOverview(ctx, repo, repoName)` для изоляции C2/C3-деталей по `repoName` и компактного 1-hop обзора зависимостей.
- [ ] Добавить флаг `--repo` в `PackCmd` (`cmd/ctx/core_cmd.go`), пробросить `repo_name` в `internal/api/server.go`, `internal/mcp/server.go` и `internal/ctxclient/worktree.go`.
- [ ] Добавить тесты в `internal/contextpack/pack_test.go`, `internal/contextpack/c4_pack_test.go` и CLI/API-тесты, покрывающие все `Scenario:` спецификации.

## 5. Верификация
- [ ] Выполнить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
- [ ] При изменении `internal/store/` / `sqlc` проверить тесты на PostgreSQL 17 (`SDD_TEST_POSTGRES_DSN=... make test-postgres`).
