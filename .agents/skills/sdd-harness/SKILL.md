---
name: sdd-harness
description: Навык командной работы через ctx в Codex, agy и pi-go. Используйте, когда коллега просит завести задачу в проекте, открыть тикет, подготовить спецификацию, показать свои поручения, сдать результат, принять работу или проверить, какие требования изменились после приёмки. В репозиториях sdd-harness также ведёт брифинг, планирование OpenSpec, реализацию, обратную синхронизацию спецификации, ревью, финализацию и синхронизацию общего контекста.
---

# SDD Harness: Пошаговый рабочий цикл (общий навык для agy, codex и pi-go)

**Цель:** Провести задачу от идеи до проверенного, отрецензированного, заархивированного коммита с гарантированным обновлением общего контекста (`control-plane` + OpenViking) и соблюдением policy-ворот `harnessd`.

**КРИТИЧЕСКОЕ ПРАВИЛО:** Если шаг предписывает «прочитать полностью и выполнить `./step-XX-...md`», прочитайте этот файл целиком и выполните его без сокращений и перескакиваний.

## Стандарты качества

### Стандарт готовности спецификации (Ready for Development)

Спецификация в `openspec/changes/<slug>/` готова к реализации, когда:
- **Конкретна (Actionable):** каждая задача в `tasks.md` указывает затрагиваемые файлы/пакеты и точное действие.
- **Логична (Logical):** задачи упорядочены по зависимостям.
- **Проверяема (Testable):** каждое требование в `specs/<capability>/spec.md` использует четкую формулировку (RFC 2119 `SHALL`/`MUST`/`SHOULD`/`MAY` + стиль EARS: *When/While/If ... the system SHALL ...*) и сценарии `GIVEN/WHEN/THEN`.
- **Полна (Complete):** нет заглушек, `TBD` и незаполненных шаблонов; заполнены `## Boundaries & Constraints` (`Always` / `Ask First` / `Never`) и `## Code Map`.
- **Непротиворечива (Coherent):** нет неразрешенных вопросов и внутренних противоречий; каждый сценарий `specs/*/spec.md` покрыт задачей в `tasks.md` и проверкой; проходит `ctx spec validate --dir <wt>`.

### Двухзонная модель контракта и правок

Внутри `openspec/changes/<slug>/` разделяются две зоны ответственности:
1. **Контракт человека (заморожен после CHECKPOINT 1):** `proposal.md` (`Why`, `What Changes`, `Boundaries & Constraints: Always / Ask First / Never`, `Non-Goals`) и `specs/<capability>/spec.md`. Агент не меняет контракт самовольно; любая правка требует согласования с человеком, `ctx agent spec validate` и `ctx agent spec repin` (отслеживается `harnessd` через `LOCAL SPEC CHANGED`).
2. **Инженерный слой (уточняется в цикле правок):** `design.md` (`Architecture`, `Code Map`, append-only `## Spec Change Log`, append-only `## Review Triage Log`, `Verification Strategy`) и `tasks.md`. Инженерные уточнения на `bad_spec` фиксируются в `## Spec Change Log` вместе с `KEEP`-инструкциями и избегаемым плохим состоянием.

### Стандарт объема (Scope Standard)

- **Одна цельная пользовательская цель** на изменение OpenSpec (~900–1600 токенов в ядре спека; крупные таблицы/матрицы выносите в отдельные companion-документы, чтобы не вызывать деградацию контекста).
- **Multi-goal** означает `>= 2` независимых поставляемых результата, каждый из которых можно проверить и влить отдельным PR без поломки остальных. Это предложение, а не жесткий блок -- решение остается за пользователем.

## Пошаговая архитектура (Step-File Architecture)

Этот навык использует **Just-In-Time загрузку микрофайлов** (все пути `./step-*.md` разрешаются относительно каталога этого навыка):

1. **НИКОГДА** не загружайте несколько файлов `step-*.md` одновременно.
2. **ВСЕГДА** читайте текущий файл шага полностью перед выполнением действий.
3. **ВСЕГДА** останавливайтесь на `CHECKPOINT` и ждите явного ответа человека.
4. **НИКОГДА** не обходите policy-хуки `harnessd` и человеческие ворота утверждения.
5. **ВСЕГДА** общайтесь на языке пользователя (документы OpenSpec и код в репозиториях с русскоязычной конвенцией -- на русском).

## Карта шагов

- `./step-01-brief-and-route.md` -- стартовый read-only брифинг (`ctx agent brief`), проверка multi-goal, выбор маршрута (**One-Shot** vs **Full SDD**), выбор существующей задачи или `ctx agent start <slug>`.
- `./step-oneshot.md` -- быстрый маршрут только для правок с нулевым blast radius (реализация -> Blind Hunter -> `ctx agent check` -> коммит -> `ctx agent sync`).
- `./step-02-spec.md` -- исследование кода, написание OpenSpec (`Boundaries Always/Ask First/Never`, `Code Map`, дельты), кросс-проверка покрытия, `ctx agent spec validate`, **CHECKPOINT 1 (`[A]` | `[E]`)**, переход через `ctx agent phase implement`.
- `./step-03-implement.md` -- последовательная реализация, контроль триггеров `Ask First`, отметка задач (`ctx agent task`), верификация (`ctx agent check`) и разделенная система правок (инженерная в `Spec Change Log` vs контрактная через `ctx agent spec repin`).
- `./step-04-review.md` -- адверсариальное ревью (**Blind Hunter** + **Edge Case Hunter** по `ctx agent diff`), проверка реальных call sites до оценки severity, каскадный триаж (`intent_gap`, `bad_spec` с `KEEP` + `Spec Change Log`, `patch`, `defer`, `reject`), `## Review Triage Log`, лимит циклов (`<= 5`).
- `./step-05-finalize-and-sync.md` -- **Suggested Review Order**, **CHECKPOINT 2 (`[A]` | `[K]` | `[E]`)**, единая финализация `ctx agent finish <slug> --dir <wt> --commit "<сообщение>" [--path ...] [--merge --cleanup]` и синхронизация контекста.

## Единый интерфейс команд: `ctx agent` (для агента) vs `ctx` (для пользователя)

**Агент использует исключительно команды с префиксом `ctx agent ...`** (никаких `curl`, никакой зависимости от MCP, никаких TTY/governance команд; локальный токен для `127.0.0.1` клиент `ctx` подхватывает сам безопасно и без вывода). Выбор бинарника: `./bin/ctx`, если существует в текущем репозитории, иначе `ctx` из `PATH`.

### Команды агента (`ctx agent ...`)

- **Брифинг и контекст (read-only):**
  - `ctx agent brief [--dir .] [--json]` -- единый брифинг (worktree, ветка, `behind_main`, чистота, фаза, спек/дрейф, задачи, шаг навыка, здоровье `control-plane`/`OpenViking`).
  - `ctx agent pack "<запрос>" [--spec <slug>] [--limit 8] [--full]` -- гибридный пакет контекста (PostgreSQL + решения + OpenViking).
  - `ctx agent search "<запрос>" [--zone confirmed|team] [--limit 10]` -- компактный поиск по базе знаний.
  - `ctx agent spec list` / `ctx agent spec get <slug>` -- список и текст спецификаций из `control-plane`.
  - `ctx agent proposal list [--status approved|pending]` -- компактный список командных решений и предложений.
  - `ctx agent audit` -- read-only диагностика маркеров аудита `harnessd`.
- **Жизненный цикл задачи:**
  - `ctx agent start <slug> --why "..."` -- создать worktree `.worktrees/feat-<slug>` (`phase=spec`) и каркас OpenSpec.
  - `ctx agent spec validate --dir <wt> [--change <slug>]` -- строгая проверка OpenSpec.
  - `ctx agent phase <spec|implement|review> --dir <wt> [--spec <slug>]` -- переключить фазу SDD.
  - `ctx agent task list [--dir <wt>]` / `ctx agent task done <N> [--dir <wt>]` -- просмотр и отметка задач `tasks.md`.
  - `ctx agent spec repin [<slug>] --dir <wt>` -- переприкрепить SHA-256 после правки спека от реализации.
  - `ctx agent check --dir <wt> [--json]` -- выполнить проверки `.harness/checks.json` (публикует fail-open L0-сводку, отключается `--no-log`).
  - `ctx agent diff [--dir <wt>] [--base <ref>]` -- чистый read-only diff для ревью.
  - `ctx agent log "<текст>" [--dir <wt>] [--body-file <файл>]` (алиас `ctx agent note`) -- записать короткую неблокирующую L0-заметку (`status_note`) о ходе работы в тред задачи (без засорения L1/L2 и без сырых логов/секретов).
  - `ctx agent propose "<заголовок>" [--kind note|decision|spec_delta] [--body "..." | --body-file <файл>] [--dir <wt>]` -- опубликовать архитектурное решение, инвариант или заметку в `/proposals` с автоподхватом `task_id` и `SessionID` (также поддерживается `ctx agent proposal create --dir <wt> --body-file ...`).
  - `ctx agent page create|get|list|wait|close` -- опубликовать одноразовую страницу выбора в стиле `telegra.ph` (`/p/{id}`), запустить фоновый `ctx agent page wait --id <uuid>` (просыпается по SSE сразу после клика в браузере), получить JSON ответа или закрыть устаревшую страницу (`close`). **ОБЯЗАТЕЛЬНО:** на каждом `CHECKPOINT` и перед любым важным подтверждением человека агент **ВСЕГДА** (при доступном `control-plane`) публикует страницу подтверждения с полным структурированным Markdown-планом/отчетом через `ctx agent page create --input ...`, дает пользователю прямую ссылку `page_url` и запускает фоновый `wait`; если человек подтвердил переход в чате без клика на странице или открывается новый чекпоинт, агент немедленно закрывает предыдущую открытую страницу через `ctx agent page close --id <uuid> --reason "..."`.
  - `ctx agent checkpoint create --stage <plan|review> --dir <wt> --change <slug>` -- собрать полный пакет документов OpenSpec (без обрезки) в страницу подтверждения `/p/{id}` для `CHECKPOINT 1`/`CHECKPOINT 2`.
  - `ctx agent finish <slug> --dir <wt> [--commit "<сообщение>"] [--path <путь>...] [--merge] [--cleanup]` -- финализация (проверка drift -> архивация -> валидация -> безопасный коммит -> семантический 3-way merge `openspec/specs/*/spec.md` и слияние в `main` -> sync -> cleanup).
  - `ctx agent merge-sync --dir <wt> [--base <ref>] [--continue] [--abort]` -- безопасно подтянуть `main` в feature worktree (с 3-way автослиянием OpenSpec, проверкой маркеров конфликта на unmerged/staged файлах, сбросом `ReviewSnapshot` и точечным разрешением правки unmerged-файлов при активном `MERGE_HEAD`).
  - `ctx agent lease list|takeover|release` -- просмотр, claim-ready перехват (без синтетических `cli-*` сессий) и освобождение владений worktree.
  - `ctx agent sync [--dir <wt>]` -- синхронизация `control-plane`/OpenViking и локального `.ctx/`.

### Параллельная работа и peer-to-peer координация между агентами

- Перед созданием новой ветки или правкой общих файлов проверяйте `Linked worktrees/tasks:` и `ctx agent brief --dir .` (`task=...`, `files=...`).
- Если соседний активный worktree уже затрагивает нужный файл или решает пересекающуюся задачу, либо `harnessd` вернул `file_overlap_conflict`, **сначала свяжитесь с соседним агентом напрямую** через `ctx agent mail send --task-id <peer_task_id> --kind consult --body "..."` (или `ctx agent handoff`), чтобы согласовать очередность или разделение файлов, не дублируя работу и не блокируясь на человеке.
- После слияния соседа в `main` (уведомление `L0 MAIN ADVANCED`) выполните `ctx agent merge-sync --dir <wt>` (и при конфликтах `--continue`), прежде чем продолжать правки и финализацию.

### Команды строго для человека-оператора (заблокированы для агентов в `PolicyEngine`)

- **Governance:** `ctx approve`, `ctx reject`, `ctx unlock`, `ctx spec approve`, `ctx proposal approve`, `ctx proposal reject`, `ctx audit reconcile`.
- **Интерактивный TTY:** `ctx go`, `ctx chat`, `ctx start ... --open`.

### Безопасность и типовая диагностика

- Никогда не выводите токены, `.env`, сырой `.ctx/session.json`, секреты и сырые промпты; не коммитьте `.ctx/`, `.context/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`; никогда не используйте `git add -A` / `git add .` (только точные пути).
- `harnessd unavailable (fail-closed)` -> проверить `pgrep -fl harnessd` или `launchctl print "gui/$(id -u)/io.sdd-harness.harnessd"` (`make install-local` на macOS).
- `LOCAL SPEC CHANGED` / `local_spec_changed_blocks_admission` -> `ctx agent spec validate` -> подтверждение человека -> `ctx agent spec repin <slug> --dir <wt>`.
- `unresolved pre-action audit marker` -> проверьте `ctx agent audit` и `git status`, сохраните понятное пояснение через `ctx agent audit explain "<что произошло и безопасно ли разблокировать>"` и попросите человека выполнить `ctx unlock` (или нажать `1` в `ctx`).

## Командные задачи

Для запроса об общей проектной задаче используйте маршрут первого шага и `./team-task-chat.md`. Команды группы `ctx agent team-task` доступны из обычного чата участника.

## ТОЧКА ВХОДА

Если контекст `harnessd` уже указывает конкретный `Skill step: step-XX-...md` и пользователь прямо просит продолжить текущую задачу -- прочитайте полностью и выполните указанный файл шага. Во всех остальных случаях (старт сессии, неясная задача, новая задача, статус) прочитайте полностью и выполните: `./step-01-brief-and-route.md`.
