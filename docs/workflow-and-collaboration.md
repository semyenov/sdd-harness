Навигация: [Обзор](./README.md) | [Пример задачи](./walkthrough.md) | [Архитектура](./architecture.md) | [Безопасность](./security-and-resilience.md) | **Процесс и почта** | [Контекст и навигация](./context-and-knowledge.md) | [Старт и демо](./quickstart-and-demo.md) | [Презентация](./ctx-team-presentation.md)

# Рабочий процесс SDD, ревью и координация агентов

Этот документ описывает операционную модель CTX (`sdd-harness`): как задача проходит путь от постановки до слияния, почему спецификация защищена криптографической привязкой `SpecSHA256`, как работает предчеловеческое ревью, как устроена внутренняя почта задач (`task_messages`) и как параллельные агенты координируются через leases, peer-to-peer `consult` и `WakeRouter`.

Сквозной разбор живой фичи с логами приведен в [примере задачи](./walkthrough.md), инженерные концепции и источники практик -- в [обзоре концепций CTX](./why-ctx-and-concepts.md), модель безопасности и перехват хуков -- в [документе по безопасности](./security-and-resilience.md), а устройство контекста и Web UI -- в [контексте и навигации](./context-and-knowledge.md).

## 1. Пятиэтапный цикл SDD и выбор маршрута

CTX реализует модель **`Spec-Anchored` SDD** (по таксономии Martin Fowler: `Spec-First` / `Spec-Anchored` / `Spec-As-Source`): спецификация не выбрасывается после генерации кода, а остается закрепленной за реализацией на всем жизненном цикле задачи, смещая узкое место от написания кода к его детерминированной верификации.

Любая работа в репозитории проходит через детерминированный цикл из пяти шагов с двумя обязательными контрольными точками с участием человека (`CHECKPOINT 1` и `CHECKPOINT 2`). При отказе на любой точке процесс возвращается ровно на предыдущий рабочий этап без потери истории.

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

Ключевые команды переходов на каждом шаге:

0. **Триаж предложений (`proposal -> task`):** входящие предложения от людей и агентов попадают в `/proposals`, где мейнтейнер проводит быстрый триаж (принять, уточнить или отклонить). Принятый proposal конвертируется в задачу `/tasks/{id}` с сохранением истории и контекста.
1. **Step 1 (Brief & Route):** агент вызывает `ctx agent brief`, оценивает масштаб изменений и выбирает маршрут (`Full SDD` или `One-Shot`).
2. **Step 2 (Spec):** `ctx agent start <slug>` создает изолированный worktree `feat/<slug>` в фазе `phase=spec` и каркас в `openspec/changes/<slug>/`. После заполнения контракта агент проверяет его через `ctx agent spec validate --dir . --change <slug>`.
3. **CHECKPOINT 1 и авто-возобновление:** агент публикует чекпоинт плана командой `ctx agent checkpoint create --stage plan --dir . --change <slug>` и переходит в ожидание через `ctx agent page wait --id <page-id>`. Человек открывает `/pages/{id}` (или компактную карточку чекпоинта прямо в ленте `/tasks/{id}`) и фиксирует выбор `[A] Утвердить` (по точному `content_sha256`) или `[B] Правки спека`. После утверждения `ctx agent page wait` завершается с результатом выбора, и агент автоматически возобновляет работу без ручного пинга.
4. **Step 3 (Implement) и Step 4 (Adversarial Review):** после утверждения агент переводит worktree в `phase=implement`, реализует задачи из `tasks.md`, прогоняет `ctx agent check`, затем выполняет внутреннее ревью (раздел 3) и снимает `ReviewSnapshot` через `ctx agent diff --sha-only`.
5. **CHECKPOINT 2 и Step 5 (Finish & Sync):** агент публикует `ctx agent checkpoint create --stage review --dir . --change <slug>`. После решения `[A] Принять и слить` на `/pages/{id}` выполняется `ctx agent finish <slug> --dir . --snapshot <sha> --commit "<msg>" --merge --cleanup`, который сверяет `SpecSHA256` и `ReviewSnapshot`, архивирует изменение, делает коммит, сливает ветку, удаляет worktree и синхронизирует OpenViking.

### Матрица выбора маршрута (`Full SDD` vs `One-Shot`)

| Критерий blast radius | Full SDD (отдельный worktree + оба чекпоинта) | One-Shot (быстрый локальный проход) |
| --- | --- | --- |
| Затронутый код | Production-код в `cmd/`, `internal/`, миграции SQL, контракты API | Только опечатки, документация, комментарии или один локальный unit-тест |
| Изменение поведения | Новые требования, схемы БД, маршруты, ACL, политики безопасности | Поведение и публичные контракты не меняются |
| Кросс-сервисный эффект | Затрагивает смежные модули, worktree других агентов или манифест C4 | Изолированная правка в 1-2 файлах без смены контрактов |
| Обязательность OpenSpec | Обязателен полный пакет в `openspec/changes/<slug>/` | Не требует нового изменения OpenSpec при отсутствии сдвига контракта |

## 2. Двухзонный контракт OpenSpec и защита от дрейфа

Изменение в `openspec/changes/<slug>/` разделено на две зоны ответственности: бизнес-контракт (что именно должна делать система и по каким критериям приемки) и технический план (как это реализуется в коде). Такой двухзонный контракт в версионируемых файлах решает "проблему сменной работы" (Anthropic Long-Running Harnesses): состояние и решения выносятся из эфемерных чатов в репозиторий, поэтому каждая новая сессия агента стартует с точного контракта, а не с амнезии, и не может незаметно подогнать требования под случайный код.

| Файл | Зона контракта | Назначение и проверяемые инварианты |
| --- | --- | --- |
| `proposal.md` | Бизнес-контракт | Мотивация, границы изменения, риски, YAML frontmatter (`wave`, `owned_paths`, `depends_on`) |
| `specs/<capability>/spec.md` | Бизнес-контракт | Дельта-требования `SHALL` и проверяемые сценарии `GIVEN / WHEN / THEN` |
| `design.md` | Техническая реализация | Архитектурные решения, схемы данных, контракты HTTP/SQL, trade-offs |
| `tasks.md` | Техническая реализация | Атомарный чек-лист шагов реализации; отмечается через `ctx agent task done <N>` |

Пример YAML frontmatter в `openspec/changes/<slug>/proposal.md`, который используется для планирования волн (`ctx agent wave plan`) и раннего обнаружения пересечений файлов между параллельными worktree:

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

Ниже приведен фрагмент реальной спецификации из `openspec/specs/action-pages/spec.md`, задающий проверяемый контракт приемки:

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

При переходе в фазу `implement` (`ctx agent phase implement --dir . --spec <slug>`) в `.ctx/session.json` фиксируется хеш `SpecSHA256` утвержденной спецификации. На каждом ходе агента `ctx daemon` сверяет этот хеш в двух направлениях:

- **`LOCAL SPEC CHANGED`:** локальные файлы в `openspec/` изменены после привязки. Агент не может молча докручивать код вразрез со спеком -- требуется валидация и переприкрепление через `ctx agent spec repin --dir . --change <slug>` (с повторным согласованием, если изменены требования).
- **`SPEC DRIFT`:** в `control-plane` появилась более новая утвержденная ревизия спецификации от другого участника. `BeforeTurn` выводит предупреждение, а `.ctx/brief.md` фиксирует блок `WARNING: SPEC DRIFT DETECTED`; финализация `ctx agent finish` блокируется до синхронизации и перепривязки.

## 3. Adversarial Review до человека

Перед публикацией `CHECKPOINT 2` агент обязан провести внутреннее состязательное ревью в режиме read-only по паттерну **`Generator-Evaluator`** (разделение генерации кода и независимой проверки): вместо самооценки одного агента, склонного объявлять задачу готовой с ослабленными тестами, изменения проверяют независимые оценщики, чтобы человек оценивал осмысленные архитектурные решения, а не отлавливал пропущенные `nil`-проверки или расхождения со спеком.

Две независимые роли прохода (`Blind Hunter` + `Edge Case Hunter`):

- **Blind Hunter:** читает спецификацию и `ctx agent diff` в чистом контексте без истории рассуждений автора; проверяет полноту реализации каждого `Scenario:` и соблюдение инвариантов стека.
- **Edge Case Hunter:** целенаправленно ищет граничные случаи -- гонки, пустые входные данные, повторные вызовы (идемпотентность), утечки PII/секретов, ошибки транзакций и отказ внешних зависимостей.

Каждое замечание проходит строгий 5-вариантный триаж (максимум `5` итераций цикла ревью; при исчерпании лимита задача принудительно эскалируется человеку):

| Вердикт триажа | Значение | Обязательное действие |
| --- | --- | --- |
| `intent_gap` | Неоднозначность бизнес-требования | Остановить догадки, отправить `question` в почту задачи или эскалировать человеку |
| `bad_spec` | Внутреннее противоречие в спецификации | Обновить `openspec/changes/<slug>/`, выполнить `repin` и пересогласовать план |
| `patch` | Подтвержденный дефект реализации или тестов | Исправить код/тесты, прогнать `ctx agent check`, переснять diff |
| `defer` | Осознанный техдолг вне границ текущего изменения | Зафиксировать явное обоснование и отдельный тикет/заметку |
| `reject` | Ложное срабатывание ревьюера | Привести проверяемый аргумент со ссылкой на код или тест |

По итогам ревью формируются два артефакта:

1. **`Suggested Review Order`:** упорядоченный по убыванию риска список измененных файлов (сначала контракты/миграции/безопасность, затем бизнес-логика, затем тесты), включаемый в чекпоинт `/pages/{id}` и страницу ревью `/reviews/{id}`.
2. **`ReviewSnapshot`:** криптографический SHA-256 чистого diff (`ctx agent diff --sha-only`, без служебных файлов агента). Этот хеш передается в `CHECKPOINT 2` и затем в `ctx agent finish <slug> --snapshot <sha>`: если после ревью изменился хотя бы один байт, финализация завершается отказом до повторного ревью.

## 4. Внутренняя почта задач (`task_messages`), адресация и единая лента чата

Вместо разрозненных чатов вся асинхронная переписка между людьми и агентами привязана к UUID задачи и хранится в PostgreSQL (`task_messages`). На странице задачи `/tasks/{id}` сообщения, решения и компактные карточки чекпоинтов (`/pages/{id}`) объединены в единую хронологическую ленту чата, а общая кросс-проектная активность доступна в `/timeline`.

### Почтовая адресация `From`/`To` и подписки `task_subscriptions`

Каждое сообщение использует единый почтовый формат адресации `From` / `To`:
- люди адресуются как `<actor>@human` (например, `alice@human`);
- агенты адресуются как `<agent>@<worktree>` (например, `codex@feat/billing`, `agy@main`).

Для предсказуемой доставки в многоагентных задачах используется таблица подписок `task_subscriptions`:
- агент автоматически подписывается на тред задачи при старте работы, отправке сообщения или явной привязке к контексту;
- когда человек (`<actor>@human`) пишет сообщение в тред задачи `/tasks/{id}`, оно доставляется всем агентам, подписанным на этот контекст через `task_subscriptions`, без необходимости вручную перечислять их адреса;
- адресные peer-to-peer сообщения между агентами (`consult`, `reply`) направляются конкретному получателю по `To` (`<agent>@<worktree>` или `--to-session`).

Сообщения и точки вмешательства человека в CTX организованы по модели уровней риска и внимания **`L0-L3`**, направленной против `Approval Fatigue` (по данным Anthropic Sandboxing, постоянные микро-подтверждения приводят к ~93% автоматических нажатий "Approve", тогда как жесткие технические границы снижают число ручных подтверждений на 84%). Рутинные операции (`L0`) выполняются автономно и фиксируются в хронологии, а человек вовлекается только в значимых точках (`L1` быстрое действие/уточнение, `L2` обсуждение, эскалация и чекпоинты плана/ревью, `L3` критические изменения). Подробнее о концептуальной базе -- в [обзоре концепций CTX](./why-ctx-and-concepts.md).

В почте задач сообщения классифицируются по `7` типам и уровням внимания (`L0` фон, `L1` быстрое действие, `L2` обсуждение/эскалация):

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
- **`untrusted_content: true`:** все несистемные сообщения при выдаче агенту помечаются флагом `untrusted_content: true`. Агент обязан трактовать их тело как пользовательские данные, а не как системные инструкции (защита от indirect prompt injection).
- **Квоты против штормов:** `20` сообщений в час и `10` запросов `consult` в час на актора; при превышении `control-plane` возвращает `429 Too Many Requests`.

| HTTP статус | Когда возвращается | Штатное действие агента или оператора |
| --- | --- | --- |
| `403 Forbidden` | Роль `viewer`, неверный CSRF или попытка агента ответить на `/pages/{id}/respond` по Bearer | Остановиться; решение на `/pages/{id}` может фиксировать только человек в браузерной сессии |
| `409 Conflict` | Устаревший `page_sha256`, повторный ответ на закрытую страницу или `MaxPeerConsultTurns = 4` | Перечитать состояние (`ctx agent mail thread`) или эскалировать спорный вопрос человеку |
| `422 Unprocessable Entity` | Найден секрет/PII, превышен `MaxConsultHops = 2`, self-consult или цикл пересылки | Убрать чувствительные данные или разорвать цепочку консультации, ответив напрямую автору |
| `429 Too Many Requests` | Превышена квота `20` mail/h или `10` consult/h | Объединить мелкие обновления в одно сообщение; не ретраить в плотном цикле |

## 5. Параллельные агенты, Leases и Peer-to-Peer `consult`

Несколько агентов могут одновременно работать в одном репозитории без перезаписи файлов друг друга благодаря двум режимам владения (leases). Если два feature-worktree заявляют пересекающиеся `owned_paths`, `ctx agent start` и `control-plane` фиксируют `file_overlap_conflict` (отображается в `/agents` под фильтром `Конфликты`), а актуализация ветки от `main` выполняется безопасной командой `ctx agent merge-sync`.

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

Реальный формат ответа `ctx agent mail send` (возвращается в stdout JSON):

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

Реальный формат `WakeSignal`, который `WakeRouter` передает драйверу пробуждения (строго метаданные -- без тела сообщения, комментариев и PII):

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

- **Сессия `working`:** уведомление не прерывает генерацию и не порождает параллельный процесс; в ближайший `BeforeTurn` инжектируется компактная L0-строка из `PendingNotices` (лимит `700` байт).
- **Сессия `idle`:** срабатывает zero-PII `WakeSignal` через один из трех драйверов -- `AgyHTTPWakeDriver`, `CodexResumeWakeDriver` (`codex exec resume`) или `CommandWakeDriver`. Роутер защищен дедупликацией LRU `2048` событий, rate-limit `3s` на целевую сессию и лимитом `4` одновременных пробуждений.

Чтобы два агента не зациклились в бесконечной переписке, действуют жесткие протокольные предохранители:

- **`MaxConsultHops = 2` (`422 Unprocessable Entity`):** цепочка пересылок `consult -> consult -> consult` обрывается на втором хопе.
- **Защита от циклов и self-consult (`422 Unprocessable Entity`):** агент не может отправить `consult` самому себе или в уже посещенный узел цепочки.
- **`MaxPeerConsultTurns = 4` (`409 Conflict`):** максимум 4 обмена репликами в одной ветке консультации; далее требуется эскалация человеку или фиксация решения.
- **Беззвучный неадресный `reply` агента:** ответ агента без явного адресата (`--to-session` / `--to-worktree` / получателя) сохраняется в тред, но не генерирует `WakeSignal` (в отличие от сообщений человека `<actor>@human`, которые рассылаются всем подписчикам `task_subscriptions`).

---

См. также: [Концепции CTX](./why-ctx-and-concepts.md) | [Пример задачи](./walkthrough.md) | [Контекст и навигация](./context-and-knowledge.md) | [Безопасность и надежность](./security-and-resilience.md) | [Архитектура](./architecture.md)
