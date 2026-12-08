# Design: Схема БД и хранилище Multi-Repo + C4 (`internal/store`)

## Architecture

1. **Миграция `internal/store/migrations/20261208020000_multirepo_and_c4.sql`**:
   - `repositories`: канонический `repo_id`, `display_name`, `default_branch`, `kind`, `stack`, `remote_urls JSONB`, `architecture_json JSONB`, `architecture_sha256`, `updated_at`.
   - `repo_dependencies`: `(consumer_repo_id, provider_repo_id, contract_slug)` PK, `pinned_sha256`, `drifted`, `updated_at`.
   - `task_repositories`: `(task_id, repo_id)` PK, `role`, `created_at`.
   - `specs`: `ADD COLUMN IF NOT EXISTS repo_name TEXT NOT NULL DEFAULT ''`, `ADD COLUMN IF NOT EXISTS spec_kind TEXT NOT NULL DEFAULT 'internal'`, замена `specs_slug_key` на `UNIQUE (repo_name, slug)`.
   - `action_pages`, `proposals`: `ADD COLUMN IF NOT EXISTS repo_name TEXT NOT NULL DEFAULT ''`.
   - `capability_maintainers`: `ADD COLUMN IF NOT EXISTS repo_name TEXT NOT NULL DEFAULT ''`, замена PK на `(repo_name, capability)`.

2. **Хранилище (`internal/store/multirepo.go`, `multirepo_postgres.go`, `multirepo_memory.go`)**:
   - Новый ролевой интерфейс `RepositoryRegistryStore` (встроен в `Repository`).
   - В `MemoryStore` индекс спецификаций переводится на составной ключ `specKey(repoName, slug)` (`repoName + "\x00" + slug`), а `maintainers` — на `maintainerKey(repoName, capability)`.
   - В `PGStore` `UpsertSpec`/`GetSpecBySlug`/`ApproveSpec` явно фильтруют `repo_name = ''`, а новые `UpsertSpecForRepo`/`GetSpecByRepoSlug`/`ApproveSpecForRepo`/`ListSpecsByRepo` принимают явный `repoName` и `specKind`.
   - `MarkContractDrift(ctx, providerRepoID, contractSlug, approvedSHA256)`: помечает `drifted = (pinned_sha256 <> '' AND pinned_sha256 <> $approvedSHA256)` для всех потребителей данного контракта и возвращает список затронутых `RepoDependency`.

## Code Map

- `internal/store/migrations/20261208020000_multirepo_and_c4.sql` — SQL-миграция goose.
- `internal/store/multirepo.go` — типы `RepositoryRecord`, `RepoDependency`, `TaskRepositoryLink` и `RepositoryRegistryStore`.
- `internal/store/multirepo_postgres.go` — PostgreSQL-реализация + repo-aware методы `specs`.
- `internal/store/multirepo_memory.go` — in-memory реализация + repo-aware методы `specs`.
- `internal/store/interface.go`, `memory.go`, `postgres.go`, `task_mail_postgres.go`, `task_mail_memory.go` — безопасная фильтрация `repo_name = ''` для старых вызовов и составные ключи.
- `internal/store/multirepo_test.go` — тесты изоляции `(repo_name, slug)`, `ResolveRepositoryByRemote`, `MarkContractDrift`, `task_repositories`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`
- `go test -race -count=1 ./internal/store/...`
- `ctx agent spec validate --dir <wt> --change multirepo-registry-and-store`
