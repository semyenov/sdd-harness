# Proposal: subagent-live-telemetry (SDD-28)

## Проблема
Когда оркестратор запускает параллельных субагентов в изолированных worktree (`invoke_subagent` с `Workspace: "share"` или `branch`), они часто начинают работу без вызова `ctx agent start`. В результате:
- в `CTX Hub` на странице `/agents` пусто (`Сейчас нет активных агентов`), хотя 3–4 агента реально редактируют код;
- при падении или зависании субагента нет ни lease, ни heartbeat, ни привязки к задаче `/tasks/{id}`.

## Решение
1. **Автоматическая регистрация и heartbeat субагента (`ctx agent lease register` / `ctx agent start --subagent`):**
   - Легковесная команда/режим регистрации lease в `CTX Hub` для субагента в любом worktree с привязкой к `--task <SDD-XX|uuid>`, `--parent-session <id>` и `--role "<role>"`.
   - Фоновый или пошаговый heartbeat (обновление `agent_leases.heartbeat_at` и `activity_summary`) при каждом `ctx hook` / `ctx agent check` / `ctx agent log`.
2. **Защита от «невидимых» агентов (fail-closed в `ctx hook`):**
   - В `PolicyEngine.Evaluate` (`internal/harness/policy.go`): если `RequireSessionLease == true` и в worktree отсутствует `.ctx/session.json` (агент начал правки без `ctx agent start`), запись файлов блокируется с `DecisionDeny` (`session_lease_required`) и подсказкой выполнить `ctx agent start`.
3. **Отображение субагентов в `/agents`:**
   - Субагенты видны на `/agents` со статусом, привязкой к задаче `SDD-XX`, ролью и временем последнего heartbeat.
