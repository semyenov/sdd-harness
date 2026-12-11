# Архитектура CTX

Навигация: [Обзор](./README.md) | [Пример задачи](./walkthrough.md) | **Архитектура** | [Безопасность](./security-and-resilience.md) | [Процесс и почта](./workflow-and-collaboration.md) | [Контекст и навигация](./context-and-knowledge.md) | [Старт и демо](./quickstart-and-demo.md) | [Презентация](./ctx-team-presentation.md)

---

Чтобы дисциплина агентов держалась не «на честном слове» в промпте, а на механических воротах, CTX (`sdd-harness`) написан целиком на чистом Go (`1.26.10`, единый `go.mod`) — без Node.js, Bun, TypeScript и Python. Вся платформа упакована в **два статических Go-бинарника**: локальный `ctx` на ноутбуке разработчика и серверный `ctx-serve` для команды. Зачем всё устроено именно так — в [Почему CTX и концепции](./why-ctx-and-concepts.md).

---

## 1. Топология и упаковка в два бинарника

Два статических бинарника разводят горячий путь перехвата хуков агента и серверную часть (PostgreSQL 17, Web UI, фоновые воркеры), но сохраняют единую кодовую базу и общие доменные контракты (`internal/contracts`). На машину разработчика ставится один файл `ctx` без `venv`, `node_modules` и Docker; на сервере команды крутится один `ctx-serve`.

| Бинарник | Контур и среда | Внутренние роли и ключевые зависимости |
|---|---|---|
| **`ctx`** (`cmd/ctx`) | Рабочая станция разработчика (macOS / Linux) | CLI для человека и агента (`kong v1.17.0`), интерактивный inline-помощник (`bubbletea/v2 v2.2.0`), фоновый **CTX Daemon** (`ctx daemon`), перехватчик хуков **CTX Hook** (`ctx hook`, pre-Kong fast-path), встроенные навыки (`go:embed`), обратная совместимость по `argv[0]` (`harness-hook`, `harnessd`) |
| **`ctx-serve`** (`cmd/ctx-serve`) | Сервер команды / контейнер (**CTX Hub**) | REST API с OpenAPI 3.1 (`huma/v2 v2.41.0` + `chi/v5 v5.5.0`), Go SSR Web UI v2 (`a-h/templ` + `templUI` + Tailwind CSS v4 + `goldmark v1.8.7` + HTMX + `idiomorph` + `svg-pan-zoom`, чистый Go без Node.js), SSE-поток `recovery.v1`, Streamable HTTP MCP (`go-sdk v1.9.0`), транзакционные воркеры (`river v0.51.2`), миграции БД (`goose/v3 v3.30.2`), раздача `/install.sh` и `/downloads/{file}` |

Такая упаковка снимает проблему дрейфа версий между CLI, демоном и хуками: разработчик обновляет один статический бинарник `ctx`, а `ctx-serve` раздаёт эталонные сборки с проверкой контрольных сумм (подробнее в [Безопасность](./security-and-resilience.md)).

---

## 2. Локальный горячий путь (`ctx hook` -> `CTX Daemon`)

Любой поддерживаемый агент (`agy`, `codex`, `pi-go`) работает поверх единого локального контура. На каждый вызов инструмента или смену фазы агент запускает `ctx hook`, который общается с фоновым демоном по локальному Unix domain socket (`0600`).

```mermaid
flowchart LR
  AGT["Агент (agy / codex / pi-go)"] --> HOOK["ctx hook (pre-Kong, stdlib-only)"]
  HOOK --> SOCK["Unix socket (0600)"]
  SOCK --> DAEMON["CTX Daemon (ctx daemon)"]
  DAEMON --> POL["CEL PolicyEngine + Lease/Overlap"]
  DAEMON --> SPOOL["AuditSpool (disk -> audit.v1)"]
  DAEMON --> GATE["Stop Gates (OpenSpec / checks.json)"]
  DAEMON --> SSE["SSE Client (recovery.v1) + WakeRouter"]
  SSE <--> HUB["CTX Hub (ctx-serve)"]
```

### Бюджет задержек и жёсткие правила горячего пути

| Этап пути `PreToolUse` | Целевой бюджет | Техническая реализация |
|---|---|---|
| Диспетчеризация `ctx hook` | `<5 ms` (типовой wire roundtrip), `<25 ms` SLA | Pre-Kong перехват в `cmd/ctx/main.go` для `argv[0] == "harness-hook"` или `ctx hook ...` до инициализации CLI-парсера |
| Зависимости клиентского пути | `0` сторонних пакетов | Компоненты `hookwire`, `ctxpaths`, `adapters` и `embed` имеют флаг `stdlib_only: true` (проверяется автоматически) |
| Вычисление политик и фазы | `<1 ms`, zero-network | In-memory движок `cel-go v0.33.4` + прямое чтение `.git/HEAD` с диска без `fork`/`exec` внешнего `git` |
| Захват worktree-lease | `<1 ms` | Локальная проверка `CheckAndClaimWorktreeLease` без сетевого похода в CTX Hub |
| Проверка пересечения файлов | `<0.1 ms` | In-memory проверка `CheckFileOverlapConflict` по активным worktree-сессиям |

За что отвечает фоновый **CTX Daemon** (`LaunchAgent` на macOS или `systemd --user` на Linux):

1. **Zero-network и zero-fork `PreToolUse`:** проверка прав на инструмент, запись в файл или bash-команду никогда не ждёт сеть и не дёргает внешний `git`.
2. **Pre-action `AuditSpool`:** до любой мутации демон пишет двухфазный маркер на диск и асинхронно сливает батчи в `/api/v1/audit/batch` (`audit.v1`) с экспоненциальным backoff (`backoff/v5 v5.0.3`). Механика `fsync` и отказоустойчивости разобрана в [Безопасность](./security-and-resilience.md).
3. **Stop Gates:** перед завершением хода в фазе `implement` демон прогоняет проектные проверки из `.harness/checks.json`, а в фазе `spec` валидирует OpenSpec-артефакты. В обычных каталогах без `openspec/` (например, `$HOME`) проверка пропускается с `DecisionAllow` (`unmanaged_workspace`).
4. **SSE, зеркало материалов и `WakeRouter`:** демон держит постоянный SSE-канал `/api/v1/events` (`recovery.v1`), синхронизирует локальное зеркало `.ctx/materials/`, показывает нативные уведомления человеку и будит `idle`-сессии агентов при ответе или `peer_consult` (подробнее в [Процесс и почта](./workflow-and-collaboration.md)).
5. **Модульный движок политик и граница `.git` worktree ([ADR-0003](./adr/ADR-0003-harness-policy-modularization-and-session-boundary.md)):** логика `internal/harness` разделена на `policy.go` (CEL-оркестратор), `policy_shell.go` (детерминированный quote-aware разбор read-only shell-команд), `policy_paths.go` (нормализация путей и защита от симлинков), `engine_presence.go` (LRU-присутствие и троттлинг lease) и `engine_sessions.go` (остановка поиска сессии на границе `.git`).

---

## 3. Серверный контур (`CTX Hub` / `ctx-serve`)

`ctx-serve` объединяет четыре подсистемы в одном Go-процессе поверх общего пула подключений к PostgreSQL 17 (`pgx/v5 v5.13.0`):

1. **Contract-first REST API (`Huma v2` + OpenAPI 3.1) и сервисный слой `internal/service/` ([ADR-0001](./adr/ADR-0001-service-layer-and-narrow-store-ports.md)):**
   - Huma v2 операции со строгой JSON Schema валидацией входов и выходов, включая API трассируемости задач и спецификаций (`/api/v1/tasks/{id}/spec-links`, `/scenario-evidence`, `/traceability`, `/api/v1/specs/{slug}/traceability`), read-only API C1-C4 трассировщика (`/api/v1/architecture/trace`, `/api/v1/architecture/reverse`, `/api/v1/architecture/trace/fragment`), потоковый SSE `/api/v1/events` (`recovery.v1` через единый PostgreSQL `LISTEN/NOTIFY` Fan-Out Broker) и прием батчей аудита `/api/v1/audit/batch` (`audit.v1`).
   - Доменная логика (RBAC, fail-closed сканирование секретов, редактирование PII, аудит и сборка агрегатов) вынесена в сервисный слой `internal/service/` (`ProposalService`, `InboxService`, `ThreadService`, `TaskTraceabilityService`) поверх узких портов `internal/store/interface.go` (`SpecProposalStore`, `TaskMailStore`, `ADRStore` и др.), общих для HTTP API, SSR и MCP.
   - Единый источник контракта: `ctx-serve --dump-openapi` выгружает OpenAPI 3.1 спецификацию, из которой `oapi-codegen/v2 v2.9.0` генерирует типизированный Go-клиент `internal/hubclient`. Ручное дублирование DTO между клиентом и сервером исключено:
   ```text
   internal/api (Huma v2 ops) -> internal/service (domain ports)
     -> ctx-serve --dump-openapi (OpenAPI 3.1 JSON)
     -> oapi-codegen/v2 v2.9.0
     -> internal/hubclient (typed Go client for ctx & ctx daemon)
   ```
2. **Серверный Web UI v2 и единые канонические URL (`sdd-101`, [ADR-0002](./adr/ADR-0002-pure-go-templ-ssr-and-doc-switcher.md)):**
   - Самодостаточные канонические URL на основе существующих имен проекта и репозитория (`internal/contracts` с реестрами зарезервированных сегментов L1/L2 и `AuditURLCollisions`): проектные `/<project>/tasks/<key>`, `/<project>/architecture` и репозиторные `/<project>/<repo>/architecture`, `/<project>/<repo>/specs/<slug>`, `/<project>/<repo>/specs/<slug>/revisions/<rev>`. Прямые ссылки разрешаются строго по URL после аутентификации и проверки ACL, не зависят от cookie `ctx_repo` и не переписывают предпочтения списков; старые плоские адреса (`/specs/{slug}`, `/tasks/{id}`) при однозначном разрешении перенаправляют (`302 Found`) на канонический адрес, а при неоднозначном `slug` рендерят выбор только среди доступных документов.
   - Глобальные SSR-разделы (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/adrs`, `/adrs/{id}`, `/projects`, `/pages/{id}`, `/reviews/{id}`, `/timeline`, `/agents`, `/architecture`, `/events`, `/team`), POST-действия и кастомные HTML-страницы ошибок (`404`, `403`, `500`).
   - Legacy-движок `html/template` полностью удален из `internal/api/`; весь рендеринг типизирован на уровне компиляции Go через `internal/api/views/*.templ`, включая двухуровневый переключатель Project -> Repository в сайдбаре, синхронизированный верхний переключатель документов `[data-doc-tabs]` на многодокументных `/pages/{id}` и встроенный поиск в тулбарах списков.
   - За интерактивность отвечают HTMX, `idiomorph` (мягкий DOM-морфинг по SSE без сброса несохраненных черновиков в формах и без detached-слушателей `hx-boost`), `alpine.csp` и локальный `svg-pan-zoom` для навигации по C4-схемам.
   - Сервер выставляет жесткий набор HTTP-заголовков безопасности и CSP (точные директивы -- в [Безопасность](./security-and-resilience.md)).

   ![Web UI v2: исполняемая C4-карта /architecture](./assets/ui-architecture.png)

   ![Web UI v2: каталог утверждённых спецификаций /specs](./assets/ui-specs.png)
3. **Транзакционные фоновые воркеры (`River`) и надежность синхронизации:**
   - Очередь `river v0.51.2` работает прямо в PostgreSQL 17 с дедупликацией задач (`UniqueOpts`), периодическими задачами (`ovWatchdog`, `backupMgr`), инкрементальной реконсиляцией `ReconcileAuthoritativeProjections` и сохранением структурированных классов ошибок в воркерах и реконсиляторе.
   - Сервер ставит задачи индексации Git/Confluence/ADR и публикации утвержденных документов в OpenViking в той же ACID-транзакции, в которой обновляет доменные таблицы (`proposals`, `materials`, `publication_intents`, `abstract_l0`/`overview_l1`, `pending_delete` + `exposure='active'`), поддерживает отзыв по `.ctxignore`, мульти-репозиторный `CreateRecoverySnapshot`, а в коннекторе Confluence DC использует пагинацию, retry/backoff и общий `PublishPendingIntents`.
   - Типобезопасные SQL-запросы генерирует `sqlc v1.30.0`, а схему развивают миграции `goose/v3 v3.30.2` (с защитой `RunMigrations` от гонок).
4. **Streamable HTTP MCP (`/mcp`) и раздача дистрибутива:**
   - Встроенный MCP-сервер (`go-sdk v1.9.0`) отдает строго `7` read/propose-инструментов; мутирующие governance-операции через MCP намеренно отсутствуют:

   | MCP-инструмент | Класс | Назначение |
   |---|---|---|
   | `sdd_get_spec` | Read | Чтение утвержденной спецификации по `slug` и ее `SHA-256` |
   | `sdd_search_context` | Read | Гибридный поиск (PostgreSQL FTS + OpenViking) по утвержденным материалам с учетом `project_id` |
   | `sdd_list_decisions` | Read | Просмотр принятых командных решений |
   | `sdd_list_adrs` | Read | Список архитектурных решений (ADR) с фильтрацией по проекту, статусу и области |
   | `sdd_get_adr` | Read | Чтение полной карточки ADR по идентификатору или пути |
   | `sdd_get_context_pack` | Read | Сборка слоистого пакета контекста (`L0-L3`) с учетом `project_id`, `phase` и `path_scopes` |
   | `sdd_propose_note` | Propose | Отправка черновика заметки в очередь предложений (`proposals`) через `ProposalService` на проверку админу |

   - Эндпоинты `/install.sh` и `/downloads/{file}` отдают клиентский бинарник и файл `checksums.txt` для самообновления `ctx upgrade`.

---

## 4. Доменная модель данных и разделение трех хранилищ

Транзакционное ядро PostgreSQL 17 связывает задачи, неизменяемую почту с адресацией `From`/`To`, подписки `task_subscriptions`, страницы решений, спецификации, предложения, аренды worktree и аудит-события строгими внешними ключами и индексами идемпотентности.

```mermaid
erDiagram
  TASKS ||--o{ TASK_MESSAGES : "contains"
  TASKS ||--o{ TASK_SUBSCRIPTIONS : "notifies"
  TASKS ||--o{ ACTION_PAGES : "gates"
  TASKS ||--o{ PROPOSALS : "produces"
  TASKS ||--o{ AGENT_LEASES : "locks_worktree"
  SPECS ||--o{ TASKS : "governs"
  SPECS ||--o{ PROPOSALS : "evolves"
  ACTION_PAGES ||--o| TASK_MESSAGES : "links_reply"
  ACTION_PAGES ||--o{ AGENT_LEASES : "blocks_waiting"

  TASKS {
    uuid id PK
    text ticket_key
    text status
    text phase
    text spec_id FK
    bigint revision
  }
  TASK_MESSAGES {
    uuid id PK
    uuid task_id FK
    text from_actor
    text to_actor
    text kind
    text audience
    int hop_count
    text content_sha256
  }
  TASK_SUBSCRIPTIONS {
    uuid task_id FK
    text subscriber_id
    text reason
    timestamptz created_at
  }
  ACTION_PAGES {
    uuid id PK
    uuid task_id FK
    text kind
    text gate_level
    text status
    text content_sha256
  }
  SPECS {
    text id PK
    text repo_name
    text slug
    text status
    text approved_sha256
  }
  PROPOSALS {
    text id PK
    text spec_id FK
    text kind
    text status
    text blob_sha256
  }
  AGENT_LEASES {
    text worktree_key PK
    uuid task_id FK
    text session_id
    text phase
    text state
    timestamptz expires_at
  }
  AUDIT_EVENTS {
    bigserial id PK
    text producer_id
    text event_id
    text hook_event
    text decision
    text payload_hash
  }
```

### Границы ответственности трех хранилищ

| Хранилище | Назначение и содержимое | Гарантия согласованности |
|---|---|---|
| **Git** (нативный бинарник через `os/exec`) | Исходный код, канонические спецификации `openspec/specs/`, активные изменения `openspec/changes/`, C4-манифест `openspec/architecture.yaml` | Единственный источник правды для кода и OpenSpec; все изменения идут через ветку, проверки и ревью |
| **PostgreSQL 17** (`pgx/v5`, `sqlc`, `goose/v3`, `river`) | Задачи (`project_key`, регистронезависимый `ticket_key`), почта (`task_messages` с адресацией `From`/`To`), подписки (`task_subscriptions`), связки `task_spec_links` и `admissions.task_id`, неизменяемые снимки `spec_revisions`, страницы решений, `blobs`, `materials`, `material_versions` (`abstract_l0`/`overview_l1`, `TSVECTOR` FTS, `pending_delete`/`exposure`), ACL, квоты, `agent_leases`, `uri_ownership`, `publication_intents`, `audit_events`, multi-repo граф (`repositories.repo_slug`) | ACID-транзакции, SQL CAS по `content_sha256`, строгие SQL-фильтры `audience` и уникальные ключи идемпотентности |
| **OpenViking** (`OpenViking/sdk/go v0.0.7`, `viking://resources/`) | Иерархическая память L0 / L1 / L2 и векторный поиск по утверждённому командному контексту (L0 ~100 токенов -> L1 ~2000 токенов -> L2 полный файл по запросу, плюс граф связей Relations) для защиты от «информационного тумана» | Агенты **никогда** не пишут в `viking://resources/` напрямую; публикация идёт только через governance-слой `CTX Hub` и River-воркеры |

Подробнее о гибридной сборке `ContextPack` (PostgreSQL FTS + OpenViking RRF + прогрессивная деградация L2 -> L1 -> L0) см. в [Контекст и навигация](./context-and-knowledge.md).

---

## 5. Исполняемая C4-архитектура и живая документация (`openspec/architecture.yaml`)

В CTX модель C4 — не мёртвая диаграмма в Confluence и не текстовый запрет в промпте, который модель забудет через десять ходов. Это единая машиночитаемая модель (**Model-first, Views-derived**) в [`openspec/architecture.yaml`](../openspec/architecture.yaml), из которой выводятся и визуальные проекции, и контекст агентов, и механические проверки в CI:

- **Принцип «код — источник топологии, YAML — источник ограничений»:** фактическую карту пакетов, зависимостей и публичных символов снимает `ctx agent discover` (`go/ast` для Go + pure-Go `gotreesitter` для Java, TypeScript, Python, Kotlin и Rust). В `openspec/architecture.yaml` фиксируются реальные границы (`stdlib_only`, `allowed_imports` / слои, контракты `exposes` / `depends_on`), а не ручные счётчики, которые устаревают после каждого PR.
- **Маппинг C4 -> иерархия OpenViking (`L0 / L1 / L2`):**
  - **C1 (System Context -> `L0`):** акторы, внешние системы и роль репозитория (`AGENTS.md <= 150` строк, ~100 токенов).
  - **C2 (Containers -> `L1`):** запускаемые узлы (`ctx-hub`, `ctx`, `ctx-daemon`, `ctx-hook`), протоколы связей и привязанные ADR (`decisions`).
  - **C3 (Components -> `L1/L2`):** логические модули, пакеты и границы импортов (`ctx agent arch check` и write-scope в `ctx hook`).
  - **C4 (Code -> JIT `L2`):** код никогда не рисуется вручную и не заливается сырым дампом в векторный индекс; `ctx agent pack --repo <name>` точечно подгружает нужные символы и файлы для целевых C3-компонентов.
- **Двухуровневый гейт качества (Evolutionary Architecture):** детерминированные AST/import-проверки границ C3 жёстко блокируют сборку (`fail`, ноль ложных срабатываний), а семантические проверки дрейфа C1/C2 и соответствия ADR идут в отчёт ревью (`warn`).
- **Живая документация (Diátaxis + arc42/MADR без дрейфа):** справочники (OpenAPI, CLI-флаги, C4-вьюхи) генерируются из модели и кода, поведенческие требования живут в `openspec/specs/`, решения «почему» — в `decisions` (ADR), а `docs/` держат объяснение концепции и маршрутизацию без дублирования хрупких цифр.

Фрагмент манифеста `openspec/architecture.yaml`:

```yaml
schema_version: v1
repo_id: semyenov/sdd-harness
display_name: CTX
kind: platform
stack: go
c1:
  system: CTX
  external_actors: [developer, team-admin, ai-agent]
  external_systems:
    - postgres-17
    - openviking
    - confluence-dc
    - git-remotes
    - exchange-owa
    - achat-express
containers:
  - id: ctx-hub      # HTTP/Huma OpenAPI 3.1, SSR UI, SSE, MCP, River
  - id: ctx          # Developer/agent CLI + TUI
  - id: ctx-daemon   # Local Unix-socket daemon, CEL, leases, audit spool
  - id: ctx-hook     # Fast-path (<5ms) stdlib-only hook client
components:
  - id: hookwire
    packages: [internal/hookwire]
    stdlib_only: true
  - id: adapters
    packages: [internal/adapters, internal/adapters/...]
    allowed_imports: [hookwire]
    stdlib_only: true
  - id: embed
    packages: ["."]
    stdlib_only: true
```

Локально и в CI проверку запускает команда `ctx agent arch check --dir .`, а после `ctx repo sync` серверная страница `/architecture` (и канонический `/<project>/<repo>/architecture`) рендерит серверный SVG (без внешних CDN и без Node.js, с локальным `svg-pan-zoom`) в трех режимах: **`c2`** (контекст и контейнеры с переходом кликом к отфильтрованным C3-компонентам), **`c3`** (слоистый DAG компонентов с привязанными `specs[]` и явной пометкой "принадлежность не объявлена" для общих библиотек без `container_id`) и **`landscape`** (multi-repo карта зависимостей с автоматической подсветкой **`DRIFT`**, если провайдер обновил контракт, а потребитель еще ссылается на старый `pinned_sha256`).

### Pure-Go C1-C4 трассировщик кода и основания ребер (`SDD-100`)

Для сквозного прохода от системы до конкретной строки кода и обратно (`ReverseResolveC4`) в `internal/openspec/c4_trace.go` работает детерминированный pure-Go трассировщик на базе `go/parser`, `go/ast`, `go/token` и нативного `git` (`os/exec` с явными срезами аргументов, включая просмотр произвольной ревизии `git show <rev>:<path>`):

- **Четыре строго разделенных типа оснований ребер (`EdgeEvidenceKind`):**
  - `manifest_declaration` -- явная декларация контейнера, компонента или контракта в `openspec/architecture.yaml`;
  - `allowed_import` -- разрешенная граница импорта между C3-компонентами (не смешивается с фактическим вызовом);
  - `code_symbol` -- фактическое объявление или вызов символа в AST Go-кода (`file:line`);
  - `di_wiring` -- связывание интерфейса с конкретной реализацией при инициализации (например, `pgStore` в `cmd/ctx-serve/main.go`).
- **Обратное разрешение и честная диагностика:** `ReverseResolveC4` переводит `file[:line]` или имя символа в `repo_id`, C3-компонент, C2-контейнеры (`ownership_declared` / `used_by_containers`), C1-систему и `specs[]`; при отсутствующей ревизии Git, символе или DI-связке трассировщик возвращает структурированную диагностику без выдумывания ребер.
- **Манифест-ориентированный дрейф спецификаций (`DetectSpecDriftWithManifest`):** связывает измененные файлы production-кода с `C3Component.Packages` и проверяет обновление сопоставленных `C3Component.Specs`.
- **Read-only API и HTMX:** трассировщик доступен через `GET /api/v1/architecture/trace`, `GET /api/v1/architecture/reverse` и экранированный HTML-фрагмент `GET /api/v1/architecture/trace/fragment`.

---

## 6. Архитектурные компромиссы («Почему мы выбрали именно этот стек»)

| Решение в CTX | Отвергнутая альтернатива | Инженерное обоснование компромисса |
|---|---|---|
| **Go SSR v2 (`templ` + `templUI` + Tailwind CSS v4 + HTMX + `idiomorph` + SSE)** | Отдельный SPA-фронт (React / Next.js) | Один бинарник, ноль Node-тулчейна, строгий CSP без внешних CDN, 5-цветная семантическая палитра, мгновенный TTFB и общие типы с сервером. Цена — нет сложного офлайн-редактора в браузере, но для триажа и утверждения решений он и не нужен |
| **Два статических Go-бинарника (`ctx`, `ctx-serve`)** | Микросервисы + хуки на Node.js / Python | Холодный старт `ctx hook` `<5 ms` (`stdlib_only`), простая доставка и самообновление по `checksums.txt`, транзакционная связка API + River в одной БД. Цена — вертикальное масштабирование `ctx-serve`, пока нагрузка не потребует вынести воркеры отдельно |
| **Гибридный поиск (PostgreSQL FTS + OpenViking vectors)** | Vector-only RAG | Точные совпадения тикетов, символов и кодов ошибок берёт PostgreSQL `TSVECTOR`, семантику и уровни L0/L1/L2 даёт OpenViking без «информационного тумана». Если OpenViking упал, поиск тихо деградирует в FTS без простоя команды |
| **Нативный `git` через `os/exec` argv slices** | Библиотека `go-git` | Физическая изоляция параллельных агентов в отдельных `git worktree` (`.worktrees/feat-<slug>`), честная работа с `git merge-tree`, `--no-optional-locks` и системными настройками Git без сюрпризов сторонних реализаций; аргументы срезом исключают shell-инъекции |
| **Локальный Unix-socket демон (`ctx daemon`)** | Прямые HTTP-хуки от агента в CTX Hub | Ворота `PreToolUse` срабатывают за `<5 ms` (`<25 ms` SLA) без сети даже при сбое сервера; локальный `AuditSpool` и CEL-политики держат контроль и буферизируют события, пока связь не вернётся |

---

Далее: [Почему CTX и концепции](./why-ctx-and-concepts.md) | [Безопасность и отказоустойчивость](./security-and-resilience.md) | [Пример задачи](./walkthrough.md) | [Старт и демо](./quickstart-and-demo.md)
