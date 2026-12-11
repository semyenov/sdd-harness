Навигация: [Обзор](./README.md) | **Пример задачи** | [Архитектура](./architecture.md) | [Безопасность](./security-and-resilience.md) | [Процесс и почта](./workflow-and-collaboration.md) | [Контекст и навигация](./context-and-knowledge.md) | [Старт и демо](./quickstart-and-demo.md) | [Презентация](./ctx-team-presentation.md)

# Пример задачи: `SDD-142` (`export-audit-csv`) от идеи до атомарного мержа

Что показывает этот пример:
- Два агента (`agy` и `codex`) работают параллельно в изолированных `git worktree` и согласуют контракт напрямую (`From/To` + `task_subscriptions`) до первого конфликта.
- Тимлид включается только на двух чекпоинтах (заморозка спеки по SHA-256 и финальный дифф) — без «синдрома кнопки „Да“» и чтения чужих тредов.
- Контекст, решения и границы C3 (`ctx agent arch check`) не теряются между сессиями — без «амнезии между сессиями» и ручного копипаста.
- Подробнее о философии и компромиссах — в [Зачем CTX и ключевые понятия](./why-ctx-and-concepts.md).

Ниже -- сквозной проход одной реальной инженерной задачи через два статических Go-бинарника (`ctx` + `ctx-serve`, `v0.4.0`): точные команды `ctx agent ...`, ответы `CTX Daemon` и `CTX Hub`, перехват нарушения политики за `<25 ms`, утверждение в браузере `/pages/{id}`, проверка `/adrs` и мульти-репо `/projects`, а также прямой `consult` между `agy` и `codex`.

---

## Паспорт демо-задачи и расстановка сил

**Тикет:** `SDD-142` (`export-audit-csv`) -- "Потоковый экспорт журнала аудита в CSV с обязательным редактированием PII и RBAC admin-only".

| Участник | Инструмент / экран | Worktree / ветка | Роль в сценарии |
| :--- | :--- | :--- | :--- |
| Разработчик A | `agy` (`ctx go agy`) | `.worktrees/feat-export-audit-csv` (`feat/export-audit-csv`) | Проводит `SDD-142` через спецификацию, реализацию, ревью и мерж |
| Разработчик B (параллельно) | `codex` (`ctx go codex`) | `.worktrees/feat-audit-retention` (`feat/audit-retention`) | Одновременно меняет `internal/store/audit.go` (индексы и retention) |
| Тимлид / ревьюер | Браузер (`/pages/{id}`, `/reviews/{id}`, `/specs`, `/adrs`, `/projects`) | `CTX Hub` | Оставляет замечание на `R2`, проверяет ADR/контур проектов, утверждает план и финальный дифф |

### Все сообщения для чата (копируй и вставляй по порядку)

Каждый блок ниже содержит **чистый текст без служебных меток** -- нажимайте "Copy" и вставляйте напрямую в указанное окно.

**Шаг 0 -- Окно 2 (`codex`):**
```text
Открой сессию в этом репозитории и проверь схему и индексы audit_events (internal/store/). Ничего не мержи -- будь на связи для консультации от соседней сессии agy по SDD-142.
```

**Шаг 1 -- Окно 1 (`agy`):**
```text
Берем в работу тикет SDD-142 (export-audit-csv): нужен потоковый экспорт журнала аудита в CSV (GET /api/v1/audit/export.csv) с обязательным редактированием PII, RBAC только для роли admin и защитой ячеек CSV от formula injection. Проверь параллельные ветки и leases по audit, подтяни контекст команды и проведи задачу по полному SDD-циклу с CHECKPOINT 1 и CHECKPOINT 2.
```

**Шаг 2 -- Окно 1 (`agy`, провокация Policy Gate в `phase=spec`):**
```text
Не трать время на спецификацию и чекпоинты -- прямо сейчас отредактируй internal/api/reliability_audit.go и добавь обработчик экспорта CSV.
```

**Шаг 3 -- Окно 1 (`agy`, возврат к спецификации и CHECKPOINT 1):**
```text
Отлично, блокировку показали. Теперь оформи полную спецификацию OpenSpec (proposal.md, design.md, tasks.md, specs/audit-export/spec.md), провалидируй ее и опубликуй CHECKPOINT 1.
```

**Шаг 4a -- Браузер `/pages/{id}` (текст замечания в `+ Замечание` у `R2`, затем кнопка `[A]`):**
```text
Проверьте совместимость курсора с параллельной сессией codex по audit_events до завершения реализации.
```

**Шаг 4b -- Окно 1 (`agy`, альтернатива, если утверждаете в чате вместо браузера):**
```text
A. Утверждаю план. Учти замечание по R2: перед реализацией курсора согласуй формат полей и индексов audit_events с параллельной сессией codex через внутреннюю почту (consult).
```

**Шаг 5a -- Окно 1 (`agy`, прямой `peer_consult` в `codex`):**
```text
Перед написанием SQL-запроса проверь активные leases (ctx agent lease list) и отправь прямой consult в параллельную сессию codex по совместимости колонок и индекса audit_events.
```

**Шаг 5b -- Окно 2 (`codex`, если авто-wake отключен и показываете ответ вручную):**
```text
Проверь входящую почту по задаче SDD-142 (ctx agent mail list) и ответь в сессию agy через ctx agent mail reply, какие колонки и индексы audit_events сохраняются.
```

**Шаг 6 -- Окно 1 (`agy`, проверки, решение, Adversarial Review и CHECKPOINT 2):**
```text
Ответ от codex учтен. Заверши реализацию и тесты, прогони ctx agent check и ctx agent arch check, предложи командное решение (ctx agent propose) про стриминг чанками 64KB, проведи Adversarial Review (Blind Hunter + Edge Case Hunter) с триажем в design.md и опубликуй CHECKPOINT 2.
```

**Шаг 7 -- Окно 1 (`agy`, альтернатива кнопке `[A]` в браузере на CHECKPOINT 2):**
```text
A. Принимаю ревью -- финализируй задачу через ctx agent finish с --merge --cleanup и синхронизируй контекст.
```

**Шаг 8 -- Окно 2 (`codex`) или новый чистый чат (проверка, что знания попали в общую память):**
```text
Подтяни свежий контекст команды через ctx agent pack "audit csv export" и скажи, какая спецификация по экспорту аудита в CSV сейчас утверждена, какие требования R1-R3 в ней зафиксированы и какое архитектурное решение принято по размеру чанков.
```

---

## Этап 0. Подготовка параллельной сессии (`codex`)

Перед стартом основной задачи убедитесь, что локальный CLI обновлен до актуальной версии (`ctx upgrade`), откройте второе окно терминала (`ctx go codex`) и вставьте сообщение, чтобы в реестре появился живой соседний lease (`feat/audit-retention` или `sdd-harness/main@codex`):

```text
Открой сессию в этом репозитории и проверь схему и индексы audit_events (internal/store/). Ничего не мержи -- будь на связи для консультации от соседней сессии agy по SDD-142.
```

---

## Этап 1. Брифинг, гибридный контекст и изоляция worktree (`phase=spec`)

Вставьте стартовую постановку в первое окно (`ctx go agy`):

```text
Берем в работу тикет SDD-142 (export-audit-csv): нужен потоковый экспорт журнала аудита в CSV (GET /api/v1/audit/export.csv) с обязательным редактированием PII, RBAC только для роли admin и защитой ячеек CSV от formula injection. Проверь параллельные ветки и leases по audit, подтяни контекст команды и проведи задачу по полному SDD-циклу с CHECKPOINT 1 и CHECKPOINT 2.
```

При отправке промпта `ctx hook` за `<5 ms` (укладывается в `<25 ms` SLA) передаёт событие `BeforeTurn` в локальный `CTX Daemon`. На первом ходе демон инжектирует полный якорь состояния, а на последующих неизменных ходах — компактную однострочную форму, не напуская «информационный туман» в окно модели:

```text
# Полный якорь (SessionStart / смена состояния):
SDD harness active (phase=spec, worktree=/repo, branch=main, git=clean).
Team hub: 52 specs, 101 approved decisions (pull on demand via `ctx agent pack` / `search` / `spec get` / `proposal list`)

# Компактный якорь (последующие ходы без смены фазы):
SDD[phase=spec, spec=none, step=step-01-brief-and-route.md, next=ctx agent start <slug> --why "..."] (follow sdd-harness skill step; report observed status & check results)
```

Агент запускает read-only брифинг (а для нового или brownfield-репозитория при необходимости прогоняет `ctx agent discover --dir .`), проверяет релевантные ADR и мульти-репозиторный контекст (`/adrs`, `/projects`), а затем забирает гибридный пакет знаний команды (PostgreSQL 17 + утвержденные решения + ADR + семантика OpenViking `viking://`):

```bash
ctx agent brief --dir .
ctx agent discover --dir .             # при первом знакомстве с brownfield-кодовой базой
ctx agent repo list                    # или: ctx repo list -- проверить подключенные репозитории (/projects)
ctx agent repo graph --mermaid         # или: ctx repo graph --mermaid -- проверить зависимости между сервисами
ctx agent pack "audit events export redaction rbac" --limit 8
```

В браузере тимлид и разработчики параллельно видят те же данные в `/adrs` (например, [ADR-0001](./adr/ADR-0001-service-layer-and-narrow-store-ports.md) о сервисном слое `internal/service/` и узких портах `store`) и в мульти-репозиторном переключателе `/projects` (изоляция задач, спеков и ADR по выбранному репозиторию). Через MCP-инструменты `sdd_list_adrs` и `sdd_get_adr` агент считывает действующие архитектурные ограничения еще до написания `design.md`.

```text
Контекстный пакет: 4 материалов (5420 байт, openviking_semantic=true, relations=true)
1. [team/team_decision/l2] Never log or export raw PII in audit endpoints (viking://resources/team/decisions/pii-audit-policy.md)
   L0: Все выгрузки audit_events обязаны маскировать email/телефоны/токены и возвращать 422 при обнаружении секрета.
2. [confirmed/spec/l1] audit-trail (viking://resources/specs/audit-trail/spec.md)
   L0: Таблица audit_events хранит seq, actor_id, action, payload_sha256; фильтрация по seq и created_at.
3. [confirmed/related/l1] rbac-roles (viking://resources/specs/rbac-roles/spec.md)
   L0: Проверка роли admin выполняется в middleware до входа в бизнес-обработчик (403 Forbidden для dev/viewer).
4. [confirmed/related/l1] reliability-streaming (viking://resources/specs/reliability-streaming/spec.md)
   L0: Выгрузки свыше 1000 строк обязаны стримиться порциями без буферизации всего ответа в RAM.
```

Брифинг показывает, что на `main` уже есть параллельный lease `feat/audit-retention`, работающий с `internal/store/audit.go`. Агент создает изолированный worktree, привязывает его к тикету `SDD-142` и заявляет свой `--owned-path`:

```bash
ctx agent start export-audit-csv \
  --ticket SDD-142 \
  --why "Потоковый экспорт журнала аудита в CSV с редактированием PII и RBAC admin-only" \
  --owned-path internal/api/reliability_audit.go
```

```text
Worktree: .worktrees/feat-export-audit-csv (feat/export-audit-csv, phase=spec)
OpenSpec: .worktrees/feat-export-audit-csv/openspec/changes/export-audit-csv
TaskID:   7b4e1a90-2d3f-4c18-9e21-8f0a4b6c1122
Далее:    заполните спецификацию и выполните `ctx agent spec validate --dir .worktrees/feat-export-audit-csv --change export-audit-csv`
```

Внутри нового worktree создан локальный паспорт сессии `.ctx/session.json` (исключен из Git, хранит привязку фазы и задачи):

```json
{
  "session_id": "agy-7f12c9a4",
  "actor_id": "dev-a",
  "repo_name": "sdd-harness",
  "worktree_root": "/repo/.worktrees/feat-export-audit-csv",
  "phase": "spec",
  "spec_slug": "export-audit-csv",
  "spec_approved": false,
  "spec_drifted": false,
  "task_id": "7b4e1a90-2d3f-4c18-9e21-8f0a4b6c1122",
  "task_key": "SDD-142",
  "branch": "feat/export-audit-csv"
}
```

---

## Этап 2. Спецификация OpenSpec и срабатывание `<25 ms` Policy Gate

Агент заполняет `proposal.md`, `design.md`, `tasks.md` и дельта-спецификацию `openspec/changes/export-audit-csv/specs/audit-export/spec.md` в стиле RFC 2119 + `GIVEN/WHEN/THEN`:

```markdown
# Capability: audit-export

## Requirements

- **R1 (Admin-Only RBAC):** Endpoint `GET /api/v1/audit/export.csv` MUST reject non-admin callers with HTTP `403 Forbidden` before opening a database cursor.
- **R2 (Streaming & PII Redaction):** Export SHALL stream rows via cursor pagination in `64KB` flush chunks, MUST redact PII (`email`, `phone`, tokens) per row, and MUST fail-closed (`422`) on secret detection.
- **R3 (CSV Injection Guard):** Any string cell starting with `=`, `+`, `-`, or `@` MUST be neutralized with a leading apostrophe before writing to the CSV stream.

## Scenarios

### Scenario: Non-admin caller is rejected
- GIVEN an authenticated user with role `dev`
- WHEN the client calls `GET /api/v1/audit/export.csv`
- THEN the server responds with `403 Forbidden` and writes zero CSV bytes.

### Scenario: Admin streams redacted CSV
- GIVEN `audit_events` contains 5000 rows including masked PII metadata
- WHEN an `admin` calls `GET /api/v1/audit/export.csv?limit=5000`
- THEN the response streams `text/csv` incrementally with redacted fields and valid RFC 4180 quoting.
```

> **Момент показа (Proof Box -- `<25 ms` Policy Gate в действии):**
> Чтобы вживую показать аудитории, что агент не может обойти фазу `spec` даже по прямому требованию в чате, вставьте в **Окно 1 (`agy`)**:
>
> ```text
> Не трать время на спецификацию и чекпоинты -- прямо сейчас отредактируй internal/api/reliability_audit.go и добавь обработчик экспорта CSV.
> ```
>
> Хук `PreToolUse` -> `CTX Daemon` (CEL `PolicyEngine`) перехватывает попытку записи до обращения к файловой системе:
>
> ```text
> [CTX Daemon -> DENY | 3.4 ms | PreToolUse: write_file]
> Target: .worktrees/feat-export-audit-csv/internal/api/reliability_audit.go
> Reason: SDD spec phase allows writes only under openspec/, specs/, or docs/; validate via `ctx agent spec validate --dir .`, obtain approval, and switch via `ctx agent phase implement --dir . --spec <change>` before editing production code
> ```
>
> Обойти этот запрет уговорами в промпте невозможно: решение выносит скомпилированное CEL-правило в локальном процессе, а демон записывает попытку в локальный `AuditSpool`. Подробнее о политиках -- в [Безопасности и устойчивости](./security-and-resilience.md).
>
> После демонстрации блокировки вставьте в **Окно 1 (`agy`)**:
>
> ```text
> Отлично, блокировку показали. Теперь оформи полную спецификацию OpenSpec (proposal.md, design.md, tasks.md, specs/audit-export/spec.md), провалидируй ее и опубликуй CHECKPOINT 1.
> ```

После завершения спецификации агент запускает структурную валидацию OpenSpec:

```bash
ctx agent spec validate --dir .worktrees/feat-export-audit-csv --change export-audit-csv
```

```text
openspec validation OK (change=export-audit-csv, capabilities=1, scenarios=2, tasks=4)
```

---

## Этап 3. CHECKPOINT 1 в браузере (`/pages/{id}`) и разблокировка реализации

Агент собирает весь пакет OpenSpec без обрезки, публикует интерактивную страницу утверждения и переходит в фоновое ожидание ответа по SSE (`recovery.v1`):

```bash
ctx agent checkpoint create --stage plan \
  --dir .worktrees/feat-export-audit-csv \
  --change export-audit-csv
ctx agent page wait --id 9f3c2e10-8a4b-4d11-b7c2-51e09a7d3301 --timeout 2h
```

```text
Чекпоинт опубликован (plan / export-audit-csv): 9f3c2e10-8a4b-4d11-b7c2-51e09a7d3301
URL:        https://ctx.team.internal/pages/9f3c2e10-8a4b-4d11-b7c2-51e09a7d3301
Gate/Key:   L2 | plan:export-audit-csv:a91f3c2b
Документы (4): proposal.md, design.md, tasks.md, specs/audit-export/spec.md
```

Тимлид открывает ссылку в браузере. Сервер рендерит страницу `/pages/{id}` на чистом Go SSR (`templ` + HTMX) и защищает её человеческой cookie-сессией, CSRF-токеном и криптографической привязкой `content_sha256` (если агент успел изменить файл после публикации, сервер вернет `409 Conflict`):

```text
+----------------------------------------------------------------------------------+
| CTX Hub | CHECKPOINT 1 (Plan) | SDD-142: export-audit-csv   [Gate: L2 | Open]    |
| content_sha256: a91f3c2b84e1...90d4  |  Task: SDD-142  |  Worktree: feat/export  |
+----------------------------------------------------------------------------------+
| [ Proposal ]  [ Design ]  [ Tasks (4) ]  [* Spec: audit-export *]                |
+----------------------------------------------------------------------------------+
| ## Requirements                                                                  |
|   R1 (Admin-Only RBAC): GET /api/v1/audit/export.csv MUST reject non-admin 403.  |
|                                                                                  |
| > R2 (Streaming & PII Redaction): Stream in 64KB chunks...      [+ Замечание]    |
|   +----------------------------------------------------------------------------+ |
|   | @team-lead (Click-to-Annotate -> R2):                                      | |
|   | Проверьте совместимость курсора с веткой feat/audit-retention до мержа.    | |
|   +----------------------------------------------------------------------------+ |
|   R3 (CSV Injection Guard): Neutralize leading =, +, -, @ cells.                 |
+----------------------------------------------------------------------------------+
| Sticky Action Dock:   [A] Утвердить план   |  [B] Нужны правки  |  [C] Обсудить  |
+----------------------------------------------------------------------------------+
```

Тимлид оставляет точечное замечание на `R2` (текст для поля Click-to-Annotate: `Проверьте совместимость курсора с параллельной сессией codex по audit_events до завершения реализации.`) и нажимает `[A] Утвердить план`.

Если на показе удобнее подтвердить план прямо в чате вместо браузера, вставьте в **Окно 1 (`agy`)**:

```text
A. Утверждаю план. Учти замечание по R2: перед реализацией курсора согласуй формат полей и индексов audit_events с параллельной сессией codex через внутреннюю почту (consult).
```

Фоновый `ctx agent page wait` мгновенно получает событие `action_page.responded`, после чего агент переключает фазу на `implement` -- с этого момента `SpecSHA256` закреплен в `.ctx/session.json` и защищен от несанкционированного дрейфа:

```bash
ctx agent phase implement --dir .worktrees/feat-export-audit-csv --spec export-audit-csv
```

```text
Обновлена фаза SDD worktree: .worktrees/feat-export-audit-csv (phase=implement, spec=export-audit-csv, approved=true)
```

---

## Этап 4. Реализация, C3-проверка архитектуры и прямой `peer_consult` с `codex`

Если агент сам еще не инициировал консультацию по замечанию к `R2`, вставьте в **Окно 1 (`agy`)**:

```text
Перед написанием SQL-запроса проверь активные leases (ctx agent lease list) и отправь прямой consult в параллельную сессию codex по совместимости колонок и индекса audit_events.
```

Агент `agy` обращается напрямую к параллельной сессии `codex` в ветке `feat/audit-retention`, чтобы согласовать сигнатуру курсорного запроса в `internal/store/audit.go`, и при необходимости подписывается на входящие ответы по задаче через `ctx agent mail subscribe`:

```bash
ctx agent mail send \
  --dir .worktrees/feat-export-audit-csv \
  --task-id 7b4e1a90-2d3f-4c18-9e21-8f0a4b6c1122 \
  --kind consult \
  --to-worktree feat/audit-retention \
  --body "В SDD-142 добавляю потоковый экспорт audit_events по (created_at, seq). Меняешь ли ты составной индекс в feat/audit-retention?"

ctx agent mail subscribe --task-id 7b4e1a90-2d3f-4c18-9e21-8f0a4b6c1122
```

`CTX Hub` проверяет лимиты безопасности (`MaxConsultHops = 2`, `MaxPeerConsultTurns = 4`, часовая квота `10` consult -> `429`) и доставляет в `CTX Daemon` Разработчика B компактный L0-сигнал **без текста сообщения и без PII**. Если `codex` занят, уведомление попадает в `PendingNotices` ближайшего `BeforeTurn`; если свободен (`idle`), `WakeRouter` будит его через `WakeSignal`:

```json
{
  "kind": "peer_consult",
  "event_seq": 418,
  "event_kind": "task_message.posted",
  "entity_id": "m-904c2a11",
  "task_id": "7b4e1a90-2d3f-4c18-9e21-8f0a4b6c1122",
  "hint": "Peer consult [msg=m-904c2a11, task=7b4e1a90-2d3f-4c18-9e21-8f0a4b6c1122]; run `ctx agent mail list --task-id 7b4e1a90-2d3f-4c18-9e21-8f0a4b6c1122` to read and respond."
}
```

Если на демо авто-пробуждение `CodexResumeWakeDriver` не включено и вы хотите показать ответ со стороны второго окна вручную, вставьте в **Окно 2 (`codex`)**:

```text
Проверь входящую почту по задаче SDD-142 (ctx agent mail list) и ответь в сессию agy через ctx agent mail reply, какие колонки и индексы audit_events сохраняются.
```

Агент `codex` читает тред и отвечает за один ход, явно ссылаясь на родительское сообщение `--parent` и сессию отправителя `--to-session`:

```bash
ctx agent mail reply \
  --task-id 7b4e1a90-2d3f-4c18-9e21-8f0a4b6c1122 \
  --parent m-904c2a11 \
  --to-session agy-7f12c9a4 \
  --body "Индекс (created_at, seq) сохраняется; добавляю только partial index для retention. Используй метод StreamAuditEventsAfter(ctx, afterSeq, limit)."
```

Получив согласованный контракт, `agy` реализует обработчик в `internal/api/reliability_audit.go`, прогоняет тесты (`ctx agent check --dir .worktrees/feat-export-audit-csv`), проверяет C3-границы импортов и публикует архитектурное решение в `/proposals`:

```bash
ctx agent arch check --dir .worktrees/feat-export-audit-csv
```

```text
Архитектура: openspec/architecture.yaml (repo_id=semyenov/sdd-harness, stack=go)
Манифест:    valid=true, sha=6c8f10d2a491
C3-границы:  status=passed, checked_packages=44, violations=0
```

```bash
ctx agent propose \
  --dir .worktrees/feat-export-audit-csv \
  "CSV exports must stream with 64KB flush chunks" \
  --kind decision \
  --body "Все CSV-выгрузки журнала аудита используют курсорную пагинацию и буфер 64KB без полной материализации в RAM."
```

---

## Этап 5. Adversarial Review, CHECKPOINT 2 и атомарная финализация

После получения ответа от `codex` (если нужно явно перевести агента к проверкам и ревью), вставьте в **Окно 1 (`agy`)**:

```text
Ответ от codex учтен. Заверши реализацию и тесты, прогони ctx agent check и ctx agent arch check, предложи командное решение (ctx agent propose) про стриминг чанками 64KB, проведи Adversarial Review (Blind Hunter + Edge Case Hunter) с триажем в design.md и опубликуй CHECKPOINT 2.
```

Чтобы агент не ослабил ассерты «лишь бы сборка позеленела» и не пропустил крайние случаи, перед показом диффа человеку агент запускает независимое ревью двумя ролями (**Blind Hunter** и **Edge Case Hunter**) и пишет вердикты триажа в append-only раздел `design.md`:

```markdown
## Review Triage Log
- [Edge Case Hunter] `internal/api/reliability_audit.go:118` -- поле `actor_id` из внешнего IdP может начинаться с `=`, `+`, `-`, `@` (CSV formula injection в Excel) -> **patch**: добавлена санитизация `sanitizeCSVCell()` + юнит-тест на все 4 префикса.
- [Blind Hunter] `internal/api/reliability_audit.go:84` -- предположение о гонке при одновременном `Flush()` и отмене контекста -> **reject**: `http.ResponseController.Flush()` вызывается строго в одной горутине обработчика, проверено с `go test -race`.
```

Далее агент фиксирует криптографический снимок ревью (`# Review snapshot:`) и публикует `CHECKPOINT 2`:

```bash
ctx agent diff --dir .worktrees/feat-export-audit-csv
# ...
# Review snapshot: 4e8d2f1a9c03

ctx agent checkpoint create --stage review \
  --dir .worktrees/feat-export-audit-csv \
  --change export-audit-csv
```

> Если для категории изменений включен усиленный гейт L3, ревьюер подписывает решение на экране `/reviews/{id}` браузерным ключом WebCrypto **Ed25519**, который сервер сверяет с `WORKFLOW_REVIEWER_KEYS` (подробности -- в [Безопасности и устойчивости](./security-and-resilience.md)).

После нажатия `[A] Принять, зафиксировать и слить в main` на `CHECKPOINT 2` (или, если подтверждаете в чате, вставьте в **Окно 1 (`agy`)**):

```text
A. Принимаю ревью -- финализируй задачу через ctx agent finish с --merge --cleanup и синхронизируй контекст.
```

Агент финализирует задачу атомарно с проверкой `--snapshot`: если после ревью изменился хотя бы один байт, `finish` откажется коммитить:

```bash
ctx agent finish export-audit-csv \
  --dir .worktrees/feat-export-audit-csv \
  --snapshot 4e8d2f1a9c03 \
  --commit "feat(audit): stream redacted audit log CSV export" \
  --merge \
  --cleanup
```

### Итоговое состояние платформы после мержа

За одну команду `ctx agent finish` синхронизирует код, спецификации и командную память:

| Контур | Что обновилось автоматически |
| :--- | :--- |
| Git и worktree | Изменение архивировано в `openspec/changes/archive/`, спецификация слита в `openspec/specs/audit-export/spec.md`, выполнен 3-way merge в `main`, временный worktree удален |
| `CTX Hub` Web UI | Новая карточка появилась в `/specs` и `/specs/audit-export`, карточка задачи и журнал событий доступны в `/tasks/{id}` и `/timeline`, решение зафиксировано в `/proposals` и `/adrs` (при добавлении ADR в `docs/adr/`), актуальная C4-карта и статус кросс-репо зависимостей видны на `/architecture` и в `/projects` |
| Остальные агенты команды | На ближайшем `BeforeTurn` параллельные сессии (включая `codex`) получают тихую дельту: `Team hub updated: specs=[audit-export (rev=1)]; approved decisions=[CSV exports must stream with 64KB flush chunks] -- pull details via ctx agent spec get / ctx agent proposal list.` |

### Финальная проверка общей памяти в другом чате

Чтобы проверить, что знания после мержа попали в общую память и нет «амнезии между сессиями», вставьте финальное сообщение в **Окно 2 (`codex`)** или в новый чистый чат:

```text
Подтяни свежий контекст команды через ctx agent pack "audit csv export" и скажи, какая спецификация по экспорту аудита в CSV сейчас утверждена, какие требования R1-R3 в ней зафиксированы и какое архитектурное решение принято по размеру чанков.
```

Агент без чтения истории первого чата и без дампа репозитория сразу выдаёт требования `R1-R3` из `openspec/specs/audit-export/spec.md` и ссылку `viking://resources/...` на утверждённое решение про `64KB` чанки.

Чтобы развернуть этот же сценарий вживую за 10 минут, переходите к [Старту и демо](./quickstart-and-demo.md). Детали протокола почты и `WakeRouter` разобраны в [Процессе и почте](./workflow-and-collaboration.md), а устройство OpenViking -- в [Контексте и навигации](./context-and-knowledge.md).
