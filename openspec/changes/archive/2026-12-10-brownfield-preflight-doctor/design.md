# Design: Pre-flight аудит brownfield-репозитория (`ctx doctor --brownfield`)

## Архитектура и границы компонентов

Согласно `openspec/architecture.yaml`:
- Компонент `ctxclient` (`internal/ctxclient`) уже имеет `openspec` в `allowed_imports`.
- Компонент `cmd-ctx` (`cmd/ctx`) уже имеет `ctxclient` в `allowed_imports`.
- Новых зависимостей между компонентами и новых внешних библиотек не требуется (чистый Go, нативный `git` через `os/exec` с явными срезами аргументов без shell-интерполяции).

## Структуры данных (`internal/ctxclient/doctor_brownfield.go`)

```go
type BrownfieldDoctorOptions struct {
    Dir string
}

type BrownfieldCounts struct {
    OK   int `json:"ok"`
    Warn int `json:"warn"`
    Fail int `json:"fail"`
}

type BrownfieldReport struct {
    OK       bool             `json:"ok"`
    RepoRoot string           `json:"repo_root"`
    Counts   BrownfieldCounts `json:"counts"`
    Checks   []DoctorCheck    `json:"checks"`
}
```

Используется существующая структура `DoctorCheck` (`name`, `status`, `summary`, `hint`) и константы `DoctorStatusOK`, `DoctorStatusWarn`, `DoctorStatusFail` из `internal/ctxclient/doctor.go`.

Поле `report.OK` равно `true` тогда и только тогда, когда `Counts.Fail == 0`. Предупреждения (`warn`) не переводят `report.OK` в `false`, но явно подсчитываются в `Counts.Warn` и выводятся с подсказкой (`Hint`) по следующему шагу.

## Логика 7 проверок

1. **`git_repo`**
   - Выполняет `git -C <dir> rev-parse --show-toplevel` с таймаутом 3s.
   - При ошибке -> `fail` (подсказка: инициализируйте git-репозиторий или укажите корректный `--dir`).
   - При успехе сохраняет `RepoRoot`, затем выполняет `git -C <root> status --porcelain`.
   - Если рабочее дерево чистое -> `ok`; если есть незакоммиченные изменения -> `warn` (подсказка: зафиксируйте или уберите локальные изменения перед brownfield discovery).

2. **`openspec_init`**
   - Проверяет `openspec/config.yaml` в `RepoRoot`. Если отсутствует -> `fail` (подсказка: инициализируйте `openspec/config.yaml` или выполните `ctx agent discover`).
   - Запускает `openspec.ValidateAllActive(repoRoot)`. Если есть `issues` -> `fail` с количеством и кратким описанием первой проблемы (подсказка: выполните `ctx agent spec validate` для подробностей).
   - Проверяет наличие хотя бы одной базовой спецификации в `openspec/specs/*/spec.md`. Если каталог пуст или отсутствует -> `warn` (подсказка: выполните `ctx agent discover` для формирования базовых спецификаций).
   - Иначе -> `ok`.

3. **`architecture_c4`**
   - Вызывает `openspec.CheckArchitecture(ctx, repoRoot)`.
   - Если `rep.C3Status == openspec.C3StatusMissing` -> `warn` (подсказка: создайте `openspec/architecture.yaml` через `ctx agent arch init` или `ctx agent discover`).
   - Если `!rep.ManifestValid` или `rep.C3Status == openspec.C3StatusFailed` или `len(rep.Violations) > 0` -> `fail` (подсказка: выполните `ctx agent arch check --dir .` и устраните нарушения C3/манифеста).
   - Если есть `rep.Warnings` (за исключением дублирующих `agents_md_*`, которые покрываются отдельной проверкой `agents_md`) -> `warn` (подсказка: выполните `ctx agent arch check --dir .` для просмотра предупреждений).
   - Иначе -> `ok` (указывается `stack`, `c3_status`, число проверенных пакетов).

4. **`agents_md`**
   - Определяет пороги бюджета: по умолчанию `openspec.DefaultAgentsMDMaxLines` (150) и `openspec.DefaultAgentsMDMaxTokens` (1500); если `openspec/architecture.yaml` валиден и задает `fitness.agents_md_max_lines` / `fitness.agents_md_max_tokens`, использует их.
   - Проверяет `AGENTS.md` в `RepoRoot` (используя те же метрики, что `openspec.CheckArchitecture` / `AgentsMDReport`, или локальный подсчет строк и оценочных токенов `utf8.RuneCountInString/4`, если манифеста архитектуры нет).
   - Если `AGENTS.md` отсутствует -> `warn` (подсказка: создайте компактный `AGENTS.md` в пределах 150 строк / 1500 токенов).
   - Если `AGENTS.md` превышает бюджет строк или токенов -> `warn` (подсказка: сократите `AGENTS.md`, вынеся детали в `openspec/specs/`).
   - Иначе -> `ok` (с указанием `lines/max_lines`, `tokens/max_tokens`).

5. **`agent_hooks`**
   - Проверяет наличие `.agents/hooks.json`, `.codex/hooks.json`, `.pi-go/config.json` в `RepoRoot` (переиспользуя логику `checkWorktreeHooks` с именем проверки `agent_hooks`).
   - Если ни один файл не найден -> `warn` (подсказка: выполните `ctx go` для настройки хуков агентов).
   - Иначе -> `ok`.

6. **`build_test_tooling`**
   - Проверяет наличие в `RepoRoot` стандартных файлов сборки/тестирования: `Makefile`, `go.mod`, `package.json`, `pyproject.toml`, `pom.xml`, `build.gradle`, `build.gradle.kts`, `Cargo.toml`.
   - Если ничего не найдено -> `warn` (подсказка: добавьте `Makefile` или стандартный манифест сборки/тестов для верификации SDD).
   - Иначе -> `ok` со списком найденных манифестов.

7. **`gitignore_hygiene`**
   - Читает только `.gitignore` в `RepoRoot` (никогда не читает `.env` или другие файлы с секретами).
   - Если `.gitignore` отсутствует -> `warn` (подсказка: добавьте `.gitignore` с правилами для `.env` и `.worktrees/`).
   - Проверяет наличие правил, покрывающих `.env` и `.worktrees/` (по непустым некомментарным строкам). Если чего-то не хватает -> `warn` с перечнем отсутствующих паттернов.
   - Иначе -> `ok`.

## CLI-интерфейс (`cmd/ctx/auth_doctor.go`)

В `DoctorCmd` добавляется поле:
```go
Brownfield bool `name:"brownfield" help:"Выполнить автономный read-only pre-flight аудит готовности brownfield-репозитория к SDD"`
```

Поведение `DoctorCmd.Run(cli *CLI)`:
- Если `c.Brownfield && c.Fix`: возвращается ошибка `нельзя одновременно указывать --brownfield и --fix (pre-flight аудит строго read-only)`.
- Если `c.Brownfield`:
  - Вызывается `ctxclient.RunBrownfieldDoctor(context.Background(), ctxclient.BrownfieldDoctorOptions{Dir: c.Dir})`.
  - Не выполняются сетевые запросы к CTX Hub и обращения к `ctx daemon`.
  - При `c.JSON`: сериализует `BrownfieldReport` с отступами в `cli.stdout()`.
  - Без `c.JSON`: печатает заголовок `Brownfield pre-flight: <repo_root>`, список проверок в едином формате `[OK  ] name: summary` + `подсказка: ...`, и итоговую строку `Итого: ok=N, warn=M, fail=K`.
  - Если `!report.OK`: возвращает ошибку `pre-flight аудит обнаружил критические проблемы (<failCount>)` (ненулевой код возврата).

## Безопасность и тестирование

- Никакие секреты, токены, содержимое `.env` или PII не читаются и не выводятся.
- Все тесты используют `t.TempDir()` и не обращаются к хостовому `~/.ctx` или рабочим `.worktrees/`.
- Для git-сценариев в тестах создаются изолированные временные репозитории через `exec.Command("git", ...)` с локальным `user.name`/`user.email`.
