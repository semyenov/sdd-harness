---
name: ctx
description: Единый навык командной работы через CTX (ctx) в Codex, agy и pi-go: командные тикеты, брифинг, планирование OpenSpec, реализация, обратная синхронизация спека, ревью, финализация и синхронизация общего контекста.
---

# CTX: Пошаговый рабочий цикл (agy, codex, pi-go)

**Цель:** провести задачу от идеи до проверенного, отрецензированного, заархивированного коммита с обновлением общего контекста (`CTX Hub` + OpenViking) и соблюдением policy-ворот `CTX Daemon` (`ctx daemon`).

**КРИТИЧЕСКОЕ ПРАВИЛО:** если шаг предписывает прочитать и выполнить `./step-XX-...md`, прочитайте файл целиком и выполните без сокращений и перескакиваний.

## Стандарты качества

### Готовность спецификации (Ready for Development)

Спецификация в `openspec/changes/<slug>/` готова к реализации, когда она:
- **Actionable:** каждая задача в `tasks.md` указывает файлы/пакеты и точное действие.
- **Logical:** задачи упорядочены по зависимостям.
- **Testable:** требования в `specs/<capability>/spec.md` используют RFC 2119 (`SHALL`/`MUST`/`SHOULD`/`MAY`) в стиле EARS и сценарии `GIVEN/WHEN/THEN`.
- **Complete:** нет заглушек и `TBD`; заполнены `## Boundaries & Constraints` (`Always` / `Ask First` / `Never`) и `## Code Map`.
- **Coherent:** каждый сценарий покрыт задачей в `tasks.md` и проверкой; проходит `ctx agent spec validate --dir <wt>`.

### Двухзонная модель контракта

1. **Контракт человека (заморожен после CHECKPOINT 1):** `proposal.md` (`Why`, `What Changes`, `Boundaries & Constraints`, `Non-Goals`) и `specs/<capability>/spec.md`. Меняется только с согласия человека через `ctx agent spec validate` и `ctx agent spec repin` (контроль `CTX Daemon`: `LOCAL SPEC CHANGED`).
2. **Инженерный слой:** `design.md` (`Architecture`, `Code Map`, append-only `## Spec Change Log`, append-only `## Review Triage Log`, `Verification Strategy`) и `tasks.md`. Уточнения по `bad_spec` фиксируются в `## Spec Change Log` с `KEEP`-инструкциями и избегаемым плохим состоянием.

### Стандарт объема

- Одна цель на изменение (~900-1600 токенов в ядре спека; крупные таблицы выносите в companion-файлы).
- **Multi-goal** (`>= 2` независимых результата) -- повод предложить разбиение; решение за человеком.

## Пошаговая архитектура (Step-File Architecture)

Пути `./step-*.md` разрешаются относительно каталога навыка (Just-In-Time):
1. **НИКОГДА** не загружайте несколько `step-*.md` одновременно.
2. **ВСЕГДА** читайте текущий `step-XX` целиком до начала действий.
3. **ВСЕГДА** останавливайтесь на `CHECKPOINT` и ждите явного ответа человека. При доступном `CTX Hub` сразу после публикации страницы (`ctx agent checkpoint create` / `ctx agent page create`) **ОБЯЗАТЕЛЬНО** запускайте `ctx agent page wait --id <uuid> --timeout 2h` фоновой задачей (`WaitMsBeforeAsync: 500`, `IsDaemon: false`), затем завершайте ход -- когда пользователь нажмет "Утвердить" в Web UI, фоновая задача завершится, автоматически разбудит агента, и агент сразу продолжит следующий шаг (для CHECKPOINT 1 -- немедленно перейдет к `ctx agent phase implement --dir <wt> --spec <slug>` и начнет реализацию без ручного пинга в чате).
4. **НИКОГДА** не обходите policy-хуки `CTX Daemon` и ворота утверждения.
5. **ВСЕГДА** общайтесь на языке пользователя (обычная клавиатурная пунктуация).
6. **ВСЕГДА оформляйте ссылки и действия пользователя компактными сносками в самом низу ответа:** после основного текста делайте **двойной отступ** (две пустые строки, без разделителя `---`) и плотные blockquote (`> ...`) **без вложенных списков и пустых строк внутри блока**. Если в ответе есть **и ссылки, и выбор/действия**, **разделяйте их пустой строкой на два отдельных blockquote-блока** (сначала блок ссылок, затем блок выбора):
   - **Блок ссылок:** только релевантные текущему ответу ссылки на Web UI `CTX Hub` (`/tasks/{id}`, `/pages/{id}`, `/proposals/{id}`, `/specs/{slug}`, `/reviews/{id}` -- при параллельных агентах по строке на каждую активную задачу/чекпоинт; не добавляйте общие ссылки на `/inbox`/`/tasks`, если они не относятся к ответу).
   - **Блок выбора и действий:** на `CHECKPOINT`, при любом вопросе с вариантами, при блокировке или ручных командах (`ctx unlock`, `ctx apply`, `ctx repo sync`, `make install-local`) -- выносите варианты **построчно** отдельным blockquote-блоком (`> [1] ...`, `> [2] ...` или `> [A] ...`, `> [E] ...`, без склейки в одну длинную строку через `·`).

### Карта шагов

- `./step-00-brownfield-discover.md` -- первичный Brownfield Context Discovery (`ctx agent discover`), подготовка `openspec/architecture.yaml`, micro-block `AGENTS.md` и baseline-спеков `openspec/specs/` с `CHECKPOINT` до синхронизации.
- `./step-01-brief-and-route.md` -- брифинг (`ctx agent brief`), multi-goal, маршрут (**One-Shot** vs **Full SDD**), выбор задачи или `ctx agent start <slug>`.
- `./step-oneshot.md` -- быстрый маршрут только для правок с нулевым blast radius.
- `./step-02-spec.md` -- исследование, OpenSpec, `ctx agent spec validate`, **CHECKPOINT 1 (`[A]` | `[E]`)**, `ctx agent phase implement`.
- `./step-03-implement.md` -- реализация, контроль `Ask First`, `ctx agent task`, `ctx agent check`, `ctx agent arch check`, обратная синхронизация спека.
- `./step-04-review.md` -- адверсариальное ревью (**Blind Hunter** + **Edge Case Hunter** по `ctx agent diff`), `ctx agent arch check`, триаж (`intent_gap`/`bad_spec`/`patch`/`defer`/`reject`), `## Review Triage Log`, лимит `<= 5`.
- `./step-05-finalize-and-sync.md` -- **Suggested Review Order**, **CHECKPOINT 2 (`[A]` | `[K]` | `[E]`)**, `ctx agent finish` и синхронизация.

## Команды: `ctx agent` (агент) vs `ctx` (человек)

**Агент использует только `ctx agent ...`** (без `curl`, MCP и TTY/governance команд). Бинарник: `./bin/ctx` в репозитории, иначе `ctx` из `PATH`.

### Команды агента (`ctx agent ...`)

- **Контекст (read-only):**
  - `ctx agent brief [--dir .] [--json]` -- worktree, ветка, `behind_main`, фаза, спек/дрейф, задачи, шаг навыка, здоровье `CTX Hub`/OpenViking.
  - `ctx agent discover [--dir .] [--json]` -- детерминированное read-only сканирование brownfield-репозитория (стек, точки входа, модули, миграции, тесты, CI, интеграции, статус базовых артефактов).
  - `ctx agent pack "<запрос>" [--spec <slug>] [--limit 8] [--full]` -- гибридный пакет контекста (PostgreSQL + решения + OpenViking).
  - `ctx agent search "<запрос>" [--zone confirmed|team] [--limit 10]` -- поиск по базе знаний.
  - `ctx agent spec list` / `ctx agent spec get <slug>` -- спецификации `CTX Hub`.
  - `ctx agent proposal list [--status approved|pending]` -- решения и предложения команды.
  - `ctx agent audit` -- диагностика маркеров аудита `CTX Daemon`.
- **Жизненный цикл и проверки:**
  - `ctx agent start <slug> --why "..."` -- создать worktree `.worktrees/feat-<slug>` (`phase=spec`) и каркас OpenSpec. **Флаг `--why "..."` обязателен** (1-2 предложения о цели и контексте задачи), чтобы карточка задачи в `CTX Hub` никогда не была без описания.
  - `ctx agent spec validate --dir <wt> [--change <slug>]` -- валидация OpenSpec.
  - `ctx agent phase <spec|implement|review> --dir <wt> [--spec <slug>]` -- переключить фазу.
  - `ctx agent task list [--dir <wt>]` / `ctx agent task done <N> [--dir <wt>]` -- чек-лист `tasks.md`.
  - `ctx agent spec repin [<slug>] --dir <wt>` -- переприкрепить SHA-256 после согласованной правки спека.
  - `ctx agent check --dir <wt> [--json]` -- проверки `.harness/checks.json` (L0-сводка fail-open, `--no-log` отключает).
  - `ctx agent arch check --dir <wt>` -- проверка C4-манифеста `openspec/architecture.yaml` и C3-границ пакетов (включая `stdlib_only`).
  - `ctx agent diff [--dir <wt>] [--base <ref>]` -- read-only diff и `# Review snapshot: <sha>`.
  - `ctx agent log "<текст>" [--dir <wt>]` (алиас `note`) -- короткая осмысленная заметка в тред задачи (`status_note`) без сырых логов/секретов. **Обязательно оставляйте 1 содержательную запись по итогам реализации/ревью** (что именно сделано, какие ключевые файлы/компоненты изменены, какие проверки прошли), а также при блокерах, рисках или изменении скоупа; не дублируйте системный шум о переходах фаз.
  - `ctx agent propose "<заголовок>" [--kind note|decision|spec_delta] [--body "..."] [--dir <wt>]` -- публикация инициативного предложения агента в `/proposals` с автоподхватом `task_id`/`SessionID`. **Проактивно используйте в процессе работы** (реализации, ревью, отладки), когда замечаете техдолг, архитектурный риск, UX-несостыковку или полезное улучшение **вне текущего скоупа** -- оформляйте его кратким конкретным предложением, не расширяя текущую задачу молча и не дублируя уже поставленные запросы пользователя из чата.
  - `ctx agent checkpoint create --stage <plan|review> --dir <wt> --change <slug>` -- публикация полного пакета OpenSpec в `/pages/{id}` для `CHECKPOINT 1`/`2`. Сразу после вызова возьмите `id` из ответа и запустите фоновый `ctx agent page wait --id <uuid> --timeout 2h` (`WaitMsBeforeAsync: 500`, `IsDaemon: false`), после чего завершите ход.
  - `ctx agent page create|get|list|wait|close` -- страницы `/pages/{id}`. **ОБЯЗАТЕЛЬНО:** на каждом `CHECKPOINT` (при доступном `CTX Hub`) публикуйте страницу (`checkpoint create` или `page create --input ...`), давайте `page_url` и запускайте фоновый `ctx agent page wait --id <uuid> --timeout 2h` (`WaitMsBeforeAsync: 500`, `IsDaemon: false`), чтобы клик "Утвердить" в Web UI автоматически разбудил агента и сразу запустил переход в `phase=implement` (`ctx agent phase implement --dir <wt> --spec <slug>`) и реализацию без ручного пинга в чате; при ответе в чате или новой редакции сразу закрывайте старую (`ctx agent page close --id <uuid> --reason "..."`).
  - `ctx agent finish <slug> --dir <wt> [--commit "<msg>"] [--path ...] [--merge] [--cleanup]` -- финализация (drift -> архив -> валидация -> коммит -> 3-way merge в `main` -> sync -> cleanup).
  - `ctx agent merge-sync --dir <wt> [--base <ref>] [--continue] [--abort]` -- подтянуть `main` в worktree (3-way автослияние OpenSpec, проверка конфликтов, сброс `ReviewSnapshot`).
  - `ctx agent lease list|takeover|release` -- владение worktree.
  - `ctx agent sync [--dir <wt>]` -- синхронизация `CTX Hub`/OpenViking и `.ctx/`.
- **Межсессионный peer consult (`ctx agent mail`):**
  - `ctx agent mail send --task-id <id> --kind consult --to-worktree <branch-or-key> [--to-session <sid>] --body "..."`
  - `ctx agent mail reply --task-id <id> --parent <msg-id> --to-session <sid> --body "..."`
  - `ctx agent mail list --task-id <id>`
  - Anti-ping-pong: лимит `4` последовательных хода агентов -> `409 Conflict` (сбрасывается человеком/системой). Доставка: `working` -> `PendingNotices` в `BeforeTurn`, `idle` -> `WakeRouter`.

### Правила параллельной работы и субагентов

- До правки общих файлов проверяйте `Linked worktrees/tasks:` и `ctx agent brief --dir .`. При пересечении или `file_overlap_conflict` согласуйте действия через `ctx agent mail send --kind consult --to-worktree ...` (или `ctx agent handoff`). После `L0 MAIN ADVANCED` выполните `ctx agent merge-sync --dir <wt>`.
- **Не удаляйте шаблонный `openspec/changes/<slug>/specs/<slug>/spec.md` после `phase implement`:** ломает `SpecSHA256` -> `LOCAL SPEC CHANGED` (удаляйте строго в `phase=spec` до CHECKPOINT 1).
- **Не более 1-2 параллельных фоновых `ctx agent page wait`:** закрывайте устаревшие страницы через `ctx agent page close`.
- **Передавайте `--body` inline в `ctx agent propose`:** `write_file` за пределами worktree блокируется `CTX Daemon`.
- **Субагенты в `phase=implement`:** после проверок и `ctx agent diff` переводите свой worktree в `phase=review` (`ctx agent phase review --dir <wt>`) перед завершением хода.

### Команды только для человека-оператора (заблокированы в `PolicyEngine`)

- **Governance:** `ctx approve`, `ctx reject`, `ctx unlock`, `ctx spec approve`, `ctx proposal approve`, `ctx proposal reject`, `ctx audit reconcile`.
- **TTY:** `ctx go`, `ctx chat`, `ctx start ... --open`.
- **Обслуживание и архитектура:** `ctx repo sync` (обновляет `/architecture` SVG после правок `openspec/architecture.yaml`), `ctx notify test`, `ctx apply`.

### Безопасность и диагностика

- Не выводите токены, `.env`, `.ctx/session.json`, секреты и промпты; не коммитьте `.ctx/`, `.context/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`; без `git add -A` / `git add .`.
- `CTX Daemon unavailable (fail-closed)` -> `pgrep -fl "ctx daemon|harnessd"` или `launchctl print "gui/$(id -u)/io.ctx.daemon"` (`make install-local` на macOS).
- `LOCAL SPEC CHANGED` -> `ctx agent spec validate` -> подтверждение человека -> `ctx agent spec repin <slug> --dir <wt>`.
- `unresolved pre-action audit marker` -> `ctx agent audit`, `git status`, `ctx agent audit explain "<причина>"`, затем человек выполняет `ctx unlock`.

## Командные задачи и точка входа

- Для общих проектных тикетов используйте `./team-task-chat.md` (`ctx agent team-task`).
- Если `CTX Daemon` указывает `Skill step: step-XX-...md` и пользователь просит продолжить задачу -- прочитайте и выполните этот шаг. Иначе прочитайте полностью и выполните `./step-01-brief-and-route.md`.
