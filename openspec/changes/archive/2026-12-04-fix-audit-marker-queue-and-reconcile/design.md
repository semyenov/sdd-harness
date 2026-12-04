# Дизайн: FIFO-очередь маркеров аудита и команда ctx audit reconcile

## 1. Корреляция параллельных вызовов в Engine

В `internal/harness/engine.go`:
- `pendingByCall map[string]string` (ключ `sessionID:call:toolCallID`) для клиентов с явным `ToolCallID` (`agy`, `codex`).
- `pendingByTool map[string][]string` (ключ `sessionID:tool:toolName`) как FIFO-очередь для клиентов без `ToolCallID` (`pi-go`).
- `rememberPendingAction` записывает в `pendingByCall` (если `toolCallID != ""`) и добавляет `actionID` в хвост `pendingByTool[toolKey]`.
- `consumePendingAction`:
  - при наличии `toolCallID` извлекает `actionID` из `pendingByCall` и удаляет именно этот `actionID` из `pendingByTool[toolKey]`;
  - иначе извлекает первый элемент (FIFO) из `pendingByTool[toolKey]`.

## 2. Живое применение операторской сверки в AuditSpool

В `internal/harness/audit_spool.go`:
- `ListPendingMarkers() ([]PendingActionMarker, error)` возвращает текущие неразрешенные маркеры с диска (без секретов).
- `ReconcileAuditGap(sessionID, operatorID, reason)` после записи события `audit.reconcile` и удаления маркеров записывает атомарный штамп в `<spool>/reconciled/<scope>.json` (где `<scope>` -- хэш `sessionID` или `global`, с `reconciled_at` UTC).
- `CheckGateBlocked(sessionID)` при наличии блокировки в памяти проверяет, появился ли на диске штамп сверки с `reconciled_at >= blockedSince` (и отсутствуют ли маркеры для этой сессии): только при наличии валидного штампа сверки блокировка снимается без перезапуска `harnessd`. Простое удаление файлов маркеров без `ReconcileAuditGap` блокировку не снимает.

## 3. Команды CLI `ctx audit`

В `cmd/ctx/main.go`:
- `ctx audit status [--state-dir /tmp]` выводит число ожидающих событий в буфере, неразрешенные маркеры (`action_id`, `session_id`, `tool_name`, `agent_kind`) и статус блокировки.
- `ctx audit reconcile [--session <id>] --reason <text> [--operator <actor>] [--state-dir /tmp]` вызывает `AuditSpool.ReconcileAuditGap` и печатает подтверждение сверки.

## Границы безопасности

- Логи и вывод `ctx audit` содержат только идентификаторы, имена инструментов, пути worktree и причины сверки (без секретов и промптов).
- `cmd/harness-hook` остается stdlib-only.
