# Capability Delta: remote-sdd-harness

## MODIFIED Requirements

### Requirement: Запрет интерактивных TTY-команд `ctx` для агентов и корректное обновление очищенной сессии
`PolicyEngine` MUST отклонять shell-вызовы агента для интерактивных TTY-команд (`ctx tui`, `ctx go`, `ctx chat`, `ctx start ... --open`). `isOrchestrationTool` SHALL исключать интерактивные UI и мультиагентные оркестрационные инструменты (`subagent`, `invoke_subagent`, `send_message`, `manage_subagents`, `define_subagent`, `ask_question`, `update_steps`, `manage_task`, `schedule`, `run_workflow`) из создания crash-маркеров и из fail-closed блокировки `CheckGateBlocked` на `PreToolUse`, сохраняя их обязательную запись в аудит и оставляя все файловые, shell-инструменты и `Stop` строго fail-closed. `refreshSessionFromDisk` MUST очищать `SpecSlug`, `SpecID`, `SpecSHA256` и `PinnedSpecPath` в памяти `Engine`, когда они очищены в `.context/session.json` на диске.

#### Scenario: Оркестрационные инструменты субагентов не создают crash-маркеры и доступны при блокировке аудита
- **GIVEN** в сессии имеется неразрешенный pre-action маркер аудита, блокирующий сессию fail-closed
- **WHEN** агент вызывает `PreToolUse` для `send_message` или `manage_subagents`, а затем `PreToolUse` для `run_command` или `edit_file`
- **THEN** `send_message` и `manage_subagents` получают `DecisionAllow` без создания новых crash-маркеров на диске и с записью события в `AuditSpool`, тогда как `run_command` и `edit_file` по-прежнему отклоняются с `DecisionDeny` (`audit_unavailable`)

## ADDED Requirements

### Requirement: Изоляция сессии и маркеров аудита для shell-команд во вложенных worktree
`harnessd` `Engine` SHALL привязывать shell-вызовы (`PreToolUse`/`PostToolUse`) к вложенной сессии `.worktrees/<name>`, если команда однозначно ссылается ровно на один каталог `.worktrees/<name>` (включая многострочные команды с переменными/переходом `cd` и флаги `--dir`) без сегментов `..`. Если команда содержит `..` или упоминает два разных вложенных worktree, `extractNestedWorktreeFromShell` MUST возвращать пустой результат без угадывания целевой сессии.

#### Scenario: Многострочная shell-команда субагента привязывается к вложенному worktree
- **GIVEN** корневой репозиторий в `phase=spec` и вложенный worktree `.worktrees/feat-demo` с собственной `.ctx/session.json` в `phase=implement`
- **WHEN** агент вызывает shell-инструмент с многострочной командой, задающей переменную пути `.worktrees/feat-demo` и выполняющей `go test`, либо с флагом `--dir /repo/.worktrees/feat-demo`
- **THEN** `Engine` разрешает вызов в сессию `.worktrees/feat-demo`, а не в корневую сессию репозитория

#### Scenario: Неоднозначная shell-команда с двумя worktree не угадывает целевую сессию
- **GIVEN** два вложенных worktree `.worktrees/feat-a` и `.worktrees/feat-b`
- **WHEN** shell-команда упоминает оба пути `.worktrees/feat-a` и `.worktrees/feat-b`
- **THEN** `extractNestedWorktreeFromShell` возвращает пустой путь и не переключает сессию на произвольный worktree
