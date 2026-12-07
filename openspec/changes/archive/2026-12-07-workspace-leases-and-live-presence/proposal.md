# Proposal: Волна 2 -- agent_leases, мульти-сессионная изоляция harnessd, радар конфликтов merge-tree и живая панель агентов

## Why

Сейчас при параллельной работе нескольких агентов одного человека (`agy`, `codex`, `pigo`) или команды:
- `harnessd` хранит `IsBusy`/`LastActiveAt` только в RAM, авто-прикрепляется к вложенному worktree только когда активен **один** `.worktrees/<name>`, а `PreToolUse` не блокирует случайную запись второго агента в чужой занятый worktree;
- в `control-plane`, `/inbox`, `/tasks` и `ctx status` не видно, какие агенты сейчас живы, на какой фазе и в каком worktree они работают, и кто из них ждет ответа человека;
- конфликты между параллельными ветками (`feat-*` против `main` и друг против друга) обнаруживаются только на финальном `ctx agent finish`, а не заранее во время работы.

## What Changes

1. **Хранилище и API `agent_leases` (`internal/store/agent_leases*.go`, `internal/api/agent_leases.go`):**
   - Timestamp-миграция `20261207190000_agent_leases.sql` (совместима с `goose.WithAllowMissing()` из Волны 1) + синхронизация `schema.sql`.
   - Таблица `agent_leases` хранит `worktree_key` (безопасный логический ключ `<repo>/<branch>` без утечки локальных путей хоста), `task_id`, `repo_name`, `branch`, `actor_id`, `agent_kind`, `session_id`, `phase`, `state` (`working|waiting_human|idle|released`), `waiting_page_id`, `conflict_summary`, `heartbeat_at`, `expires_at`.
   - REST API: `POST /api/v1/leases/heartbeat` (`200` или `409 Conflict` при активном чужом lease), `POST /api/v1/leases/takeover` (разрешено владельцу `actor_id` или `admin`, пишется в `audit_events` и SSE `agent_lease.updated`), `POST /api/v1/leases/release`, `GET /api/v1/leases`.
2. **Мульти-сессионная изоляция, lease-защита и неблокирующие heartbeats в `harnessd`:**
   - При наличии нескольких активных `.worktrees/*` `harnessd` маршрутизирует `SessionStart`/`BeforeTurn`/`Stop` по точному совпадению `req.SessionID` (`AgentConversationID`/`LastHookSessionID`/`SessionID`) без перетирания владельца чужой сессией.
   - `PreToolUse` проверяет локального владельца и in-memory кэш удаленных leases при мутирующих вызовах инструментов (`isWriteTool` или мутирующий shell не являющийся чистым `ctx agent ...`), возвращая `DecisionDeny` (`status: "lease_conflict"`) с подсказкой `ctx agent lease takeover` без синхронных сетевых запросов (сохраняя бюджет `<5ms`).
   - Фоновая горутина `Daemon.leaseLoop` (fail-open, коалесцирующий канал + тикер 20s + SSE `agent_lease.updated`) отправляет heartbeats в `control-plane` и синхронизирует удаленные leases в `Engine`.
3. **Радар конфликтов `git merge-tree` (`internal/ctxclient/git.go`, `brief.go`):**
   - `GitMergeTreeCheckRefs` парсит список конфликтующих файлов (`ConflictFiles []string`) через `git merge-tree --write-tree --name-only`.
   - `BuildBrief` выполняет read-only проверку каждого активного worktree против `main` и попарно между соседними активными worktree, а также подтягивает активные leases из `control-plane`, отображая их в `ctx agent brief` и `ctx status`.
4. **Живая панель агентов в Go SSR UI (`/inbox`, `/tasks`) и CLI `ctx agent lease`:**
   - В `/inbox` и `/tasks` добавляется компактная панель `"Активные агенты"` (имя актора + бейдж агента, ветка, фаза, статус `Работает` / `Ждет ответа` со ссылкой на `/p/{id}` / `Простаивает`, предупреждение о конфликте, CSRF-кнопка `"Освободить"` для своих или `admin`-сессий); в `/tasks` статус активного агента отображается также на карточке задачи.
   - Новые команды `ctx agent lease list|takeover|release`.

## Boundaries & Constraints

- **Always:**
  - Чистый Go (`go 1.26+`), Huma v2, `pgx/v5`, встроенные Go `html/template`, нативный `git` через `os/exec` с явными срезами аргументов.
  - Никаких синхронных HTTP-запросов в `PreToolUse`/`PostToolUse` (проверка lease строго по in-memory состоянию; `leaseLoop` полностью асинхронна и fail-open).
  - Никаких локальных путей ФС хоста (`/Users/...`), секретов, токенов или сырых промптов в `agent_leases`, SSE `agent_lease.updated` и `audit_events` -- в БД и SSE передается только логический `worktree_key` (`<repo>/<branch>`).
  - `cmd/harness-hook` остается строго stdlib-only (`<5ms`).
  - Модульная организация: новые файлы `internal/store/agent_leases*.go`, `internal/api/agent_leases.go`, `internal/harness/leases.go`, `cmd/ctx/agent_lease.go` с минимальным подключением в `server.go`/`interface.go`.
- **Ask First:**
  - Автоматическое принудительное убийство OS-процессов чужих агентов при `takeover` (в Волне 2 `takeover` меняет владение lease и локальную привязку, но не посылает `SIGKILL` сторонним процессам).
- **Never:**
  - Не позволять не-админу делать `takeover` или `release` lease другого участника (`actor_id != caller.ID`).
  - Не позволять роли `viewer` мутировать leases (`heartbeat`, `takeover`, `release` -> `403`).
  - Не коммитить `.ctx/`, `.context/` и не использовать `git add -A`.

## Non-Goals

- Уровни решений `gate_level` (`L0..L3`), co-editing и `annotations[]` (Волна 3).
- Протокол `handoff`/`consult`/`draft_answer`, `owned_paths` DAG и merge-lock в `finish` (Волна 4).
- Изменение `cmd/harness-hook` или протокола `hookwire`.
