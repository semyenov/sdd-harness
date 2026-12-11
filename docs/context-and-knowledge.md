Навигация: [Обзор](./README.md) | [Пример задачи](./walkthrough.md) | [Архитектура](./architecture.md) | [Безопасность](./security-and-resilience.md) | [Процесс и почта](./workflow-and-collaboration.md) | **Контекст и навигация** | [Старт и демо](./quickstart-and-demo.md) | [Презентация](./ctx-team-presentation.md)

# Контекст, OpenViking, локальное состояние и Web UI

Запихнуть половину репозитория в промпт — верный способ напустить «информационный туман» и уронить точность модели, а держать решения в истории чата — получить «амнезию между сессиями». CTX разводит знания по трём зонам доверия, заменяет «мёртвые диаграммы в Confluence» исполняемым C4 (`openspec/architecture.yaml` + `ctx agent arch check`), индексирует факты в `OpenViking` (`viking://`) и подаёт агенту только нужный срез через `ctx agent pack`.

Базовые принципы разобраны в [Зачем CTX и базовые концепции](./why-ctx-and-concepts.md), маскирование PII и fail-closed сканирование секретов — в [Безопасность и надежность](./security-and-resilience.md), жизненный цикл SDD и почта задач — в [Процесс и почта](./workflow-and-collaboration.md).

## 1. Три зоны доверия контекста (`confirmed`, `team`, `private`)

Агенты **никогда** не пишут напрямую в `viking://resources/` — общая память не держится «на честном слове». Любая публикация проходит через governance-слой `CTX Hub` (`control-plane`): маскирование PII, fail-closed сканирование секретов, расчёт SHA-256 и проверку ACL.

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

| Зона | Хранилище | Источники | Публикация | Видимость |
| --- | --- | --- | --- | --- |
| `confirmed` | PostgreSQL + `viking://resources/` | Утвержденные `openspec/specs/`, код из Git, синхронизированный Confluence | Синхронизация `control-plane` и утверждение человеком по SHA-256 | Вся команда проекта |
| `team` | PostgreSQL + `viking://resources/team/` | Решения (`decision`), заметки (`note`), вложения задач | Предложение агента/участника + утверждение или `ctx source attach <id> --task <task-id> --audience team` | Команда проекта (или `restricted` по ACL) |
| `private` | Только локальная машина | Выгрузки `OWA`, `A-Chat`, локальные черновики | Автосинхронизации нет; перенос только вручную через `ctx source attach <id> --task <task-id> [--audience restricted\|team]` | Только владелец до явного `attach` |

> [!IMPORTANT]
> Источники `OWA` и `A-Chat` остаются в зоне `private`: ни один байт не покидает локальный хост, пока владелец явно не выполнит `ctx source attach <id> --task <task-id> [--audience restricted|team]` (по умолчанию `restricted`).

Перенос факта из личной почты или чата в задачу:

```bash
ctx source sync all --since 7d
ctx source search "CSRF action-pages" --source all
ctx source show <record-id>
ctx source attach <record-id> --task <task-id> --audience restricted
```

На `attach` запись проходит fail-closed санитизацию локально и повторную проверку в `control-plane` перед записью в тред задачи.

### Концепция серверной интеграции OWA и А-Чат

В командном контуре **OWA (корпоративная почта)** и **А-Чат** работают через governance `CTX Hub` (`ctx-serve`) — без раздачи корпоративных токенов на ноутбуки разработчиков и без доступа агентов к сырой переписке:

- **Входящий контур (read-only по триггеру):** `ctx-serve` забирает только целевые письма и треды по явному триггеру (упоминание бота, выделенная папка/тег или ручной запрос), а не сырой дамп всей переписки. Каждый фрагмент проходит маскирование PII и fail-closed скан секретов, после чего попадает в очередь `/proposals` на проверку человеком и только после утверждения попадает в индекс `OpenViking` на уровнях `L0/L1/L2`.
- **Исходящий контур (outbound уведомления):** оперативные сигналы уровней `L1-L3` (чекпоинты, блокирующие вопросы, конфликты worktree) уходят в А-Чат со ссылкой на `/pages/{id}` или `/tasks/{id}`, а формальные `L3`-согласования и сводные дайджесты приходят в OWA.

## 2. OpenViking (`viking://`) и трехуровневый зум L0 / L1 / L2

Вместо плоского RAG и дампа репозитория в «информационный туман» общий контекст лежит в [OpenViking](https://github.com/volcengine/OpenViking) как дерево URI с тремя уровнями детализации (`L0/L1/L2`).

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

Для каждого каталога OpenViking поддерживает две проекции: `.abstract.md` (L0) и `.overview.md` (L1). Агент сначала просматривает карту раздела, затем открывает нужный файл на уровне L2.

| Уровень | Артефакт | Типичный размер | Назначение |
| --- | --- | --- | --- |
| **L0 (Abstract)** | `.abstract.md` | ~100 токенов на узел | Фильтрация кандидатов, обзор дерева, `PendingNotices` |
| **L1 (Overview)** | `.overview.md` + оглавление (TOC) | ~500-1 000 токенов | Структура спека, контракты модуля, список секций |
| **L2 (Full Body)** | Полный Markdown / исходный файл | По бюджету (`max_bytes`) | Чтение конкретных требований, кода и решений при реализации |

### Экономия окна модели (Token Funnel)

Запрос: *"Как в `action-pages` проверяются CSRF, cookie-сессия и `page_sha256`?"*

| Стратегия | Что попадает в окно | Объем | Итог |
| --- | --- | --- | --- |
| Наивный дамп репозитория | Десятки файлов `cmd/`, `internal/`, `openspec/specs/` целиком | ~60 000+ токенов | «Информационный туман», размазанное внимание, перерасход токенов |
| Шаг 1: зум **L0** | `.abstract.md` для `specs/`, `git/sdd-harness/internal/`, `team/decisions/` | ~100 токенов | Найдены 2 URI: `action-pages` и решение по auth |
| Шаг 2: зум **L1** | `.overview.md` и TOC выбранных документов | ~800 токенов | Выделены H2-секции по `/pages/{id}/respond` |
| Шаг 3: целевой **L2** | Фрагменты спека, кода handler и `team_decision` | ~2 500 токенов | ~95% экономии окна при 100% точности фактов |

### Гибридный алгоритм `ctx agent pack` (`internal/contextpack/pack.go`)

Агент собирает контекст по JIT-протоколу перед планированием или реализацией, вызывая `ctx agent pack` с жестким бюджетом и дедупликацией:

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

Алгоритм заполняет слоты в четырех приоритетных группах с учетом слоистого бюджета (`ApplyLayeredBudget` L0-L3), `TrustLevel` и строгой изоляции по `project_id`/репозиторию:

1. **`pinned` (score `100.0`):** закрепленные URI текущей задачи и указанной спецификации (`--spec`).
2. **`team_decision` и `adr` (score `50.0`):** активные утвержденные решения команды и релевантные ADR из `docs/adr/ADR-*.md` (синхронизируются через `internal/adrparser` в `internal/sources/git/sync.go` и доступны через `sdd_list_adrs` / `sdd_get_adr`).
3. **`related` (score `30.0`):** 1-hop связи из графа OpenViking Relations и `ExpandL1Neighbors` (до `2` слотов, таймаут `400ms`; отключается флагом `--no-relations`).
4. **Гибридный поиск (RRF):** параллельный PostgreSQL FTS + семантический поиск OpenViking (таймаут `1800ms`, порог `min_score=0.35`), объединенные через Reciprocal Rank Fusion: `1 / (60 + rank + 1)` с последующей фильтрацией и ранжированием (`FilterAndRankCandidates`).

В режиме `--tier auto` действует прогрессивная деградация `L2 -> L1 -> L0`. Бюджет по умолчанию в CLI -- `64 KiB` (в API -- `120 KiB`, жесткий максимум -- `400 KiB`). Каждый незакрепленный материал после первого слота ограничен порогом `40%` бюджета, чтобы один крупный документ не вытеснил остальные.

Пример вывода `ctx agent pack`:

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

Проверить согласованность индекса OpenViking с PostgreSQL можно read-only командами `ctx ov status` и `ctx ov consistency` (для агента: `ctx agent ov status`, `ctx agent ov consistency`); переиндексацию запускает оператор через `ctx ov reindex`.

### Brownfield discovery (`ctx agent discover` и `step-00-brownfield-discover.md`)

В существующем репозитории без спецификаций не нужно переписывать всё руками с нуля -- работает **BMAD Brownfield Discovery**. После `ctx init` агент идет по `step-00-brownfield-discover.md` и запускает `ctx agent discover --generate-drafts`: встроенный в статический бинарник `ctx` AST-сканер (`go/ast` для Go + pure-Go `gotreesitter` для Java, JS/TS/TSX, Python, Kotlin и Rust, без LLM и внешних рантаймов) снимает стек, точки входа, модули, БД/миграции, тесты и CI. По отчету детерминированно собираются черновики `openspec/architecture.yaml` (границы C3 проверяет `ctx agent arch check`), компактный `AGENTS.md` (`<= 150` строк для C1/C2) и базовые спеки, которые выносятся на `CHECKPOINT` до старта фич.

## 3. Локальное хранилище (`.ctx/`, `openspec/`, `AGENTS.md`) и окно модели

Внутри `git worktree` версионируемый контракт проекта (`openspec/`, `AGENTS.md`) строго отделён от локального кэша сессии (`.ctx/`), чтобы временные материалы не засоряли `git status`:

| Характеристика | `openspec/` (Git) | `.ctx/` (локальный кэш worktree) |
| --- | --- | --- |
| Статус в Git | Коммитится в репозиторий, проходит ревью | Добавляется в `.git/info/exclude`, `git status` остается чистым |
| Состав файлов | `changes/<slug>/`, `specs/<cap>/spec.md`, `architecture.yaml` | `session.json` (`0600`), `brief.md`, `spec.md`, `materials/01-*.md`, `materials/index.json` (`0600`) |
| Большие файлы | Полные спецификации и схемы | Материалы `> 12 KiB` разбиваются по `## ` (H2) в `<base>.shards/` (обрезка на `120 KiB`) |

Структура `.ctx/` внутри worktree:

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

Пример `.ctx/brief.md`, который генерирует `internal/harness/context_writer.go`:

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

`ctx daemon` хранит fingerprint состояния сессии, чтобы не дублировать инструкции на каждом ходе:

- **Смена фазы, спека или шага:** демон вставляет полный блок инструкций (`<= 1800` байт).
- **Установившийся режим (fingerprint не менялся):** демон вставляет однострочный якорь:
  `SDD[phase=implement, spec=action-pages, step=step-3-implement.md, next=ctx agent check] (follow sdd-harness skill step; report observed status & check results)`
- **Оперативные сигналы:** демон дописывает новые события и сообщения как L0-строки из `PendingNotices` (лимит `700` байт), а если спецификация разошлась — добавляет маркеры `LOCAL SPEC CHANGED` или `SPEC DRIFT`.

## 4. Пульт оператора в Web UI (pure-Go `templ` SSR, 3 шага и UX-механики)

Браузерный пульт целиком построен на чистом Go `templ` SSR внутри статического бинарника `ctx-serve` без legacy `html/template`, SPA-бандла и Node.js (см. [ADR-0002](./adr/ADR-0002-pure-go-templ-ssr-and-doc-switcher.md)). Маршрута `/login` нет: без cookie `sdd_session` любой GET-экран рендерит форму входа inline, не раскрывая данных. В левом сайдбаре доступен мульти-репозиторный переключатель (scope `/projects` / cookie `ctx_repo`), изолирующий все рабочие списки и счетчики по выбранному проекту. Разделение `/inbox` на развилки (`L1-L3`) и фоновую ленту (`L0`) снимает "синдром кнопки Да".

### Три рабочих шага оператора

1. **Постановка и контекст задачи (`/tasks`, `/tasks/{id}`, `/projects`):** переключение активного репозитория/проекта, список задач с inline-поиском и карточка с 4-шаговым пайплайном, блоком `Что дальше`, переключением ленты (`Все` / `Документы и решения` / `Переписка`) и автосохранением черновика комментария в `sessionStorage`.
2. **Приемка и решения (`/inbox`, `/pages/{id}`, `/reviews/{id}`, `/proposals`):**
   - `/inbox` -- две зоны: требующие действия решения и фоновая лента; L1-карточки поддерживают 1-click inline HTMX-кнопки и предпросмотр.
   - `/pages/{id}` -- синхронизированный верхний переключатель документов OpenSpec (`[data-doc-tabs]`), Click-to-Annotate (до 50 замечаний с привязкой к строкам), Sticky Action Dock и кнопка цепочки `Следующий запрос (N) ->`.
   - `/reviews/{id}` -- подписание командного решения через WebCrypto `Ed25519` и дифф требований `Было` / `Стало`.
   - `/proposals` -- очередь командных предложений (`note`, `decision`, `spec_delta`) до утверждения.
3. **Наблюдаемость, ADR и карта системы (`/adrs`, `/agents`, `/specs`, `/specs/{slug}`, `/architecture`, `/timeline`, `/events`, `/team`):**
   - `/adrs` и `/adrs/{id}` (`g d`) -- реестр и редакционный просмотр архитектурных решений (ADR) из `docs/adr/ADR-*.md` с бейджами `status`/`scope`, паспортом затронутых C4-компонентов и фильтрацией по проекту.
   - `/agents` -- активные worktree и presence-сессии с фильтрами `Все` / `Ждут ответа` / `В работе` / `Без связи >5m` / `Конфликты`.
   - `/specs` и `/specs/{slug}` -- каталог и просмотр утвержденных спецификаций с TOC scrollspy, L0/L1 выжимкой и паспортом SHA-256.
   - `/architecture` -- 3 pure-Go SVG режима (`c2`, `c3`, `landscape`) из [`../openspec/architecture.yaml`](../openspec/architecture.yaml) и экспорт Mermaid.
   - `/timeline` и `/events` -- единый раздел "Активность" с ACL-фильтрованным журналом событий; `/team` -- глобальное управление RBAC и одноразовый onboarding участников.

Схема двухзонного `/inbox` и страницы чекпоинта `/pages/{id}`:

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

- **Single-leader SSE (`recovery.v1`):** вкладки координируются через Web Lock `navigator.locks.request("sdd-sse-stream")` и рассылают события по `BroadcastChannel("sdd-sse-v1")`, удерживая одно SSE-соединение на браузер.
- **Мягкое обновление:** события запускают `450ms` debounced soft HTMX refresh с сохранением фокуса, прокрутки и черновиков форм. Если версии разошлись, UI показывает `409 Conflict` reload toast; asset hash guard следит за актуальностью статики после обновления сервера.
- **Гибридный поиск (`Cmd+K` / `Ctrl+K`):** палитра ищет параллельно по PostgreSQL и векторному индексу OpenViking с бюджетом `300ms`; при превышении бюджета UI без задержки выводит результаты PostgreSQL.

| Клавиша | Действие в Web UI | Клавиша | Быстрый переход (`g` + буква) |
| --- | --- | --- | --- |
| `Cmd+K` / `Ctrl+K` | Командная палитра (PostgreSQL + OpenViking, `300ms`) | `g i` / `g t` | `/inbox` / `/tasks` |
| `j` / `k` + `Enter` | Навигация по списку и открытие элемента | `g a` / `g p` | `/agents` / `/proposals` |
| `/` / `?` / `Esc` | Фокус на поиск / справка / закрытие панели | `g s` / `g d` / `g r` | `/specs` / `/adrs` / `/architecture` |
| `Cmd+Enter` / `Ctrl+Enter` | Отправка активной формы или ответа | `g l` / `g m` | `/timeline` (Активность) / `/team` |

## 5. Каноническая шпаргалка: где и что посмотреть

Основные команды человека -- `ctx approve`, `ctx reject` и `ctx open inbox|tasks|specs|proposals|events` (`ctx spec list` и `ctx proposal ...` оставлены как скрытые legacy-алиасы).

| Вопрос | Браузер (Web UI) | `ctx` (человек) | `ctx agent` (агент) | Диск |
| --- | --- | --- | --- | --- |
| Что требует решения сейчас? | `/inbox` | `ctx inbox` / `ctx open inbox` | `ctx agent mail inbox` | -- |
| Какие задачи активны и что дальше? | `/tasks`, `/tasks/{id}` | `ctx open tasks` | `ctx agent brief` | `.ctx/brief.md` |
| Где согласовать план или приемку? | `/pages/{id}` | `ctx approve <id>` / `ctx reject <id>` | `ctx agent checkpoint create --stage plan\|review --dir . --change <slug>` | `openspec/changes/<slug>/` |
| Где подписать решение по требованиям? | `/reviews/{id}` | `ctx open inbox` | `ctx agent mail thread --task-id <uuid>` | -- |
| Какие спецификации утверждены? | `/specs`, `/specs/{slug}` | `ctx open specs` | `ctx agent spec list` / `ctx agent spec get <slug>` | `openspec/specs/<cap>/spec.md` |
| Какие архитектурные решения (ADR) приняты? | `/adrs`, `/adrs/{id}` | `ctx search "<adr>"` | MCP `sdd_list_adrs` / `sdd_get_adr` | `docs/adr/ADR-*.md` |
| Какие репозитории и проекты подключены? | `/projects` (переключатель в сайдбаре), `/architecture` | `ctx repo sync\|list\|graph` | `ctx agent repo sync\|list\|graph` | `openspec/architecture.yaml` |
| Какие предложения и решения ждут? | `/proposals` | `ctx open proposals` | `ctx agent proposal list` | -- |
| Кто работает, есть ли конфликты? | `/agents` | `ctx status` | `ctx agent lease list` | `.ctx/session.json` |
| Как собрать контекст по теме (JIT)? | `/specs`, `/specs/{slug}` | -- | `ctx agent pack "<query>" --limit 6 --spec <slug>` | `.ctx/materials/` |
| Как разобрать brownfield-репозиторий до спеков? | `/specs`, `/architecture` | -- | `ctx agent discover` (`step-00-brownfield-discover.md`) | `openspec/` |
| Как прикрепить локальный файл (OWA/A-Chat)? | `/tasks/{id}` | `ctx source attach <id> --task <task-id>` | -- | Локальный каталог `private` |
| Где C2/C3-карта архитектуры? | `/architecture` | `ctx repo graph` | `ctx agent arch check` | `openspec/architecture.yaml` |
| Что происходило в системе по шагам? | `/events` | `ctx open events` | `ctx agent audit status` | `audit_spool/` (у демона) |
| Кто в команде и какие роли выданы? | `/team` | `ctx doctor` | `ctx agent maintainers list` | -- |

---

См. также: [Зачем CTX и базовые концепции](./why-ctx-and-concepts.md) | [Процесс и почта](./workflow-and-collaboration.md) | [Пример задачи](./walkthrough.md) | [Старт и демо](./quickstart-and-demo.md) | [Безопасность и надежность](./security-and-resilience.md)
