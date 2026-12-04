# Проектирование: Упрощенный направляемый UX для Operator TUI и `ctx` CLI

## 1. Архитектура и границы пакетов

Вся UX-логика является общей для `cmd/ctx` и `internal/tui` через `internal/ctxclient`, при этом `cmd/harness-hook` остается строго на стандартной библиотеке Go, а контракты `control-plane` / PostgreSQL / OpenViking не затрагиваются:

```
cmd/ctx/main.go
  |-- default (без аргументов, TTY) -> ctx tui
  |-- ctx start <slug>              -> ctxclient.StartFeature
  |-- ctx next [--run|--json]       -> ctxclient.ComputeNextStep (+ опциональный исполнитель)
  |-- ctx go                        -> алиас для ctx chat (использует сохраненный default_agent)
  |-- существующие подкоманды       -> status, sync, search, spec, proposal, worktree, chat, tui
  v
internal/ctxclient/
  |-- config.go              # Локальные UX-настройки без секретов (~/.config/sdd-harness/config.json)
  |-- workflow.go            # StartFeature (1-шаговый worktree + OpenSpec) и движок ComputeNextStep
  |-- worktree.go            # Существующее управление git worktree + .context/ (переиспользуется)
  |-- openspec_workflow.go   # Существующий каркас/задачи OpenSpec + определитель изменения с учетом ветки
  |-- chat.go                # Существующий автозапуск harnessd + конфиг хуков + сборщик exec.Cmd
  v
internal/tui/
  |-- app.go                 # Маршрутизатор 3 рабочих пространств (Work, Team, System), спокойная шапка, MouseModeNone
  |-- keymap.go              # Минимальная бесконфликтная глобальная раскладка (~10 базовых клавиш)
  |-- palette.go             # Палитра команд Ctrl+K (вторичные + админ-действия, смена агента по умолчанию)
  |-- modals.go              # Упрощенный 1-шаговый мастер New Feature, Quick Worktree Switcher (w) и др.
  |-- tab_work.go            # [1] Work: панель Next Step Action Bar, подпредставления Tasks / Files / Spec
  |-- tab_team.go            # [2] Team: Search + очередь ожидающих ревью (Proposals & Remote Specs)
  |-- tab_system.go          # [3] System: Worktrees, Checks, Admissions, Live Events, Audit, Sources
```

Строгие гарантии изоляции:
- `cmd/harness-hook`, `internal/hookwire` и `internal/adapters/*` НИКОГДА не импортируют `internal/ctxclient`, `internal/tui` или `charm.land/*`.
- Все операции Git продолжают использовать нативный бинарник `git` через `os/exec.Command("git", ...)` с явными срезами аргументов.
- OpenViking остается строго за границами HTTP/MCP сервиса `control-plane`; `ctx` никогда не пишет в `viking://resources/` напрямую.

## 2. Общий движок направляемого рабочего процесса (`internal/ctxclient/workflow.go`)

### 2.1 Определение активного изменения с учетом ветки

`ResolveActiveChange(worktreePath, branch string, session *harness.SessionBinding, changes []OpenSpecChangeInfo) *OpenSpecChangeInfo` определяет активное изменение OpenSpec в строгом порядке приоритета:
1. Точное совпадение с `session.SpecSlug` (если поле не пустое).
2. Совпадение с нормализованным slug ветки/worktree: удаление стандартных префиксов (`feat/`, `fix/`, `chore/`, `feat-`, `fix-`, `chore-`) из `branch` и `filepath.Base(worktreePath)` и сопоставление с `change.Name`.
3. Наиболее недавно измененный каталог изменения (время модификации mtime из `os.Stat`) как детерминированный запасной вариант, когда существует несколько активных изменений и ни одно не совпадает с веткой/сессией.

### 2.2 Вычисление следующего шага (`ComputeNextStep`)

`NextStep` представляет единственное действие жизненного цикла с наивысшим приоритетом для активного worktree:

```go
type NextStepID string

const (
    NextStepSyncDrift      NextStepID = "sync_drift"
    NextStepStartFeature   NextStepID = "start_feature"
    NextStepWriteSpec      NextStepID = "write_spec"
    NextStepFixSpec        NextStepID = "fix_spec"
    NextStepAdvanceImpl    NextStepID = "advance_implement"
    NextStepLaunchAgent    NextStepID = "launch_agent"
    NextStepRunChecks      NextStepID = "run_checks"
    NextStepCommitChanges  NextStepID = "commit_changes"
    NextStepArchiveChange  NextStepID = "archive_change"
)

type NextStep struct {
    ID          NextStepID `json:"id"`
    Title       string     `json:"title"`       // Короткая метка действия, например "Approve & start implementing"
    Reason      string     `json:"reason"`      // Краткое объяснение, почему это следующий шаг
    Phase       string     `json:"phase"`
    ChangeName  string     `json:"change_name,omitempty"`
    CLICommand  string     `json:"cli_command"` // Эквивалентная команда для неинтерактивных пользователей
}
```

Детерминированные правила оценки (вычисляются сверху вниз):
1. **Дрейф спецификации (`session.SpecDrifted == true`):** `sync_drift` ("Sync spec drift into .context").
2. **Нет активного изменения OpenSpec:** `start_feature` ("Start a new feature (worktree + OpenSpec)").
3. **В активном изменении есть ошибки валидации (`len(change.Issues) > 0`):** `fix_spec` ("Fix N OpenSpec validation issue(s)").
4. **Активное изменение все еще является неизмененным шаблонным каркасом (например, `proposal.md` совпадает с нетронутым шаблоном) в `phase=spec`:** `write_spec` ("Open agent to write specification").
5. **Спецификация валидна и `phase == spec`:** `advance_implement` ("Validate spec & switch to implement").
6. **`phase == implement` и (`TotalTasks > 0 && DoneTasks < TotalTasks` или (`len(gitFiles) == 0 && !checksPassed`)):** `launch_agent` ("Continue implementation with agent").
7. **Задачи завершены (или есть изменения), а последние проверки не пройдены:** `run_checks` ("Run .harness/checks.json verification").
8. **Проверки пройдены и `len(gitFiles) > 0`:** `commit_changes` ("Commit verified changes").
9. **Проверки пройдены и дерево git чистое:** `archive_change` ("Archive completed OpenSpec change").

### 2.3 Одношаговый запуск фичи (`StartFeature`)

`StartFeature(ctx, client, StartFeatureOptions)` выполняется атомарно (с информацией для наилучшего возможного отката при ошибке):
1. Нормализует `Name` в kebab-case `slug` (например, `"Simplify UX"` -> `simplify-ux`, отклоняя пустой ввод или попытки обхода пути).
2. Задает значения по умолчанию: `Branch = "feat/" + slug`, `BaseRef = "HEAD"`, `ParentDir = filepath.Join(repoRoot, ".worktrees")`, `Phase = contracts.PhaseSpec`.
3. Вызывает `PrepareWorktree` для создания `<ParentDir>/feat-<slug>` с `.context/{session.json,brief.md}` и `SpecSlug = slug`.
4. Вызывает `ScaffoldOpenSpecChange` внутри нового worktree, создавая `openspec/changes/<slug>/{proposal.md,design.md,tasks.md,specs/<slug>/spec.md}`, проходящий `openspec.ValidateChange`.
5. Возвращает `{WorktreeDir, Branch, ChangeDir, Slug}`, чтобы и `ctx start`, и TUI немедленно активировали новый worktree и сфокусировались на `[1] Work`.

## 3. Локальные UX-настройки без секретов (`internal/ctxclient/config.go`)

Настройки хранятся в формате JSON по пути `$XDG_CONFIG_HOME/sdd-harness/config.json` (по умолчанию `~/.config/sdd-harness/config.json`, или переопределяются через `SDD_CONFIG_PATH` для тестов):

```json
{
  "default_agent": "agy",
  "control_plane_url": "http://127.0.0.1:8799",
  "worktree_parent_dir": ""
}
```

Правила безопасности и приоритетов:
- **Никогда не хранит секреты:** `Token` / `CONTROL_PLANE_TOKEN` намеренно исключен из структуры и никогда не записывается на диск.
- **Приоритет:** Явный флаг CLI > переменная окружения (`CONTROL_PLANE_URL`, `SDD_DEFAULT_AGENT`) > сохраненный файл конфигурации > встроенное значение по умолчанию (`http://127.0.0.1:8799`, `agy`).
- **Поведение при сбоях:** Отсутствие файла конфигурации возвращает встроенные значения по умолчанию без ошибки; нечитаемый/поврежденный файл безопасно откатывается к значениям по умолчанию с нефатальным предупреждением.

## 4. Оптимизированный дизайн TUI с 3 рабочими пространствами (`internal/tui`)

### 4.1 Визуальная система (эргономика в стиле Crush / OpenCode / gh-dash)

Чтобы устранить визуальный шум из вложенных рамок и достичь современного качества терминального интерфейса на Lip Gloss v2:
- **Однострочная единая верхняя панель:** Объединяет 3 вкладки рабочих пространств слева (`[1] Work  [2] Team (2)  [3] System`) с компактным отображением активного worktree/фазы и состояния здоровья справа (`feat-next [spec] | online`), отделенную от рабочей области одной тонкой горизонтальной линией. Это заменяет прежний 3-строчный стек элементов (`HeaderBar` + `TabBar` + `PipelineBar`).
- **Дисциплина границ (свободное пространство вместо вложенных рамок):** Убрать двойные полные рамки вокруг списка и панели деталей. Использовать щедрые внутренние отступы (`Padding(0, 1)` / `Padding(1, 2)`), один тонкий вертикальный разделитель между панелями (или тонкий горизонтальный разделитель при вертикальной компоновке на ширине ниже 108 колонок) и аккуратную акцентную полосу слева у активной панели / выбранной строки / блока Next Step. Оставить полные скругленные рамки (`lipgloss.RoundedBorder()`) исключительно для всплывающих оверлеев (палитра команд `Ctrl+K`, переключатель worktree `w`, модальные окна Huh v2 и справка `?`).
- **4-уровневая адаптивная цветовая иерархия (`theme.go`):**
  1. Холст / приподнятая поверхность (спокойный темно-угольный `#0E1116` / `#161B22` или светлый эквивалент через `tea.BackgroundColorMsg`).
  2. Ненавязчивые структурные разделители (`#2A2E37` для темной темы / `#D1D5DB` для светлой).
  3. Иерархия текста: высококонтрастный основной цвет текста + приглушенные вторичные метаданные.
  4. Единый акцент фокуса (используется для активной вкладки рабочего пространства, левого индикатора активного элемента и основного блока `Next`), при этом зеленый/янтарный/красный резервируются строго для семантических статусов (`PASS`, `FAIL`, `DRIFT`, `offline`, `OV degraded`).
- **Выровненные по правому краю горячие клавиши в палитре команд (`Ctrl+K`):** Каждая строка действия выводит `Title` слева, краткое описание приглушенным текстом и одиночное сочетание клавиш, выровненное по правому краю (в стиле Zed/Crush).

```
+------------------------------------------------------------------------------+
| [1] Work   [2] Team (2)   [3] System            feat-next [spec] | online    |
|------------------------------------------------------------------------------|
| | Next: [Enter] Validate spec & start implementing      (Spec ready, 0 err)  |
|                                                                              |
|  Tasks  Files  Spec              |  # Design: Simplified Guided UX           |
|                                  |                                           |
| | [ ] 1.1 Local preferences      |  All UX logic is shared between cmd/ctx   |
|   [ ] 1.2 Next-step engine       |  and internal/tui through ctxclient...    |
|   [ ] 2.1 3-workspace TUI        |                                           |
|                                  |                                           |
|------------------------------------------------------------------------------|
| Enter next | a agent (agy) | w switch | n new | Ctrl+K more | ? help | q quit|
+------------------------------------------------------------------------------+
```

Правила шапки:
- Здоровое состояние: одна верхняя строка с `[1] Work  [2] Team  [3] System` слева и `<branch-or-wt> [<phase>] | online` справа.
- Состояние тревоги (добавляется только при отклонении от нормы): `offline`, `PG err`, `OV degraded` или `DRIFT (d sync)`.
- Бейдж счетчика ожидающих элементов управления `(N)` появляется на `[2] Team` всякий раз, когда `pendingProposals > 0`.
- `tea.View.MouseMode` установлен в `tea.MouseModeNone`, чтобы нативное выделение текста и копирование-вставка в терминале работали без перехвата.

### 4.2 Рабочие пространства

1. **`[1] Work`:**
   - Отображает интерактивную панель **Next Step Action Bar**, управляемую `ctxclient.ComputeNextStep`. Нажатие `Enter` при фокусе на панели действий (или нажатие `Enter` на пустом списке / контекстный триггер `g`/`Enter`) напрямую выполняет рекомендованный шаг.
   - Левая панель чисто переключается между 3 локальными рабочими представлениями клавишами `[` / `]`:
     - **Tasks**: индикатор прогресса `tasks.md` + переключение чекбокса по `Space`.
     - **Files**: измененные файлы из `git status` + цветной предпросмотр diff (`c` или коммит через `Ctrl+K`).
     - **Spec**: документы активного изменения OpenSpec (`proposal.md`, `design.md`, `tasks.md`, `spec.md`) с бейджем валидации (`v` для валидации, `x` для архивации через `Ctrl+K`).
   - Quick Worktree Switcher (`w`): всплывающий оверлей Lip Gloss v2 со списком worktree с указанием ветки, фазы, количества несохраненных изменений и маркера дрейфа; `Enter` немедленно переключает активный worktree, не покидая `[1] Work`.
   - Запуск агента одной клавишей (`a`): немедленно запускает `BuildAgentCommand` с сохраненным `default_agent` через `tea.ExecProcess` без открытия лишнего модального окна выбора. Смена агента по умолчанию доступна через `Ctrl+K -> Change Default Agent` и сохраняется в локальных настройках.

2. **`[2] Team`:**
   - Единое представление с 3 подпредставлениями (`[` / `]`):
     - **Queue** (по умолчанию при наличии ожидающих предложений): список предложений с фильтром по статусу (`f`), предпросмотром Glamour, созданием предложения (`n`) и админскими действиями SHA-256 Approve (`A`) / Reject (`X`).
     - **Search** (`/` немедленно переводит фокус на поле запроса): `GET /api/v1/search` с переключением зоны (`z`: `all`/`confirmed`/`team`) и предпросмотром фрагментов через Glamour.
     - **Remote Specs**: `GET /api/v1/specs` с предпросмотром Glamour, админским SHA-256 Approve (`A`) и привязкой к активному worktree (`P`).

3. **`[3] System`:**
   - Операционные и административные подпредставления (`[` / `]`):
     - **Worktrees**: полная таблица с активацией (`Enter`), подготовкой/запуском (`n`), сменой фазы (`p`), запуском агента (`a`) и безопасным удалением (`D`).
     - **Checks**: запуск проверок `.harness/checks.json` (`t` запустить все, `Enter` запустить шаг, `R` записать admission).
     - **Admissions**: `GET /api/v1/admissions`.
     - **Live Events**: кольцевой буфер SSE со статусом переподключения по `Last-Event-ID`.
     - **Audit**: `GET /api/v1/audit` с редактированной телеметрией и фильтром по решениям (`f`).
     - **Sources**: `GET /api/v1/sources` с синхронизацией (`S`), синхронизацией всех (`A`) и повторной публикацией подтвержденных материалов в OpenViking (`R`).

### 4.3 Бесконфликтная базовая раскладка клавиш

Глобальные клавиши (никогда не перегружаются по-разному на вкладках):
- `1`, `2`, `3`: переключение рабочего пространства (`Work`, `Team`, `System`).
- `j`/`k` или `Up`/`Down`: перемещение курсора или прокрутка панели деталей.
- `Tab`: переключение фокуса между списком и панелью деталей.
- `[` / `]`: циклическое переключение подпредставлений в текущем рабочем пространстве.
- `a`: запуск агента по умолчанию в активном worktree (немедленный `tea.ExecProcess`).
- `w`: открытие всплывающего окна Quick Worktree Switcher.
- `n`: открытие контекстного 1-шагового модального окна создания (`New Feature` в Work/System, `New Proposal` в Team).
- `d`: синхронизация дрейфа спецификации в `.context/` (при наличии дрейфа или в любое время в Work).
- `Ctrl+K`: палитра команд со всеми действиями жизненного цикла, git, спецификаций, управления и настроек (включая `Change Default Agent`, `Switch Worktree Phase`, `Run Checks`, `Git Commit`, `Merge Conflict Preview`, `Validate OpenSpec`, `Archive OpenSpec Change`, `Sync Sources`).
- `r`: обновление рабочего пространства и повторная попытка подключения к `control-plane`.
- `?`: компактный оверлей справки.
- `Esc`: закрытие модального окна/палитры/уведомления или возврат фокуса в список.
- `q` / `Ctrl+C`: выход.

## 5. Эргономичные улучшения `cmd/ctx` CLI

- **Поведение без аргументов по умолчанию:** Когда `ctx` вызывается без подкоманды и stdout/stdin подключены к TTY, напрямую вызывается `TuiCmd.Run`. В не-TTY окружениях (конвейеры, CI) выводится краткая справка по использованию и выполняется корректный выход.
- **`ctx start <slug>`:** Принимает позиционный аргумент `<slug>`, опциональные `--why`, `--base-ref`, `--dir`, `--agent` и `--open` (немедленно запускает агента после настройки). Выводит краткую сводку из 3 строк (`Worktree`, `OpenSpec`, `Next`).
- **`ctx next`:** Принимает `--dir` (по умолчанию `.`), `--run` (выполняет рекомендованный шаг, если его можно автоматизировать, например `advance_implement`, `run_checks`, `sync_drift` или `launch_agent`) и `--json` (машиночитаемый объект `NextStep`).
- **`ctx go`:** Алиас для `ctx chat`, учитывающий сохраненный `default_agent`.
- **Единый URL по умолчанию:** Значение по умолчанию `CONTROL_PLANE_URL` в `cmd/ctx` изменяется с `http://127.0.0.1:8080` на `http://127.0.0.1:8799` (соответствуя `Makefile` и локальному порту docker-compose) и может быть переопределено через сохраненный конфиг, `CONTROL_PLANE_URL` или `--url`.

## 6. Стратегия верификации

- **Модульные тесты (`internal/ctxclient/`):**
  - `config_test.go`: сохранение/загрузка локальных настроек через `SDD_CONFIG_PATH`, проверка приоритетов (`flag > env > file > default`), проверка того, что токены никогда не сохраняются, проверка корректного отката при отсутствии/повреждении файла.
  - `workflow_test.go`: тестирование `ResolveActiveChange` (совпадение по spec slug, совпадение по ветке `feat/<slug>`, совпадение по каталогу `feat-<slug>`, откат по mtime), тестирование каждой ветки `ComputeNextStep` (от `sync_drift` до `archive_change`) и сквозное тестирование `StartFeature` на реальном временном git-репозитории (создание связанного worktree + валидный OpenSpec, проходящий `openspec.ValidateChange`).
- **Тесты TUI (`internal/tui/tui_test.go`):**
  - Проверка навигации по 3 рабочим пространствам (`1`-`3`), спокойной шапки в здоровом состоянии и бейджей тревоги при деградации/дрейфе, `tea.MouseModeNone` на отрисованном `tea.View` и необрезанной компактной нижней панели на ширине 80 и 120 колонок.
  - Проверка вычисления панели Next Step в `[1] Work` и выполнения по `Enter`, определения активного изменения с учетом ветки, всплывающего окна Quick Worktree Switcher (`w`), запуска агента по умолчанию одной клавишей `a` без окна выбора и сохранения настройки через `Ctrl+K` `Change Default Agent`.
  - Проверка единых сценариев `[2] Team` (Search / Proposals / Remote Specs), включая RBAC и модальные окна подтверждения/отклонения по SHA-256.
  - Проверка сценариев `[3] System` (Worktrees / Checks / Admissions / Live Events / Audit / Sources) и автономного режима деградации.
- **Тесты CLI (`cmd/ctx/main_test.go`):**
  - Проверка маршрутизации `ctx start`, `ctx next --json`, `ctx go`, вывода справки без аргументов в не-TTY, единого порта по умолчанию `8799` и обратной совместимости прежних подкоманд.
- **Архитектурная проверка:** `go test -race ./...`, включая `cmd/harness-hook/stdlib_guard_test.go`, а также `make spec-validate`.
