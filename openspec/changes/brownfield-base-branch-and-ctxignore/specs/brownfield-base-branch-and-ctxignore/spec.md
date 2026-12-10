# Capability: brownfield-base-branch-and-ctxignore

## ADDED Requirements

### Requirement: Конфигурация base_branch в openspec/config.yaml и детерминированное автоопределение базовой ветки

Пакет `internal/openspec` SHALL поддерживать опциональное поле `base_branch` в `openspec/config.yaml` через функцию `LoadConfig`, а пакет `internal/ctxclient` SHALL предоставлять единую функцию `ResolveBaseBranch` для определения базовой ветки репозитория. Разрешение базовой ветки MUST выполняться в строгом порядке приоритета: (1) явно переданный параметр/флаг `--base`, (2) непустое поле `base_branch` из `openspec/config.yaml`, (3) символическая ссылка `refs/remotes/origin/HEAD` (с удалением префикса `origin/`), (4) первая существующая локальная ветка из списка `develop`, `main`, `master`. Если `base_branch` указан в `openspec/config.yaml`, но соответствующая ветка (ни локальная, ни `origin/<base_branch>`) не существует в git, `ResolveBaseBranch` MUST возвращать явную ошибку.

#### Scenario: Автоопределение develop в brownfield-репозитории без ветки main
- **GIVEN** временный git-репозиторий с локальной веткой `develop`, без веток `main` и `master` и без `base_branch` в `openspec/config.yaml`
- **WHEN** вызывается `ResolveBaseBranch(ctx, repoDir, "")`
- **THEN** возвращается `"develop"` без ошибки

#### Scenario: Приоритет явного base_branch из openspec/config.yaml над main и develop
- **GIVEN** временный git-репозиторий, в котором существуют ветки `main`, `develop` и `release/v2`, а в `openspec/config.yaml` указано `base_branch: release/v2`
- **WHEN** вызывается `ResolveBaseBranch(ctx, repoDir, "")`
- **THEN** возвращается `"release/v2"`

#### Scenario: Ошибка при несуществующем base_branch в openspec/config.yaml
- **GIVEN** временный git-репозиторий с веткой `main`, где в `openspec/config.yaml` указано `base_branch: nonexistent`
- **WHEN** вызывается `ResolveBaseBranch(ctx, repoDir, "")`
- **THEN** возвращается ненулевая ошибка с упоминанием `nonexistent` без молчаливого отката к `main`

### Requirement: Использование определенной базовой ветки в операциях ctxclient

Операции `internal/ctxclient` -- `resolveMergeSyncBaseRef` и защита от запуска `merge-sync` в базовой ветке (`merge_sync.go`), `CleanReviewDiff` и `countCommitsBehindMain` (`agent_ops.go`), а также `deriveTaskQuery` (`worktree.go`) -- SHALL использовать единый механизм разрешения базовой ветки вместо жестко заданного списка `main`/`master`.

#### Scenario: merge-sync и CleanReviewDiff работают в репозитории с базовой веткой develop
- **GIVEN** временный git-репозиторий с базовой веткой `develop` и связанный worktree на ветке `feat/test-branch` с новым коммитом
- **WHEN** выполняется `resolveMergeSyncBaseRef(ctx, wtDir, "")` и `CleanReviewDiff(ctx, wtDir, "")`
- **THEN** `resolveMergeSyncBaseRef` возвращает `"develop"`, а `CleanReviewDiff` строит diff относительно `merge-base` с `develop` без ошибки

#### Scenario: merge-sync отклоняется при запуске непосредственно в базовой ветке develop
- **GIVEN** временный git-репозиторий с базовой веткой `develop`, где текущая ветка равна `develop`
- **WHEN** вызывается `MergeSync` в этом каталоге
- **THEN** команда завершается с ошибкой о запрете запуска `merge-sync` в базовой ветке

### Requirement: Поддержка .ctxignore в brownfield discovery (DiscoverRepository и InspectDiscoveryState)

Функции `openspec.InspectDiscoveryState` и `openspec.DiscoverRepository` SHALL читать файл `.ctxignore` из корня репозитория (если он существует) и исключать совпадающие каталоги и файлы из сканирования кода, подсчета языков, модулей, точек входа, манифестов сборки, миграций, CI-конфигов, тестов и Go AST symbol graph. Парсер `.ctxignore` SHALL поддерживать пустые строки, комментарии `#`, исключение каталогов с завершающим `/`, закрепление от корня ведущим `/`, glob-шаблоны `*`, `?`, `**` и правила отрицания `!`. Правила `.ctxignore` (включая `!`) MUST NOT переопределять встроенные исключения безопасности (`isSecretFilename` для `.env*`, `credentials.json`, `*.pem`, `*.key`) и служебные каталоги (`.git`, `.worktrees`, `.ctx`, `.context`).

#### Scenario: Исключение сгенерированных каталогов и файлов через .ctxignore в DiscoverRepository
- **GIVEN** временный репозиторий с файлами `internal/app/main.go`, `generated/proto/api.pb.go`, `legacy/old.py` и файлом `.ctxignore`, содержащим `generated/` и `**/*.py`
- **WHEN** вызывается `openspec.DiscoverRepository(ctx, repoDir)`
- **THEN** в отчете присутствует язык `go` (1 файл), отсутствуют язык `python`, файлы из `generated/` и символы из `generated/proto/api.pb.go`

#### Scenario: Отрицание в .ctxignore не отключает защиту от чтения секретных файлов
- **GIVEN** временный репозиторий с `main.go`, файлом `.env` с секретом и `.ctxignore`, содержащим `!.env`
- **WHEN** вызывается `openspec.DiscoverRepository(ctx, repoDir)`
- **THEN** файл `.env` по-прежнему игнорируется и не читается сканером

### Requirement: Поддержка .ctxignore в Git-синхронизации (gitsource.Sync)

Функция `gitsource.Sync` в `internal/sources/git/sync.go` SHALL читать `.ctxignore` из дерева целевого `commitSHA` (через `git show <commitSHA>:.ctxignore`) и исключать совпадающие пути из синхронизации в PostgreSQL и `OpenViking`, даже если они соответствуют `allowlist`. Отсутствие `.ctxignore` в коммите MUST трактоваться как пустой список исключений. Встроенное fail-closed сканирование секретов MUST продолжать выполняться для всех неисключенных файлов.

#### Scenario: gitsource.Sync пропускает Markdown-файлы, исключенные в .ctxignore на commitSHA
- **GIVEN** временный git-репозиторий с закоммиченными файлами `docs/guide.md`, `docs/archive/old.md` и `.ctxignore` со строкой `docs/archive/`, а также незакоммиченным изменением в рабочем `.ctxignore`, добавляющим `docs/guide.md`
- **WHEN** выполняется `gitsource.Sync` с `allowlist: ["docs/"]` на текущем `HEAD`
- **THEN** `docs/guide.md` успешно синхронизируется (так как `.ctxignore` читается строго из `commitSHA`), а `docs/archive/old.md` пропускается и не публикуется в `OpenViking`
