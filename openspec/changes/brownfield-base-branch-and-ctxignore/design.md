# Design: Brownfield автоопределение базовой ветки (develop/main) и .ctxignore

## 1. Архитектурный обзор и C3-границы

Изменение затрагивает три компонента из `openspec/architecture.yaml`:
- `openspec` (`internal/openspec`, **leaf**): парсинг `openspec/config.yaml` (`base_branch`), улучшенный `detectDefaultBranch`, парсер и матчер `.ctxignore`, применение `.ctxignore` в `InspectDiscoveryState` и `DiscoverRepository`.
- `ctxclient` (`internal/ctxclient`): единая функция определения базовой ветки репозитория, использующая `openspec.LoadConfig` и нативный `git` (`internal/gitops`), подключенная в `merge_sync.go`, `agent_ops.go` и `worktree.go`.
- `sources` (`internal/sources/git`): чтение `.ctxignore` на целевом `commitSHA` через `git show <commitSHA>:.ctxignore` и фильтрация путей в `gitsource.Sync`.

**Соответствие C3-границам**:
- `internal/openspec` остается leaf-пакетом (без импортов других `internal/*`).
- `internal/sources/git` не импортирует `internal/openspec`, чтобы не расширять `allowed_imports` компонента `sources` (в `internal/sources/git` используется локальный stdlib-матчер с идентичной семантикой `.ctxignore`, либо при необходимости `openspec` может быть явно добавлен в `sources.allowed_imports` в `openspec/architecture.yaml` с проверкой `ctx agent arch check`). Предпочтительный вариант -- не менять `openspec/architecture.yaml` и держать компактный stdlib-матчер (~50 строк) без дублирования сложной логики, покрытый общими тестовыми кейсами.

## 2. Конфигурация `base_branch` и алгоритм разрешения

### 2.1. Поле `base_branch` в `openspec/config.yaml`

В `internal/openspec/` добавляется структура `Config` и функция `LoadConfig(repoRoot string) (*Config, error)`:

```go
type Config struct {
    Schema     string `yaml:"schema"`
    BaseBranch string `yaml:"base_branch"`
}
```

- Если `openspec/config.yaml` отсутствует, `LoadConfig` возвращает пустой `&Config{}` и `nil` (неблокирующее поведение для репозиториев до инициализации OpenSpec).
- Если файл существует, но содержит невалидный YAML, `LoadConfig` возвращает ошибку.
- Значение `BaseBranch` очищается через `strings.TrimSpace`.

### 2.2. Детерминированный порядок разрешения базовой ветки

Единая функция `ResolveBaseBranch(ctx context.Context, repoDir, explicit string) (string, error)` в `internal/ctxclient/` (и аналогичная логика для `detectDefaultBranch` в `internal/openspec/architecture.go`) работает строго в следующем порядке:

1. **Явный параметр `explicit`** (например, флаг `--base <ref>`):
   - Проверяется через `git rev-parse --verify --quiet <explicit>`.
   - Если ссылка не найдена -- возвращается явная ошибка.
2. **Поле `base_branch` из `openspec/config.yaml`**:
   - Если задано непустое значение, проверяется через `git rev-parse --verify --quiet <base_branch>`.
   - Если локальной ветки нет, дополнительно проверяется `origin/<base_branch>`.
   - Если ни `<base_branch>`, ни `origin/<base_branch>` не существуют в git, возвращается понятная ошибка с указанием некорректного `base_branch` в `openspec/config.yaml` (fail-fast вместо молчаливого отката к другой ветке).
3. **Символическая ссылка `refs/remotes/origin/HEAD`**:
   - Выполняется `git symbolic-ref --short refs/remotes/origin/HEAD`.
   - Префикс `origin/` удаляется; если полученное имя ветки существует локально (`git rev-parse --verify --quiet <name>`), возвращается `<name>`; иначе если существует `origin/<name>`, возвращается `origin/<name>`.
4. **Локальные ветки-кандидаты в порядке приоритета**: `[]string{"develop", "main", "master"}`:
   - Для каждого кандидата выполняется `git rev-parse --verify --quiet <candidate>`.
   - Возвращается первый существующий кандидат.
5. **Откат / ошибка**:
   - Для операций, требующих точную базовую ветку (`resolveMergeSyncBaseRef`), возвращается ошибка: `"не удалось автоматически определить базовую ветку (develop, main или master); укажите base_branch в openspec/config.yaml или флаг --base <ref>"`.
   - Для вспомогательных read-only функций (`CleanReviewDiff`, `countCommitsBehindMain`, `detectDefaultBranch`) сохраняется безопасный fallback (`HEAD` / `0` / `"main"`).

### 2.3. Точки интеграции в `internal/ctxclient/`

- `internal/ctxclient/merge_sync.go`:
  - `resolveMergeSyncBaseRef` делегирует в `ResolveBaseBranch`.
  - Проверка запрета запуска `merge-sync` в основной ветке проверяет совпадение текущей ветки с определенной базовой веткой (а также с `main`/`master`/`develop`, если текущая ветка совпадает с разрешенной базовой веткой).
- `internal/ctxclient/agent_ops.go`:
  - `CleanReviewDiff`: при пустом `baseRef` использует `ResolveBaseBranch` и вычисляет `git merge-base HEAD <baseBranch>` (с откатом к `HEAD`).
  - `countCommitsBehindMain`: использует `ResolveBaseBranch` вместо жесткого цикла по `["main", "master"]`.
- `internal/ctxclient/worktree.go`:
  - `deriveTaskQuery`: не включает имя ветки в поисковый запрос, если оно совпадает с базовой веткой (`main`, `master`, `develop`, `HEAD` или `base_branch` из `openspec/config.yaml`).

## 3. Формат и семантика `.ctxignore`

### 3.1. Синтаксис правил

Файл `.ctxignore` располагается в корне репозитория (`<repo-root>/.ctxignore`) и использует детерминированное подмножество синтаксиса `.gitignore`:
- Пустые строки и строки, начинающиеся с `#` (после `TrimSpace`), игнорируются.
- Пути нормализуются к POSIX-разделителю `/` (`filepath.ToSlash`) без ведущего `./`.
- Ведущий `/` закрепляет шаблон от корня репозитория (например, `/docs/archive/`).
- Завершающий `/` означает правило только для каталогов и всего их содержимого (например, `generated/` игнорирует каталог `generated` и все файлы внутри `generated/...`).
- Поддерживаются glob-шаблоны `*`, `?` (через `path.Match`) и `**` (любое число промежуточных сегментов пути, например `**/*.pb.go`, `legacy/**/docs/*.md`).
- Незакрепленный шаблон без `/` (например, `*.generated.go` или `fixtures`) применяется к базовому имени любого файла/каталога на любой глубине.
- Строка с ведущим `!` означает отрицание (re-include) ранее исключенного пути, если родительский каталог не был полностью пропущен. Примечание: в `DiscoverRepository`, если для каталога есть `!`-правило внутри него, пропуск каталога через `filepath.SkipDir` отключается для таких правил, либо документально фиксируется стандартное ограничение `.gitignore` (нельзя re-include файл внутри исключенного каталога). Для полной совместимости с `.gitignore` принимаем стандартное правило `.gitignore`: если каталог исключен, `filepath.SkipDir` пропускает его целиком и `!`-правила для файлов внутри него не восстанавливают его.

### 3.2. Применение в `internal/openspec/discover.go`

- В `InspectDiscoveryState` (`detectHasCode`) и `DiscoverRepository` загружается `.ctxignore` из `absDir/.ctxignore`.
- Если `.ctxignore` отсутствует -- используется пустой матчер (нулевой оверхед).
- При обходе `filepath.WalkDir`:
  - Сначала всегда применяются встроенные системные фильтры (`discoveryIgnoredDirs`, `discoveryMetaDirs`, `isSecretFilename`) -- `.ctxignore` с `!` НЕ МОЖЕТ их переопределить.
  - Затем проверяется `ignorer.Match(rel, d.IsDir())`. Если путь исключен и `d.IsDir()`, возвращается `filepath.SkipDir`; если файл -- возвращается `nil`.

### 3.3. Применение в `internal/sources/git/sync.go`

- В `gitsource.Sync` после получения `commitSHA` выполняется чтение `.ctxignore` непосредственно из git-дерева этого коммита:
  `git show <commitSHA>:.ctxignore`
- Если файл отсутствует в данном коммите (ошибка `git show`), используется пустой матчер.
- Для каждого файла `rel` из `git ls-tree -r --name-only <commitSHA>`:
  - После проверки расширения `.md` и `matchesAllowlist(rel, allowlist)` выполняется проверка `ignorer.Match(rel, false)`.
  - Если `rel` исключен правилами `.ctxignore`, файл пропускается и не попадает в Postgres и `OpenViking`.
  - Встроенное fail-closed сканирование секретов (`scanner.SanitizeForIngestion`) остается обязательным для всех неисключенных файлов.

## 4. Безопасность и обработка ошибок

- Все команды `git` выполняются через `os/exec` с явными срезами аргументов, без shell.
- В `.ctxignore` запрещен выход за пределы репозитория (матчинг работает только по нормализованным относительным путям `rel`).
- Ограничение размера `.ctxignore` при чтении с диска: `maxSafeManifestBytes` (256 KiB), чтобы защититься от аномально больших файлов.
- Ошибки отсутствия `.ctxignore` или `openspec/config.yaml` не являются фатальными; синтаксически битый `openspec/config.yaml` возвращает явную ошибку.
