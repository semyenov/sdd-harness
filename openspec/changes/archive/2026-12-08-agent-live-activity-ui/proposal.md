# Proposal: agent-live-activity-ui

## Why

В текущем Web UI (`/inbox` и `/tasks`) плашка активных агентов `tg-agents-strip` и карточки задач показывают только технические поля (`phase=implement`, `worktree_key`, `heartbeat 12:34:56 UTC`). Человеку невозможно с первого взгляда понять, над какой именно задачей работает агент, какой инструмент он сейчас выполняет, сколько пунктов `tasks.md` уже закрыто и какая последняя L0-заметка `status_note` опубликована в треде задачи.

## What Changes

1. **Безопасная телеметрия живой активности в `agent_leases` и `harnessd` (`remote-sdd-harness`):**
   - Добавить в `agent_leases` поля `activity_summary` (до 160 символов, без управляющих символов) и `task_progress` (до 32 символов, формат `N/M`), включая миграцию PostgreSQL, `schema.sql`, `PGStore` и `MemoryStore`.
   - В `harnessd` на каждом разрешенном вызове инструмента (`EventPreTool` / `EventPostTool`) формировать безопасную короткую сводку `LastActivitySummary` (только имя инструмента и относительный путь внутри worktree для file-инструментов, либо имя инструмента и безопасное имя бинарника/подкоманды для `run_command`/`bash`, без сырых аргументов, флагов, токенов, промптов и абсолютных путей хоста) и вычислять прогресс `tasks.md` (`done/total`) в фоновом `leaseLoop`.
   - Передавать `activity_summary` и `task_progress` в `POST /api/v1/leases/heartbeat` (и `POST /api/v1/leases/takeover`) с fail-closed проверкой сканером секретов/PII и полной обратной совместимостью для старых клиентов, не передающих эти поля.

2. **Обогащение `activeAgentLeaseView` и человекочитаемый рендер в Web UI (`action-pages`):**
   - В `buildActiveAgentLeaseViews` подтягивать для каждого активного lease название задачи (`TaskTitle` / `TicketKey` при наличии `TaskID`), последнюю видимую по ACL L0-заметку `status_note` (из `ListTaskMessages`, обрезанную до 140 символов, строго с проверкой `canAccessTaskMail`), локализованное название фазы (`Спецификация`, `Реализация`, `Ревью`), относительное время heartbeat (`только что` / `N сек назад` / `N мин назад` / `N ч назад`) с точным UTC в атрибуте `title`, а также `ActivitySummary` и `TaskProgress`.
   - Обновить рендер `tg-agents-strip` в `inbox.html`, `tasks.html` и `agents_strip.html`, а также карточки задач на `/tasks` (`tasks.html`, `tasks_page.go`, `styles.css`), чтобы пользователь с первого взгляда видел прогресс и текущую активность агента.

## Boundaries & Constraints

- **Always:** Сохранять чистый Go SSR (без Node.js/Python/SPA), обратную совместимость `POST /api/v1/leases/heartbeat` и `GET /api/v1/leases`, строгий ACL (`canAccessTaskMail`) для `status_note` и `waiting_page_id`, а также fail-closed сканирование секретов/PII.
- **Ask First:** Любое расширение состава телеметрии (например, передача аргументов команд или фрагментов кода), изменение политик ACL или нарушение обратной совместимости HTTP API требуют явного согласования.
- **Never:** Не включать в `activity_summary` сырые аргументы инструментов, значения флагов, токены, промпты или абсолютные пути хоста; не добавлять синхронные сетевые вызовы в горячий путь хуков `harnessd`; не раскрывать `restricted` заметки `status_note` пользователям без доступа.

## Non-Goals

- Полноценный стриминг терминального вывода или логов модели в Web UI.
- Изменение логики владения worktree, TTL или правил `lease_conflict` / `file_overlap_conflict`.
- Добавление новых клиентских JS-фреймворков или переписывание страниц `/inbox` и `/tasks`.

## Overlap & Approval Status

- Активные изменения в `openspec/changes/`: пересечений с другими открытыми изменениями в данном worktree нет.
- Статус утверждения: черновик спецификации на фазе `spec`, ожидает согласования перед переходом в `implement`.
