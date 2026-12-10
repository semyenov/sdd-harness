# Design: subagent-live-telemetry (SDD-28)

## Архитектурные решения
1. **Guard в `internal/harness/session_guard.go`:**
   - В `ToolCheckInput` добавляется опциональное поле `RequireSessionLease bool` и `HasSessionLease bool`.
   - Если `RequireSessionLease && !HasSessionLease` и инструмент мутирующий (`isWrite`), `PolicyEngine.Evaluate` возвращает `DecisionDeny` (`Status: "session_lease_required"`) с текстом: `"Запись заблокирована: сессия агента не зарегистрирована. Выполните ctx agent start --task <SDD-XX>."`.
   - Read-only инструменты остаются разрешёнными.
2. **Регистрация субагента в `cmd/ctx/agent_lease.go`:**
   - Подкоманда `ctx agent lease register --task <SDD-XX|uuid> --role "<role>" [--dir .]` регистрирует lease в `CTX Hub` (`POST /api/v1/leases/heartbeat`), записывает `.ctx/session.json` и выводит `session_id` + `worktree_key`.
   - Подкоманда `ctx agent lease release [--dir .]` освобождает lease при завершении воркера.
3. **Интеграция в `.agents/skills/ctx/SKILL.md`:**
   - В `Bounded Worker Brief` закрепляется обязательный первый шаг воркера: `ctx agent lease register --task <SDD-XX> --role "<role>"` (и `release` в конце).

## Риски и обратимость
- `RequireSessionLease` по умолчанию `false` для обратной совместимости существующих unit-тестов и включается в конфигурации/профиле worktree.
- Миграции БД не требуются: таблица `agent_leases` и endpoint `POST /api/v1/leases/heartbeat` уже существуют.
