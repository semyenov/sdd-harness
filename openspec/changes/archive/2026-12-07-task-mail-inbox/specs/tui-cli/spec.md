# Capability: tui-cli

## ADDED Requirements

### Requirement: Команды почты задач `ctx agent mail`, `ctx inbox` и индикатор входящих в `ctx agent brief`
The `ctx` CLI SHALL provide non-interactive commands `ctx agent mail send|reply|inbox|thread|wait`, human command `ctx inbox`, optional addressing flags (`--to`, `--ref`, `--version`, `--capability`, `--audience`, `--parent`) on `ctx agent page create`, and an open inbox counter in `ctx agent brief` read from PostgreSQL via `control-plane` so that agent sessions recover unanswered and answered mail even after SSE disconnects.

#### Scenario: Чтение входящих, переписки и ожидание ответа после обрыва SSE
- **GIVEN** в `control-plane` есть адресованный текущему участнику вопрос и ответ в треде задачи `task_id`
- **WHEN** вызываются `ctx agent mail inbox`, `ctx agent mail thread --task-id <id>`, `ctx agent mail wait --task-id <id>` (при временно отключенном или переподключающемся SSE) и `ctx agent brief`
- **THEN** `ctx agent mail inbox` и `ctx agent brief` показывают актуальные входящие из БД, `ctx agent mail thread` выводит реплики с явной маркировкой `untrusted_content` и привязкой к версии требования, а `ctx agent mail wait` корректно возвращает уже записанный ответ при старте или переподключении.
