# Proposal: Brownfield автоопределение базовой ветки (develop/main) и .ctxignore для discover и sync

## Why

В реальных brownfield-репозиториях команды часто используют модель ветвления с основной интеграционной веткой `develop` (GitFlow) или произвольной веткой по умолчанию в `origin/HEAD`, а не только `main` или `master`. Сейчас в `internal/ctxclient/` (`merge_sync.go`, `agent_ops.go`, `worktree.go`) список кандидатов базовой ветки жестко ограничен `[]string{"main", "master"}`, а `openspec/config.yaml` не поддерживает явное указание `base_branch`. В результате в репозиториях с `develop` команды `merge-sync`, `CleanReviewDiff`, подсчет отставания от базовой ветки (`countCommitsBehindMain`) и определение контекста задачи работают некорректно или требуют ручного `--base`.

Кроме того, в brownfield-репозиториях часто присутствуют крупные сгенерированные каталоги, vendor-подобные директории, архивные документы, фикстуры или легаси-подпроекты, которые не входят в жестко заданный список `discoveryIgnoredDirs` в `internal/openspec/discover.go` и попадают в `allowlist` при синхронизации документации в `internal/sources/git/sync.go`. Это зашумляет отчет `ctx agent discover` (языки, модули, Go AST symbol graph) и приводит к индексации лишних Markdown-файлов в `CTX Hub` / `OpenViking`. Нужен единый декларативный механизм исключений `.ctxignore` в корне репозитория.

## What Changes

1. **Конфигурация и автоопределение базовой ветки (`base_branch`)**:
   - Добавить опциональное поле `base_branch` в `openspec/config.yaml` и чтение этого поля в `internal/openspec/`.
   - Реализовать детерминированное разрешение базовой ветки с четким приоритетом: явный флаг `--base` -> `base_branch` из `openspec/config.yaml` -> `git symbolic-ref --short refs/remotes/origin/HEAD` -> локальные ветки в порядке `develop`, `main`, `master`.
   - Перевести `internal/ctxclient/` (`resolveMergeSyncBaseRef`, проверку запрета `merge-sync` в базовой ветке, `CleanReviewDiff`, `countCommitsBehindMain`, `deriveTaskQuery`) на использование единого механизма определения базовой ветки.
   - Учитывать `base_branch` при определении `default_branch` в `internal/openspec/architecture.go` (`detectDefaultBranch`).
2. **Поддержка `.ctxignore` в brownfield discovery (`internal/openspec/discover.go`)**:
   - Поддержать чтение `.ctxignore` из корня репозитория в `InspectDiscoveryState` (`detectHasCode`) и `DiscoverRepository`.
   - Исключать совпадающие каталоги (через `filepath.SkipDir`) и файлы из подсчета языков, модулей, точек входа, миграций, манифестов, CI-конфигов, тестов и Go AST symbol graph.
3. **Поддержка `.ctxignore` в Git-синхронизации (`internal/sources/git/sync.go`)**:
   - Читать `.ctxignore` на точном `commitSHA` целевой ветки через `git show <commitSHA>:.ctxignore` (без чтения грязного рабочего дерева).
   - Исключать файлы, подпадающие под `.ctxignore`, из синхронизации в Postgres и `OpenViking`, даже если они подходят под `allowlist`.

## Boundaries & Constraints

- **Стек**: чистый Go 1.26+, без сторонних рантаймов и без shell-интерполяции (все вызовы `git` через `os/exec` с явными срезами аргументов).
- **Безопасность (fail-closed)**: `.ctxignore` НЕ МОЖЕТ отключать встроенные проверки безопасности -- `isSecretFilename` (`.env*`, `credentials.json`, `*.pem`, `*.key`) и служебные каталоги (`.git`, `.worktrees`, `.ctx`, `.context`, `.harness`) в `discover.go`, а также fail-closed сканирование секретов (`scanner.SanitizeForIngestion`) в `gitsource.Sync`.
- **C3-границы (`openspec/architecture.yaml`)**: пакеты `internal/openspec` и `internal/gitops` остаются leaf-компонентами; `internal/sources/git` не нарушает `allowed_imports` компонента `sources`.
- **Обратная совместимость**: репозитории без `base_branch` в `openspec/config.yaml` и без `.ctxignore` продолжают работать с прежним поведением для веток `main`/`master`.

## Non-Goals

- Полная реализация всех экзотических расширений `.gitignore` (например, вложенных `.ctxignore` в подкаталогах или глобального `~/.ctxignore`). Поддерживается только корневой `.ctxignore` репозитория.
- Изменение схемы БД PostgreSQL, REST API или Web UI.
- Автоматическое создание или перезапись `.ctxignore` командой `ctx init`.
