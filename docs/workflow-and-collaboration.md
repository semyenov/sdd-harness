Навигация: [Обзор](./README.md) | [Пример задачи](./walkthrough.md) | [Архитектура](./architecture.md) | [Безопасность](./security-and-resilience.md) | **Процесс и почта** | [Контекст и навигация](./context-and-knowledge.md) | [Старт и демо](./quickstart-and-demo.md) | [Презентация](./ctx-team-presentation.md)

# Рабочий процесс SDD, ревью и координация агентов

В обычном чате с ИИ требования быстро уплывают, параллельные агенты перезаписывают файлы друг друга, а ревью скатывается в «синдром кнопки „Да“». Ниже — как CTX проводит задачу от идеи в `/proposals` до чистого мержа в `main`: с заморозкой спеки по `SpecSHA256`, независимым ревью до человека, почтой задач (`From/To` + `task_subscriptions`) и изоляцией в `git worktree`.

Смежные разделы: [пример задачи](./walkthrough.md) (сквозной разбор с логами), [концепции CTX](./why-ctx-and-concepts.md), [безопасность и хуки](./security-and-resilience.md), [контекст и Web UI](./context-and-knowledge.md).

## 1. Пятиэтапный цикл SDD и выбор маршрута

Спецификация в CTX не пылится в вики после планирования — она привязана к коду по SHA-256 на всём цикле задачи (**`Spec-Anchored` SDD**).

Задача проходит пять шагов и два обязательных чекпоинта человека (`CHECKPOINT 1` и `CHECKPOINT 2`): рутина идёт автономно под механическими воротами (`<25 ms`), а отказ на любом чекпоинте возвращает работу на шаг назад без потери контекста.

```mermaid
flowchart LR
    P0["Триаж (/proposals -> /tasks/{id})"] --> S1["Step 1: Brief & Route"]
    S1 --> S2["Step 2: Spec (phase=spec)"]
    S2 --> CP1["CHECKPOINT 1 (/pages/{id}, SHA-256)"]
    CP1 -->|"[B] Правки спека"| S2
    CP1 -->|"[A] Утвердить (ctx agent page wait)"| S3["Step 3: Implement (phase=implement)"]
    S3 --> S4["Step 4: Adversarial Review"]
    S4 --> CP2["CHECKPOINT 2 (/pages/{id} + ReviewSnapshot)"]
    CP2 -->|"[B] Замечания"| S3
    CP2 -->|"[A] Принять и слить"| S5["Step 5: Finish & Sync"]
```

Переходы и команды по шагам:

0. **Триаж (`proposal -> task`):** идеи и запросы попадают в `/proposals`, где мейнтейнер принимает, уточняет или отклоняет их. Утверждённый proposal автоматически рождает задачу `/tasks/{id}` с сохранением всей истории.
1. **Step 1 (Brief & Route):** `ctx agent brief` оценивает масштаб и выбирает маршрут (`Full SDD` или `One-Shot`).
2. **Step 2 (Spec):** `ctx agent start <slug>` создает worktree `feat/<slug>` в `phase=spec` и каркас `openspec/changes/<slug>/` с учетом `canonical_capabilities` (ошибки переключения фазы и синхронизации задачи в `StartFeature` обрабатываются в режиме fail-fast). После заполнения контракта агент проверяет его через `ctx agent spec validate --dir . --change <slug>`.
3. **CHECKPOINT 1 и авто-возобновление:** агент публикует план (`ctx agent checkpoint create --stage plan --dir . --change <slug>`) и ждет решение через `ctx agent page wait --id <page-id>` (или с флагом `--wait` в атомарном вызове). Человек на `/pages/{id}` (или в ленте `/tasks/{id}`) выбирает `[A] Утвердить` (по точному `content_sha256`) или `[B] Правки спека`. После утверждения `page wait` завершается, и агент продолжает работу автоматически.
4. **Step 3 (Implement) и Step 4 (Adversarial Review):** агент переводит worktree в `phase=implement`, выполняет пункты `tasks.md`, прогоняет `ctx agent check` и исполняемый C4 (`ctx agent arch check`), проводит внутреннее ревью (раздел 3) и снимает `ReviewSnapshot` через `ctx agent diff --sha-only`.
5. **CHECKPOINT 2 и Step 5 (Finish & Sync):** агент публикует `ctx agent checkpoint create --stage review --dir . --change <slug>` и ожидает вердикт через `ctx agent page wait --id <page-id>`. После `[A] Принять и слить` на `/pages/{id}` агент запускает `ctx agent finish <slug> --dir . --snapshot <sha> --commit "<msg>" --merge --cleanup`: команда сверяет `SpecSHA256` и `ReviewSnapshot`, архивирует изменение, коммитит и сливает ветку, удаляет worktree и синхронизирует OpenViking.

> [!IMPORTANT]
> Оба чекпоинта (`CHECKPOINT 1` и `CHECKPOINT 2`) обязательны для `Full SDD`. Агент не переходит в `phase=implement` до утверждения `CHECKPOINT 1` и не запускает `ctx agent finish` до подтверждения `CHECKPOINT 2` и совпадения `ReviewSnapshot`.

### Сквозная трассируемость задач, спецификаций, сценариев и завершения (`SDD-99`, `0e838558`, `adea3ba4`)

В `v0.5.0` жизненный цикл задачи закреплен явным графом доказательств в PostgreSQL 17 и сервисном слое `TaskTraceabilityService`:

- **Связка `task_spec_links` и `admissions.task_id` (`SDD-99`):** каждая новая задача (из API, CLI или при утверждении proposal) атомарно и идемпотентно связывается с конкретной ревизией спецификации `(spec_id, spec_revision, spec_sha256, requirement_refs, scenario_ids)` либо получает осмысленную `draft`-спецификацию. Legacy-задачи без проверенной привязки явно помечаются флагом `missing_spec_link: true` и получают только несвязывающие подсказки без авто-привязки.
- **Непереносимость проверок сценариев между ревизиями:** результаты верификации сценариев (`POST /api/v1/tasks/{id}/scenario-evidence`) сохраняются в привязке к `(spec_revision, spec_sha256)`. При публикации новой ревизии спецификации прежние доказательства остаются в истории исходной ревизии, а для актуальной ревизии сценарий автоматически переходит в статус `stale` до повторного подтверждения. Двусторонняя проекция доступна через `GET /api/v1/tasks/{id}/traceability` и `GET /api/v1/specs/{slug}/traceability`.
- **Три факта завершения (`0e838558`) и сводка продолжения (`adea3ba4`):** закрытие задачи фиксирует три проверяемых факта завершения (связанная ревизия спецификации, подтвержденные проверки/сценарии и итоговый commit/admission), а при паузе или передаче (`handoff`) формируется структурированная сводка продолжения, позволяющая следующей сессии агента или другому участнику продолжить работу без повторного сбора контекста.

### Работа с ADR (`/adrs`) и мульти-репозиторным реестром (`ctx repo` / `ctx agent repo`)

Архитектурные решения команды хранятся в Git в файлах `docs/adr/ADR-*.md` с YAML frontmatter (`title`, `status`, `scope`, `affects_c4`). При синхронизации репозитория (`ctx repo sync` или `ctx agent repo sync`) `CTX Hub` индексирует ADR через `internal/adrparser`, публикует их в экране Web UI `/adrs` (и `/adrs/{id}`, клавиша `g d`), связывает с затронутыми C4-компонентами и задачами и автоматически включает релевантные ADR в `ctx agent pack` и MCP-инструменты `sdd_list_adrs` / `sdd_get_adr`. Утверждение ADR (`/api/v1/adrs/{id}/approve`) защищено RBAC-проверкой.

Для кросс-репозиторной координации используются команды реестра репозиториев и мульти-репозиторный контур (`/projects`, переключатель репозитория в сайдбаре и `/architecture?mode=landscape`):

```bash
ctx repo list                    # или: ctx agent repo list
ctx repo sync                    # или: ctx agent repo sync
ctx repo graph --mermaid         # или: ctx agent repo graph --mermaid
```

> [!NOTE]
> Изменения в `openspec/architecture.yaml` и новые `docs/adr/ADR-*.md` сразу отражаются в `/architecture` и `/adrs` после `ctx repo sync` / `ctx agent repo sync`, позволяя агентам в соседних репозиториях обнаруживать `DRIFT` контрактов до слияния.

![Web UI: очередь предложений /proposals](./assets/ui-proposals.png)

![Web UI: доска и список задач /tasks](./assets/ui-tasks.png)

### Матрица выбора маршрута (`Full SDD` vs `One-Shot`)

Чтобы не превращать мелкий фикс в бумажную волокиту, CTX разделяет полноценный SDD и быстрый локальный проход:

| Критерий blast radius | Full SDD (отдельный worktree + оба чекпоинта) | One-Shot (быстрый локальный проход) |
| --- | --- | --- |
| Затронутый код | Production-код в `cmd/`, `internal/`, миграции SQL, контракты API | Только опечатки, документация, комментарии или один локальный unit-тест |
| Изменение поведения | Новые требования, схемы БД, маршруты, ACL, политики безопасности | Поведение и публичные контракты не меняются |
| Кросс-сервисный эффект | Затрагивает смежные модули, worktree других агентов или манифест C4 | Изолированная правка в 1-2 файлах без смены контрактов |
| Обязательность OpenSpec | Обязателен полный пакет в `openspec/changes/<slug>/` | Не требует нового изменения OpenSpec при отсутствии сдвига контракта |

## 2. Двухзонный контракт OpenSpec и защита от дрейфа

Изменение в `openspec/changes/<slug>/` разделено на бизнес-контракт (что делает система и как это проверяется) и технический план (как это устроено в коде). Контракт живёт в Git, а не тонет в чужих тредах: новая сессия стартует без «амнезии между сессиями» и «информационного тумана», а агент не может тихо подогнать требования под код, лишь бы сборка позеленела.

| Файл | Зона контракта | Назначение и жёсткие правила |
| --- | --- | --- |
| `proposal.md` | Бизнес-контракт | Мотивация, границы изменения, риски, YAML frontmatter (`wave`, `owned_paths`, `depends_on`) |
| `specs/<capability>/spec.md` | Бизнес-контракт | Дельта-требования `SHALL` и проверяемые сценарии `GIVEN / WHEN / THEN` |
| `design.md` | Техническая реализация | Архитектурные решения, схемы данных, контракты HTTP/SQL, trade-offs |
| `tasks.md` | Техническая реализация | Атомарный чек-лист шагов реализации; отмечается через `ctx agent task done <N>` |

YAML frontmatter в `openspec/changes/<slug>/proposal.md` задает порядок волн (`ctx agent wave plan`) и раннее обнаружение пересечений между worktree:

```yaml
---
wave: 2
owned_paths:
  - internal/api/action_pages.go
  - internal/store/action_pages.go
depends_on:
  - web-session-auth
---
```

Фрагмент спецификации `openspec/specs/action-pages/spec.md`:

```markdown
### Requirement: Защищенная фиксация выбора человека на странице действия
When a user submits a choice to `POST /pages/{id}/respond`, `control-plane` SHALL require
a cookie-backed `sdd_session` with a valid CSRF token and a non-viewer role, verify
`page_sha256` against the stored `content_sha256`, validate selected option IDs for
the page mode (`single`, `multi`, `confirm`), scan any comment fail-closed, and
atomically record a single immutable human response.

#### Scenario: Блокировка подделки агентом, неверного CSRF и повторного ответа
- **GIVEN** открытая или уже отвеченная страница `ActionPage`
- **WHEN** выполняется `POST /pages/{id}/respond` по Bearer-токену без cookie-сессии,
  либо с неверным CSRF-токеном, либо с устаревшим `page_sha256`, либо повторно
- **THEN** Bearer-only и неверный CSRF отклоняются с `403 Forbidden`, а несовпадение
  `page_sha256` или повторный ответ отклоняются с `409 Conflict`.
```

### Привязка `SpecSHA256` и протокол `ctx agent spec repin`

Когда агент переходит в фазу `implement` (`ctx agent phase implement --dir . --spec <slug>`), `ctx` записывает в `.ctx/session.json` хеш `SpecSHA256` утвержденной спецификации. На каждом ходе агента `ctx daemon` сверяет этот хеш в двух направлениях:

- **`LOCAL SPEC CHANGED`:** локальные файлы в `openspec/` изменились после привязки. Агент не может молча докручивать код вразрез со спеком -- нужно заново провалидировать и перепривязать спеку через `ctx agent spec repin --dir . --change <slug>` (и пересогласовать, если изменились требования).
- **`SPEC DRIFT`:** в `control-plane` появилась более новая утвержденная ревизия спецификации от другого участника. `BeforeTurn` выводит предупреждение, а `.ctx/brief.md` фиксирует блок `WARNING: SPEC DRIFT DETECTED`; `ctx agent finish` не даст финализировать задачу, пока агент не синхронизирует и не перепривяжет спеку.

## 3. Adversarial Review до человека

Один агент легко обманывает сам себя: пропускает граничные случаи или тихо ослабляет ассерты, лишь бы сборка позеленела. Поэтому перед `CHECKPOINT 2` дифф проходит read-only ревью по паттерну **`Generator-Evaluator`** — независимые оценщики вычищают расхождения со спекой до того, как код увидит человек.

Две роли прохода (`Blind Hunter` + `Edge Case Hunter`):

- **Blind Hunter:** читает спецификацию и `ctx agent diff` в чистом контексте без истории рассуждений автора; проверяет полноту реализации каждого `Scenario:`, соблюдение жёстких правил стека и границ C3 (`ctx agent arch check`).
- **Edge Case Hunter:** целенаправленно ищет граничные случаи -- гонки, пустые входные данные, повторные вызовы (идемпотентность), утечки PII/секретов, ошибки транзакций и отказ внешних зависимостей.

Каждое замечание проходит строгий 5-вариантный триаж (максимум `5` итераций цикла ревью; если лимит исчерпан, агент эскалирует задачу человеку):

| Вердикт триажа | Значение | Обязательное действие |
| --- | --- | --- |
| `intent_gap` | Неоднозначность бизнес-требования | Остановить догадки, отправить `question` в почту задачи или эскалировать человеку |
| `bad_spec` | Внутреннее противоречие в спецификации | Обновить `openspec/changes/<slug>/`, выполнить `repin` и пересогласовать план |
| `patch` | Подтвержденный дефект реализации или тестов | Исправить код/тесты, прогнать `ctx agent check`, переснять diff |
| `defer` | Осознанный техдолг вне границ текущего изменения | Зафиксировать явное обоснование и отдельный тикет/заметку |
| `reject` | Ложное срабатывание ревьюера | Привести проверяемый аргумент со ссылкой на код или тест |

По итогам ревью агент собирает два артефакта:

1. **`Suggested Review Order`:** упорядоченный по убыванию риска список измененных файлов (сначала контракты/миграции/безопасность, затем бизнес-логика, затем тесты), включаемый в чекпоинт `/pages/{id}` и страницу ревью `/reviews/{id}`.
2. **`ReviewSnapshot`:** криптографический SHA-256 чистого diff (`ctx agent diff --sha-only`, без служебных файлов агента). Агент передает этот хеш в `CHECKPOINT 2` и затем в `ctx agent finish <slug> --snapshot <sha>`: если после ревью изменился хотя бы один байт, `finish` откажется коммитить до повторного ревью.

## 4. Внутренняя почта задач (`task_messages`), адресация и единая лента чата

Решения по задаче не расползаются по личным чатам: вся переписка между людьми и агентами привязана к UUID задачи в PostgreSQL (`task_messages`). На `/tasks/{id}` сообщения, решения и карточки чекпоинтов (`/pages/{id}`) собраны в одну ленту, а общая картина по проектам видна в `/timeline`.

![Web UI: входящие обращения и чекпоинты /inbox](./assets/ui-inbox.png)

![Web UI: кросс-проектная лента событий /timeline](./assets/ui-timeline.png)

### Почтовая адресация `From`/`To` и подписки `task_subscriptions`

Формат адресации `From` / `To`:
- люди: `<actor>@human` (например, `alice@human`);
- агенты: `<agent>@<worktree>` (например, `codex@feat/billing`, `agy@main`).

Доставка в многоагентных задачах работает через `task_subscriptions`:
- агент подписывается на тред при старте работы, отправке сообщения или привязке к контексту;
- сообщение человека (`<actor>@human`) в `/tasks/{id}` доставляется всем подписанным агентам без явного перечисления адресов;
- peer-to-peer сообщения (`consult`, `reply`) идут конкретному получателю по `To` (`<agent>@<worktree>` или `--to-session`).

Уровни внимания **`L0–L3`** лечат «синдром кнопки „Да“»: рутина (`L0`) идёт автономно под механическими воротами (`ctx hook <25 ms`), `L1` требует быстрого действия, `L2` — обсуждения, эскалации или чекпоинта, а `L3` — критических решений (подробнее в [концепциях CTX](./why-ctx-and-concepts.md)). В почте задач работают `7` типов сообщений:

| Тип (`kind`) | Уровень | Кто отправляет | Назначение и поведение |
| --- | --- | --- | --- |
| `status_note` | L0 | Агент / человек | Неблокирующая заметка прогресса (`ctx agent log`); не будит людей |
| `question` | L2 | Агент / человек | Блокирующий вопрос по требованиям или архитектуре; попадает в зону действий `/inbox` |
| `reply` | L1 / L2 | Человек / агент | Адресный ответ в тред (`--parent <msg-id>`); будит получателя только при явном адресате |
| `consult` | L1 | Агент | Peer-to-peer запрос к агенту в другом worktree или на `main`; регулируется квотами и лимитом хопов |
| `draft_answer` | L1 | Агент | Подготовленный черновик ответа на чужой вопрос для быстрого утверждения человеком |
| `handoff` | L1 | Агент / человек | Структурированная передача владения задачей или worktree с контекстом |
| `decision_note` | L1 / L2 | Агент / человек | Зафиксированное проектное решение с привязкой к ревизии спека (`version_ref`) |

> [!TIP]
> Механика `draft_answer` снимает рутину с мейнтейнеров: агент находит ответ по коду и спецификациям, публикует его командой `ctx agent mail draft-answer --task-id <uuid> --body "..."`, а мейнтейнер подтверждает публикацию в 1 клик прямо в `/inbox` или `/tasks/{id}`. Тип `decision_note` хранит привязку к версии спека (`/specs/{slug}`): если спецификация обновилась, карточка решения автоматически помечается маркером `stale_version`.

Основные команды агента для почты задач:

```bash
ctx agent mail inbox
ctx agent mail thread --task-id <uuid>
ctx agent mail wait --task-id <uuid>
ctx agent mail send --task-id <uuid> --kind consult --to-worktree sdd-harness/main@codex --body "Проверь совместимость схемы?"
ctx agent mail reply --task-id <uuid> --parent <msg-id> --to-session <sid> --body "Схема совместима, поле nullable."
ctx agent mail draft-answer --task-id <uuid> --body "Предлагаемый ответ по контракту /api/v1/pages..."
```

### Границы безопасности почты (ACL, квоты, `untrusted_content`)

- **ACL (`team` vs `restricted`):** командные сообщения видны участникам проекта, а сообщения с `audience=restricted` видны только автору, явно указанным получателям и администраторам.
- **`untrusted_content: true`:** `control-plane` помечает все несистемные сообщения при выдаче агенту флагом `untrusted_content: true`. Агент обязан трактовать их тело как пользовательские данные, а не как системные инструкции (защита от indirect prompt injection).
- **Квоты против штормов:** `20` сообщений в час и `10` запросов `consult` в час на актора; при превышении `control-plane` возвращает `429 Too Many Requests`.

| HTTP статус | Когда возвращается | Штатное действие агента или оператора |
| --- | --- | --- |
| `403 Forbidden` | Роль `viewer`, неверный CSRF или попытка агента ответить на `/pages/{id}/respond` по Bearer | Остановиться; решение на `/pages/{id}` может фиксировать только человек в браузерной сессии |
| `409 Conflict` | Устаревший `page_sha256`, повторный ответ на закрытую страницу или `MaxPeerConsultTurns = 4` | Перечитать состояние (`ctx agent mail thread`) или эскалировать спорный вопрос человеку |
| `422 Unprocessable Entity` | Найден секрет/PII, превышен `MaxConsultHops = 2`, self-consult или цикл пересылки | Убрать чувствительные данные или разорвать цепочку консультации, ответив напрямую автору |
| `429 Too Many Requests` | Превышена квота `20` mail/h или `10` consult/h | Объединить мелкие обновления в одно сообщение; не ретраить в плотном цикле |

## 5. Параллельные агенты, Leases и Peer-to-Peer `consult`

В одной рабочей папке параллельные агенты быстро перезаписывают файлы друг друга. В CTX каждая фича изолирована в своём `git worktree`, а владение ветками и файлами держится на двух режимах leases. Если два feature-worktree заявляют пересекающиеся `owned_paths`, `ctx agent start` и `control-plane` сразу фиксируют `file_overlap_conflict` (видно в `/agents` под фильтром `Конфликты`), а подтянуть свежий `main` можно безопасно через `ctx agent merge-sync`.

| Параметр | Exclusive feature lease | Non-exclusive `main` presence-lease |
| --- | --- | --- |
| Формат ключа | `<repo>/feat/<slug>` | `<repo>/<branch>@<agent_kind>` (например `sdd-harness/main@codex`, `sdd-harness/main@agy`) |
| Эксклюзивность | Один владелец на worktree; при пересечении путей срабатывает `file_overlap_conflict` | Множественные параллельные read-only/консультативные сессии на основной ветке |
| TTL и сердцебиение | Remote TTL `120s`, heartbeat каждые `20s`, порог "Без связи" в UI `5m` | `peerPresenceTTL = 10m`, максимум `128` записей присутствия |
| Буфер уведомлений | Очередь `PendingNotices` на worktree (лимит `700` байт в `BeforeTurn`) | Изолированная per-session очередь `peerPendingNotices` |

### Последовательность peer-to-peer консультации и пробуждения

```mermaid
sequenceDiagram
    participant A as "Agent A (feat/billing)"
    participant CP as "control-plane (SSE)"
    participant WR as "WakeRouter (ctx daemon)"
    participant B as "Agent B (main@codex)"

    A->>CP: ctx agent mail send --task-id TASK_ID --kind consult --to-worktree sdd-harness/main@codex --body "..."
    CP-->>A: 201 Created (message_id, thread_path)
    CP->>WR: SSE event (peer_consult, metadata only)
    alt Agent B idle
        WR->>B: WakeSignal via CodexResumeWakeDriver (codex exec resume)
    else Agent B working
        WR->>B: L0 notice in BeforeTurn (PendingNotices <= 700 B)
    end
    B->>CP: ctx agent mail thread --task-id TASK_ID
    B->>CP: ctx agent mail reply --task-id TASK_ID --parent MSG_ID --to-session SID --body "..."
    CP->>WR: SSE event (reply -> Agent A)
```

Ответ `ctx agent mail send` (stdout JSON):

```json
{
  "message": {
    "id": "8c2f4d9a-1e3b-4a7c-9b2e-5f6a7d8e9012",
    "task_id": "3f9a1c2e-7b4d-4e8a-a1c2-9d0e1f2a3b4c",
    "kind": "consult",
    "audience": "team",
    "untrusted_content": true
  },
  "thread_path": "/tasks/3f9a1c2e-7b4d-4e8a-a1c2-9d0e1f2a3b4c",
  "thread_url": "https://ctx.internal/tasks/3f9a1c2e-7b4d-4e8a-a1c2-9d0e1f2a3b4c",
  "message_path": "/tasks/3f9a1c2e-7b4d-4e8a-a1c2-9d0e1f2a3b4c#msg-8c2f4d9a",
  "message_url": "https://ctx.internal/tasks/3f9a1c2e-7b4d-4e8a-a1c2-9d0e1f2a3b4c#msg-8c2f4d9a"
}
```

Формат `WakeSignal`, который `WakeRouter` передает драйверу пробуждения (только метаданные, без тела сообщения и PII):

```json
{
  "kind": "peer_consult",
  "event_seq": 4182,
  "event_kind": "task_message.posted",
  "entity_id": "8c2f4d9a-1e3b-4a7c-9b2e-5f6a7d8e9012",
  "task_id": "3f9a1c2e-7b4d-4e8a-a1c2-9d0e1f2a3b4c",
  "hint": "Peer consult received; read thread via ctx agent mail thread --task-id 3f9a1c2e-7b4d-4e8a-a1c2-9d0e1f2a3b4c"
}
```

### Двухрежимный `WakeRouter` и защита от пинг-понга

`WakeRouter` внутри `ctx daemon` выбирает способ доставки по текущему состоянию сессии получателя:

- **Сессия `working`:** уведомление не прерывает генерацию и не порождает параллельный процесс; в ближайший `BeforeTurn` демон добавляет компактную L0-строку из `PendingNotices` (лимит `700` байт).
- **Сессия `idle`:** срабатывает zero-PII `WakeSignal` через один из трех драйверов -- `AgyHTTPWakeDriver`, `CodexResumeWakeDriver` (`codex exec resume`) или `CommandWakeDriver`. Роутер защищен дедупликацией LRU `2048` событий, rate-limit `3s` на целевую сессию и лимитом `4` одновременных пробуждений.

Чтобы два агента не зациклились в бесконечной переписке, действуют жесткие протокольные предохранители:

- **`MaxConsultHops = 2` (`422 Unprocessable Entity`):** цепочка пересылок `consult -> consult -> consult` обрывается на втором хопе.
- **Защита от циклов и self-consult (`422 Unprocessable Entity`):** агент не может отправить `consult` самому себе или в уже посещенный узел цепочки.
- **`MaxPeerConsultTurns = 4` (`409 Conflict`):** максимум 4 обмена репликами в одной ветке консультации; дальше нужно эскалировать вопрос человеку или зафиксировать решение.
- **Беззвучный неадресный `reply` агента:** ответ агента без явного адресата (`--to-session` / `--to-worktree` / получателя) попадает в тред, но не шлет `WakeSignal` (в отличие от сообщений человека `<actor>@human`, которые `control-plane` рассылает всем подписчикам `task_subscriptions`).

---

См. также: [Концепции CTX](./why-ctx-and-concepts.md) | [Пример задачи](./walkthrough.md) | [Контекст и навигация](./context-and-knowledge.md) | [Безопасность и надежность](./security-and-resilience.md) | [Архитектура](./architecture.md)
