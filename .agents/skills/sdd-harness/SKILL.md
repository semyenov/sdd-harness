---
name: sdd-harness
description: Пошаговый навык (step-file архитектура) для всех клиентов (agy, codex, pi-go) при работе в любом репозитории или worktree под управлением sdd-harness. Используйте при входе в сессию, планировании OpenSpec, реализации, обратной синхронизации спецификации от реализации, адверсариальном ревью, финализации и синхронизации общего контекста (control-plane + OpenViking).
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
1. **Контракт человека (заморожен после CHECKPOINT 1):** `proposal.md` (`Why`, `What Changes`, `Boundaries & Constraints: Always / Ask First / Never`, `Non-Goals`) и `specs/<capability>/spec.md`. Агент не меняет контракт самовольно; любая правка требует согласования с человеком, `ctx spec validate` и `ctx spec repin` (отслеживается `harnessd` через `LOCAL SPEC CHANGED`).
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

- `./step-01-brief-and-route.md` -- стартовый read-only брифинг (`ctx brief`), проверка multi-goal, выбор маршрута (**One-Shot** vs **Full SDD**), выбор существующей задачи или `ctx start <slug>`.
- `./step-oneshot.md` -- быстрый маршрут только для правок с нулевым blast radius (реализация -> Blind Hunter -> `ctx check` -> коммит -> `ctx sync`).
- `./step-02-spec.md` -- исследование кода, написание OpenSpec (`Boundaries Always/Ask First/Never`, `Code Map`, дельты), кросс-проверка покрытия, `ctx spec validate`, **CHECKPOINT 1 (`[A]` | `[E]`)**, переход в `phase=implement`.
- `./step-03-implement.md` -- последовательная реализация, контроль триггеров `Ask First`, обновление `tasks.md`, верификация (`ctx check`) и разделенная система правок (инженерная в `Spec Change Log` vs контрактная через `ctx spec repin`).
- `./step-04-review.md` -- адверсариальное ревью (**Blind Hunter** + **Edge Case Hunter**), проверка реальных call sites до оценки severity, каскадный триаж (`intent_gap`, `bad_spec` с `KEEP` + `Spec Change Log`, `patch`, `defer`, `reject`), `## Review Triage Log`, лимит циклов (`<= 5`).
- `./step-05-finalize-and-sync.md` -- **Suggested Review Order**, **CHECKPOINT 2 (`[A]` | `[K]` | `[E]`)**, `ctx spec archive`, точный коммит, слияние в `main`, обязательный `ctx sync` и `ctx worktree sync`.

## Быстрый справочник единого CLI `ctx` и границ безопасности

**Единый интерфейс агента -- только `ctx`** (не вызывайте `curl` к `control-plane` и не зависите от MCP-серверов; локальный токен для `127.0.0.1` клиент `ctx` подхватывает сам безопасно и без вывода). Выбор бинарника: `./bin/ctx`, если существует в текущем репозитории, иначе `ctx` из `PATH`.

- **Брифинг и контекст:**
  - `ctx brief [--dir .] [--json]` -- единый read-only брифинг (worktree, ветка, чистота, фаза, спек/дрейф, связанные задачи/worktree, `.context/materials/`, шаг навыка, здоровье `control-plane`/`OpenViking`).
  - `ctx pack "<запрос>" [--spec <slug>] [--limit 8] [--full]` -- гибридный пакет контекста (PostgreSQL + командные решения + семантика OpenViking).
  - `ctx search "<запрос>" [--zone confirmed|team] [--limit 10]` -- поиск по подтвержденным и командным материалам.
  - `ctx spec list` / `ctx spec get <slug>` -- просмотр спецификаций из `control-plane`.
  - `ctx proposal list [--status pending]` / `ctx proposal create --kind <note|decision|spec_delta> --title "..." --body "..."` -- чтение и отправка заметок/решений команде.
  - `ctx status` -- состояние `control-plane` и текущего актора.
- **Жизненный цикл задачи:**
  - `ctx start <slug> --why "..."` -- создать worktree `.worktrees/feat-<slug>` (`phase=spec`) и каркас OpenSpec.
  - `ctx next --dir <wt> --no-auto-d` -- проверить рекомендуемый следующий шаг.
  - `ctx spec validate --dir <wt> [--change <slug>]` -- строгая проверка OpenSpec.
  - `ctx worktree phase <spec|implement|review> --dir <wt> [--spec <slug>]` -- переключить фазу SDD.
  - `ctx spec repin [<slug>] --dir <wt>` -- переприкрепить SHA-256 после обновления спека от реализации.
  - `ctx check --dir <wt> [--json]` -- выполнить детерминированные проверки `.harness/checks.json`.
  - `ctx spec archive <slug> --dir <wt> [--no-sync]` -- архивировать изменение, очистить привязку и запустить синхронизацию `control-plane`.
  - `ctx sync` / `ctx worktree sync --dir <wt>` -- синхронизировать общий контекст (после слияния в `main`) и обновить локальный `.context/`.
  - `ctx audit status` -- read-only диагностика маркеров аудита `harnessd`.
- **Строго для человека-оператора (заблокировано для агентов в `PolicyEngine`):** `ctx spec approve`, `ctx proposal approve`, `ctx proposal reject`, `ctx audit reconcile`.
- **Только интерактивный TTY человека:** `ctx tui`, `ctx chat`, `ctx go`, `ctx start --open`.
- **Безопасность:** никогда не выводите токены, `.env`, сырой `.context/session.json`, секреты и сырые промпты; не коммитьте `.context/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`; никогда не используйте `git add -A` / `git add .` (индексируйте только точные пути).
- **Типовая диагностика:**
  - `harnessd unavailable (fail-closed)` -> проверить `pgrep -fl harnessd` или `launchctl print "gui/$(id -u)/io.sdd-harness.harnessd"` (`make install-local` на macOS).
  - `LOCAL SPEC CHANGED` / `local_spec_changed_blocks_admission` -> `ctx spec validate` -> подтверждение человека -> `ctx spec repin <slug> --dir <wt>`.
  - `unresolved pre-action audit marker` -> показать пользователю `ctx audit status`; сверку выполняет человек командой `ctx audit reconcile --reason "..."`.

## ТОЧКА ВХОДА

Если контекст `harnessd` уже указывает конкретный `Skill step: step-XX-...md` и пользователь прямо просит продолжить текущую задачу -- прочитайте полностью и выполните указанный файл шага. Во всех остальных случаях (старт сессии, неясная задача, новая задача, статус) прочитайте полностью и выполните: `./step-01-brief-and-route.md`.
