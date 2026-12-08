# Tasks: multirepo-registry-and-store

- [x] 1. Добавить миграцию `internal/store/migrations/20261208020000_multirepo_and_c4.sql` (`repositories`, `repo_dependencies`, `task_repositories`, `repo_name`/`spec_kind` в `specs` с `UNIQUE(repo_name, slug)`, `repo_name` в `action_pages`, `proposals`, `capability_maintainers` с PK `(repo_name, capability)`)
- [x] 2. Добавить `RepositoryRegistryStore` и repo-aware методы `specs` в `internal/store` (`multirepo.go`, `multirepo_postgres.go`, `multirepo_memory.go`, `interface.go`), перевести старые вызовы `specs`/`capability_maintainers` на строгую фильтрацию `repo_name = ''`
- [x] 3. Добавить тесты `internal/store/multirepo_test.go`, прогнать `go build ./...`, `go vet ./...`, `go test -race -count=1 ./internal/store/...` и `ctx agent spec validate`
