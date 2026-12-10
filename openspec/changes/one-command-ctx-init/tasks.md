# Tasks: Единый идемпотентный `ctx init`

## 1. Расширение ядра инициализации в `internal/ctxclient`

- [ ] 1.1 Расширить `InitRepoOptions` и `InitRepoResult` в `internal/ctxclient/setup.go` (добавить `InitStepStatus`, `InitStepResult`, поля `BaseBranch`, `SkipArch`, `SkipGitignore`, `DryRun`, `Register`, `SourceName`, `Allowlist`, `SyncNow`, `Client`, а также `RepoRoot`, `OpenSpecConfigPath`, `GitignorePath`, `Steps`, `IndexPreview`, `SourceRegistered`, `SourceID`, `SourceName`, `Brownfield`).
- [ ] 1.2 Реализовать проверку корня Git-репозитория и детерминированное определение `base_branch` (через `ResolveBaseBranch` с fallback на текущую ветку / `main` для пустых репозиториев).
- [ ] 1.3 Реализовать идемпотентный шаг `openspec_config`: создание `openspec/config.yaml` (`schema: spec-driven`, `base_branch: <branch>`), каталогов `openspec/specs/` и `openspec/changes/` без перезаписи существующего файла (если не задан `Force`) и с поддержкой `DryRun`.
- [ ] 1.4 Обновить шаг `architecture_c4` (генерация `openspec/architecture.yaml` по умолчанию, отключение через `SkipArch`, учет `Force` и `DryRun`, статусы `created`/`updated`/`unchanged`/`skipped`/`planned`).
- [ ] 1.5 Сделать шаг `agent_hooks` строго идемпотентным (сравнение содержимого перед записью, поддержка `DryRun` и `LocalOnly` с `.git/info/exclude`).
- [ ] 1.6 Реализовать идемпотентный шаг `gitignore_hygiene`: добавление отсутствующих `.env` и `.worktrees/` в `.gitignore` (или `.worktrees/` в `.git/info/exclude` при `LocalOnly`) с поддержкой `SkipGitignore` и `DryRun`.
- [ ] 1.7 Подключить локальный read-only предпросмотр `gitsource.DryRun` (`index_preview`) с корректной обработкой пустого репозитория без коммитов.
- [ ] 1.8 Реализовать опциональную регистрацию `hub_register` через `Client.UpsertSource` с fail-closed проверкой заблокированных секретов при `SyncNow`.
- [ ] 1.9 Подключить post-init аудит `RunBrownfieldDoctor` и сохранение результата в `InitRepoResult.Brownfield`.

## 2. Обновление CLI-команды `cmd/ctx/init_cmd.go`

- [ ] 2.1 Добавить флаги `--base`, `--no-arch` (совместимо с `--arch`), `--no-gitignore`, `--dry-run`, `--register`, `--name`, `--allowlist`, `--sync-now` в `InitCmd`.
- [ ] 2.2 Передавать `ctxclient.Client` в `InitRepoHooks` только при `--register` и `!c.DryRun`.
- [ ] 2.3 Обновить человекочитаемый вывод `ctx init`: сводка по шагам, `base_branch`, итоги `index_preview` (если есть), итоги `BrownfieldReport` (`OK`/`Warn`/`Fail`) и подсказки следующих шагов; сохранить полную поддержку `--json`.

## 3. Автоматизированные тесты и верификация

- [ ] 3.1 Добавить герметичные unit-тесты в `internal/ctxclient/` на каждый `Scenario:` из `specs/one-command-ctx-init/spec.md` (свежий репо, повторный идемпотентный запуск, `--dry-run`, `--local`, `--base`, `--no-arch`/`--no-gitignore`, `--force`, `--register` с mock HTTP-сервером, fail-closed при секретах с `--sync-now`, пустой репо без коммитов, не-git каталог).
- [ ] 3.2 Добавить CLI-тесты в `cmd/ctx/` для `ctx init` (текстовый и `--json` вывод, обратная совместимость флагов).
- [ ] 3.3 Проверить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
