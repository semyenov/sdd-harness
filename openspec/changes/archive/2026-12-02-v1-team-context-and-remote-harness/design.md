# Технический дизайн: v1 Team Context Hub и Remote SDD Harness

## 1. Топология системы

Все пять сервисов работают в едином стеке `docker-compose.yml` во внутренней bridge-сети (`sdd-net`), переносимом без изменений кода на удаленную Linux VM:

```text
                       [ Developer Laptop ]
                      SSH / hc / ctx CLI / HTTPS
                                |
+-------------------------------v----------------------------------+
|                        Docker Network (sdd-net)                  |
|                                                                  |
|  +-----------------------+     +------------------------------+  |
|  | postgres (PG 17)      |<----| control-plane (Go, Huma v2)  |  |
|  | pgvector + pg_trgm    |     | :8080 REST OpenAPI 3.1       |  |
|  | Russian FTS + River   |     | :8080 /api/events (SSE)      |  |
|  | LISTEN/NOTIFY         |     | :8080 /mcp (Streamable HTTP) |  |
|  | DBs: context_hub,     |     | River: Git & Confluence sync |  |
|  |      bifrost          |     +--------------+---------------+  |
|  +-----------^-----------+                    | HTTP (Go SDK)    |
|              |                                v                  |
|  +-----------+-----------+     +------------------------------+  |
|  | llm-proxy (Bifrost)   |<----| openviking (:1933)           |  |
|  | :4000 Go LLM gateway  |     | viking:// virtual FS         |  |
|  | virtual keys & caps   |     | L0/L1/L2 + :1933/mcp         |  |
|  +-----------^-----------+     +--------------^---------------+  |
|              |                                |                  |
|              | OPENAI/ANTHROPIC/GEMINI_BASE_URL + MCP            |
|  +-----------+--------------------------------+---------------+  |
|  | agent-host (Linux container)                               |  |
|  |  - git worktrees: /workspace/worktrees/<session-id>        |  |
|  |  - herdr-core (hc) for persistent terminal sessions        |  |
|  |  - harnessd (Go) listening on /run/harness/harnessd.sock   |  |
|  |  - harness-hook (stdlib Go, <3 ms)                         |  |
|  |  - agents: pi-go (primary), codex, agy                     |  |
|  +------------------------------------------------------------+  |
+------------------------------------------------------------------+
```

### Границы маршрутизации прокси

- `pi-go`: направляет всех провайдеров (`OPENAI_BASE_URL`, `ANTHROPIC_BASE_URL`, `GEMINI_BASE_URL`) через `http://llm-proxy:4000/v1` с использованием виртуальных ключей.
- `codex`: направляет запросы через `http://llm-proxy:4000/v1` с помощью `OPENAI_BASE_URL` (откат на образ LiteLLM, если этого потребует `/v1/responses`).
- `openviking`: настраивает `embedding.dense.api_base` и `vlm.api_base` в `ov.conf` на `http://llm-proxy:4000/v1`, подчиняя расход токенов на индексацию тому же бюджету прокси.
- `agy`: аутентифицируется на нативном бэкенде Google (не совместимом с OpenAI); регулируется через egress-прокси контейнера (allowlist `HTTPS_PROXY`, когда включен) плюс автоматические выключатели `harnessd` по числу вызовов/ходов/времени и хуки аудита.

## 2. Модель данных и границы авторитетности

### Владение по принципу единственного писателя (Single-Writer Ownership)

| Доменная сущность | Авторитетный владелец | Проекция / Зеркало |
| :--- | :--- | :--- |
| Исходные спецификации и документация кода в Git | Git-репозиторий (`repo + path + commit_sha`) | Postgres `materials` + `specs` -> OpenViking `viking://resources/git/...` и `viking://resources/specs/...` |
| Страницы Confluence Data Center | Confluence DC (`page_id + version`) | Postgres `materials` -> OpenViking `viking://resources/confluence/<space>/...` |
| Командные решения, утвержденные заметки, утверждения спецификаций | Postgres (`control-plane`) | OpenViking `viking://resources/team/...` (записывается ТОЛЬКО сервисом `control-plane` после утверждения по SHA-256) |
| Личная сессионная память агента | OpenViking `viking://user/<actor>/memories/...` | Никогда не продвигается в `viking://resources/` автоматически |
| Файлы `.context/` активного worktree | `harnessd` (формируется из `control-plane` + OpenViking) | Скрыты через `.git/info/exclude`; одноразовые и пересобираемые |
| Допуски кода (admissions) и доказательства верификации | Postgres `admissions` + `.context/admission.json` в worktree | Привязаны к неизменяемой тройке `(spec_id, spec_sha256, commit_sha)` |

### Схема PostgreSQL 17 (`internal/store/migrations/`)

Управляется через `pressly/goose/v3` и опрашивается через `sqlc` + `jackc/pgx/v5`:

- `actors (id, name, role CHECK (role IN ('admin','member','viewer')), token_hash, active, created_at)`
- `sources (id, kind CHECK (kind IN ('git','confluence_dc')), name, config_json JSONB, last_synced_at, last_error, enabled)`
- `blobs (sha256 TEXT PRIMARY KEY, content_type, byte_size, body_text, created_at)`
- `materials (id, source_id, external_key, zone CHECK (zone IN ('confirmed','team','private')), exposure CHECK (exposure IN ('active','revoked')), viking_uri, current_version_id, revision BIGINT NOT NULL DEFAULT 1, updated_at)`
- `material_versions (id, material_id, blob_sha256 REFERENCES blobs, title, provenance_json JSONB, source_version, toc_json JSONB, search_vec TSVECTOR GENERATED ALWAYS AS (... 'russian' ...) STORED, created_at)` + GIN-индекс на `search_vec` + `pg_trgm` GIN-индекс на `title` и `external_key`
- `specs (id, slug UNIQUE, title, source_material_id REFERENCES materials, status CHECK (status IN ('draft','approved','superseded')), approved_sha256, approved_by REFERENCES actors, approved_at, revision BIGINT NOT NULL DEFAULT 1, updated_at)`
- `proposals (id, spec_id REFERENCES specs, author_actor_id REFERENCES actors, kind CHECK (kind IN ('decision','note','spec_delta')), title, blob_sha256 REFERENCES blobs, status CHECK (status IN ('pending','approved','rejected')), reviewed_by REFERENCES actors, reviewed_at, created_at)`
- `admissions (id, session_id, actor_id, repo_name, branch_name, commit_sha, spec_id, spec_sha256, checks_passed BOOLEAN, checks_summary_json JSONB, created_at)`
- `events (seq BIGSERIAL PRIMARY KEY, kind, entity_id, spec_id, revision, summary, payload_json JSONB, created_at)` + триггер `pg_notify('sdd_events', seq::text)`
- `audit_events (id BIGSERIAL PRIMARY KEY, occurred_at, actor_id, agent_kind, session_id, phase, hook_event, tool_name, decision, reason, file_path, file_sha256, command_sha256, duration_ms)`
- Таблицы River мигрируются через `rivermigrate` внутри той же базы данных `context_hub`.

### Контракт пространств имен OpenViking

```text
viking://resources/
├── specs/<slug>/              # Утвержденные и активные пакеты OpenSpec (синхронизируются control-plane)
├── git/<repo>/<path>          # Разрешенные документы Git, ADR, AGENTS.md (синхронизируются control-plane)
├── confluence/<space>/<id>    # Преобразованные Markdown-страницы Confluence DC (синхронизируются control-plane)
└── team/decisions/<id>.md     # Утвержденные человеком командные решения/заметки (публикуются по ctx approve)

viking://agent/skills/         # Общие SDD и инженерные навыки
viking://user/<actor>/         # Личная память агента и логи сессий (изолированы по актору)
```

`control-plane` является единственным писателем в `viking://resources/`. Перед любой записью в OpenViking сервис `control-plane` выполняет:
1. Сканирование секретов через `gitleaks/v8/detect` (fail-closed: обнаруженный секрет отклоняет загрузку и записывает отредактированное предупреждение без сохранения самого секрета).
2. Детерминированную редакцию PII (российские ИНН, ОГРН, СНИЛС, номера паспортов, 20-значные банковские счета, платежные карты, адреса email, номера телефонов).

## 3. API Control Plane, SSE и MCP (`cmd/control-plane`)

Смонтированы на одном `chi.Router`:

- **REST API на Huma v2 (OpenAPI 3.1 по `/openapi.json`, интерактивная документация по `/docs`):**
  - `GET /health` (liveness + readiness для Postgres и OpenViking)
  - `GET /api/v1/me` (аутентифицированный актор + роль)
  - `GET /api/v1/specs`, `GET /api/v1/specs/{slug}`, `POST /api/v1/specs/{slug}/approve` (требует `expected_revision` и `sha256`, возвращает `409` при конфликте)
  - `GET /api/v1/search?q=...&zone=...&source=...` (объединяет русский FTS в Postgres + точное совпадение идентификаторов через `pg_trgm`; опциональный поиск OpenViking L0/L1)
  - `POST /api/v1/proposals`, `GET /api/v1/proposals`, `POST /api/v1/proposals/{id}/approve` (проверяет `expected_sha256`, публикует в `viking://resources/team/`, отправляет `context.updated`)
  - `POST /api/v1/sources/sync` (ставит в очередь уникальную задачу синхронизации River для Git или Confluence DC)
  - `POST /api/v1/admissions` (записывает подтвержденную тройку `(spec_id, spec_sha256, commit_sha)` от `harnessd`)
  - `POST /api/v1/audit/batch` (принимает отредактированную телеметрию хуков от `harnessd`)
- **Постоянный SSE (`huma/v2/sse` по `GET /api/v1/events`):**
  - Читает `Last-Event-ID` (или `?since=<seq>`), воспроизводит пропущенные строки из таблицы `events`, затем подписывается на Postgres `LISTEN sdd_events` с heartbeat-сигналами каждые 25 секунд.
  - Отправляет события `spec.updated`, `context.updated`, `proposal.created`, `admission.recorded`.
- **Streamable HTTP MCP (`github.com/modelcontextprotocol/go-sdk`, смонтирован по `/mcp`):**
  - Инструменты, доступные `pi-go`, `codex` и `agy`: `sdd_get_spec`, `sdd_search_context`, `sdd_list_decisions`, `sdd_propose_note`.
  - Агенты также подключаются напрямую к нативному `/mcp` OpenViking (`:1933/mcp`) для иерархической навигации `viking://` L0/L1/L2.
- **Аутентификация и RBAC:** Bearer-токен (`Authorization: Bearer <token>` или `X-Workspace-Token`) проверяется через `crypto/subtle.ConstantTimeCompare` по соленым SHA-256 хешам в `actors`. Роль `viewer` допускает только GET (`403` на мутации); `member` может создавать предложения, отправлять аудит/admissions и читать; `admin` может утверждать спецификации/предложения и запускать/настраивать источники.

## 4. Удаленный SDD Harness (`cmd/harnessd` и `cmd/harness-hook`)

### Быстрое разделение IPC

- `cmd/harness-hook`: **только стандартная библиотека Go** (`encoding/json`, `net`, `os`, `io`, `time`). Читает JSON из stdin, оборачивает его параметрами `--agent=pigo|codex|agy` и `--event=...`, отправляет один запрос с префиксом длины или NDJSON в `/run/harness/harnessd.sock` (Unix domain socket), получает нормализованный вердикт и преобразует его в точный нативный JSON в stdout и код возврата, ожидаемые вызывающим агентом. Целевой показатель холодного старта + IPC: **<5 ms**.
- `cmd/harnessd`: Долгоживущий демон внутри `agent-host`. Владеет следующими компонентами:
  1. Подписка SSE (`tmaxmax/go-sse`, `MaxEventSize >= 1 MiB`) на `/api/v1/events` в `control-plane` с локальным сохранением `last_seq`, чтобы перезапуски продолжались без потери событий.
  2. Реестр активных сессий, сопоставляющий `worktree_path -> {session_id, phase, spec_id, spec_sha256, last_seen_seq, stop_retries}`.
  3. Материализатор `.context/`: записывает `.context/brief.md`, `.context/spec.md`, `.context/materials/` (автоматически разбивая Markdown >12 KiB по заголовкам `## ` через `yuin/goldmark`) и гарантирует наличие `.context/` в `.git/info/exclude` данного worktree.
  4. Вычислитель политик (`google/cel-go`): проверяет детерминированные правила фаз + границы путей (`filepath.EvalSymlinks` внутри корня worktree) + черный список разрушительных команд (`rm -rf`, `git push --force`, `DROP TABLE`, чтение `.env`/приватных ключей).
  5. Сканер секретов (`gitleaks/v8/detect`) + редактор PII для промптов и метаданных аудита инструментов.
  6. Фиксация SHA-256 записи файлов (`O_NOFOLLOW`, ограничена 32 MiB) на `PostToolUse`.
  7. Детерминированный верификатор `Stop`: выполняет нативные `git status --porcelain` и `git rev-parse HEAD`, запускает команды `.harness/checks.json` репозитория с таймаутами, применяет автоматический выключатель (по умолчанию максимум 3 последовательных отказа Stop за ход), записывает `.context/admission.json` и отправляет `POST /api/v1/admissions`.

### Матрица нативных адаптеров хуков (подтверждена в Phase 0 Spike)

| Каноническое событие | `pi-go` (`internal/extension/hooks.go`) | `codex` (`/etc/codex/hooks.json`) | `agy` (`~/.gemini/config/hooks.json`) | Сигнал Deny / Continue |
| :--- | :--- | :--- | :--- | :--- |
| `session_start` | Обертка / скрипт запуска (`ctx worktree prepare`) | `SessionStart` (`snake_case`) | `SessionStart` (`camelCase`) | Инъекция указателя на `.context/brief.md` (`injectSteps` для `agy`, контекст в stdout для `codex`) |
| `before_turn` | `user_input_required` (`{"event":"...","data":{...}}`) | `UserPromptSubmit` | `PreInvocation` | `agy`: `terminationBehavior: "terminate"` + `errorMessage`; `codex`: exit `2` + причина в stderr |
| `pre_tool` | `before_tool` (`{"tool":"...","data":{...}}`) | `PreToolUse` | `PreToolUse` | `agy`: `{"decision":"deny","reason":"..."}`; `codex` и пропатченный `pi-go`: exit `2` + причина в stderr |
| `post_tool` | `after_tool` (`{"tool":"...","data":{...}}`) | `PostToolUse` | `PostToolUse` | Запись SHA-256 + отредактированный аудит; возврат `{}` |
| `stop` | `turn_complete` (`{"event":"turn_complete","data":{...}}`) | `Stop` | `Stop` (проверяет `continuationActive`) | `agy`: `{"decision":"continue","reason":"..."}`; `codex` и пропатченный `pi-go`: exit `2` + сводка упавших проверок |

### Выводы Phase 0 Spike (зафиксированные ограничения)

1. **Нефатальность хуков в upstream `dimetron/pi-go`:** Подтверждено по `internal/extension/hooks.go` (`BuildBeforeToolCallbacks`, строки 152-156, и `RunLifecycleHook`, строка 470): upstream `pi-go` в текущей версии логирует ненулевой код выхода хука и продолжает выполнение без блокировки вызова инструмента, а также использует stdin-полезные нагрузки `{"tool","data"}` / `{"event","data"}`. Следовательно:
   - `internal/adapters/pigo` MUST разбирать точные нагрузки `{"tool","data"}` и `{"event","data"}` И возвращать код выхода `2` + причину в stderr при deny/continue.
   - `Dockerfile.agent-host` применяет небольшой MIT-патч (`deploy/docker/patches/pigo-enforcing-hooks.patch`) при сборке `pi-go`, чтобы код выхода `2` из `before_tool` возвращал ошибку инструмента в цикл ADK и жестко блокировал выполнение.
   - `codex` (0.172.0, `hooks: stable true`) и `agy` (1.5.22) поддерживают жесткую блокировку нативно без патчей.
2. **Оговорки `maximhq/bifrost` по `/v1/responses`:** Bifrost предоставляет `/v1/responses` и `/openai/v1/responses`, но в upstream-задачах (`#8616`, `#4608`) отмечаются периодические случаи удаления полей в элементах reasoning `configuration_update` у Codex и метаданных мультиагентов. `docker-compose.yml` использует `maximhq/bifrost` как Go-прокси по умолчанию (идеально подходит для `pi-go` и вызовов `embedding`/`vlm` OpenViking), а опциональный профиль Compose `litellm` задокументирован как drop-in запасной вариант, если Codex столкнется с несовместимостью схемы `/v1/responses`.

### Матрица политик фаз SDD

- `spec`: запись/редактирование разрешены ТОЛЬКО в `openspec/`, `specs/`, `docs/`; запись в пути кода (`cmd/`, `internal/`, `pkg/`, `src/`) возвращает `deny`.
- `implement`: требует `spec_id` со `status == 'approved'` и совпадающим `spec_sha256`; запись разрешена в пути кода/тестов внутри worktree; запись в утвержденные файлы спецификаций в `openspec/specs/` или в закрепленный файл спецификации возвращает `deny` (принуждая оформить явное предложение изменения спецификации вместо скрытой правки).
- `review`: все инструменты записи/редактирования и мутирующие команды оболочки возвращают `deny`; `Stop` записывает квитанцию ревью, привязанную к `(spec_sha256, commit_sha)`.

## 5. Планируемая структура Go-репозитория

```text
sdd-harness/
├── go.mod
├── sqlc.yaml
├── openspec/
├── cmd/
│   ├── control-plane/
│   ├── harnessd/
│   ├── harness-hook/         # импорты только из stdlib проверяются тестом
│   └── ctx/
├── internal/
│   ├── contracts/
│   ├── store/
│   │   ├── migrations/
│   │   └── queries/
│   ├── sources/
│   │   ├── git/
│   │   └── confluence/
│   ├── openviking/
│   ├── mcp/
│   ├── api/
│   ├── harness/
│   └── adapters/
│       ├── pigo/
│       ├── codex/
│       └── agy/
└── deploy/
    └── docker/
        ├── docker-compose.yml
        ├── Dockerfile.control-plane
        ├── Dockerfile.agent-host
        ├── bifrost.json
        ├── openviking.conf.template
        └── .env.example
```
