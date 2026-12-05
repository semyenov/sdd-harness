# Возможность: remote-sdd-harness

## ADDED Requirements

### Requirement: Исключение оркестрационных вызовов subagent из fail-closed маркеров и восстановление корреляции после рестарта
`Engine` MUST NOT создавать crash-блокирующий `PendingActionMarker` для чистых оркестрационных инструментов (`subagent`, `invoke_subagent`), сохраняя при этом оценку `PolicyEngine` и надежную запись `AuditEvent` в `AuditSpool`. Для контролируемых инструментов `PendingActionMarker` SHALL сохранять `tool_call_id`, а при поступлении `PostToolUse` после перезапуска `harnessd` (когда in-memory карта очищена) `Engine` и `AuditSpool` SHALL восстанавливать совпадение маркера с диска (по `tool_call_id` или FIFO по `tool_name`), надежно записывать `PostToolUse`, удалять маркер и снимать стартовую блокировку сессии, если для нее не осталось неразрешенных маркеров и не было сбоя записи пост-аудита.

#### Scenario: Оркестрационный вызов subagent записывается в аудит без создания блокирующего маркера
- **GIVEN** `Engine` подключен к `AuditSpool`
- **WHEN** поступает `PreToolUse` для инструмента `subagent` без последующего `PostToolUse`
- **THEN** событие аудита попадает в `AuditSpool`, каталог маркеров остается пустым и перезапуск `AuditSpool` не блокирует сессию

#### Scenario: PostToolUse после перезапуска harnessd закрывает маркер на диске и снимает стартовую блокировку
- **GIVEN** `PreToolUse` для `run_command` с `tool_call_id="call-42"` записал маркер на диск, после чего `AuditSpool` и `Engine` были перезапущены
- **WHEN** до `PostToolUse` приходит новый `PreToolUse`, он отклоняется fail-closed; затем приходит `PostToolUse` для `run_command` с `tool_call_id="call-42"`
- **THEN** `AuditSpool` надежно сохраняет пост-аудит, удаляет маркер `call-42` с диска и автоматически снимает стартовую блокировку сессии
