Навигация: [Обзор](./README.md) | [Пример задачи](./walkthrough.md) | [Архитектура](./architecture.md) | [Безопасность](./security-and-resilience.md) | [Процесс и почта](./workflow-and-collaboration.md) | **Контекст и навигация** | [Старт и демо](./quickstart-and-demo.md) | [Презентация](./ctx-team-presentation.md)

# Контекст, OpenViking, локальное состояние и Web UI

Этот документ объясняет, как CTX управляет знаниями команды, борется с `Context Rot` и собирает "smallest set of high-signal tokens" (принцип Anthropic Context Engineering): три зоны доверия, иерархия `viking://` с трехуровневым зумом L0/L1/L2 (`OpenViking`), гибридный алгоритм `ctx agent pack`, BMAD Brownfield Discovery (`ctx agent discover`), локальное хранилище `.ctx/` и стандарт `AGENTS.md`, 12 экранов Web UI оператора и каноническая шпаргалка команд.

Инженерные концепции и источники индустрии, на которых построен CTX, собраны в [Зачем CTX и базовые концепции](./why-ctx-and-concepts.md). Детали конвейера маскирования PII и fail-closed сканирования секретов описаны в [документе по безопасности](./security-and-resilience.md), а жизненный цикл SDD и почта задач -- в [процессе и почте](./workflow-and-collaboration.md).

## 1. Три зоны доверия контекста (`confirmed`, `team`, `private`)

CTX разделяет знания на три строго изолированные зоны доверия. Агенты **никогда** не пишут напрямую в `viking://resources/`: любая публикация в общий контекст обязана пройти через governance-слой `control-plane` (маскирование PII, fail-closed проверка секретов, вычисление SHA-256 и проверку прав доступа).

```mermaid
flowchart LR
    PRV["Zone: private (OWA, A-Chat, local)"] -->|"ctx source attach ID --task TASK_ID"| GOV["control-plane Governance (PII + Secret Scan + SHA-256)"]
    GIT["Git / OpenSpec / Confluence"] --> GOV
    PROP["Team Proposals / Decisions"] --> GOV
    GOV --> PG["PostgreSQL 17 (FTS + ACL)"]
    GOV --> OV["OpenViking (viking://resources/...)"]
    PG --> PACK["ctx agent pack (Hybrid RRF)"]
    OV --> PACK
    PACK --> CTX["Local .ctx/ (brief.md + materials/)"]
```

| Зона | Где хранится | Источники | Кто и как публикует | Видимость |
| --- | --- | --- | --- | --- |
| `confirmed` | PostgreSQL + `viking://resources/` | Утвержденные `openspec/specs/`, код из Git, синхронизированный Confluence | Синхронизация `control-plane` и утверждение человеком по SHA-256 | Вся команда проекта |
| `team` | PostgreSQL + `viking://resources/team/` | Командные решения (`decision`), заметки (`note`), прикрепленные вложения задач | Предложение агента/участника + утверждение (или `ctx source attach <id> --task <task-id> --audience team`) | Команда проекта (или `restricted` по ACL) |
| `private` | Только локальная машина участника | Выгрузки `OWA`, `A-Chat`, локальные черновики и заметки | Не синхронизируется автоматически; публикация только вручную через `ctx source attach <id> --task <task-id> [--audience restricted\|team]` | Только владелец до явного attach |

> [!IMPORTANT]
> Локальные источники `OWA` и `A-Chat` остаются строго в зоне `private`. Пока человек явно не выполнит `ctx source attach <id> --task <task-id> [--audience restricted|team]` (по умолчанию `restricted`), ни один байт из них не покидает локальный хост и не попадает в `control-plane` или `OpenViking`.

Типовой цикл контролируемого переноса факта из личной почты или чата в задачу:

```bash
ctx source sync all --since 7d
ctx source search "CSRF action-pages" --source all
ctx source show <record-id>
ctx source attach <record-id> --task <task-id> --audience restricted
```

При `attach` запись прогоняется через fail-closed санитизацию на локальной стороне и повторно проверяется в `control-plane` перед сохранением в тред задачи.

## 2. OpenViking (`viking://`) и трехуровневый зум L0 / L1 / L2

Чем больше сырых файлов и логов попадает в окно модели, тем сильнее проявляется `Context Rot` (деградация внимания и качества рассуждений). Чтобы подавать агенту "smallest set of high-signal tokens" (Anthropic Context Engineering) вместо плоского RAG или дампа репозитория, общий семантический и структурный контекст индексируется в OpenViking в виде единого иерархического дерева URI с тремя уровнями детализации L0/L1/L2. Официальный проект: [OpenViking на GitHub](https://github.com/volcengine/OpenViking).

### Каноническое дерево `viking://`

```text
viking://
  resources/
    specs/<spec-slug>/<file>.md
    git/<repo-name>/<relative-path>
    confluence/<space>/<page-id>.md
    team/decisions/<title-slug>-<shortID>.md
  agent/
    skills/<skill-name>
```

Для каждого каталога OpenViking автоматически поддерживает два компактных проекционных файла: `.abstract.md` (уровень L0) и `.overview.md` (уровень L1), что позволяет агенту сначала увидеть карту раздела, а затем точечно открыть нужный файл уровня L2.

| Уровень | Артефакт | Типичный размер | Когда используется |
| --- | --- | --- | --- |
| **L0 (Abstract)** | `.abstract.md` | ~100 токенов на узел | Быстрая фильтрация кандидатов, первичный обзор дерева и `PendingNotices` |
| **L1 (Overview)** | `.overview.md` + оглавление (TOC) | ~500-1 000 токенов | Понимание структуры спека, контрактов модуля и списка секций |
| **L2 (Full Body)** | Полный Markdown / исходный файл | По бюджету (`max_bytes`) | Точное чтение выбранных требований, кода и решений при реализации |

### Конкретная экономия контекста (Token Funnel)

Рассмотрим реальный архитектурный запрос: *"Как в `action-pages` проверяются CSRF, cookie-сессия и `page_sha256`?"*

| Стратегия загрузки | Что попадает в окно модели | Оценка объема | Результат |
| --- | --- | --- | --- |
| Наивный дамп репозитория | Десятки файлов `cmd/`, `internal/`, `openspec/specs/` целиком | ~60 000+ токенов | Шум, деградация внимания модели, высокий расход токенов |
| Шаг 1: зум **L0** | `.abstract.md` для `specs/`, `git/sdd-harness/internal/`, `team/decisions/` | ~100 токенов | Найдены 2 точных URI: `action-pages` и решение по auth |
| Шаг 2: зум **L1** | `.overview.md` и TOC выбранных документов | ~800 токенов | Выделены конкретные H2-секции по `/pages/{id}/respond` |
| Шаг 3: целевой **L2** | Точные фрагменты спека, кода handler и `team_decision` | ~2 500 токенов | ~95% экономии окна при 100% точности фактов |

### Гибридный алгоритм `ctx agent pack` (`internal/contextpack/pack.go`)

Агенты собирают контекст по JIT-протоколу (Just-In-Time) -- не предзагружая весь репозиторий на старте, а вызывая `ctx agent pack --limit 6` непосредственно перед планированием или реализацией с жестким бюджетом и дедупликацией:

```bash
ctx agent pack "<query>" \
  [--spec <slug>] \
  [--tier auto|l0|l1|l2] \
  [--target-uri viking://resources/...] \
  [--min-score 0.35] \
  [--no-relations] \
  [--limit 6] \
  [--max-bytes 65536] \
  [--full] [--json]
```

Сборщик заполняет слоты в четырех приоритетных группах:

1. **`pinned` (score `100.0`):** закрепленные URI текущей задачи и указанной спецификации (`--spec`).
2. **`team_decision` (score `50.0`):** активные утвержденные решения команды (до `min(3, limit)` слотов).
3. **`related` (score `30.0`):** 1-hop связи из графа OpenViking Relations (до `2` слотов, таймаут `400ms`; отключается флагом `--no-relations`).
4. **Гибридный поиск (RRF):** параллельный PostgreSQL FTS + семантический поиск OpenViking (таймаут `1800ms`, порог `min_score=0.35`), объединенные через Reciprocal Rank Fusion с формулой `1 / (60 + rank + 1)`.

В режиме `--tier auto` действует прогрессивная деградация бюджета (`L2 -> L1 -> L0`): CLI использует лимит `64 KiB` по умолчанию (API -- `120 KiB`, жесткий максимум -- `400 KiB`), а каждый не-закрепленный материал после первого слота ограничен мягким порогом `40%` бюджета, чтобы один крупный документ не вытеснил остальные.

Пример реального вывода `ctx agent pack`:

```text
Контекстный пакет: 4 материалов (9840 байт, openviking_semantic=true, relations=true)
1. [confirmed/pinned/l2] Capability: action-pages (viking://resources/specs/action-pages/spec.md)
   L0: Неизменяемые страницы действий /pages/{id} с SHA-256, cookie sdd_session, CSRF и fail-closed сканированием.
2. [team/team_decision/l2] Единый CSRF для SSR-форм (viking://resources/team/decisions/ssr-csrf-9a4f1c.md)
   L0: Все POST-формы браузера требуют sdd_session cookie и заголовок/поле CSRF; Bearer-only отклоняется с 403.
3. [confirmed/related/l1] Auth & Sessions (viking://resources/specs/web-session-auth/spec.md)
   L0: Cookie-сессии браузера, роли admin/member/viewer, запрет хранения токенов в localStorage.
4. [confirmed/hybrid/l1] Action Page Handler (viking://resources/git/sdd-harness/internal/api/action_pages.go)
   L0: HTTP-обработчики GET /pages/{id} и POST /pages/{id}/respond с проверкой page_sha256 и записью в SSE.
```

Согласованность индекса OpenViking относительно PostgreSQL проверяется read-only командами `ctx ov status` / `ctx ov consistency` (для агента: `ctx agent ov status` и `ctx agent ov consistency`), а при необходимости оператор запускает `ctx ov reindex`.

### Brownfield discovery (`ctx agent discover` и `step-00-brownfield-discover.md`)

Для существующих (brownfield) репозиториев без готовых спецификаций используется подход **BMAD Brownfield Discovery**: после `ctx init` перед созданием первого OpenSpec-изменения агент выполняет шаг `step-00-brownfield-discover.md` с командой `ctx agent discover`. Детерминированный Go-сканер без LLM анализирует структуру проекта, стек, точки входа, модули, БД/миграции, тесты и CI. На основе отчета агент формирует карту архитектуры `openspec/architecture.yaml`, компактный файл проектных инструкций `AGENTS.md` (`<= 150` строк по открытому межвендорному стандарту Linux Foundation / AAIF) и базовые спецификации, после чего выносит их на `CHECKPOINT` до начала генерации фич.

## 3. Локальное хранилище (`.ctx/`, `openspec/`, `AGENTS.md`) и окно модели

Локальный worktree строго разделяет версионируемый контракт проекта (`openspec/` и компактные проектные инструкции `AGENTS.md` по стандарту Linux Foundation / AAIF) и временную материализацию контекста текущей сессии (`.ctx/`):

| Характеристика | `openspec/` (Git) | `.ctx/` (локальный кэш worktree) |
| --- | --- | --- |
| Статус в Git | Коммитится в репозиторий, проходит ревью | Автоматически добавляется в `.git/info/exclude`, `git status` остается чистым |
| Состав файлов | `changes/<slug>/`, `specs/<cap>/spec.md`, `architecture.yaml` | `session.json` (`0600`), `brief.md`, `spec.md`, `materials/01-*.md`, `materials/index.json` (`0600`) |
| Работа с большими файлами | Полные спецификации и схемы | Материалы `> 12 KiB` автоматически разбиваются по `## ` (H2) в `<base>.shards/` (обрезка на `120 KiB`) |

Структура локального каталога `.ctx/` внутри worktree (автоматически скрыта через `.git/info/exclude`):

```text
.ctx/
  session.json                     # 0600: phase, spec_slug, SpecSHA256, task_id, lease
  brief.md                         # сводка состояния сессии и оглавление материалов
  spec.md                          # закрепленная ревизия активной спецификации
  materials/
    index.json                     # 0600: метаданные и SHA-256 выбранных материалов
    01-action-pages.md             # L1-оглавление ссылок (если оригинал > 12 KiB)
    01-action-pages.shards/        # H2-шарды (01-requirements.md, 02-scenarios.md, ...)
    02-ssr-csrf.md                 # компактный документ <= 12 KiB целиком
```

Пример реального `.ctx/brief.md`, формируемого `internal/harness/context_writer.go`:

```markdown
# SDD Harness Context Brief

- Session: `sess-4f92c1e8`
- Phase: `implement`
- Synced Event Seq: `4182`
- Updated At: `2026-12-09T11:40:12Z`
- Pinned Spec: `action-pages` (Capability: action-pages) sha256=`e3b0c44298fc...`
- Spec File: `.ctx/spec.md`
- Task ID: `3f9a1c2e-7b4d-4e8a-a1c2-9d0e1f2a3b4c`
- Linked Task: `SDD-42 Hardening /pages/{id} CSRF` (repo=sdd-harness role=primary)

## Materialized Context Files

- `.ctx/materials/01-action-pages.md` -- Capability: action-pages (sharded: 6 sections, sha: `e3b0c442`)
- `.ctx/materials/02-ssr-csrf.md` -- Единый CSRF для SSR-форм (2140 bytes, sha: `9a4f1c0b`)
```

### Компактная подача контекста в `BeforeTurn`

Чтобы не раздувать промпт на каждом ходе, `ctx daemon` хранит отпечаток (fingerprint) состояния сессии:

- **При смене фазы, спека или шага:** инжектируется полный блок инструкций объемом `<= 1800` байт.
- **В установившемся режиме (fingerprint не менялся):** инжектируется однострочный якорь:
  `SDD[phase=implement, spec=action-pages, step=step-3-implement.md, next=ctx agent check] (follow sdd-harness skill step; report observed status & check results)`
- **Оперативные сигналы:** новые события и сообщения добавляются как L0-строки из `PendingNotices` (лимит `700` байт), а при расхождении спецификации добавляются маркеры `LOCAL SPEC CHANGED` или `SPEC DRIFT`.

## 4. Пульт оператора в Web UI (12 экранов, 3 шага и UX-механики)

Весь браузерный интерфейс состоит из 12 GET-экранов на чистом Go SSR без отдельного SPA-бандла. Отдельного маршрута `/login` нет: при обращении без cookie `sdd_session` любой GET-экран рендерит форму входа inline, не раскрывая данных.

### Три рабочих шага оператора

1. **Постановка и контекст задачи (`/tasks`, `/tasks/{id}`):** список задач проекта и карточка задачи с 4-шаговым пайплайном, блоком `Что дальше`, переключением ленты (`Все` / `Документы и решения` / `Переписка`) и автосохранением черновика комментария в `sessionStorage`.
2. **Приемка и решения (`/inbox`, `/pages/{id}`, `/reviews/{id}`, `/proposals`):**
   - `/inbox` разделен на две зоны: требующие действия решения vs фоновая лента; L1-карточки поддерживают 1-click inline HTMX-кнопки без перехода на отдельную страницу.
   - `/pages/{id}` отображает вкладки документов OpenSpec, режим Click-to-Annotate (до 50 привязанных к строкам замечаний), Sticky Action Dock внизу экрана и кнопку цепочки `Следующий запрос (N) ->`.
   - `/reviews/{id}` обеспечивает криптографическое подписание командного решения через WebCrypto `Ed25519` и наглядный дифф требований `Было` / `Стало`.
   - `/proposals` собирает командные предложения (`note`, `decision`, `spec_delta`) до утверждения.
3. **Наблюдаемость и карта системы (`/agents`, `/specs`, `/specs/{slug}`, `/architecture`, `/events`, `/team`):**
   - `/agents` -- живые worktree и presence-сессии с фильтрами `Все` / `Ждут ответа` / `В работе` / `Без связи >5m` / `Конфликты`.
   - `/specs` и `/specs/{slug}` -- каталог и просмотр утвержденных спецификаций с TOC scrollspy, L0/L1 выжимкой и паспортом SHA-256.
   - `/architecture` -- 3 pure-Go SVG режима (`c2`, `c3`, `landscape`) из [`../openspec/architecture.yaml`](../openspec/architecture.yaml) плюс экспорт Mermaid.
   - `/events` -- ACL-фильтрованный журнал событий (120 записей на страницу); `/team` -- управление RBAC и одноразовый onboarding участников.

Схема двух ключевых рабочих экранов оператора -- двухзонного `/inbox` и страницы чекпоинта `/pages/{id}`:

```text
+-----------------------------------------------------------------------------+
| /inbox  [Требуют действия (3)]                         [Фоновая лента (12)] |
|  [L2] CHECKPOINT 1: action-pages-csrf -> /pages/a1b2    [L0] status_note    |
|  [L1] draft_answer: CSRF для SSR-форм [Опубликовать]    [L0] spec synced    |
|  [L2] Решение по требованиям SDD-42   -> /reviews/c3d4  [L0] lease renewed  |
+-----------------------------------------------------------------------------+

+-----------------------------------------------------------------------------+
| /pages/a1b2 [proposal.md] [spec.md*] [design.md] [tasks.md] sha256: e3b0c44 |
|  14 | - WHEN POST /pages/{id}/respond без CSRF-токена  [+ Аннотация (до 50)]|
|  15 | - THEN сервер возвращает 403 Forbidden                                |
| --------------------------------------------------------------------------- |
| Sticky Action Dock:  (o) [A] Утвердить  ( ) [B] Правки  [Отправить]         |
|                      [Следующий запрос (2) ->]                              |
+-----------------------------------------------------------------------------+
```

### Live-обновления SSE и клавиатурная навигация (`ui_enhance.js`)

- **Single-leader SSE (`recovery.v1`):** все открытые вкладки браузера координируются через Web Lock `navigator.locks.request("sdd-sse-stream")` и транслируют события через `BroadcastChannel("sdd-sse-v1")`, удерживая ровно одно SSE-соединение на браузер.
- **Мягкое обновление:** события запускают `450ms` debounced soft HTMX refresh с сохранением фокуса, позиции прокрутки и черновиков форм. При гонке версий показывается `409 Conflict` reload toast, а asset hash guard гарантирует согласованность статики после обновления сервера.
- **Гибридный векторный поиск в `Cmd+K` / `Ctrl+K`:** командная палитра выполняет параллельный поиск по PostgreSQL и векторному индексу OpenViking с бюджетом `300ms`; если OpenViking не успевает уложиться в бюджет, интерфейс без задержки показывает результаты PostgreSQL.

| Клавиша | Действие в Web UI | Клавиша | Быстрый переход (`g` + буква) |
| --- | --- | --- | --- |
| `Cmd+K` / `Ctrl+K` | Командная палитра (гибридный поиск PostgreSQL + OpenViking, `300ms`) | `g i` / `g t` | `/inbox` / `/tasks` |
| `j` / `k` + `Enter` | Навигация по списку и открытие элемента | `g a` / `g p` | `/agents` / `/proposals` |
| `/` / `?` / `Esc` | Фокус на поиск / справка / закрытие панели | `g s` / `g r` | `/specs` / `/architecture` |
| `Cmd+Enter` / `Ctrl+Enter` | Отправка активной формы или ответа | `g e` / `g m` | `/events` / `/team` |

## 5. Каноническая шпаргалка: где и что посмотреть

Основные команды человека -- `ctx approve`, `ctx reject` и `ctx open inbox|tasks|specs|proposals|events` (команды `ctx spec list` и `ctx proposal ...` сохранены только как скрытые legacy-алиасы).

| Вопрос | Браузер (Web UI) | `ctx` (человек) | `ctx agent` (агент) | Диск |
| --- | --- | --- | --- | --- |
| Что требует моего решения сейчас? | `/inbox` | `ctx inbox` / `ctx open inbox` | `ctx agent mail inbox` | -- |
| Какие задачи активны и что дальше? | `/tasks`, `/tasks/{id}` | `ctx open tasks` | `ctx agent brief` | `.ctx/brief.md` |
| Где согласовать план или приемку? | `/pages/{id}` | `ctx approve <id>` / `ctx reject <id>` | `ctx agent checkpoint create --stage plan\|review --dir . --change <slug>` | `openspec/changes/<slug>/` |
| Где подписать командное решение по требованиям? | `/reviews/{id}` | `ctx open inbox` | `ctx agent mail thread --task-id <uuid>` | -- |
| Какие спецификации утверждены в системе? | `/specs`, `/specs/{slug}` | `ctx open specs` | `ctx agent spec list` / `ctx agent spec get <slug>` | `openspec/specs/<cap>/spec.md` |
| Какие командные предложения и решения ждут? | `/proposals` | `ctx open proposals` | `ctx agent proposal list` | -- |
| Кто сейчас работает, есть ли конфликты? | `/agents` | `ctx status` | `ctx agent lease list` | `.ctx/session.json` |
| Как собрать релевантный контекст по теме (JIT)? | `/specs`, `/specs/{slug}` | -- | `ctx agent pack "<query>" --limit 6 --spec <slug>` | `.ctx/materials/` |
| Как исследовать brownfield-репозиторий до спеков? | `/specs`, `/architecture` | -- | `ctx agent discover` (`step-00-brownfield-discover.md`) | `openspec/` |
| Как прикрепить локальный файл (OWA/A-Chat)? | `/tasks/{id}` | `ctx source attach <id> --task <task-id>` | -- | Локальный каталог `private` |
| Где увидеть C2/C3-карту архитектуры? | `/architecture` | `ctx repo graph` | `ctx agent arch check` | `openspec/architecture.yaml` |
| Что происходило в системе по шагам? | `/events` | `ctx open events` | `ctx agent audit status` | `audit_spool/` (у демона) |
| Кто в команде и какие роли выданы? | `/team` | `ctx doctor` | `ctx agent maintainers list` | -- |

---

См. также: [Зачем CTX и базовые концепции](./why-ctx-and-concepts.md) | [Процесс и почта](./workflow-and-collaboration.md) | [Пример задачи](./walkthrough.md) | [Старт и демо](./quickstart-and-demo.md) | [Безопасность и надежность](./security-and-resilience.md)
