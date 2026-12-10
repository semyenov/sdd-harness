# Design: Дерево делегирования родитель -> субагент и sub-leases в /agents

## 1. Схема БД и слой хранения (`internal/store/`)

### 1.1 Миграция PostgreSQL 17 (goose)

Добавляется новая миграция в `internal/store/migrations/`:

```sql
ALTER TABLE agent_leases
    ADD COLUMN IF NOT EXISTS parent_worktree_key TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS parent_session_id   TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS role                TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_agent_leases_parent_worktree_key
    ON agent_leases (parent_worktree_key)
    WHERE parent_worktree_key <> '';
```

Откат (`+goose Down`) удаляет индекс и три колонки.

### 1.2 Структура `AgentLease` и валидация (`internal/store/agent_leases.go`)

В `AgentLease` добавляются поля:
- `ParentWorktreeKey string` (`json:"parent_worktree_key,omitempty"`)
- `ParentSessionID string` (`json:"parent_session_id,omitempty"`)
- `Role string` (`json:"role,omitempty"`)

В `AgentLeaseFilter` добавляется:
- `ParentWorktreeKey string`

Правила нормализации в `AgentLease.Normalize()`:
1. `ParentWorktreeKey`: очищается через `contracts.SanitizeWorktreeKey`. Если после очистки `ParentWorktreeKey == WorktreeKey` (самоссылка), возвращается `ErrLeaseInput`.
2. `ParentSessionID`: очищается через `contracts.SanitizeAgentSession`.
3. `Role`: `strings.ToLower(strings.TrimSpace(l.Role))`; если непусто, допускаются только символы `[a-z0-9_-]` длиной до 32 рун, иначе `ErrLeaseInput`.
4. Защита от циклов в графе: в `AcquireOrHeartbeatAgentLease` (как в `PGStore`, так и в `MemoryStore`) при непустом `ParentWorktreeKey` проверяется цепочка предков (до глубины 16); если в цепочке встречается `lease.WorktreeKey`, возвращается `ErrLeaseInput`.

### 1.3 Поведение при release родителя

`ReleaseAgentLease` освобождает только указанный `worktree_key`. Дочерние leases не удаляются и не переводятся в `released`, чтобы субагенты могли корректно завершить работу и освободить свой lease самостоятельно.

## 2. HTTP API (`internal/api/agent_leases.go`)

- `LeaseHeartbeatInput` и `LeaseTakeoverInput` расширяются опциональными полями:
  - `ParentWorktreeKey string` (`json:"parent_worktree_key,omitempty" maxLength:"180"`)
  - `ParentSessionID string` (`json:"parent_session_id,omitempty" maxLength:"128"`)
  - `Role string` (`json:"role,omitempty" maxLength:"32"`)
- `scanLeaseTextFields` дополнительно сканирует `Role` (fail-closed при обнаружении PII/секретов -> HTTP 422).
- `ListLeasesInput` получает query-параметр `parent_worktree_key` (`query:"parent_worktree_key"`), который передается в `AgentLeaseFilter.ParentWorktreeKey`.
- В событиях `EventAgentLeaseUpdated` (`takeover`, `released`) в `Payload` включаются `parent_worktree_key`, `parent_session_id` и `role`.

## 3. CLI (`cmd/ctx/agent_lease.go`)

### 3.1 `ctx agent lease register`

Добавляются флаги:
- `--parent-key` (`name:"parent-key"`): явный `parent_worktree_key` родительской сессии; если не задан, читается из `SDD_PARENT_WORKTREE_KEY`.
- `--parent-session` (`name:"parent-session"`): явный `parent_session_id` родительской сессии; если не задан, читается из `SDD_PARENT_SESSION_ID`.

В payload запроса `POST /api/v1/leases/heartbeat` передаются:
- `role`: нормализованное значение `--role` (по умолчанию `worker`)
- `parent_worktree_key` (если определен)
- `parent_session_id` (если определен)

В JSON-выводе `ctx agent lease register --json` возвращаются также `parent_worktree_key` и `parent_session_id` (если заданы).

### 3.2 `ctx agent lease list`

- При `--json` формат ответа остается плоским массивом `[]store.AgentLease` (с новыми полями) для обратной совместимости.
- В текстовом выводе активные leases группируются в дерево: корневые узлы выводятся на первом уровне, дочерние — с отступом `    |- ` под своим родителем, с отображением роли (например, `role=spec-writer`). Осиротевшие дочерние leases (чей родитель отсутствует в списке) выводятся на верхнем уровне с пометкой `parent=<key> (неактивен)`.

## 4. Web UI `/agents` (`internal/api/agents_page.go`, `internal/api/views/agents.templ`)

### 4.1 Построение дерева делегирования

В `handleGetAgentsHTML`:
1. Все активные `rawLeases` преобразуются в `agentCardView` (с добавлением полей `ParentWorktreeKey`, `ParentSessionID`, `Role`, `IsOrphanSubagent`, `Children []views.AgentCard`).
2. Строится дерево по `ParentWorktreeKey`:
   - Если `ParentWorktreeKey != ""` и родитель присутствует среди активных leases, карточка добавляется в `Children` родителя (поддерживается рекурсивная вложенность с защитой от циклов).
   - Если `ParentWorktreeKey != ""` и родитель не найден среди активных leases, карточка остается корневой с флагом `IsOrphanSubagent = true`.
3. Подсчет счетчиков вкладок (`AllCount`, `WaitingCount`, `WorkingCount`, `StaleCount`, `ConflictCount`) ведется по всем активным leases (включая субагентов), чтобы оператор видел реальное число ожидающих или конфликтующих агентов.
4. Фильтрация (`all`, `waiting`, `working`, `stale`, `conflicts`):
   - Узел дерева включается в результат, если сам узел соответствует фильтру ИЛИ хотя бы один из его потомков соответствует фильтру (при этом несовпадающие потомки отфильтровываются).

### 4.2 Отображение в `agents.templ`

- Реализация строго на чистом Go `templ` + Tailwind CSS без добавления JS/Node.js.
- Если у карточки задана `Role`, в шапке карточки выводится бейдж роли.
- Если `IsOrphanSubagent == true`, выводится бейдж `субагент · родитель завершен`.
- Если у карточки есть `Children`, под телом карточки рендерится компактный вложенный блок sub-leases с вертикальной направляющей (`border-l-2 border-border pl-3`), где для каждого субагента показаны:
  - индикатор статуса и бейдж роли (`spec-writer`, `implementer`, `reviewer` и др.);
  - фаза, состояние, `worktree_key` (копируемый), `activity_summary`, `heartbeat`;
  - ссылка на `waiting_page_id` (если есть и прошла ACL) и форма `Освободить` (POST `/leases/release` с CSRF-токеном, если `CanRelease == true`).
- HTMX-переключение фильтров (`#agents-list-wrap`) продолжает работать без изменений.
