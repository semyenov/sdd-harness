# Capability: tui-cli

## Requirements

### Requirement: Локализация справки и человекочитаемого вывода CLI на русский язык
Справка (`ctx --help`), сообщения об ошибках и человекочитаемый вывод команд `ctx` и `inlinehelper` SHALL отображаться на русском языке без упоминаний удаленной команды `ctx tui`.

#### Scenario: Справка CLI выводится на русском языке без ctx tui
- **GIVEN** бинарник `ctx` собран после удаления `TuiCmd`
- **WHEN** оператор запускает `ctx --help`
- **THEN** справка выводится на русском языке и не содержит подкоманду `tui`.

### Requirement: Архивация очищает устаревшую привязку спецификации в сессии
После успешного выполнения `ctx spec archive <change>` команда SHALL проверять `.context/session.json` в целевом каталоге и, если `spec_slug` совпадает с архивированным изменением, очищать поля привязки спецификации, сбрасывать `phase` в `spec` и обновлять `.context/brief.md`.

#### Scenario: Архивация закрепленного изменения сбрасывает сессию в фазу spec
- **GIVEN** в worktree `.context/session.json` закрепляет `spec_slug="demo"` в фазе `implement`
- **WHEN** разработчик запускает `ctx spec archive demo --dir <worktree>`
- **THEN** `openspec/changes/demo` переносится в `openspec/changes/archive/`, в `.context/session.json` очищаются `spec_slug`/`spec_sha256`/`spec_approved` и устанавливается `phase="spec"`, а `.context/brief.md` отражает очищенную привязку

### Requirement: Безопасная перепривязка фазы worktree и явный выбор спецификации
`ctx worktree phase <phase>` SHALL поддерживать опциональный флаг `--spec <change>` для явного закрепления активного локального изменения OpenSpec. При переходе в `implement` без `--spec`, если текущий `spec_slug` соответствует архивному локальному изменению в `openspec/changes/archive/*-<slug>`, `ctx` MUST NOT оставлять worktree в `implement` с неподтвержденным архивным slug: при единственном валидном активном изменении оно привязывается автоматически, иначе возвращается ошибка со списком кандидатов без записи `implement`. Неархивные Hub-привязки MUST сохраняться без перезаписи.

#### Scenario: Переход в implement с архивным spec_slug автоматически перепривязывает единственное активное изменение
- **GIVEN** `.context/session.json` закрепляет архивное изменение `task-context-assembly` (`spec_approved=false`), а в `openspec/changes/` есть единственное валидное активное изменение `russian-localization`
- **WHEN** разработчик запускает `ctx worktree phase --dir . implement`
- **THEN** `ctx` привязывает `russian-localization` с SHA-256 и `spec_approved=true`, материализует `.context/spec.md` и `.context/brief.md` и устанавливает `phase=implement`

#### Scenario: Переход в implement с архивным spec_slug при нескольких активных изменениях завершается ошибкой fail-closed
- **GIVEN** `.context/session.json` закрепляет архивное изменение, а в `openspec/changes/` существуют два валидных активных изменения (`alpha`, `beta`)
- **WHEN** разработчик запускает `ctx worktree phase --dir . implement` без `--spec`
- **THEN** `ctx` возвращает ошибку со списком `alpha` и `beta` и подсказкой `--spec <change>`, не переводя сессию в неподтвержденный `implement`

#### Scenario: Явный флаг --spec закрепляет выбранное активное изменение
- **GIVEN** в `openspec/changes/` существуют два валидных активных изменения (`alpha`, `beta`)
- **WHEN** разработчик запускает `ctx worktree phase --dir . --spec beta implement`
- **THEN** `ctx` закрепляет `beta` с `spec_approved=true` и `phase=implement`

### Requirement: Переприкрепление обновленной локальной спецификации командой ctx spec repin
CLI `ctx` SHALL предоставлять команду `ctx spec repin [<change>] --dir <dir>`, которая валидирует обновленное активное изменение в `openspec/changes/<change>/`, пересчитывает его SHA-256, обновляет `.context/spec.md` и `.context/session.json` (`SpecSHA256`, `SpecApproved=true`, `SpecDrifted=false`), сохраняет `.context/materials/` и выводит прежний и новый SHA-256. При обнаружении локального расхождения в фазе `implement` `ctx next` SHALL предлагать шаг `repin_spec`.

#### Scenario: ctx spec repin обновляет закрепленный SHA-256 после правки спецификации от реализации
- **GIVEN** worktree в фазе `implement` закреплен за валидным изменением `demo`, чей файл `openspec/changes/demo/specs/demo/spec.md` был изменен после перехода в `implement`
- **WHEN** разработчик выполняет `ctx spec repin demo --dir <worktree>`
- **THEN** `.context/session.json` получает новый `SpecSHA256`, `.context/spec.md` обновляется, существующие `.context/materials/` сохраняются, а `ctx next` больше не сообщает о расхождении

### Requirement: Единая архивация с очисткой привязки и синхронизацией общего контекста
Архивация OpenSpec (`ctx done`, `ctx agent finish`, `ctx spec archive`) SHALL структурно сливать дельты в `openspec/specs/`, очищать архивную привязку в `.ctx/session.json` и синхронизировать `control-plane` без участия удаленного `ctx tui`.

#### Scenario: Единая архивация работает через CLI без ctx tui
- **GIVEN** активное изменение OpenSpec готово к финализации
- **WHEN** выполняется `ctx agent finish` или `ctx done`
- **THEN** изменение архивируется, дельты сливаются, привязка очищается и синхронизация запускается штатно.

### Requirement: Команда явной синхронизации контекста worktree и автозапуск локального harnessd
CLI `ctx` SHALL предоставлять подкоманду `ctx worktree sync --dir <dir> [--spec <slug>]` для ручного обновления `.context/{brief.md,spec.md,materials/}` из `control-plane`. Цель `make install-local` на macOS SHALL устанавливать LaunchAgent `io.sdd-harness.harnessd`, запускающий `harnessd` через локальный скрипт-обертку без хранения секретов в plist-файле или Git.

#### Scenario: ctx worktree sync обновляет .context/brief.md и .context/materials/
- **GIVEN** worktree с `.context/session.json` и доступный `control-plane`, возвращающий пакет материалов
- **WHEN** разработчик запускает `ctx worktree sync --dir <worktree>`
- **THEN** `.context/materials/` и `.context/brief.md` обновляются без загрязнения `git status`

### Requirement: Единый read-only брифинг командой ctx brief
CLI `ctx` SHALL предоставлять команду `ctx brief [--dir .] [--json]`, которая за один read-only вызов без раскрытия секретов или сырого `.context/session.json` возвращает состояние текущего worktree (ветка, чистота, фаза SDD, закрепленная спецификация, флаги `SPEC DRIFT` и `LOCAL SPEC CHANGED`), активные изменения OpenSpec с прогрессом `tasks.md`, связанные worktree, список файлов `.context/materials/`, рекомендуемый шаг (`SkillStep` и `NextStep`) и состояние доступности `control-plane` и `OpenViking`.

#### Scenario: ctx brief собирает единую сводку worktree, связанных задач и здоровья control-plane
- **GIVEN** репозиторий с активным изменением OpenSpec, материализованным `.context/materials/` и доступным `control-plane`
- **WHEN** агент запускает `ctx brief --dir <repo> --json`
- **THEN** команда возвращает валидный JSON со сведениями о ветке, фазе, активных изменениях, материалах, следующем шаге и статусе `control_plane.reachable=true`

### Requirement: Полное покрытие операций контекста, предложений и проверок через CLI ctx
CLI `ctx` SHALL предоставлять команды `ctx pack <query> [--spec <slug>] [--limit N] [--full] [--json]` (вызывающую `POST /api/v1/context/pack`), `ctx spec get <slug> [--json]` (вызывающую `GET /api/v1/specs/{slug}`), `ctx proposal create --kind <note|decision|spec_delta> --title ... --body ... [--json]` (вызывающую `POST /api/v1/proposals`) и `ctx check [--dir .] [--json]` (выполняющую `.harness/checks.json`), чтобы агент мог проходить весь жизненный цикл без `curl` и без прямых вызовов MCP.

#### Scenario: Агент запрашивает пакет контекста, читает спецификацию, создает предложение и запускает проверки через ctx
- **GIVEN** доступный `control-plane` и worktree с `.harness/checks.json`
- **WHEN** выполняются `ctx pack`, `ctx spec get`, `ctx proposal create` и `ctx check`
- **THEN** каждая команда возвращает структурированный результат соответствующего API или шага проверки

### Requirement: Безопасное авторазрешение локального токена control-plane только для loopback
Когда `--token` и переменные окружения токена не заданы, `ctx` SHALL автоматически считывать локальный токен из ближайшего `deploy/docker/.env` исключительно при обращении к loopback-URL (`127.0.0.1`, `localhost`, `::1`), не записывая токен в `UserConfig`, не выводя его в stdout/stderr и MUST NOT отправляя его на не-loopback адреса.

#### Scenario: Локальный токен из deploy/docker/.env используется для 127.0.0.1 и не используется для удаленного URL
- **GIVEN** в `deploy/docker/.env` задан `AGENT_CONTROL_PLANE_TOKEN` и в окружении нет `CONTROL_PLANE_TOKEN`
- **WHEN** вызывается `ResolveLocalToken` для `http://127.0.0.1:8799` и для `https://cp.example.com`
- **THEN** для `http://127.0.0.1:8799` возвращается токен из `.env`, а для `https://cp.example.com` возвращается пустая строка

### Requirement: Структурированный каркас границ и журналов правок в ScaffoldOpenSpecChange
`ctxclient.ScaffoldOpenSpecChange` SHALL генерировать в `proposal.md` раздел `## Boundaries & Constraints` с тремя уровнями (`Always`, `Ask First`, `Never`), а в `design.md` -- разделы `## Code Map`, `## Spec Change Log` (append-only журнал инженерных правок с `KEEP`-инструкциями) и `## Review Triage Log`, сохраняя валидность OpenSpec и распознавание нетронутого шаблона функцией `IsScaffoldPlaceholder`.

#### Scenario: Новый каркас OpenSpec содержит границы и журналы правок и проходит валидацию
- **GIVEN** пустой репозиторий без активных изменений
- **WHEN** вызывается `ctxclient.ScaffoldOpenSpecChange(repo, "demo", "demo", "Demo", "Why")`
- **THEN** `proposal.md` содержит `## Boundaries & Constraints` (`Always`, `Ask First`, `Never`), `design.md` содержит `## Code Map`, `## Spec Change Log` и `## Review Triage Log`, `openspec.ValidateChange` возвращает `0` ошибок, а `IsScaffoldPlaceholder` возвращает `true`

### Requirement: Выделенный неймспейс команд агента `ctx agent`
CLI `ctx` SHALL предоставлять выделенное подпространство `ctx agent` для всех неинтерактивных операций ИИ-агента (`brief`, `start`, `phase`, `task`, `spec`, `pack`, `search`, `proposal`, `check`, `diff`, `finish`, `sync`, `audit`), физически исключая из него интерактивные TTY-команды (`tui`, `go`, `chat`, `--open`) и операторские команды утверждения/сверки (`spec approve`, `proposal approve/reject`, `audit reconcile`), при сохранении обратной совместимости корневых команд `ctx`. Команды чтения `ctx agent search`, `ctx agent spec list` и `ctx agent proposal list` SHALL возвращать компактный человекочитаемый вывод по умолчанию и полный JSON по флагу `--json`.

#### Scenario: Агент выполняет задачи, diff и компактный поиск через ctx agent
- **GIVEN** worktree с активным изменением OpenSpec, `tasks.md` и доступным `control-plane`
- **WHEN** выполняются `ctx agent brief`, `ctx agent task list`, `ctx agent task done 1`, `ctx agent diff`, `ctx agent search` и `ctx agent proposal list`
- **THEN** задача #1 отмечается `- [x]` в `tasks.md`, `ctx agent diff` исключает `.context/`, а `ctx agent search` и `ctx agent proposal list` возвращают компактный вывод без `"$schema"`

### Requirement: Единая финализация задачи командой `ctx agent finish`
Команда `ctx agent finish <slug> --dir <wt> [--commit "<сообщение>"] [--path <путь>...] [--merge] [--cleanup] [--no-sync]` SHALL проверять отсутствие неразрешенного `LOCAL SPEC CHANGED` в фазах `implement` и `review` (отклоняя финализацию до `ctx agent spec repin`), выполнять архивацию и валидацию OpenSpec (если изменение еще не заархивировано), при `--commit` безопасно индексировать проверенные пути без `git add -A` и создавать коммит в ветке фичи, а при `--merge` -- безопасно сливать чистую ветку в чистый основной worktree, запускать `POST /api/v1/sources/sync` и обновление `.context/` основного worktree, и при `--cleanup` -- удалять чистый связанный worktree и слитую ветку.

#### Scenario: ctx agent finish блокируется при неразрешенном LOCAL SPEC CHANGED в implement и review
- **GIVEN** worktree в фазе `implement` или `review`, где `openspec/changes/demo/specs/demo/spec.md` изменен относительно `SpecSHA256`
- **WHEN** запускается `ctx agent finish demo --dir <wt>`
- **THEN** команда завершается ошибкой с указанием `ctx agent spec repin`, не выполняя архивацию и коммит

#### Scenario: Единый цикл финализации из фазы review с архивацией, коммитом и слиянием
- **GIVEN** связанный worktree на ветке `feat/demo` в фазе `review` с измененным кодом, валидным изменением OpenSpec `demo`, untracked-артефактами `.ctx/`/`.context/` и чистым основным worktree на `main`
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat(demo): завершить фичу" --merge --cleanup`
- **THEN** изменение архивируется и валидируется, все неслужебные файлы (включая архив и обновленный `openspec/specs/`) индексируются точными путями и коммитятся без `.ctx/`/`.context/`, ветка сливается в `main`, запускается `POST /api/v1/sources/sync`, а связанный worktree удаляется

#### Scenario: Восстановление уже заархивированного worktree в фазе spec через ctx agent finish --commit --merge
- **GIVEN** связанный worktree на ветке `feat/demo`, где изменение `demo` уже перенесено в `openspec/changes/archive/`, сессия сброшена в `phase=spec`, а изменения и архив еще не закоммичены
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat(demo): зафиксировать изменения" --merge --cleanup`
- **THEN** `PreToolUse` разрешает чистую команду `ctx agent finish` (продолжая блокировать сырые `git add`/`git commit`), команда фиксирует проверенные файлы и завершает слияние в `main`

### Requirement: Simplified Human CLI Verbs and Clean Help Output
CLI `ctx` SHALL предоставлять простые повседневные глаголы (`go`, `start`, `status`, `next`, `done`, `inbox`, `sync`, `approve`, `reject`, `unlock`, `search`) и неймспейс `ctx agent`, скрывая низкоуровневые служебные команды (`brief`, `pack`, `check`, `spec`, `proposal`, `worktree`, `audit`, `chat`, `helper`) из базового `ctx --help`. Удаленные команды `tui` и `web` MUST NOT присутствовать в CLI.

#### Scenario: Справка ctx --help чиста и не содержит tui или web
- **GIVEN** бинарник `ctx` собран в Волне 4
- **WHEN** пользователь запускает `ctx --help`, `ctx tui` или `ctx web`
- **THEN** `ctx --help` показывает компактный список глаголов, а `ctx tui` и `ctx web` отклоняются как неизвестные команды.

### Requirement: Human-Friendly Status, Unified Sync, Clean Search, and One-Step Done
The `ctx` CLI SHALL provide readable, low-friction defaults for human status inspection, context synchronization, search, and feature completion.

#### Scenario: Readable ctx status with Web Portal and pending count
- **WHEN** a developer runs `ctx status`
- **THEN** `ctx` SHALL display the worktree branch, phase, active tasks, linked worktrees, control-plane reachability, Web Portal URL, pending proposals count, and recommended next step (or JSON when `--json` is passed)

#### Scenario: Unified ctx sync refreshes both control-plane and local context
- **WHEN** a developer runs `ctx sync` in a worktree
- **THEN** `ctx` SHALL trigger control-plane source sync and refresh local `.context/` files in a single command

#### Scenario: Compact human ctx search
- **WHEN** a developer runs `ctx search <query>`
- **THEN** `ctx` SHALL print compact UTF-8-safe human-readable hits without `$schema` boilerplate (and full JSON when `--json` is passed)

#### Scenario: One-command ctx done with auto-detected change
- **WHEN** a developer runs `ctx done` (or `ctx finish`) inside a feature worktree without specifying a change name
- **THEN** `ctx` SHALL automatically resolve the active OpenSpec change, archive and validate it, and when `-m`/`--merge` is supplied, merge into `main`, trigger sync, and clean up the linked worktree and branch unless `--no-cleanup` is set

### Requirement: Frictionless Governance Approval and Web Portal Shortcut
The `ctx` CLI SHALL preserve `ctx approve` and `ctx reject` for governance approvals while removing the legacy `ctx web` Web Portal shortcut, the `Web Portal:` status line in `ctx status`, and the `"web"` menu item in `inlinehelper`, because all browser interactions are served through direct per-action page URLs (`/p/{id}` and `/review/{id}`).

#### Scenario: Удаление ctx web и строки Web Portal при сохранении ctx approve и ctx reject
- **GIVEN** собранный бинарник `ctx` после удаления legacy Web-панели
- **WHEN** пользователь запускает `ctx status` или просматривает `ctx --help`
- **THEN** вывод не содержит команды `web` и строки `Web Portal:`, а команды `ctx approve`, `ctx reject` и `ctx agent page` продолжают работать.

### Requirement: Default Inline Terminal Helper for Interactive ctx
При запуске `ctx` без аргументов в интерактивном TTY система SHALL открывать компактный `internal/tui/inlinehelper`, а в неинтерактивном режиме печатать справку по командам. Пакет `internal/tui/inlinehelper` SHALL предоставлять проверку `IsTerminal` без зависимости от удаленного `internal/tui/workbench`, а бинарник `ctx` MUST NOT содержать подкоманду `ctx tui` или зависимости на OpenTUI/Bun.

#### Scenario: Интерактивный ctx запускает inlinehelper без workbench и OpenTUI
- **GIVEN** репозиторий собран как 100% чистый Go-стек без `internal/tui/workbench`, `internal/workspacebridge` и `ui/opentui`
- **WHEN** пользователь запускает `ctx --help` или использует `inlinehelper.IsTerminal` / `inlinehelper.RenderMarkdown`
- **THEN** подкоманда `tui` отсутствует в CLI, `inlinehelper` работает штатно, а `make check` проходит только на Go (`go vet`, `go test -race`, `spec validate`).

### Requirement: Idiomatic Charm v2 Inline Helper Ergonomics
The inline terminal helper (`internal/tui/inlinehelper`) SHALL adopt Bubble Tea v2 and Lip Gloss v2 inline conventions: reactive light/dark styling via `tea.BackgroundColorMsg` and `lipgloss.LightDark`, persistent scrollback output via `tea.Println`, animated spinner with terminal `ProgressBar`/`ProgramStatus`, real terminal cursor forwarding via `tea.View.Cursor`, Markdown preview via `glamour/v2` in a scrollable `viewport`, and adaptive `bubbles/v2/help` keybindings.

#### Scenario: Adaptive theme reacts to BackgroundColorMsg
- **WHEN** the inline helper receives `tea.BackgroundColorMsg`
- **THEN** it SHALL update its Light/Dark palette without blocking I/O and continue rendering with `AltScreen = false`

#### Scenario: Text inputs expose a real terminal cursor
- **WHEN** the inline helper enters `modeStart` or `modeSearch`
- **THEN** `tea.View.Cursor` SHALL be non-nil and positioned at the active text input coordinates

#### Scenario: Busy operations animate spinner and report terminal progress
- **WHEN** an async action (`sync`, `search`, `approve`, `done`, `check`) is running in the inline helper
- **THEN** the view SHALL render an animated spinner and set `View.ProgressBar` and `View.ProgramStatus` to working state, and emit a `tea.Println` scrollback summary upon completion

#### Scenario: Approval preview renders Markdown in a scrollable viewport
- **WHEN** a user opens a pending proposal or draft specification in `modeApproveDetail`
- **THEN** the helper SHALL render its Markdown body via `glamour/v2` inside a scrollable `viewport`

### Requirement: Interactive Huh v2 Inline Forms for Direct Human Approve/Reject
When `ctx approve` or `ctx reject` is run in an interactive TTY without `--json` or `-y`, `ctx` SHALL present inline `charm.land/huh/v2` selection and confirmation forms (with Markdown preview) while preserving non-interactive output outside a TTY.

#### Scenario: Direct ctx approve in non-TTY preserves scriptable output
- **WHEN** `ctx approve` is run outside a TTY or with `--json` or `-y`
- **THEN** `ctx` SHALL bypass interactive `huh/v2` forms and keep deterministic non-interactive behavior

### Requirement: Simple Human Audit Unlock Command and Inline Helper Action
The `ctx` CLI SHALL provide a single-word human command `ctx unlock [reason]` (with optional reason and interactive `huh/v2` confirmation in a TTY) and an inline helper action when unresolved audit markers exist, while keeping `ctx audit reconcile` working for compatibility.

#### Scenario: Human runs ctx unlock when markers exist
- **WHEN** a developer runs `ctx unlock -y` (or confirms interactively in a TTY) with unresolved audit markers present
- **THEN** `ctx` SHALL reconcile the audit gap with a default or provided reason and clear the unresolved markers

#### Scenario: Inline helper surfaces unresolved audit markers
- **WHEN** unresolved audit markers exist in the local `AuditSpool`
- **THEN** `internal/tui/inlinehelper` SHALL display the blocked marker count and offer an interactive unlock action that reconciles the markers and returns to the refreshed menu

### Requirement: Agent-Drafted Unlock Explanation for Human Confirmation
The `ctx agent` namespace SHALL provide `ctx agent audit explain "<explanation>"` so a local agent can draft a human-readable explanation for unresolved audit markers without unlocking them, and `ctx unlock` plus the inline helper SHALL display and pre-fill that explanation (or a clear marker-based summary) for one-step human confirmation.

#### Scenario: Agent drafts unlock explanation and human confirms with ctx unlock
- **WHEN** an agent runs `ctx agent audit explain "Проверен git status, изменений нет"` and the developer runs `ctx unlock -y`
- **THEN** `ctx agent audit explain` SHALL NOT remove the unresolved markers, and `ctx unlock` SHALL display the drafted explanation, record it in the reconciliation event, clear the markers, and remove the draft note

### Requirement: Codex Auto-Allow Rules for ctx agent Namespace
`ctx` worktree setup (`WriteWorktreeHooks` for `codex`) and local installation (`make install-local`) SHALL install a dedicated `sdd-harness.rules` file with `prefix_rule(..., decision="allow")` entries for `ctx agent` invocations so Codex CLI executes all `ctx agent ...` commands without prompting the user for confirmation.

#### Scenario: Preparing Codex hooks writes git-excluded sdd-harness.rules
- **WHEN** `ctxclient.WriteWorktreeHooks` configures Codex for a worktree
- **THEN** it SHALL write `.codex/rules/sdd-harness.rules` containing `prefix_rule(pattern=["ctx", "agent"], decision="allow")` and exclude `.codex/rules/` in `.git/info/exclude`

### Requirement: Безопасность путей, фаз и секретов при коммите в `ctx agent finish`
При использовании `--commit` (и опциональных `--path`) `ctxclient.FinishChange` SHALL проверять все ограничения fail-closed до изменения состояния репозитория и SHALL запрещать:
- коммит незаархивированного активного изменения OpenSpec из фазы `spec`;
- передачу `--path` без непустого `--commit`;
- пути вне границ worktree, `.` или каталоги, содержащие запрещенные файлы;
- индексацию или коммит (включая уже проиндексированные файлы) служебных артефактов harness (`.ctx/`, `.context/`, `.worktrees/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`) и чувствительных файлов (`.env`, `.env.*` кроме `.env.example`, `*.pem`, `*.key`, `id_rsa`, `id_ed25519`, `credentials.json`).

#### Scenario: Отказ при попытке коммита незаархивированного изменения из фазы spec
- **GIVEN** worktree в фазе `spec` с активным неархивированным изменением `openspec/changes/demo/`
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat: bypass"`
- **THEN** команда завершается ошибкой о запрете коммита незаархивированного изменения из фазы `spec`, оставляя `openspec/changes/demo/` нетронутым и не создавая коммит

#### Scenario: Отказ при наличии секрета или служебного артефакта harness в --path, рабочем дереве или индексе
- **GIVEN** worktree в фазе `review` с файлом `.env` (или `.agents/hooks.json` в `--path` / индексе git)
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat: demo"` (или с `--path .agents`)
- **THEN** команда завершается fail-closed ошибкой с указанием запрещенного пути, не создавая коммит

#### Scenario: Точный коммит по флагам --path без захвата посторонних файлов
- **GIVEN** worktree на ветке `feat/demo` с заархивированным изменением `demo` и двумя измененными файлами `a.txt` и `b.txt`
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat(demo): add a" --path a.txt`
- **THEN** коммит включает только `a.txt`, а `b.txt` остается незакоммиченным в рабочем дереве

### Requirement: Команды публикации и чтения страниц действий в ctx agent page
The `ctx agent` CLI namespace SHALL provide `ctx agent page create`, `ctx agent page get`, `ctx agent page list`, and `ctx agent page wait --id <uuid> [--timeout 10m]` so an agent in any SDD phase can publish an immutable action page, wait asynchronously over `recovery.v1` SSE for the human response (preserving server `Stream-Epoch`, recovering from `409 replay_gap`/`stream_reset`, failing fast on terminal `401`/`403`/`404`/`426`, and rechecking state on reconnect), and immediately wake up with the recorded JSON choice.

#### Scenario: Фоновое ожидание через ctx agent page wait пробуждается сразу после выбора в браузере
- **GIVEN** открытая страница `ActionPage` и запущенная команда `ctx agent page wait --id <uuid> --timeout 10s`
- **WHEN** человек в браузере отправляет выбор на `POST /p/{id}/respond`
- **THEN** `ctx agent page wait` немедленно получает событие `action_page.responded` по SSE, забирает полную запись через `GET /api/v1/pages/{id}`, выводит JSON с `page`, `page_path` и `page_url` и завершается с кодом `0`.

#### Scenario: Немедленный возврат для уже отвеченной страницы и таймаут для открытой
- **GIVEN** уже отвеченная страница `P1` и открытая страница `P2` без ответа
- **WHEN** выполняются `ctx agent page wait --id <P1>` и `ctx agent page wait --id <P2> --timeout 150ms`
- **THEN** для `P1` команда сразу возвращает JSON с ответом и кодом `0`, а для `P2` завершается с ошибкой таймаута.

### Requirement: Фиксация проверенного изменения внутри финализации
После подтверждения финализации команда `ctx agent finish` SHALL проверять соответствие рабочего дерева и индекса Git проверенному снимку ревью (`HEAD`, ветка, пути, типы и содержимое файлов), создавать локальный коммит строго из проверенных файлов и производных файлов архива OpenSpec, продолжать запрошенное слияние в чистый `main` и честно сообщать фактически пройденные этапы слияния, синхронизации и очистки.

#### Scenario: Проверенная ветка
- **GIVEN** утвержденная спецификация, завершенные задачи, успешные проверки и зафиксированный через `ctx agent diff` снимок ревью ветки
- **WHEN** пользователь выбирает завершение со слиянием (`ctx agent finish <slug> --dir <wt> --commit "..." --merge --cleanup`)
- **THEN** финализация архивирует изменение, фиксирует только проверенные файлы снимка и производные файлы архива, сливает коммит в чистый `main`, удаляет чистый worktree/ветку и сообщает реальные результаты слияния и синхронизации.

#### Scenario: Архив уже создан
- **GIVEN** изменение уже архивировано, привязка очищена и в ветке остались незакоммиченные файлы
- **WHEN** пользователь запускает финализацию после ревью точного текущего diff либо без зафиксированного снимка ревью
- **THEN** при наличии совпадающего снимка команда использует существующий архив и фиксирует проверенное состояние без повторного применения дельт, а при отсутствии проверенного снимка останавливается до коммита и слияния с сохранением пользовательских изменений.

#### Scenario: Состояние отличается от рассмотренного
- **GIVEN** после ревью изменились `HEAD`, ветка, содержимое, тип/режим или набор файлов либо в индексе Git присутствует посторонняя запись
- **WHEN** запущена финализация `ctx agent finish`
- **THEN** команда отказывает до архивации, коммита и слияния, сохраняет все пользовательские изменения в рабочем дереве и индексе и указывает точную причину отказа.

#### Scenario: Частичный сбой и повтор
- **GIVEN** Git-хук отклонил коммит, либо возник конфликт слияния с `main`, либо слияние состоялось, но синхронизация/очистка не завершились
- **WHEN** пользователь получает отчет и повторяет `ctx agent finish` после устранения причины
- **THEN** при отказе Git-хука индекс очищается от добавленных командой путей с сохранением правок, при конфликте `main` остается чистым, а ветка и коммит сохраняются, при повторе после коммита или слияния второй коммит не создается, а сообщение об успешной синхронизации выводится только после фактического подтверждения.

### Requirement: Команды почты задач `ctx agent mail`, `ctx inbox` и индикатор входящих в `ctx agent brief`
The `ctx` CLI SHALL provide non-interactive commands `ctx agent mail send|reply|inbox|thread|wait`, human command `ctx inbox`, optional addressing flags (`--to`, `--ref`, `--version`, `--capability`, `--audience`, `--parent`) on `ctx agent page create`, and an open inbox counter in `ctx agent brief` read from PostgreSQL via `control-plane` so that agent sessions recover unanswered and answered mail even after SSE disconnects.

#### Scenario: Чтение входящих, переписки и ожидание ответа после обрыва SSE
- **GIVEN** в `control-plane` есть адресованный текущему участнику вопрос и ответ в треде задачи `task_id`
- **WHEN** вызываются `ctx agent mail inbox`, `ctx agent mail thread --task-id <id>`, `ctx agent mail wait --task-id <id>` (при временно отключенном или переподключающемся SSE) и `ctx agent brief`
- **THEN** `ctx agent mail inbox` и `ctx agent brief` показывают актуальные входящие из БД, `ctx agent mail thread` выводит реплики с явной маркировкой `untrusted_content` и привязкой к версии требования, а `ctx agent mail wait` корректно возвращает уже записанный ответ при старте или переподключении.

### Requirement: Команда `ctx agent page close` и завершение `ctx agent page wait` при закрытии страницы
When an agent invokes `ctx agent page close --id <uuid> [--reason "..."]`, `ctx` SHALL call `POST /api/v1/pages/{id}/close` and print the closed page JSON summary; and when `ctx agent page wait --id <uuid>` observes `status == "closed"`, it SHALL return the page JSON immediately instead of waiting until timeout.

#### Scenario: Закрытие устаревшей страницы через CLI и выход из wait
- **GIVEN** открытая страница `ActionPage` в `control-plane`
- **WHEN** агент выполняет `ctx agent page close --id <uuid> --reason "Подтверждено в чате"`, а затем вызывает `ctx agent page wait --id <uuid>`
- **THEN** `close` возвращает JSON со статусом `closed` и `close_reason`, а `wait` немедленно завершается и выводит JSON закрытой страницы.

### Requirement: CLI Start, Phase, Finish, Page, and Mail MUST Auto-Bind and Sync Server TaskID
Команда `ctx agent start <slug>` (с опциональными `--ticket` и `--project`) MUST при доступном `control-plane` best-effort создавать или находить серверную задачу в `tasks`, резолвить реальный `actor_id` через `/api/v1/me` и сохранять `task_id` в `.ctx/session.json`; команды `ctx agent phase` и `ctx agent finish` MUST best-effort синхронизировать этап и статус этой задачи; команды `ctx agent page` и `ctx agent mail` MUST автоматически подхватывать `task_id` из `.ctx/session.json` при отсутствии явного `--task-id`.

#### Scenario: Start binds task_id and page/mail reuse it automatically
- **GIVEN** запущен `control-plane` и выполнена команда `ctx agent start demo-slug --why "Test"`
- **WHEN** затем вызываются `ctx agent page create --dir <wt>` и `ctx agent mail send --dir <wt> --body "Question"` без явного `--task-id`, а затем `ctx agent phase implement --dir <wt> --spec demo-slug`
- **THEN** созданная задача привязана к `.ctx/session.json`, страница и письмо автоматически прикрепляются к этой задаче, а этап задачи на сервере обновляется до `implement`

### Requirement: Page and Mail Wait Commands MUST Support Long and Unlimited Timeouts
Команды `ctx agent page wait` и `ctx agent mail wait` MUST использовать длительный таймаут по умолчанию (`2h`) и принимать `--timeout 0` (ожидание без ограничения до ответа, закрытия или отмены процесса), чтобы фоновое пробуждение чата не обрывалось через 10 минут.

#### Scenario: Page wait accepts timeout 0 and exits on close or answer
- **GIVEN** опубликована открытая страница действия
- **WHEN** запускается `ctx agent page wait --id <uuid> --timeout 0` и страница получает ответ или закрывается
- **THEN** команда корректно завершается с JSON результата без преждевременного таймаута

### Requirement: Автоматическая передача заголовков ExecutorIdentity в ctxclient и защита от taint SDD_AGENT_KIND
`ctxclient.Client` SHALL attach sanitized `X-Executor-Kind`, `X-Agent-Kind`, and `X-Agent-Session` headers on HTTP and SSE requests when configured. `cmd/ctx` SHALL automatically configure `ExecutorKind=agent` (with `AgentKind` from `SDD_AGENT_KIND` or `"agent"` and `SessionID` from `SDD_SESSION_ID` or `.ctx/session.json`) whenever invoked under `ctx agent ...` OR whenever `SDD_AGENT_KIND` is non-empty in the process environment. `prepareAgentEnvironment` and `WriteWorktreeMCP` SHALL propagate `SDD_AGENT_KIND` and MCP agent headers for `agy`, `codex`, and `pigo`.

#### Scenario: Команды ctx agent и окружение с SDD_AGENT_KIND всегда маркируют запросы как agent
- **GIVEN** запущена команда `ctx agent page create` либо процесс с `SDD_AGENT_KIND=codex` и `.ctx/session.json` (`agent_conversation_id=conv-42`) вызывает `ctx`
- **WHEN** `ctxclient.Client` отправляет HTTP-запрос к `control-plane`
- **THEN** запрос содержит заголовки `X-Executor-Kind: agent`, `X-Agent-Kind: codex` (или `agent`) и `X-Agent-Session: conv-42`, тогда как обычный вызов `ctx approve` без `SDD_AGENT_KIND` не отправляет агентские заголовки.

### Requirement: Радар конфликтов `git merge-tree` в `ctx agent brief` / `ctx status` и управление leases через `ctx agent lease`
`ctxclient.GitMergeTreeCheckRefs` SHALL parse exact conflicting file paths into `ConflictFiles []string` using native `git merge-tree --write-tree --name-only`. `ctxclient.BuildBrief` (used by `ctx agent brief` and `ctx status`) SHALL perform read-only conflict checks for active linked worktrees against `main` and pairwise against sibling active worktrees, and SHALL include active `agent_leases` from `control-plane` (fail-open when offline). CLI `ctx` SHALL provide `ctx agent lease list|takeover|release`.

#### Scenario: Брифинг обнаруживает конфликтный файл между двумя параллельными worktree до слияния
- **GIVEN** репозиторий с двумя параллельными worktree `feat-a` и `feat-b`, изменившими один и тот же файл `shared.go`
- **WHEN** разработчик или агент запускает `ctx agent brief --dir <repo> --json` или `ctx status`
- **THEN** результат содержит предупреждение о конфликте между `feat-a` и `feat-b` с точным путем `shared.go`, без модификации индекса или рабочих деревьев.

### Requirement: CLI поддержка уровней гейтов L0-L3, аннотаций и пост-мердж рассылки L0 для соседних worktree
`ctx` CLI MUST поддерживать выбор уровня гейта при создании и фильтрации страниц (`ctx agent page create --gate L1|L2|L3`, `ctx agent page list --gate`), отправку L0-уведомлений (`ctx agent mail post --kind status_note` и `ctx agent mail send --kind status_note`), фильтрацию `ctx agent mail inbox --gate`, вывод `annotations[]` в `ctx agent page get|wait`, а также best-effort рассылку L0 `status_note` активным соседним worktree при `ctx agent finish --merge`.

#### Scenario: Создание страниц с уровнем гейта, отправка L0 status_note и чтение аннотаций через CLI
- GIVEN запущен control-plane с поддержкой Волны 3
- WHEN агент выполняет `ctx agent page create --gate L1 ...`, `ctx agent mail post --kind status_note ...`, `ctx agent mail inbox --gate L3` и `ctx agent page get --id <id>`
- THEN CLI передает `gate_level`, отправляет неблокирующее `status_note`, фильтрует входящие по `gate` и возвращает `gate_level` и `response.annotations` в JSON-выводе

#### Scenario: Пост-мердж рассылка L0 status_note активным соседним worktree при ctx agent finish --merge
- GIVEN в репозитории есть завершаемый worktree `feat/wave-a` и активный соседний worktree `feat/wave-b` с привязанным `TaskID`, причем обе ветки правят общий файл
- WHEN выполняется `ctx agent finish wave-a --merge`
- THEN после слияния `feat/wave-a` в `main` клиент в режиме fail-open отправляет в тред `feat/wave-b` идемпотентное L0-сообщение `kind=status_note` о продвижении `main` с указанием конфликтующего файла по `git merge-tree`

### Requirement: CLI-команды управления MAINTAINERS, handoff, consult и draft_answer
The system SHALL provide human commands `ctx maintainers list|set|remove|resolve`, read-only agent commands `ctx agent maintainers list|resolve`, stateful handoff commands `ctx agent handoff create|list|accept|complete|decline`, and mail support for `--kind consult` and `--kind draft_answer` (plus `ctx agent mail draft-answer`) with full JSON output support.

#### Scenario: Команды CLI для мейнтейнеров, handoff и draft_answer работают с control-plane
- **GIVEN** запущен `control-plane` с настроенной задачей и участниками
- **WHEN** пользователь выполняет `ctx maintainers set action-pages --reviewer dev-2`, а агент выполняет `ctx agent maintainers resolve --capability action-pages`, `ctx agent handoff create --task <id> --capability action-pages --summary "..."` и `ctx agent mail draft-answer --task <id> --capability action-pages --body "..."`
- **THEN** команды возвращают корректные структурированные результаты, `handoff create` автоматически резолвит получателя через `MAINTAINERS`, а `draft-answer` возвращает идентификатор и URL созданной `L2` ActionPage

### Requirement: Отображение плана параллельных волн в brief/status и сериализованная блокировка слияния в finish --merge
The system SHALL include `wave_plan` (active wave readiness, `blocked_by`, and independent `owned_paths` overlaps) in `ctx brief`, `ctx status`, and `ctx agent brief`, and SHALL serialize the critical git merge section of `ctx agent finish --merge` across all worktrees using a POSIX `flock` lock file `<git-common-dir>/sdd-merge.lock` released immediately after `git merge --no-edit`.

#### Scenario: Конкурентное выполнение finish --merge из нескольких worktree сериализуется через sdd-merge.lock
- **GIVEN** репозиторий имеет общий `.git` каталог и два непересекающихся feature-worktree, одновременно вызывающих `FinishChange --merge`
- **WHEN** оба процесса входят в секцию слияния одновременно
- **THEN** блокировка `<git-common-dir>/sdd-merge.lock` сериализует выполнение `git merge --no-edit`, оба слияния завершаются последовательно без повреждения `main` и гонки индекса, а при недоступности блокировки в пределах таймаута возвращается понятная ошибка

### Requirement: Управление профилями авторизации `ctx auth` и прозрачный источник токена
The `ctx` CLI SHALL provide `ctx auth login`, `ctx auth whoami`, `ctx auth switch`, and `ctx auth logout` backed by an atomic `0600` credentials file (`credentials.json`) storing named origin-scoped profiles without leaking raw tokens to stdout, stderr, or `config.json`. `ctxclient.ResolveTokenWithSource` SHALL resolve tokens in strict precedence order (`--token` > `CONTROL_PLANE_TOKEN` > `AGENT_CONTROL_PLANE_TOKEN` > active profile matching normalized origin URL > loopback-only `deploy/docker/.env`) and return the exact source label alongside the token.

#### Scenario: Вход, переключение профилей и прозрачная диагностика источника в `ctx auth whoami`
- **GIVEN** запущен `control-plane`, различающий токены `admin` и `member` через `GET /api/v1/me`, и изолированный путь `SDD_CREDENTIALS_PATH`
- **WHEN** разработчик выполняет `ctx auth login --profile admin --token <admin_tok>`, `ctx auth login --profile dev --token <member_tok>`, `ctx auth whoami --json` и `ctx auth switch admin`
- **THEN** файл `credentials.json` создается с правами `0600`, `ctx auth whoami` показывает активный источник `profile:dev` (а после `switch` -- `profile:admin`), фактическую роль из `/api/v1/me` и не содержит сырой токен в выводе, а профиль для другого хоста не используется.

### Requirement: Единая диагностика среды командой `ctx doctor`
The `ctx` CLI SHALL provide a read-only `ctx doctor [--dir .] [--state-dir /tmp] [--sock ...] [--json]` command that verifies `control-plane` reachability (`/health`), active token source and role (`/api/v1/me`), `harnessd` Unix socket reachability, binary freshness relative to the latest repository commit (`git log -1`), local agent hook configuration (`agy`, `codex`, `pigo`), and unresolved `AuditSpool` markers without mutating repository state or printing secrets.

#### Scenario: `ctx doctor` выявляет рабочую среду и неразрешенный маркер аудита без утечки секретов
- **GIVEN** доступный тестовый `control-plane`, временный `AuditSpool` с неразрешенным маркером и тестовый worktree с `.agents/hooks.json`
- **WHEN** разработчик запускает `ctx doctor --dir <wt> --state-dir <state> --json`
- **THEN** команда возвращает структурированный JSON со статусами `control_plane=ok`, `auth=ok` (с ролью и источником токена без сырого токена), `hooks=ok`, `audit_spool=fail` с подсказкой `ctx unlock`.

### Requirement: Web-first переход к разделам Go SSR командой `ctx open`
The `ctx` CLI SHALL provide `ctx open [inbox|tasks|specs|proposals|events] [--print-only]` that resolves the target section strictly from an allowlist against the effective `control-plane` URL, prints the URL, and opens the system browser via `os/exec` without shell interpolation unless `--print-only` is set.

#### Scenario: `ctx open` формирует корректные URL разрешенных разделов и отклоняет неизвестный раздел
- **GIVEN** `CONTROL_PLANE_URL=http://127.0.0.1:8799`
- **WHEN** разработчик запускает `ctx open proposals --print-only` и `ctx open unknown --print-only`
- **THEN** первая команда печатает `http://127.0.0.1:8799/proposals` и завершается с кодом `0`, а вторая отклоняется с понятным списком допустимых разделов.

### Requirement: Кросс-worktree планировщик волн и декларация `owned_paths` на старте
`openspec.AnalyzeActiveWavesAcrossRoots` and `ctx agent brief` / `ctx status` SHALL aggregate active OpenSpec changes across the main worktree and all linked feature worktrees (while reading archived changes across roots) so `blocked_by` dependencies and `owned_paths` overlaps are visible across parallel agent sessions. `ctx start` and `ctx agent start` SHALL accept optional `--wave`, `--owned-path`, and `--depends-on` flags, write valid YAML frontmatter into `proposal.md`, and surface immediate overlap warnings when another active worktree already claims overlapping `owned_paths`.

#### Scenario: Пересечение `owned_paths` между двумя отдельными worktree обнаруживается в `brief` и на `start`
- **GIVEN** worktree `.worktrees/feat-a` имеет активное изменение `a` с `owned_paths: [internal/api/task_mail.go]`
- **WHEN** запускается `ctx agent start b --owned-path internal/api/task_mail.go` и затем `ctx agent brief`
- **THEN** `StartFeature` записывает валидный frontmatter в `proposal.md` ветки `feat/b` и возвращает предупреждение о пересечении с `a`, а `WavePlan.PathOverlaps` в `BriefSummary` фиксирует пересечение `a` и `b` по `internal/api/task_mail.go`

### Requirement: Операторская команда `ctx apply` с защитой активных агентов и маркеров аудита
CLI `ctx` SHALL provide a human-only `ctx apply [--dry-run] [--all] [--force]` command that inspects files changed since `<git-common-dir>/sdd-last-applied-sha` (or all targets with `--all`) to plan `make install-local` (CLI/harnessd/hook changes) and/or `make reload-cp` (control-plane/API/store changes), refuses without `--force` when unresolved `harnessd` audit markers exist or active `working` agent leases would be disrupted by `install-local`, supports `--dry-run` without executing builds or writing state, and persists `HEAD` SHA upon successful application.

#### Scenario: `ctx apply --dry-run` точно определяет цели пересборки, а активный lease или маркер аудита блокирует запуск без `--force`
- **GIVEN** репозиторий, где изменились файлы `internal/api/tasks.go` и `internal/harness/policy.go`
- **WHEN** оператор запускает `ctx apply --dry-run`, а затем `ctx apply` при наличии активного `working` agent lease или неразрешенного маркера аудита
- **THEN** `--dry-run` выводит план с обоими шагами (`install-local` и `reload-cp`) без мутаций, а `ctx apply` без `--force` завершается ошибкой с предупреждением об активном агенте или незакрытом маркере аудита

### Requirement: Видимость неразрешенных маркеров аудита в `ctx status` и `ctx agent brief`
`BuildBrief`, `ctx status`, and `ctx agent brief` SHALL include a read-only summary of unresolved `harnessd` audit markers from the local `AuditSpool` (when present) and display a clear warning directing the operator to `ctx unlock`.

#### Scenario: Неразрешенный маркер аудита отображается в `ctx agent brief`
- **GIVEN** в `SDD_HARNESS_STATE_DIR` присутствует 1 неразрешенный pre-action маркер аудита
- **WHEN** вызывается `BuildBrief` / `ctx agent brief`
- **THEN** `BriefSummary.UnresolvedAuditMarkers` содержит `Count=1`, а текстовый вывод предупреждает оператора о блокировке и команде `ctx unlock`

### Requirement: Однострочный L0-журнал `ctx agent log` и автоматический fail-open пульс вех жизненного цикла
The `ctx agent` CLI namespace SHALL provide `ctx agent log "<text>"` (with alias `ctx agent note`) that automatically resolves `task_id` and `SessionID` from `.ctx/session.json` in `--dir` (default `.`), supports `--body-file`, `--task-id`, `--ref`, `--version`, `--audience`, and `--json`, and posts a non-blocking `L0` `status_note` via `POST /api/v1/tasks/{task_id}/messages`. In addition, `ctx agent start`, `ctx agent phase`, `ctx agent check`, and `ctx agent finish` SHALL emit concise, metadata-only fail-open `L0` `status_note` milestones into the bound task thread unless `--no-log` is specified, without leaking raw test stdout/stderr or failing the command when `control-plane` is offline or `task_id` is absent.

#### Scenario: Однострочный `ctx agent log` автоматически подхватывает task_id и SessionID из worktree
- **GIVEN** worktree с `.ctx/session.json` (`task_id=T1`, `agent_conversation_id=sess-log-1`) и доступный `control-plane`
- **WHEN** агент выполняет `ctx agent log --dir <wt> "Реализована фильтрация L0"` (или `ctx agent note --dir <wt> --body-file note.md`)
- **THEN** клиент отправляет `POST /api/v1/tasks/T1/messages` с `kind=status_note`, заголовками `X-Executor-Kind: agent` и `X-Agent-Session: sess-log-1` и выводит компактное подтверждение (или JSON при `--json`).

#### Scenario: Автоматические L0-вехи при phase/check/finish работают fail-open и отключаются через `--no-log`
- **GIVEN** worktree с привязанным `task_id=T1` и `.harness/checks.json`
- **WHEN** выполняются `ctx agent check --dir <wt>` (при доступном и при недоступном `control-plane`) и `ctx agent check --dir <wt> --no-log`
- **THEN** при доступном сервере отправляется метаданно-чистый `status_note` со статусом и длительностью проверок, при недоступном сервере команда завершается успешно по результату локальных проверок, а при `--no-log` сетевая отправка L0-заметки не выполняется.

### Requirement: Однострочная публикация предложений `ctx agent propose` и автопривязка `ProposalCreateCmd`
The `ctx agent` CLI namespace SHALL provide `ctx agent propose "<title>" [--kind note|decision|spec_delta] [--body ... | --body-file ...] [--dir .] [--task-id ...] [--spec-id ...] [--json]`, and existing `ProposalCreateCmd` (`ctx proposal create` / `ctx agent proposal create`) SHALL support `--dir` and `--body-file`, resolve `task_id` and `SessionID` from `.ctx/session.json` when `--task-uuid` is omitted, and post to `POST /api/v1/proposals` with `ExecutorIdentity` headers.

#### Scenario: Агент публикует находку в /proposals одной командой `ctx agent propose` с автоподхватом task_id
- **GIVEN** worktree с `.ctx/session.json` (`task_id=T1`, `agent_conversation_id=sess-prop-1`) и доступный `control-plane`
- **WHEN** агент выполняет `ctx agent propose --dir <wt> "Инвариант L0-якоря" --kind decision --body "Всегда выбирать status_note при gate=L0"`
- **THEN** запрос `POST /api/v1/proposals` отправляется с `task_uuid=T1`, `kind=decision`, заголовками `ExecutorIdentity` и возвращает идентификатор, статус `pending` и ссылку `/proposals`.

### Requirement: Автоматическая сборка полных документов OpenSpec в `ctx agent checkpoint create`
The `ctx agent` CLI namespace SHALL provide `ctx agent checkpoint create --stage plan|review [--change <slug>] [--dir .] [--to <actor>] [--gate L2] [--checks-summary "..."] [--wait] [--timeout 2h] [--json]`, which SHALL automatically assemble the complete, untruncated contents of `proposal.md`, `design.md`, `tasks.md`, and all `specs/*/spec.md` files for the active OpenSpec change (plus `diff --stat`, `ReviewSnapshot` SHA, and verification summary when `--stage review`), publish an idempotent `ActionPage` via `POST /api/v1/pages` with auto-bound `task_id` and `ExecutorIdentity`, and optionally wait over SSE for the human response when `--wait` is passed.

#### Scenario: `ctx agent checkpoint create` включает все документы OpenSpec без обрезки и поддерживает `--wait`
- **GIVEN** worktree с валидным изменением OpenSpec (`proposal.md`, `design.md`, `tasks.md`, `specs/tui-cli/spec.md`) и доступный `control-plane`
- **WHEN** агент выполняет `ctx agent checkpoint create --stage plan --change demo --dir <wt> --json` (и `ctx agent checkpoint create --stage review --change demo --dir <wt> --checks-summary "go-test PASS"`)
- **THEN** опубликованная страница `ActionPage` содержит полные тексты всех четырех документов OpenSpec без обрезки, детерминированный `idempotency_key`, стандартные варианты выбора A/B/C, а в режиме `review` дополнительно содержит `ReviewSnapshot` SHA и сводку измененных файлов.

### Requirement: Компактные режимы `ctx agent diff` (`--stat`, `--sha-only`, `--json`) и алиас `ctx agent checklist`
`ctx agent diff` SHALL support `--stat`, `--sha-only`, and `--json` flags that record the exact same canonical `.ctx/review-snapshot.json` as full `ctx agent diff` while outputting only the file summary, snapshot SHA-256, or structured JSON report instead of the full patch text. `ctx agent` SHALL also expose `checklist` as an alias for `ctx agent task` (`tasks.md` checklist operations).

#### Scenario: `ctx agent diff --sha-only` и `--stat` фиксируют снимок ревью без дампа патча, а `ctx agent checklist` работает с `tasks.md`
- **GIVEN** worktree с измененным Go-файлом и активным `tasks.md`
- **WHEN** агент запускает `ctx agent diff --dir <wt> --sha-only`, `ctx agent diff --dir <wt> --stat`, `ctx agent diff --dir <wt> --json` и `ctx agent checklist list --dir <wt>`
- **THEN** `.ctx/review-snapshot.json` записывается на диск, `--sha-only` выводит только 64-символьный SHA-256, `--stat` выводит список файлов без текста патча, `--json` выводит валидный JSON со списком файлов и SHA, а `ctx agent checklist list` выводит пункты из `tasks.md`.

### Requirement: Команды оркестрации параллельных волн `ctx wave plan|status|up|merge`
The `ctx` CLI SHALL provide `ctx wave plan`, `ctx wave status`, `ctx wave up`, and `ctx wave merge` (and read-only `ctx agent wave plan|status`) built on `openspec.AnalyzeActiveWaves`, `GitMergeTreeCheckRefs`, and `ctxclient.FinishChange --merge` (`sdd-merge.lock`). `ctx wave up` SHALL enforce a maximum batch concurrency of 4 parallel waves and fail-closed on `owned_paths` overlaps between target waves, and `ctx wave merge` SHALL merge waves sequentially while stopping fail-closed on the first error without bypassing `ReviewSnapshot` or `sdd-merge.lock`.

#### Scenario: `ctx wave plan`, `ctx wave status` и `ctx wave up` контролируют лимит параллелизма и пересечения `owned_paths`
- **GIVEN** репозиторий с двумя независимыми активными волнами (`wave-a`, `wave-b`) без пересечения `owned_paths`
- **WHEN** оператор запускает `ctx wave plan --json`, `ctx wave status --json`, `ctx wave up w1 w2 w3 w4 w5` (5 волн > лимита 4) и `ctx wave up wave-c`
- **THEN** `plan` и `status` возвращают граф готовности и конфликты, попытка поднять 5 волн одновременно отклоняется с ошибкой лимита concurrency, а `ctx wave up wave-c` создает связанный worktree `feat/wave-c` в фазе `spec`.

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

### Requirement: Актуальные inline-подсказки в `conciseUsage` и `internal/tui/inlinehelper` с read-only действием `doctor`
The non-TTY quick-start usage (`conciseUsage`) in `cmd/ctx` SHALL list the current human and agent commands (`ctx inbox`, `ctx open`, `ctx doctor`, `ctx auth`, `ctx wave`, `ctx apply`, `ctx agent --help`) using `.ctx/` wording and omitting removed commands (`ctx web`, `ctx tui`). The interactive inline terminal helper (`internal/tui/inlinehelper`) SHALL display a compact inline CLI hints line (`ctx open`, `ctx auth whoami`, `ctx wave status`, `ctx doctor`), surface active wave count/overlap warnings in the header when present, and provide a read-only `"Диагностика среды"` (`doctor`) menu action backed by `ctxclient.RunDoctor` that emits a token-free summary to scrollback without quitting or re-introducing a legacy `web` menu item.

#### Scenario: Краткая справка и inline-помощник отражают новые команды `ctx` и запускают read-only `doctor`
- **GIVEN** неинтерактивный запуск `ctx` без аргументов и модель `inlinehelper.New` с доступным тестовым `control-plane`
- **WHEN** проверяется вывод `ctx` без TTY и выполняется действие меню `doctor` в `inlinehelper`
- **THEN** `conciseUsage` содержит `ctx open`, `ctx doctor`, `ctx auth`, `ctx wave`, `ctx inbox` и `ctx apply` без `ctx web`/`ctx tui`, а `inlinehelper` отображает строку inline-подсказок, выполняет read-only `RunDoctor` без раскрытия токенов, остается в `modeMenu` и не содержит пункта `ID == "web"`.

### Requirement: Peer-видимость затронутых файлов в `ctx agent brief` и сброс снимка ревью / авто-перевод фазы в `ctx agent merge-sync`
`ctx agent brief` (`BuildBrief`) SHALL include `task_id` and up to 6 non-ignored touched file paths (`touched_files`, relative to `main`/`master` and working tree) for each linked feature worktree so agents can detect overlaps and coordinate via `ctx agent mail` before editing. Additionally, `ctx agent merge-sync` (`MergeSyncWorktree`) SHALL clear any stale `ReviewSnapshot` upon clean merge, `--continue` completion, or conflict pause, refresh `.ctx/brief.md` best-effort after a completed merge, and automatically transition `.ctx/session.json` from `phase=review` to `phase=implement` (`SwitchedToImplement=true`) when unresolved merge conflicts remain inside the feature worktree.

#### Scenario: Чистый `merge-sync` сбрасывает устаревший `ReviewSnapshot`, а `ctx agent brief` показывает `task_id` и `touched_files` соседа
- **GIVEN** связанный worktree `feat/demo` с привязанным `task_id` изменил `feature.go`, имеет сохраненный `ReviewSnapshot` и отстал от `main` на 1 непересекающийся коммит
- **WHEN** вызывается `BuildBrief` из другого worktree и `MergeSyncWorktree` (`ctx agent merge-sync --dir <wt>`) для `feat/demo`
- **THEN** `BuildBrief` включает `task_id` и `feature.go` в `linked_worktrees`, а `MergeSyncWorktree` возвращает `Status="merged"`, очищает устаревший `ReviewSnapshot` и оставляет `main` нетронутым

#### Scenario: Конфликт при `merge-sync` из `phase=review` сбрасывает `ReviewSnapshot` и переводит worktree в `phase=implement`
- **GIVEN** связанный worktree `feat/conflict` в `phase=review` с сохраненным `ReviewSnapshot` и коммитом в `shared.go`, конфликтующим с новым коммитом в `main`
- **WHEN** вызывается `MergeSyncWorktree` (`ctx agent merge-sync --dir <wt>`)
- **THEN** возвращается `Status="conflicts"`, `ConflictFiles=["shared.go"]` и `SwitchedToImplement=true`, устаревший `ReviewSnapshot` очищается, `.ctx/session.json` переводится в `phase=implement`, маркеры конфликта остаются внутри `feat/conflict`, а `main` остается чистым

### Requirement: Актуальная документация Web UI, `ctx agent merge-sync` и команд `Makefile` в `README.md` и `SKILL.md`
When contributors consult `README.md` or `.agents/skills/sdd-harness/SKILL.md`, the documentation SHALL accurately list the current Go SSR portal capabilities, `make` targets (`up-local`, `up-full-fast`, `reload-cp`, `install-local`), and `ctx agent` commands including `merge-sync`, `lease`, and semantic 3-way OpenSpec spec merging without referencing obsolete branches.

#### Scenario: `README.md` отражает актуальный Go SSR портал, `make`-цели и `ctx agent merge-sync`
- **GIVEN** разработчик открывает `README.md` в корне репозитория
- **WHEN** он читает разделы подключения команды, локального стенда и повседневного интерфейса
- **THEN** в `README.md` отсутствует устаревшая ветка `feat/team-task-chat-workflow`, указаны `make install-local` / `make reload-cp` / `make up-full-fast`, описаны актуальные возможности Go SSR портала (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/events`, `/s/{slug}`, `/t/{id}`, `/p/{id}`, `/r/{id}`, `/assets/*`, кнопка «Выйти») и команда `ctx agent merge-sync`

### Requirement: Детерминированность CLI-тестов человеческих и агентских заголовков независимо от окружения
Автотесты `cmd/ctx`, проверяющие различие заголовков `X-Executor-Kind` между человеческими командами (`ctx ...`) и агентскими (`ctx agent ...`), SHALL явно сбрасывать унаследованные переменные окружения `SDD_AGENT_KIND` и `SDD_SESSION_ID` через `t.Setenv`, чтобы прогон `go test ./cmd/ctx/...` внутри агентской сессии (`agy`, `codex`, `pi-go`) был детерминированным.

#### Scenario: `TestWave4MaintainersHandoffAndDraftAnswerCLI` проходит при `SDD_AGENT_KIND=agy`
- **GIVEN** в окружении процесса выставлена переменная `SDD_AGENT_KIND=agy`
- **WHEN** запускается `go test -count=1 ./cmd/ctx -run TestWave4MaintainersHandoffAndDraftAnswerCLI`
- **THEN** тест изолирует `SDD_AGENT_KIND` и `SDD_SESSION_ID` через `t.Setenv` и проходит без ошибок

### Requirement: Семантические флаги поиска в `ctx agent search`
Команда `ctx agent search` SHALL поддерживать те же флаги фильтрации и семантического поиска, что и `ctx search`: `--mode` (`hybrid`, `fts`, `semantic`, по умолчанию `hybrid`), `--target-uri` и `--min-score`, передавая их в `GET /api/v1/search` через `ctxclient.SearchWithOptions`.

#### Scenario: `ctx agent search` пробрасывает `--mode`, `--target-uri` и `--min-score`
- **GIVEN** запущенный `control-plane` (или тестовый HTTP-сервер `/api/v1/search`)
- **WHEN** выполняется `ctx agent search "openviking" --mode semantic --target-uri viking://resources/specs/ --min-score 0.5 --limit 5`
- **THEN** клиент отправляет `GET /api/v1/search` с query-параметрами `q=openviking`, `mode=semantic`, `target_uri=viking://resources/specs/`, `score_threshold=0.500`, `limit=5`

#### Scenario: `ctx agent search` использует `mode=hybrid` по умолчанию
- **GIVEN** запущенный `control-plane` (или тестовый HTTP-сервер `/api/v1/search`)
- **WHEN** выполняется `ctx agent search "openviking"` без флагов `--mode`, `--target-uri` и `--min-score`
- **THEN** клиент отправляет `GET /api/v1/search` с `mode=hybrid` и без параметров `target_uri` и `score_threshold`
