# Design: CLI-управление репозиториями (`ctx repo add/list/sync`) и `--dry-run`

## 1. Архитектурный обзор

Изменение связывает клиентский CLI `cmd/ctx` с существующим API управления источниками `ctx-serve` (`/api/v1/sources`, `/api/v1/sources/sync`) и локальным движком анализа Git-дерева `internal/sources/git`.

```mermaid
flowchart LR
    CLI["ctx repo add / list / sync"] -->|--dry-run| DryRun["gitsource.DryRun()"]
    DryRun --> Git["native git (rev-parse, ls-tree, show)"]
    DryRun --> Sec["security.Scanner (DetectSecrets + RedactPIIWithStats)"]
    CLI -->|live mode| Client["internal/ctxclient"]
    Client -->|GET/POST /api/v1/sources| API["ctx-serve Huma v2 API"]
    Client -->|POST /api/v1/sources/sync| API
```

## 2. Разделение `ctx repo` и `ctx agent repo`

Сейчас в `cmd/ctx/main.go` поле `CLI.Repo` использует `AgentRepoCmd`. Чтобы не ломать агентский контракт `ctx agent repo sync|list|graph`:
- `AgentCmd.Repo` продолжает использовать `AgentRepoCmd` без изменений.
- `CLI.Repo` переводится на новую структуру `RepoCmd`:
  - `ctx repo add` (`RepoAddCmd`): регистрация/обновление Git-источника (`POST /api/v1/sources`, `kind="git"`), поддержка `--dry-run`.
  - `ctx repo list` (`RepoListCmd`): список зарегистрированных Git-источников (`GET /api/v1/sources`), опциональный фильтр `--kind git|all`.
  - `ctx repo sync` (`RepoSyncCmd`): запуск синхронизации (`POST /api/v1/sources/sync`) или локальный `--dry-run` предпросмотр.
  - `ctx repo graph` (`AgentRepoGraphCmd`): сохраняется для обратной совместимости просмотра C4-графа.

## 3. Контракты CLI

### 3.1 `ctx repo add`

Флаги и аргументы:
- `Path` (позиционный, опциональный, по умолчанию `.`): путь к локальному Git-репозиторию. Приводится к абсолютному пути (`filepath.Abs`).
- `--name`: имя источника (по умолчанию `filepath.Base(absPath)`).
- `--branch`: ветка или git ref (по умолчанию `HEAD` или текущая ветка, если передана явно).
- `--allowlist`: повторяемый флаг (`[]string`), переопределяющий список разрешенных путей. Если не задан, используется стандартный allowlist из `gitsource.DefaultAllowlist` (`AGENTS.md`, `README.md`, `docs/`, `openspec/`, `specs/`).
- `--disabled`: зарегистрировать источник с `enabled=false` (по умолчанию `enabled=true`).
- `--sync-now`: передать `sync_now=true` в `POST /api/v1/sources` для немедленной синхронизации.
- `--dry-run`: выполнить локальный read-only предпросмотр без обращения к `POST /api/v1/sources` и без записи в БД/OpenViking.
- `--json`: машиночитаемый JSON-вывод.

Payload для `POST /api/v1/sources`:
```json
{
  "name": "<name>",
  "kind": "git",
  "config": {
    "repo_name": "<name>",
    "local_path": "<abs_path>",
    "branch": "<branch>",
    "allowlist": ["AGENTS.md", "README.md", "docs/", "openspec/", "specs/"]
  },
  "enabled": true,
  "sync_now": false
}
```

### 3.2 `ctx repo list`

Флаги:
- `--kind` (`default:"git"`, `enum:"git,all"`): по умолчанию показывает только `kind == "git"`, при `all` -- все источники из `GET /api/v1/sources`.
- `--json`: JSON-вывод.

Текстовый вывод показывает имя, `local_path`, `branch`, статус (`enabled`/`disabled`), время последней синхронизации и `last_error` (если есть).

### 3.3 `ctx repo sync`

Флаги и аргументы:
- `Name` (позиционный, опциональный): имя конкретного источника для синхронизации. Если не указан (и не задан `--dry-run`), запускается синхронизация всех активных источников (`source_name: ""`).
- `--path`: локальный путь репозитория для `--dry-run` (если не указан, при заданном `Name` берется `local_path` из `GET /api/v1/sources`, иначе `.`).
- `--branch`: переопределение ветки для `--dry-run`.
- `--allowlist`: переопределение allowlist для `--dry-run`.
- `--republish-openviking`: передать `republish_openviking: true` в `POST /api/v1/sources/sync`.
- `--dry-run`: локальный read-only предпросмотр без вызова `POST /api/v1/sources/sync`.
- `--json`: JSON-вывод.

## 4. Детерминированный `--dry-run` (`internal/sources/git`)

Добавляется экспортируемая функция:
```go
func DryRun(ctx context.Context, scanner *security.Scanner, cfg Config) (*DryRunReport, error)
```

Структура отчета `DryRunReport`:
- `RepoName string`
- `LocalPath string`
- `Branch string`
- `CommitSHA string`
- `Allowlist []string`
- `CtxIgnoreActive bool`
- `Included []DryRunIncludedFile` (`Path`, `VikingURI`, `SpecSlug`, `SizeBytes`, `PIIRedactions map[string]int`)
- `ExcludedByAllowlist []string` (относительные пути `.md`-файлов, не попавших в allowlist)
- `ExcludedByCtxIgnore []string` (относительные пути `.md`-файлов, исключенных `.ctxignore`)
- `BlockedSecrets []DryRunBlockedFile` (`Path`, `Findings []security.SecretFinding`)
- `Summary DryRunSummary` (`TotalMarkdown`, `IncludedCount`, `ExcludedAllowlistCount`, `ExcludedCtxIgnoreCount`, `BlockedSecretCount`, `PIIRedactedFilesCount`, `PIIRedactionsTotal`)

Алгоритм `DryRun`:
1. Проверяет `cfg.LocalPath != ""` и `scanner != nil` (fail-closed: если `scanner == nil`, возвращает ошибку).
2. Вызывает нативный `git` (`os/exec`, явные срезы аргументов): `git rev-parse <ref>`, `git ls-tree -r --name-only <sha>`.
3. Загружает `.ctxignore` через `git show <sha>:.ctxignore` (если файл присутствует в коммите) и парсит через `parseCtxIgnore`.
4. Применяет `DefaultAllowlist`, если `cfg.Allowlist` пуст.
5. Для каждого `.md`-файла из дерева:
   - Если не проходит `matchesAllowlist`: добавляет в `ExcludedByAllowlist`.
   - Если матчится `ignorer.Match(rel)`: добавляет в `ExcludedByCtxIgnore`.
   - Иначе читает содержимое через `git show <sha>:<rel>`:
     - Вызывает `scanner.DetectSecrets(rawBody)`. Если найдены секреты -- добавляет в `BlockedSecrets` только метаданные (`RuleID`, `Description`, `Line`), без исходного текста.
     - Иначе вызывает `security.RedactPIIWithStats(rawBody)`, вычисляет `vikingURI` и `specSlug` тем же кодом, что и `Sync`, и добавляет в `Included` с картой `PIIRedactions`.
6. Не выполняет никаких записей в PostgreSQL, OpenViking, `audit_events` или на диск.

## 5. Подсчет PII в `internal/security/redact.go`

Добавляется функция:
```go
func RedactPIIWithStats(text string) (string, map[string]int)
```
Она применяет те же регулярные выражения (`reAccount20`, `reCard16`, `reSNILS`, `rePassport`, `reOGRN`, `reINN`, `reEmail`, `rePhoneRU`) и возвращает:
- очищенный текст (идентичный `RedactPII(text)`),
- карту счетчиков по категориям (`ACCOUNT`, `CARD`, `SNILS`, `PASSPORT`, `OGRN`, `INN`, `EMAIL`, `PHONE`) только для ненулевых совпадений.

Исходные значения PII никуда не сохраняются и не возвращаются.

## 6. Обработка ошибок и права доступа

- `POST /api/v1/sources` на сервере требует роль `admin` (403 Forbidden для обычных пользователей). CLI должен понятно сообщать об ошибке 403 при попытке `ctx repo add` без прав администратора.
- Ошибки валидации локального пути (не существует или не является Git-репозиторием) обнаруживаются на клиенте до отправки запроса.
- При `--dry-run` и наличии заблокированных секретов команда выводит полный отчет (включая список заблокированных файлов и `RuleID`), а при наличии секретов завершается с понятным статусом/предупреждением без раскрытия значений секретов.
