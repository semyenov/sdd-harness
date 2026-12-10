# Design: Единый идемпотентный `ctx init`

## Архитектурный обзор

`ctx init` становится единой точкой входа для онбординга любого Git-репозитория в `sdd-harness`. Вся бизнес-логика оркестрации располагается в `internal/ctxclient` (без дублирования в `cmd/ctx`), а `cmd/ctx/init_cmd.go` отвечает только за разбор флагов Kong, опциональное создание HTTP-клиента `ctxclient.Client` при `--register` и форматирование вывода (текст или JSON).

Никаких новых внешних зависимостей, сетевых протоколов или изменений схемы PostgreSQL не требуется: используются существующие примитивы:
- `ctxclient.ResolveBaseBranch` (`internal/ctxclient/base_branch.go`)
- `openspec.GenerateArchitectureManifest` и `openspec.MarshalArchitectureYAML` (`internal/openspec/`)
- `openspec.InspectDiscoveryState` (`internal/openspec/`)
- `gitsource.DryRun` (`internal/sources/git/dry_run.go`)
- `security.NewScanner` (`internal/security/`)
- `ctxclient.RunBrownfieldDoctor` (`internal/ctxclient/doctor_brownfield.go`)
- `(*ctxclient.Client).UpsertSource` (`internal/ctxclient/sources.go`)

## Контракт CLI (`cmd/ctx/init_cmd.go`)

Существующие флаги сохраняются, добавляются новые опциональные флаги:

```go
type InitCmd struct {
	Dir         string   `default:"." help:"Каталог git-репозитория для инициализации"`
	Base        string   `help:"Явно задать базовую ветку для openspec/config.yaml (по умолчанию автоопределение)"`
	Arch        bool     `default:"true" negatable:"" help:"Сгенерировать стартовый openspec/architecture.yaml (отключить: --no-arch)"`
	Gitignore   bool     `default:"true" negatable:"" help:"Добавить .env и .worktrees/ в .gitignore (отключить: --no-gitignore)"`
	Local       bool     `help:"Локальный режим: писать исключения в .git/info/exclude, не трогая .gitignore"`
	Force       bool     `help:"Перезаписать существующие openspec/config.yaml и openspec/architecture.yaml"`
	DryRun      bool     `name:"dry-run" help:"Read-only предпросмотр планируемых изменений, индексации и аудита без записи"`
	Register    bool     `help:"Зарегистрировать репозиторий как Git-источник в ctx-serve"`
	Name        string   `help:"Имя Git-источника при --register (по умолчанию имя каталога репозитория)"`
	Allowlist   []string `help:"Allowlist путей для индексации при --register / dry-run"`
	SyncNow     bool     `name:"sync-now" help:"Запустить синхронизацию источника сразу после --register"`
	JSON        bool     `name:"json" help:"Вывести результат в формате JSON"`
}
```

Примечание по совместимости Kong: `default:"true" negatable:""` поддерживает как старый вызов `ctx init --arch`, так и `ctx init` (включено по умолчанию) и `ctx init --no-arch`.

## Контракт `internal/ctxclient`

### Структуры данных

```go
type InitStepStatus string

const (
	InitStepCreated   InitStepStatus = "created"
	InitStepUpdated   InitStepStatus = "updated"
	InitStepUnchanged InitStepStatus = "unchanged"
	InitStepSkipped   InitStepStatus = "skipped"
	InitStepPlanned   InitStepStatus = "planned"
)

type InitStepResult struct {
	Name   string         `json:"name"`
	Status InitStepStatus `json:"status"`
	Path   string         `json:"path,omitempty"`
	Detail string         `json:"detail,omitempty"`
}
```

`InitRepoOptions` расширяется полями:
- `RepoDir string`
- `BaseBranch string` (явный `--base`)
- `WithArch *bool` (nil => true по умолчанию, для сохранения совместимости существующих Go-вызовов можно также поддерживать `WithArch bool` / `SkipArch bool` -- в реализации оставляем `WithArch bool` и добавляем `SkipArch bool`, чтобы старые тесты `InitRepoOptions{RepoDir: dir}` без `WithArch` не ломались или осознанно обновляются; в `InitCmd.Run` передаем `WithArch: c.Arch`, `SkipArch: !c.Arch`)
- `SkipGitignore bool`
- `LocalOnly bool`
- `Force bool`
- `DryRun bool`
- `Register bool`
- `SourceName string`
- `Allowlist []string`
- `SyncNow bool`
- `Client *Client` (используется только когда `Register == true && !DryRun`)

`InitRepoResult` сохраняет все существующие JSON-поля и добавляет:
- `RepoRoot string` (`json:"repo_root"`)
- `BaseBranch string` (`json:"base_branch,omitempty"`)
- `DryRun bool` (`json:"dry_run,omitempty"`)
- `OpenSpecConfigPath string` (`json:"openspec_config_path,omitempty"`)
- `GitignorePath string` (`json:"gitignore_path,omitempty"`)
- `Steps []InitStepResult` (`json:"steps"`)
- `IndexPreview *gitsource.DryRunReport` (`json:"index_preview,omitempty"`)
- `SourceRegistered bool` (`json:"source_registered,omitempty"`)
- `SourceID string` (`json:"source_id,omitempty"`)
- `SourceName string` (`json:"source_name,omitempty"`)
- `Brownfield *BrownfieldReport` (`json:"brownfield,omitempty"`)

## Пошаговый алгоритм `InitRepoHooks`

1. **Определение корня Git-репозитория (`git_repo`)**:
   - Выполнить `git -C <dir> rev-parse --show-toplevel` через `os/exec` с явным срезом аргументов.
   - Если каталог не является Git-репозиторием, вернуть понятную ошибку (fail-fast).
2. **Определение базовой ветки (`base_branch`)**:
   - Вызвать `ResolveBaseBranch(ctx, repoRoot, opts.BaseBranch)`.
   - Если `opts.BaseBranch` задан явно и не существует -- вернуть ошибку.
   - Если автоопределение не нашло `develop`/`main`/`master` (например, свежий репозиторий с веткой `trunk` или без коммитов), выполнить fallback через `git -C <repoRoot> symbolic-ref --short HEAD` (если пусто -- `"main"`).
   - Нормализовать префикс `origin/`, если он есть.
3. **Bootstrap OpenSpec (`openspec_config`)**:
   - Целевой путь: `<repoRoot>/openspec/config.yaml`, каталоги `<repoRoot>/openspec/specs` и `<repoRoot>/openspec/changes`.
   - Если `openspec/config.yaml` отсутствует (или `opts.Force`):
     - В режиме `DryRun`: шаг `planned`, файлы не создаются.
     - Иначе: создать каталоги и записать минимальный валидный YAML:
       ```yaml
       schema: spec-driven
       base_branch: <baseBranch>
       ```
     - Статус: `created` (или `updated` при `Force` и изменении содержимого).
   - Если файл уже существует и `!opts.Force`: не изменять, статус `unchanged`.
4. **Манифест архитектуры C4 (`architecture_c4`)**:
   - Если отключено (`SkipArch`): статус `skipped`.
   - Если `openspec/architecture.yaml` уже существует и `!opts.Force`: статус `unchanged`.
   - В режиме `DryRun`: статус `planned`.
   - Иначе: сгенерировать через `openspec.GenerateArchitectureManifest(ctx, repoRoot)` и записать. Статус `created` / `updated`.
5. **Переносимые хуки агентов (`agent_hooks`)**:
   - Сформировать детерминированные JSON-документы для `.agents/hooks.json` и `.codex/hooks.json`.
   - Сравнить байт-в-байт с существующими файлами на диске:
     - Если оба совпадают: статус `unchanged` (без лишней перезаписи).
     - Если отличаются или отсутствуют: в `DryRun` -- статус `planned`, иначе записать (`created` / `updated`).
   - При `opts.LocalOnly`: добавить `.agents/hooks.json` и `.codex/hooks.json` в `.git/info/exclude` (идемпотентно, не в `DryRun`).
6. **Гигиена `.gitignore` (`gitignore_hygiene`)**:
   - Если `opts.SkipGitignore`: статус `skipped`.
   - Если `opts.LocalOnly`: вместо `.gitignore` добавить `.worktrees/` в `.git/info/exclude` (идемпотентно), чтобы не модифицировать отслеживаемые файлы репозитория.
   - Иначе: проверить `<repoRoot>/.gitignore` по тем же правилам, что и `checkBrownfieldGitignoreHygiene` (наличие `.env` и `.worktrees/`).
   - Если оба правила уже присутствуют: статус `unchanged`.
   - Если чего-то не хватает: в `DryRun` -- статус `planned`, иначе дописать недостающие строки в конец `.gitignore` (создав файл, если его нет), сохраняя существующие строки нетронутыми. Статус `created` / `updated`.
7. **Предпросмотр индексации и безопасности (`index_preview`)**:
   - Если в репозитории есть `HEAD` (проверка `git rev-parse --verify HEAD`), инициализировать `security.NewScanner()` и вызвать `gitsource.DryRun(ctx, scanner, cfg)` с `LocalPath: repoRoot`, `RepoName: sourceName`, `Branch: "HEAD"`, `Allowlist: opts.Allowlist`.
   - Если репозиторий пустой (unborn `HEAD`, 0 коммитов): пропустить `DryRun` со статусом `skipped` (не падать на пустом репо).
   - Результат сохранить в `res.IndexPreview` (без утечки сырых секретов или PII).
8. **Опциональная регистрация в CTX Hub (`hub_register`)**:
   - Если `!opts.Register`: статус `skipped`.
   - Если `opts.DryRun`: статус `planned` (сетевые вызовы не выполняются).
   - Если `opts.SyncNow` и `res.IndexPreview != nil && res.IndexPreview.Summary.BlockedSecretCount > 0`: вернуть ошибку fail-closed до вызова API, указав пути заблокированных файлов (без значений секретов).
   - Иначе: вызвать `opts.Client.UpsertSource(ctx, UpsertSourceRequest{...})` с `Kind: "git"`, `Name: sourceName`, `Config: {"local_path": repoRoot, "repo_name": sourceName, "branch": baseBranch, "allowlist": ...}`, `SyncNow: opts.SyncNow`.
9. **Post-init аудит и состояние discovery**:
   - Вызвать `openspec.InspectDiscoveryState(repoRoot)` -> `res.DiscoveryState`.
   - Вызвать `RunBrownfieldDoctor(ctx, BrownfieldDoctorOptions{Dir: repoRoot})` -> `res.Brownfield`.

## Идемпотентность и безопасность

- Повторный запуск `ctx init` в уже инициализированном репозитории возвращает `unchanged` для `openspec_config`, `architecture_c4`, `agent_hooks` и `gitignore_hygiene` и не вносит никаких изменений в файловую систему.
- В режиме `--dry-run` ни один файл не создается и не изменяется, ни один сетевой запрос не отправляется.
- Все тесты герметичны (`t.TempDir()`, без обращения к хостовому `~/.ctx`).
