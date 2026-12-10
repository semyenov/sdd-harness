# Tasks: Brownfield автоопределение базовой ветки (develop/main) и .ctxignore

## 1. Конфигурация `base_branch` в `internal/openspec`
- [ ] Добавить `Config` и `LoadConfig(repoRoot string) (*Config, error)` в `internal/openspec/` для чтения `schema` и `base_branch` из `openspec/config.yaml`.
- [ ] Обновить `detectDefaultBranch` в `internal/openspec/architecture.go`, чтобы учитывать `base_branch` из `openspec/config.yaml`, `refs/remotes/origin/HEAD` и fallback-порядок `develop` -> `main` -> `master`.
- [ ] Написать герметичные unit-тесты (`t.TempDir()`) для `LoadConfig` и `detectDefaultBranch` (с `base_branch`, с `origin/HEAD`, с локальной веткой `develop`, с `main`/`master`).

## 2. Единое разрешение базовой ветки в `internal/ctxclient`
- [ ] Реализовать `ResolveBaseBranch(ctx context.Context, repoDir, explicit string) (string, error)` в `internal/ctxclient/` с приоритетом: `explicit` -> `openspec/config.yaml:base_branch` -> `refs/remotes/origin/HEAD` -> `develop` -> `main` -> `master`.
- [ ] Обновить `internal/ctxclient/merge_sync.go` (`resolveMergeSyncBaseRef` и защиту от запуска в базовой ветке), `internal/ctxclient/agent_ops.go` (`CleanReviewDiff`, `countCommitsBehindMain`) и `internal/ctxclient/worktree.go` (`deriveTaskQuery`) для использования `ResolveBaseBranch`.
- [ ] Написать герметичные тесты (`t.TempDir()`, `CTX_HOME`/`HOME`) на реальных временных git-репозиториях с веткой `develop` (без `main`), с `base_branch` в `openspec/config.yaml` и с явным `--base`.

## 3. Поддержка `.ctxignore` в `internal/openspec/discover.go`
- [ ] Реализовать детерминированный парсер и матчер `.ctxignore` (комментарии `#`, пустые строки, каталоги `/`, закрепление `/path`, glob `*`/`?`/`**`, отрицание `!`) с лимитом чтения `256 KiB`.
- [ ] Подключить `.ctxignore` в `detectHasCode` и `DiscoverRepository` в `internal/openspec/discover.go`, сохранив приоритет встроенных фильтров безопасности (`isSecretFilename`, `discoveryIgnoredDirs`).
- [ ] Написать герметичные unit-тесты в `internal/openspec/discover_test.go`, проверяющие исключение каталогов, glob-шаблонов, `**`, `!`-правил и невозможность обойти `isSecretFilename` через `!.env`.

## 4. Поддержка `.ctxignore` в `internal/sources/git/sync.go`
- [ ] Добавить чтение `.ctxignore` из целевого коммита (`git show <commitSHA>:.ctxignore`) и фильтрацию путей в `gitsource.Sync`.
- [ ] Написать герметичные тесты в `internal/sources/git/sync_test.go`, проверяющие исключение Markdown-файлов по `.ctxignore` даже при совпадении с `allowlist`, а также чтение `.ctxignore` строго из `commitSHA` (игнорируя незакоммиченные изменения в working tree).

## 5. Верификация
- [ ] Запустить `go test -race ./internal/openspec/... ./internal/ctxclient/... ./internal/sources/git/...`.
- [ ] Запустить полную проверку `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
- [ ] Запустить проверку C3-границ `ctx agent arch check --dir .`.
