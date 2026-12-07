# Capability: tui-cli

## ADDED Requirements

### Requirement: Перехват lease через `ctx agent lease takeover` без генерации самоблокирующих `cli-*` сессий
`ctx agent lease takeover` MUST NOT generate synthetic `cli-<hex>` session identifiers. When an explicit `--session-id` or agent session environment variable (`SDD_SESSION_ID`, `AGY_CONVERSATION_ID`, `CODEX_SESSION_ID`, `PI_SESSION_ID`) is provided, the command SHALL transfer the lease to that real session ID in `control-plane` and `.ctx/session.json`. When no real session ID is available in CLI flags or environment, the command SHALL perform a claim-ready takeover by releasing the remote lease via `POST /api/v1/leases/release` (enforcing same-actor or admin RBAC and failing closed on `403 Forbidden`, while tolerating `404 Not Found`) and clearing `AgentConversationID` and `AgentConversationOwner` in `.ctx/session.json` so the calling agent session can immediately claim ownership without manual `lease release`.

#### Scenario: Запуск `ctx agent lease takeover` без SDD_SESSION_ID не создает самоблокирующий cli-lease
- **GIVEN** worktree имеет устаревший локальный владелец в `.ctx/session.json` и активный lease того же актора на `control-plane`, а переменные окружения сессии агента не заданы
- **WHEN** агент выполняет `ctx agent lease takeover --dir <wt>`
- **THEN** CLI вызывает `POST /api/v1/leases/release`, очищает `AgentConversationID` и `AgentConversationOwner` в `.ctx/session.json` и не записывает идентификатор вида `cli-*`

#### Scenario: Отказ control-plane 403 при попытке перехвата чужого актора сохраняет fail-closed состояние
- **GIVEN** удаленный lease принадлежит другому актору и `control-plane` возвращает `403 Forbidden` на `/api/v1/leases/release`
- **WHEN** агент выполняет `ctx agent lease takeover --dir <wt>` без прав admin
- **THEN** команда завершается ошибкой и не очищает `.ctx/session.json`

### Requirement: Команда `ctx agent merge-sync` для безопасной синхронизации `main` и разрешения конфликтов в `feat/*`
CLI `ctx` SHALL provide `ctx agent merge-sync --dir <wt> [--base <ref>] [--continue] [--abort] [--json]` strictly for non-`main`/`master` worktrees. The command MUST reject execution in `main`/`master` or detached HEAD. In default mode it SHALL run native `git merge --no-commit --no-ff <base>`, automatically resolve pure semantic `openspec/specs/*/spec.md` conflicts via `openspec.MergeBaselineSpec3Way`, commit via `git commit --no-edit` (without `--no-verify`) if clean, or leave `MERGE_HEAD` active with the exact remaining `conflict_files` list. In `--continue` mode it SHALL verify active `MERGE_HEAD`, reject unresolved conflict markers (`<<<<<<<`, `=======`, `>>>>>>>`) in unmerged files, stage the resolved files, and commit via `git commit --no-edit`. In `--abort` mode it SHALL abort the active merge cleanly via `git merge --abort`.

#### Scenario: Безопасное разрешение конфликта кода через `ctx agent merge-sync` и `--continue`
- **GIVEN** чистый worktree `feat/demo` отстает от `main` с конфликтом в `internal/app.go`
- **WHEN** агент запускает `ctx agent merge-sync --dir <wt>`, исправляет `internal/app.go` и запускает `ctx agent merge-sync --dir <wt> --continue`
- **THEN** первый вызов оставляет `MERGE_HEAD` и возвращает `internal/app.go` в списке конфликтов, попытка `--continue` до удаления маркеров `<<<<<<<` отклоняется, а после исправления `--continue` создает merge-коммит в `feat/demo`

#### Scenario: Запрет запуска `ctx agent merge-sync` в ветке `main`
- **GIVEN** рабочий каталог находится на ветке `main`
- **WHEN** агент запускает `ctx agent merge-sync --dir <main-root>`
- **THEN** команда завершается ошибкой fail-closed без изменения рабочего дерева или индекса `main`

### Requirement: Семантическое автослияние `openspec/specs/*/spec.md` в `ctx agent finish --merge`
When `ctx agent finish <change> --dir <wt> --merge` detects a `git merge-tree` conflict inside `AcquireRepoMergeLock` where every conflicting path matches `openspec/specs/<capability>/spec.md`, `FinishChange` SHALL run `openspec.MergeBaselineSpec3Way` against the common merge-base, `main`, and the feature branch. If all conflicting spec files resolve cleanly and pass OpenSpec validation, `FinishChange` SHALL complete the merge commit into `main` cleanly; if any file has a real semantic conflict or any non-spec file conflicts, `FinishChange` MUST fail closed leaving `main` completely clean and unmodified.

#### Scenario: `ctx agent finish --merge` автоматически сливает независимые требования OpenSpec из параллельных веток
- **GIVEN** две параллельные ветки `feat/a` и `feat/b` заархивировали разные `### Requirement:` в один файл `openspec/specs/tui-cli/spec.md`, и `feat/a` уже слита в `main`
- **WHEN** выполняется `ctx agent finish b --dir <wt-b> --merge`
- **THEN** слияние в `main` завершается успешно без текстового конфликта, а `openspec/specs/tui-cli/spec.md` в `main` содержит требования обеих веток и проходит `openspec.ValidateSpecMarkdown`

#### Scenario: `ctx agent finish --merge` fail-closed отклоняет реальный конфликт в одном и том же требовании
- **GIVEN** `main` и `feat/b` по-разному изменили один и тот же блок `### Requirement: Shared Req` в `openspec/specs/tui-cli/spec.md`
- **WHEN** выполняется `ctx agent finish b --dir <wt-b> --merge`
- **THEN** команда возвращает ошибку с указанием конфликтующего требования `Shared Req`, а основной worktree `main` остается чистым и без `MERGE_HEAD`
