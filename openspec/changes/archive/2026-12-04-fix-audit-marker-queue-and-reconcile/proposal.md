# Предложение: FIFO-очередь маркеров аудита для параллельных инструментов и CLI-команда операторской сверки ctx audit reconcile

## Проблема

1. **Утечка pre-action маркеров при параллельных вызовах инструментов**: в `internal/harness/engine.go` карта `pendingActions` хранит одно значение на ключ `sessionID:tool:toolName`. Клиенты без `tool_call_id` (например, `pi-go` при параллельных вызовах `bash`) перезаписывают предыдущий `action_id`, оставляя маркеры незакрытыми в `audit_spool/markers/`. После перезапуска `harnessd` сканирует эти маркеры и блокирует всю сессию fail-closed.
2. **Отсутствие CLI-команды операторской сверки**: `AuditSpool.ReconcileAuditGap` реализован в `internal/harness/audit_spool.go`, но не выведен в `ctx`, из-за чего оператор не может штатно посмотреть и закрыть пробел аудита без ручного вмешательства и перезапуска `harnessd`.

## Область изменений

- Заменить одиночную запись в `pendingActions` на FIFO-очередь `actionID` по ключу `sessionID:tool:toolName` (с удалением конкретного `actionID` из очереди, если `toolCallID` совпал по `:call:`).
- Добавить в `AuditSpool` метод `PendingMarkers()` и штамп операторской сверки, чтобы запущенный `harnessd` подхватывал результат `ReconcileAuditGap` без обязательного перезапуска, сохраняя fail-closed при отсутствии явной сверки.
- Добавить подкоманды `ctx audit status` и `ctx audit reconcile --session <id> --reason <text> [--state-dir ...]` в `cmd/ctx/main.go`.

## Non-Goals

- Ослабление fail-closed блокировки при наличии неразрешенных маркеров или сбое записи пост-аудита.
- Изменение формата протокола `audit.v1` в `control-plane`.
