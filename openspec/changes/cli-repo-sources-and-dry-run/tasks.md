# Tasks: CLI-управление репозиториями (`ctx repo add/list/sync`) и `--dry-run`

## 1. Подсчет PII в `internal/security`

- [ ] 1.1 Добавить `RedactPIIWithStats(text string) (string, map[string]int)` в `internal/security/redact.go`, переиспользуя те же правила, что и `RedactPII`.
- [ ] 1.2 Добавить unit-тесты в `internal/security/redact_test.go`, проверяющие точность счетчиков по категориям PII и отсутствие сырых значений PII в результате.

## 2. Read-only движок `--dry-run` в `internal/sources/git`

- [ ] 2.1 Вынести константу/слайс `DefaultAllowlist` в `internal/sources/git/sync.go` и переиспользовать ее в `Sync` и `DryRun`.
- [ ] 2.2 Реализовать `DryRun(ctx, scanner, cfg) (*DryRunReport, error)` в `internal/sources/git/dry_run.go` с поддержкой `allowlist`, `.ctxignore`, fail-closed `scanner == nil`, детекции секретов и статистики PII.
- [ ] 2.3 Добавить unit-тесты в `internal/sources/git/dry_run_test.go` на временном Git-репозитории (`t.TempDir()`): allowlist, `.ctxignore`, секреты (fail-closed, без утечки значений), маскирование PII (счетчики по категориям), отсутствие побочных эффектов.

## 3. HTTP-клиент источников в `internal/ctxclient`

- [ ] 3.1 Добавить методы `ListSources`, `UpsertSource`, `SyncSources` и соответствующие DTO в `internal/ctxclient/`.
- [ ] 3.2 Добавить unit-тесты с `httptest.Server` на все три метода и обработку 403 Forbidden.

## 4. Команды CLI `ctx repo add/list/sync` в `cmd/ctx`

- [ ] 4.1 Выделить `RepoCmd` (`add`, `list`, `sync`, `graph`) в `cmd/ctx/repo_cmd.go` и подключить его в `cmd/ctx/main.go` (оставив `AgentCmd.Repo` на `AgentRepoCmd`).
- [ ] 4.2 Реализовать `RepoAddCmd`, `RepoListCmd`, `RepoSyncCmd` с поддержкой `--dry-run` и `--json`.
- [ ] 4.3 Добавить герметичные CLI-тесты в `cmd/ctx/repo_cmd_test.go` (с `t.TempDir()`, временным Git-репозиторием и mock `httptest.Server`), покрывающие все сценарии OpenSpec и отсутствие регрессии для `ctx agent repo`.

## 5. Верификация

- [ ] 5.1 Запустить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
