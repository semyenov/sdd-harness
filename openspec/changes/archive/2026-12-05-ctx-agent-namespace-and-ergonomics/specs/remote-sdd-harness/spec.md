# Возможность: remote-sdd-harness

## ADDED Requirements

### Requirement: Запрет интерактивных TTY-команд `ctx` для агентов и корректное обновление очищенной сессии
`PolicyEngine` MUST отклонять shell-вызовы агента для интерактивных TTY-команд (`ctx tui`, `ctx go`, `ctx chat`, `ctx start ... --open`). `isOrchestrationTool` SHALL исключать интерактивные UI/оркестрационные инструменты (`ask_question`, `update_steps`, `manage_task`) из создания crash-маркеров, сохраняя их запись в аудит. `refreshSessionFromDisk` MUST очищать `SpecSlug`, `SpecID`, `SpecSHA256` и `PinnedSpecPath` в памяти `Engine`, когда они очищены в `.context/session.json` на диске.

#### Scenario: PolicyEngine блокирует запуск ctx tui, ctx go, ctx chat и ctx start --open из агента
- **GIVEN** активная сессия агента в любой фазе SDD
- **WHEN** агент вызывает shell-инструмент с `ctx tui`, `ctx go`, `ctx chat` или `ctx start demo --open`
- **THEN** `PreToolUse` возвращает `DecisionDeny` с указанием использовать неинтерактивные команды `ctx agent`

#### Scenario: refreshSessionFromDisk очищает архивный SpecSlug без перезапуска harnessd
- **GIVEN** `Engine` держит в памяти сессию с `SpecSlug="demo"` в фазе `implement`
- **WHEN** на диске `.context/session.json` обновляется с `phase="spec"` и пустым `spec_slug=""`
- **THEN** следующий `BeforeTurn` отражает `phase=spec` и `spec=none` без упоминания `demo`
