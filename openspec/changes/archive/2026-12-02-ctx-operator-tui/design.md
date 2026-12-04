# Проектирование: Интерактивный операторский TUI полного жизненного цикла (`ctx tui`) на Charm v2

## 1. Архитектура и границы пакетов

TUI располагается в `internal/tui/` и использует общий выделенный пакет `internal/ctxclient/`, охватывающий REST/SSE для `control-plane`, нативные операции `git`, локальную генерацию каркаса OpenSpec и отслеживание задач, выполнение `.harness/checks.json` и настройку сессий агентов, благодаря чему одноразовые подкоманды `ctx` и `ctx tui` выполняют идентичную логику без дублирования:

```
cmd/ctx/main.go
  |-- CLI commands (status, sync, search, spec, proposal, worktree, chat, tui)
  v
internal/ctxclient/
  |-- client.go             # Типизированный HTTP-клиент для REST-эндпоинтов control-plane
  |-- sse.go                # Переподключаемый SSE-читатель на базе github.com/tmaxmax/go-sse
  |-- worktree.go           # git worktree list/prepare/remove, смена фазы .context/ и синхронизация дрейфа
  |-- git.go                # Нативные git status, diff, stage, commit, проверка конфликтов merge-tree
  |-- openspec_workflow.go  # Создание каркаса нового OpenSpec-изменения, парсинг и переключение чек-листа tasks.md
  |-- chat.go               # Автозапуск harnessd, запись git-excluded конфигов хуков, сборщик exec.Cmd
  v
internal/tui/
  |-- app.go                # Корневая tea.Model (v2), маршрутизатор вкладок, цикл SSE, композитинг canvas/layer
  |-- theme.go              # Адаптивная палитра Lip Gloss v2 в духе Crush/Glow (dark/light через BackgroundColorMsg)
  |-- markdown.go           # Детерминированный рендерер Markdown на Glamour v2 с синхронизацией темы и кэшированием по ширине
  |-- keymap.go             # Общие определения bubbles/v2 key.Binding и контекстная панель подсказок в футере
  |-- palette.go            # Плавающая палитра команд Ctrl+K поверх lipgloss.NewCanvas/NewLayer
  |-- modals.go             # Мастера Huh v2 и композитные оверлеи Lip Gloss v2 для подтверждения SHA-256 / форм / уведомлений
  |-- tab_workbench.go      # [1] Степпер конвейера SDD, чек-лист tasks.md, git status/diff/commit, быстрые действия
  |-- tab_specs.go          # [2] Локальный OpenSpec (scaffold/validate/archive) и удаленные Specs (approve/pin)
  |-- tab_proposals.go      # [3] Фильтр предложений, предпросмотр Glamour, мастер создания, admin approve/reject по SHA-256
  |-- tab_verify.go         # [4] Локальный раннер .harness/checks.json, Admissions, живые SSE-события, отредактированный Audit
  |-- tab_search.go         # [5] Поиск по контексту (query/zone/source + Glamour) и синхронизация/перепубликация источников
  |-- tab_worktrees.go      # [6] Таблица worktree, мастер подготовки, смена фазы, ExecProcess агента, очистка
```

Строгие гарантии изоляции:
- `cmd/harness-hook`, `internal/hookwire` и `internal/adapters/*` НИКОГДА не импортируют `internal/tui`, `internal/ctxclient` или какие-либо пакеты `charm.land/*`. `cmd/harness-hook/stdlib_guard_test.go` остается неизменным и зеленым.
- Все операции Git в `internal/ctxclient/worktree.go` и `internal/ctxclient/git.go` вызывают нативный бинарный файл `git` через `os/exec.Command("git", ...)` с явными срезами аргументов (без интерполяции в shell и без `go-git`).
- OpenViking остается внешним сервисом за `control-plane`; `ctx tui` никогда не обращается к OpenViking напрямую.

## 2. Зависимости Charm v2 (`charm.land`) и визуальное качество

Используется современная экосистема **Charm v2** на чистом Go из пространства `charm.land` в корневом `go.mod`:
- `charm.land/bubbletea/v2` -- среда выполнения с архитектурой Elm, рендерером Ultraviolet с поклеточным диффингом, декларативным `View() tea.View` (`AltScreen = true`, `MouseMode`), `tea.KeyPressMsg`, `tea.BackgroundColorMsg` и `tea.ExecProcess` для нативной передачи TTY агенту.
- `charm.land/lipgloss/v2` -- чистая детерминированная стилизация, панели со скругленными рамками, статусные бейджи, `lipgloss.NewLayer` + `lipgloss.NewCanvas` для плавающих модальных диалогов и палитры команд `Ctrl+K` без разрушения подлежащих панелей.
- `charm.land/bubbles/v2` -- `viewport`, `textinput`, `textarea`, `spinner`, `progress`, `help`, `key`.
- `charm.land/glamour/v2` -- детерминированный рендеринг Markdown (`glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(w))`, где `style` отслеживает темную/светлую тему из `tea.BackgroundColorMsg`) для спецификаций, предложений, `.context/brief.md` и фрагментов поиска.
- `charm.land/huh/v2` -- насыщенные интерактивные многопольные формы и мастера подтверждения (Scaffold OpenSpec Change, Prepare Worktree, Create Proposal, Git Commit, Reject Proposal with Reason, SHA-256 Confirm).

Принципы визуального дизайна (терминальная эргономика уровня Crush/Glow):
- **Адаптивная темная/светлая тема (`theme.go`):** реагирует на `tea.BackgroundColorMsg` (`IsDark()`), выбирая откалиброванные токены переднего плана/приглушенного текста/акцента/фона/рамок и соответствующую таблицу стилей Glamour (`"dark"` или `"light"`).
- **Четкая визуальная иерархия:** верхняя статусная строка с компактными индикаторами состояния (`CP`, `PG`, `OV`), бейджем счетчика живых SSE-событий, плашкой активного worktree/ветки/фазы и плашкой роли актора; аккуратные карточки со скругленными рамками (`lipgloss.RoundedBorder()`) и акцентной рамкой активной панели; структурированные пустые состояния с практическими подсказками; компактные контекстные подсказки клавиш в футере + бейдж палитры команд `Ctrl+K`.
- **Композитные оверлеи:** модальные окна, формы Huh v2, палитра команд (`Ctrl+K`) и справка `?` отрисовываются поверх активного рабочего пространства через `lipgloss.NewCanvas` / `lipgloss.NewLayer` с затемненными/оформленными рамками вместо резкой замены всего экрана.

## 3. Дополнения в API и хранилище `control-plane`

Для поддержки полноценного мониторинга и управления предложениями в `ctx tui` без обхода `control-plane` добавляются три операции Huma v2 и соответствующие методы `store.Repository` (реализованные как в `PGStore`, так и в `MemoryStore`):

### 3.1 Отклонение предложения (`POST /api/v1/proposals/{id}/reject`)
- **Аутентификация / RBAC:** требует аутентифицированного актора `admin` (не-администратор получает HTTP `403 Forbidden`; `viewer` блокируется существующим middleware для изменяющих запросов).
- **Тело запроса:**
  ```json
  {
    "expected_sha256": "<64-hex-sha256>",
    "reason": "Optional reviewer rationale"
  }
  ```
- **Поведение:**
  - Атомарно обновляет запись в `proposals` при условии `id = $1 AND status = 'pending' AND blob_sha256 = $2`, устанавливая `status = 'rejected'`, `reviewed_by = $actorID`, `reviewed_at = NOW()`.
  - Возвращает HTTP `404 Not Found`, если запись отсутствует, и HTTP `409 Conflict`, если предложение уже рассмотрено или SHA-256 не совпадает.
  - НЕ публикует ничего в `materials` и в OpenViking `viking://resources/team/`.
  - Добавляет событие `proposal.rejected` (`contracts.EventProposalRejected`) в таблицу `events` (записывая `proposal_id`, `sha256` и опциональную усеченную сводку без секретов и PII).
- **Влияние на схему БД:** не требуется (`proposals.status` уже допускает `'rejected'` в `00001_initial.sql`). Добавить `contracts.EventProposalRejected = "proposal.rejected"`.

### 3.2 Список admissions (`GET /api/v1/admissions`)
- **Аутентификация / RBAC:** любой аутентифицированный актор (`admin`, `member`, `viewer`).
- **Параметры запроса:** `spec_id` (опционально), `limit` (по умолчанию `50`, максимум `200`).
- **Ответ:** `{"admissions": [contracts.Admission]}`, отсортированный по `created_at DESC`.
- **Метод хранилища:** `ListAdmissions(ctx context.Context, specID string, limit int) ([]contracts.Admission, error)` (расширение существующего `ListAdmissionsBySpec`, при котором пустой `specID` возвращает последние admissions по всем спецификациям).

### 3.3 Список отредактированных событий аудита (`GET /api/v1/audit`)
- **Аутентификация / RBAC:** любой аутентифицированный актор (`admin`, `member`, `viewer`).
- **Параметры запроса:** `session_id` (опционально), `decision` (опционально: `allow`, `deny`, `block`, `warn`), `limit` (по умолчанию `100`, максимум `500`).
- **Ответ:** `{"events": [contracts.AuditEvent]}`, отсортированный по `occurred_at DESC`.
- **Граница безопасности:** возвращает только столбцы, хранящиеся в `audit_events` (`occurred_at`, `actor_id`, `agent_kind`, `session_id`, `phase`, `hook_event`, `tool_name`, `decision`, `reason`, `file_path`, `file_sha256`, `command_sha256`, `duration_ms`). Сырые промпты, входные данные инструментов, токены и PII никогда не сохраняются и не возвращаются.
- **Метод хранилища:** `ListAuditEvents(ctx context.Context, filter AuditFilter) ([]contracts.AuditEvent, error)`.

## 4. Сквозной жизненный цикл SDD-разработки в `ctx tui`

### 4.1 Компоновка экрана и навигационный каркас

```
+------------------------------------------------------------------------------+
| sdd-harness  * CP OK  * PG OK  * OV OK | SSE live #42 | wt:feat [implement] |
+------------------------------------------------------------------------------+
| [1] Workbench  [2] Specs  [3] Proposals  [4] Verify  [5] Search  [6] Worktree|
+------------------------------------------------------------------------------+
| Pipeline: (ok) Spec -> (ok) Approve -> (*) Implement -> ( ) Verify -> ...    |
+-----------------------------------+------------------------------------------+
| Master List / Tasks / Git Files   | Detail / Glamour Markdown / Diff / Logs  |
| (rounded border, active accent)   | (scrollable viewport, contextual actions)|
+-----------------------------------+------------------------------------------+
| Toast / Status Banner (auto-clearing or inline error)                        |
| 1-6 tabs | Tab pane | Ctrl+K commands | c agent | r refresh | ? help | q quit|
+------------------------------------------------------------------------------+
```

Правила адаптивного масштабирования:
- Ширина терминала >= 108 колонок: горизонтальное разделение на две панели (38% список / 62% область деталей).
- Ширина терминала < 108 колонок: вертикальное разделение (44% список / 56% детали) или развернутая панель деталей с переключением по `z` / `Tab`.
- Корректная отрисовка при минимальном размере до `60x18` без паник и выхода за границы срезов.

### 4.2 Повкладочный дизайн полного жизненного цикла

1. **`[1] Workbench` (центр сквозного конвейера SDD):**
   - Привязан к текущему выбранному worktree (по умолчанию `--repo` / cwd, если это worktree; переключается через `w` или вкладку `[6]`).
   - **Панель степпера конвейера:** вычисляет статус стадий в реальном времени по локальной валидации OpenSpec, статусу утверждения/дрейфа закрепленной спецификации, фазе в `.context/session.json`, доле выполнения `tasks.md`, состоянию `.harness/checks.json` / последнего admission и чистоте git:
     `Spec` -> `Approve` -> `Implement` -> `Verify` -> `Review` -> `Archive`.
   - **Контекстные действия следующего шага:**
     - `p`: **Переключить SDD-фазу worktree** (`spec` / `implement` / `review`) через селектор Huh v2 с обновлением `.context/session.json` и повторной материализацией `.context/brief.md` через `harness.MaterializeContext` (также доступно через вспомогательную команду `ctx worktree phase` в `ctxclient`).
     - `d`: **Синхронизировать контекст / устранить дрейф** -- загружает последнюю версию закрепленной спецификации из `control-plane` (при наличии сети), обновляет `spec_sha256` / `spec_approved` / `spec_drifted = false` и повторно материализует `.context/{brief.md,spec.md}`.
     - `c`: **Запустить агента (`agy`, `codex`, `pigo`)** внутри активного worktree через `tea.ExecProcess`.
     - `t`: **Выполнить проверки `.harness/checks.json`** асинхронно и показать сводку pass/fail.
     - `g`: **Мастер коммита Git** (форма Huh v2: переключатель stage-all + сообщение коммита -> нативные `git add` + `git commit`).
     - `m`: **Предпросмотр конфликтов слияния** через нативный `git merge-tree --write-tree <base> HEAD` (только чтение, никогда не изменяет рабочее дерево).
   - **Подпанели (`[` / `]`):**
     - **Tasks (`tasks.md`):** автоматически находит `tasks.md` активного изменения OpenSpec, показывает прогресс-бар `bubbles/v2` (`done / total`), отображает интерактивный чек-лист, где `Space` переключает `- [ ]` / `- [x]` непосредственно в `tasks.md` (когда это разрешено фазой или после локального подтверждения оператора), а правая панель показывает предпросмотр `design.md` / `proposal.md` изменения через Glamour v2.
     - **Git Status & Diff:** левая панель перечисляет измененные файлы из `git status --porcelain=v1`; правая панель отрисовывает подсвеченный `git diff` (или предпросмотр неотслеживаемого файла) для выбранного файла в прокручиваемом viewport.

2. **`[2] Specs` (локальное создание OpenSpec и удаленные спецификации):**
   - Подрежимы переключаются клавишей `m`: **Local OpenSpec** и **Remote Specs**.
   - **Local OpenSpec:**
     - Выводит список активных изменений в `<active-worktree>/openspec/changes/` с количеством файлов и бейджем валидации.
     - Правая панель отрисовывает `proposal.md`, `design.md`, `tasks.md` или дельта-`spec.md` выбранного изменения с помощью Glamour v2 (переключение документа клавишами `[` / `]`).
     - `n`: **Создать каркас нового OpenSpec-изменения** (мастер Huh v2: slug изменения, имя capability, заголовок/обоснование), создающий валидный скелет `openspec/changes/<slug>/{proposal.md,design.md,tasks.md,specs/<capability>/spec.md}`, который проходит `openspec.ValidateChange`.
     - `v`: запускает `openspec.ValidateChange` / `openspec.ValidateAllActive` и отображает структурированную диагностику `[]openspec.Issue` или зеленый статус `OK`.
     - `x`: запрашивает подтверждение и запускает `openspec.ArchiveChange(worktreeRoot, changeName)` после прохождения валидации, перенося изменение в `openspec/changes/archive/` и сливая дельта-спецификации в `openspec/specs/`.
   - **Remote Specs (`control-plane`):**
     - Левая панель: `GET /api/v1/specs` (`slug`, `status`, `rev`, короткий `current_sha256`, бейдж дрейфа).
     - Правая панель: тело Markdown через Glamour v2 (`GET /api/v1/specs/{slug}`), полный SHA-256 и метаданные утверждения.
     - `A`: **Модальное окно утверждения по SHA-256** (только `admin`), отображающее `slug`, `revision` и полный `current_sha256`; вызывает `POST /api/v1/specs/{slug}/approve` с автоматической перезагрузкой при `409 Conflict`.
     - `P`: **Закрепить спецификацию за активным worktree** -- привязывает выбранную удаленную спецификацию в `.context/session.json` и повторно материализует `.context/{brief.md,spec.md}`.

3. **`[3] Proposals` (управление командным контекстом):**
   - Клавиша `f` циклически переключает фильтр статусов `pending` -> `approved` -> `rejected` -> `all`.
   - Левая панель: таблица предложений (`kind`, `title`, `author_actor_id`, `status`, короткий `blob_sha256`, `created_at`).
   - Правая панель: очищенное тело Markdown `body_text` в рендеринге Glamour v2, `spec_id`, полный `blob_sha256`, метаданные ревью.
   - `n`: **Мастер создания предложения** (форма Huh v2 для `member`/`admin`: тип `decision` / `note` / `spec_delta`, заголовок, тело Markdown, автоматически подставленный `spec_id` из активного worktree), вызывающий `POST /api/v1/proposals`. Аккуратно отображает отклонение сканером секретов с HTTP `422` без потери текста черновика.
   - `A` (`admin` + `pending`): **Модальное окно утверждения предложения**, отображающее полный `blob_sha256` и `viking://resources/team/decisions/<id>.md`; отправляет `POST /api/v1/proposals/{id}/approve`.
   - `X` (`admin` + `pending`): **Модальное окно отклонения предложения** с опциональным полем причины и полным `blob_sha256`; отправляет `POST /api/v1/proposals/{id}/reject`.

4. **`[4] Verify & Live` (проверки, Admissions, SSE, отредактированный аудит):**
   - Подпредставления переключаются клавишами `[` / `]`:
     - **Checks (`.harness/checks.json`):** загружает `harness.LoadChecksPlan(activeWorktree)`, перечисляет шаги (`name`, `command`, `timeout`), запускает все шаги (`t`) или выбранный шаг (`Enter`) через `harness.RunChecks` в фоновой горутине со спиннером, отображает бейджи pass/fail, длительности, коды возврата и прокручиваемый вывод, а также опциональное действие `Record Admission` (`R`, в онлайне для не-`viewer`), отправляющее `POST /api/v1/admissions` с привязкой к текущему git `HEAD` SHA и SHA закрепленной спецификации.
     - **Admissions:** таблица из `GET /api/v1/admissions` со столбцами `created_at`, `repo@branch`, коротким `commit_sha`, `spec_sha256`, бейджем `PASS`/`FAIL`; панель деталей перечисляет каждый `CheckResult`.
     - **Live Events (SSE):** кольцевой буфер (максимум 500 событий), инициализируемый из `GET /api/v1/events?since=0` и обновляемый в реальном времени через `go-sse` с `Last-Event-ID` и экспоненциальной задержкой (1s -> 2s -> 4s -> 15s). Запускает целевые обновления (`spec.updated` -> Specs + дрейф worktree; `proposal.created`/`proposal.rejected` -> Proposals; `context.updated` -> Proposals + Sources; `admission.recorded` -> Admissions).
     - **Redacted Audit:** таблица из `GET /api/v1/audit` с фильтром по решениям (`a`: all / deny / block / allow), отображающая только хеши, пути, события хуков, имена инструментов, решения и причины.

5. **`[5] Search & Sync` (поиск по контексту и источники):**
   - Строка поиска фокусируется по `/`, переключение зоны по `z` (`all`, `confirmed`, `team`), `Enter` выполняет `GET /api/v1/search`; правая панель отрисовывает фрагмент через Glamour + происхождение (`viking_uri`, `source_version`, `blob_sha256`).
   - Подпредставление источников (`s`): выводит список из `GET /api/v1/sources` (`name`, `kind`, `enabled`, `last_synced_at`, `last_error`); действия `S` для синхронизации выбранного источника, `Shift+A` для синхронизации всех включенных источников, `R` для подтверждаемой повторной публикации в OpenViking (`republish_openviking: true`). Недоступно для `viewer`.

6. **`[6] Worktrees` (жизненный цикл worktree и передача управления агенту):**
   - Обнаруживает worktree через `git -C <repo> worktree list --porcelain`, обогащает данными `.context/session.json`, проверкой дрейфа `.context/brief.md`, количеством измененных файлов из `git status` и проверкой работоспособности Unix-сокета `harnessd`.
   - `Enter`: устанавливает выбранный worktree в качестве активного контекста Workbench и переходит на `[1] Workbench`.
   - `n`: **Мастер подготовки worktree** (форма Huh v2: имя ветки, базовая ссылка по умолчанию `HEAD`, фаза `spec`/`implement`/`review`, опциональный slug удаленной спецификации, целевой родительский каталог), запускающий `ctxclient.PrepareWorktree`.
   - `p`: **Переключить фазу** (`spec` / `implement` / `review`) для выбранного worktree.
   - `c`: **Модальное окно запуска агента** (`agy`, `codex`, `pigo`, по умолчанию `--agent`): убеждается, что `harnessd` запущен, записывает исключенную из git конфигурацию хуков worktree, передает управление терминалом через `tea.ExecProcess(cmd, onAgentExitMsg)` и восстанавливает + обновляет состояние TUI после выхода.
   - `D`: **Безопасное удаление worktree** (`git worktree remove <path>`): сначала проверяет `git status --porcelain`; блокирует удаление основного worktree или грязных worktree без явного подтверждения пользователя, предотвращая случайную потерю данных.

### 4.3 Глобальная палитра команд (`Ctrl+K`)

Нажатие `Ctrl+K` с любой вкладки открывает плавающую композитную палитру команд на Lip Gloss v2 с нечетким поиском, перечисляющую действия жизненного цикла (например, `Scaffold OpenSpec Change`, `Validate OpenSpec`, `Archive OpenSpec Change`, `Switch Worktree Phase`, `Sync Spec Drift (.context)`, `Launch Agent (agy/codex/pigo)`, `Run Verification Checks`, `Git Commit Changes`, `Preview Merge Conflicts`, `Create Team Proposal`, `Approve Selected Spec`, `Prepare New Worktree`, `Sync Sources`, `Reconnect Control-Plane`), которая фильтруется по мере ввода оператора и выполняет выбранное действие по `Enter`.

### 4.4 Безопасность, RBAC и обработка сбоев

- **Отсутствие утечек секретов:** bearer-токен хранится только в памяти для HTTP-заголовков и окружения дочерних процессов `ctx chat`/`harnessd` и никогда не выводится в заголовке TUI, модальных окнах, логах или баннерах ошибок.
- **Осведомленность о RBAC:** при запуске вызывается `GET /api/v1/me`. Управляющие действия (`approve`/`reject`) требуют роли `admin`; изменяющие действия с контекстом (`create proposal`, `sync`, `republish`, `record admission`) требуют `admin` или `member` (отключены для `viewer`). Серверный RBAC остается авторитетным, а ошибки HTTP `401`/`403`/`409`/`422` отображаются в виде аккуратных закрываемых баннеров.
- **Обработка конфликтов (HTTP 409):** при конфликте устаревшего SHA-256 или ревизии во время утверждения/отклонения спецификации или предложения модальное окно закрывается с явным уведомлением о конфликте и автоматически перезагружает актуальную серверную ревизию и SHA-256.
- **Офлайн/деградированный режим:** если `/health` или `/api/v1/me` завершаются ошибкой при запуске, `ctx tui` корректно открывается с индикатором `CP: offline` в заголовке. Все локальные операции жизненного цикла (Workbench, локальные scaffold/validate/archive OpenSpec, `tasks.md`, `git status`/diff/commit/merge-tree, `.harness/checks.json`, управление worktree, передача управления агенту через `tea.ExecProcess`) остаются полностью доступными, а клавиша `r` повторяет попытку подключения к `control-plane`.
- **Безопасность без TTY:** если `ctx tui` вызван без интерактивного TTY (вне headless-режима тестирования), команда возвращает понятную ненулевую ошибку, направляя вызывающего к скриптовым подкомандам `ctx` вместо зависания.

## 5. Стратегия верификации

- **Тесты API и хранилища:** модульные и HTTP интеграционные тесты в `internal/store/` и `internal/api/server_test.go`, покрывающие `POST /api/v1/proposals/{id}/reject` (успех `admin`, 403 для `viewer`/`member`, 409 при устаревшем SHA, отсутствие публикации в OpenViking), `GET /api/v1/admissions` и `GET /api/v1/audit` (фильтры, сортировка, только отредактированные поля).
- **Тесты `ctxclient` (`internal/ctxclient/*_test.go`):**
  - Тесты с мок-сервером HTTP + SSE (включая воспроизведение при переподключении через `Last-Event-ID` и создание/отклонение предложений).
  - Тесты на реальном временном git-репозитории, покрывающие `ListWorktrees`, `PrepareWorktree`, `UpdateWorktreePhase`, `SyncWorktreeContext`, `RemoveWorktree` (включая защиту от грязного дерева), `GitStatus`/`GitDiff`/`GitCommit`/`GitMergeTreeCheck`, `ScaffoldOpenSpecChange`, `ParseTasks`/`ToggleTask` и `BuildAgentCommand`.
- **Тесты модели TUI (`internal/tui/*_test.go`):** чистые детерминированные тесты `Update` + `View` на Bubble Tea v2 (без необходимости в реальном TTY), проверяющие:
  - Рендеринг Charm v2 `tea.View`, адаптацию темной/светлой темы через `tea.BackgroundColorMsg`, рендеринг Markdown на Glamour, адаптивное изменение размеров (`60x18` и `140x40`), переключение вкладок (`1`-`6`), а также фильтрацию и выполнение в палитре команд `Ctrl+K`.
  - Полный жизненный цикл SDD на `[1] Workbench`: вычисление стадий конвейера, переключение `tasks.md`, предпросмотр `git diff`, переключение фазы, устранение дрейфа и локальный запуск `.harness/checks.json`.
  - Локальные scaffold/validate/archive OpenSpec и удаленное утверждение по SHA-256 (успешный сценарий, перезагрузка при конфликте 409, блокировка RBAC для не-`admin`).
  - Создание предложения (включая отображение ошибки сканера секретов 422) + административное утверждение/отклонение по SHA-256.
  - Прием SSE-событий, индикатор переподключения с `Last-Event-ID`, просмотр admissions и аудита без раскрытия секретов.
  - Поиск + фильтрация по зонам + подтверждение синхронизации/перепубликации источников.
  - Подготовка worktree, переключение фазы, сборка команды `tea.ExecProcess` для `agy`/`codex`/`pigo`, безопасное удаление и деградированный офлайн-режим.
- **Архитектурный страж:** `go test -race ./...`, включая `cmd/harness-hook/stdlib_guard_test.go`.
