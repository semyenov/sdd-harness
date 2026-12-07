---
wave: 4
owned_paths:
  - internal/store/migrations/20261207210000_handoff_and_delegation.sql
  - internal/store/handoffs*.go
  - internal/api/handoffs.go
  - internal/openspec/wave_dag.go
  - internal/ctxclient/merge_lock.go
  - cmd/ctx/agent_handoff.go
  - cmd/ctx/maintainers.go
depends_on:
  - actor-executor-identity
  - workspace-leases-and-live-presence
  - tiered-gates-and-human-coediting
---

# Proposal: Протокол передачи задач, делегирования агентов и готовность к параллельным волнам (Волна 4)

## Проблема

После завершения Волн 1--3 (`actor-executor-identity`, `workspace-leases-and-live-presence`, `tiered-gates-and-human-coediting`) в `sdd-harness` есть разделение субъекта и исполнителя, атомарная аренда worktree и приоритизированные гейты `L0-L3`. Остаются четыре системных пробела, без которых нельзя безопасно масштабировать командную работу и запускать до 4 волн параллельно:

1. **Неполное управление `MAINTAINERS`:** таблица `capability_maintainers` и `PUT /api/v1/maintainers/{capability}` уже существуют, но нет `GET /api/v1/maintainers`, `DELETE /api/v1/maintainers/{capability}`, CLI-команд `ctx maintainers` / `ctx agent maintainers` и UI-секции управления мейнтейнерами на `/specs`, а также не закреплена защита `requireHumanExecutor` на мутациях мейнтейнеров.
2. **Неструктурированная передача задач (`handoff`):** сейчас `task_messages.kind = 'handoff'` -- это просто текстовое сообщение без жизненного цикла (`open -> accepted -> completed | declined`), без атомарного перевода `tasks.assignee_actor_id` и без корректного освобождения/передачи `agent_leases` при приеме задачи.
3. **Нет безопасного меж-агентного взаимодействия (`consult` и `draft_answer`):** агенты не могут провести ограниченный read-only запрос к другому специалисту с защитой от бесконечных циклов (`max_hops=2`, защита от циклов и часовая квота), а также подготовить черновик ответа (`draft_answer`) для обязательной подписи человеком-мейнтейнером (паттерн Draft-then-Sign через L2 Action Page в `/inbox`).
4. **Риски при параллельном запуске 4 волн:** у изменений OpenSpec нет декларативных метаданных `owned_paths` и `depends_on` для раннего выявления пересечений и циклов зависимостей в `ctx agent brief` / `ctx status`, а в `ctx agent finish --merge` отсутствует сериализующая блокировка слияния репозитория (`<git-common-dir>/sdd-merge.lock`), из-за чего одновременное завершение нескольких волн может создать гонку на ветке `main`.

## Решение

1. **Управление `MAINTAINERS` (API, Go SSR UI на `/specs` и CLI):**
   - Добавить `DeleteCapabilityMaintainer` в `PGStore` и `MemoryStore`, эндпоинты `GET /api/v1/maintainers` и `DELETE /api/v1/maintainers/{capability}`, а также усилить `PUT`/`DELETE` проверкой `requireHumanExecutor` + `RoleAdmin` + записью в `audit_events`.
   - Добавить на `/specs` таблицу мейнтейнеров по возможностям и админ-форму назначения/удаления (cookie + CSRF + `RoleAdmin`).
   - Добавить человеческие команды `ctx maintainers list|set|remove|resolve` и read-only команды агента `ctx agent maintainers list|resolve`.
2. **Жизненный цикл `handoff` (`open -> accepted -> completed | declined`) с атомарным переводом владения:**
   - Ввести таблицу `task_handoffs` (миграция `20261207210000_handoff_and_delegation.sql` с Up/Down и паритетом `PGStore`/`MemoryStore`).
   - Реализовать REST API (`/api/v1/tasks/{task_id}/handoffs`, `/api/v1/handoffs`, `/api/v1/handoffs/{id}/{accept,complete,decline}`), HTML-действия на `/t/{task_id}`, отображение входящих передач в `/inbox` и CLI `ctx agent handoff create|list|accept|complete|decline`.
   - При `accept` атомарно переводить `tasks.assignee_actor_id` на принимающего участника, увеличивать `tasks.revision` и при `transfer_lease=true` безопасно освобождать или передавать аренду `agent_leases` прежнего владельца (не затрагивая активные аренды третьих лиц).
3. **Ограниченный `consult` и `draft_answer` (Draft-then-Sign):**
   - Расширить `task_messages` типами `'consult'` и `'draft_answer'` и полями `hop_count`, `delegation_root_id`, `action_page_id`.
   - Для `consult` ввести жесткие fail-closed ограничения: `max_hops = 2`, запрет циклов по цепочке `delegation_root_id` (и самовызова), отдельная часовая квота (`10/час` + общая квота агентской почты), исключительно read-only семантика без передачи прав/аренд.
   - Для `draft_answer` автоматически создавать `L2` ActionPage (`kind=signoff`) в `/inbox` целевого мейнтейнера/подписанта и связывать его через `task_messages.action_page_id`; подписать черновик может только человек через cookie + CSRF.
   - Обновить `harnessd` (`recovery_cursor.go`) для обработки `task_handoff_updated`, `consult` и `draft_answer` без утечки чувствительных тел в SSE.
4. **Готовность к 4 параллельным волнам (DAG метаданных + сериализованный merge-lock):**
   - Поддержать опциональный YAML frontmatter в `openspec/changes/<slug>/proposal.md` (`wave`, `owned_paths`, `depends_on`), валидацию путей/самозависимостей/циклов в `internal/openspec` и отчет `WavePlanReport` (готовые волны, заблокированные `depends_on`, пересечения `owned_paths` между независимыми волнами) в `ctx brief` / `ctx status` / `ctx agent brief`.
   - Добавить кросс-worktree блокировку слияния `<git-common-dir>/sdd-merge.lock` на базе POSIX `flock` вокруг критической секции `FinishChange --merge` в `internal/ctxclient`, освобождаемую сразу после `git merge --no-edit` (до сетевых вызовов рассылки и синхронизации).

## Границы (Out of Scope)

- Автоматическое переписывание/ребейз конфликтующих веток без участия оператора.
- Автономная подпись `draft_answer` агентом или обход человеческих гейтов `L2`/`L3`.
- Внешние мессенджеры и внешние очереди вне `control-plane` / PostgreSQL 17.
