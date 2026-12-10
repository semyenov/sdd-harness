# Capability: subagent-telemetry

## ADDED Requirements

### Requirement: Блокировка записи без зарегистрированной сессии (session_lease_required)
Когда включён режим `RequireSessionLease`, `PolicyEngine.Evaluate` MUST блокировать мутирующие инструменты агента, если сессия не зарегистрирована (`!HasSessionLease`), возвращая `DecisionDeny` со статусом `session_lease_required`.

#### Scenario: Запись файла без регистрации сессии блокируется
- **GIVEN** `ToolCheckInput` с `RequireSessionLease: true`, `HasSessionLease: false` и мутирующим инструментом (`write_file`)
- **WHEN** вызывается `PolicyEngine.Evaluate`
- **THEN** возвращается `DecisionDeny` со `Status: "session_lease_required"` и подсказкой выполнить `ctx agent start`

#### Scenario: Чтение файла без регистрации сессии разрешено
- **GIVEN** `ToolCheckInput` с `RequireSessionLease: true`, `HasSessionLease: false` и read-only инструментом (`read_file`)
- **WHEN** вызывается `PolicyEngine.Evaluate`
- **THEN** запрос не блокируется правилом `session_lease_required`

#### Scenario: Запись файла с зарегистрированной сессией разрешена
- **GIVEN** `ToolCheckInput` с `RequireSessionLease: true`, `HasSessionLease: true` и мутирующим инструментом
- **WHEN** вызывается `PolicyEngine.Evaluate`
- **THEN** правило `session_lease_required` пропускает запрос

### Requirement: Регистрация и освобождение lease субагента через CLI
CLI `ctx agent lease register` SHALL регистрировать активный lease субагента в `CTX Hub` с привязкой к задаче и ролью, чтобы агент отображался на `/agents`, а `ctx agent lease release` SHALL переводить lease в `released`.

#### Scenario: Субагент регистрирует lease и появляется в CTX Hub
- **GIVEN** запущенный `CTX Hub` и worktree с задачей `SDD-28`
- **WHEN** субагент выполняет `ctx agent lease register --task SDD-28 --role "Worker"`
- **THEN** отправляется heartbeat с `state=working` и создаётся локальный `.ctx/session.json`
