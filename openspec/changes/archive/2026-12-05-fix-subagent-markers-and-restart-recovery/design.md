# Проектирование: Маркеры оркестрационных вызовов и восстановление после рестарта harnessd

## Архитектура

1. **`isOrchestrationTool(tool string) bool`** в `internal/harness/policy.go`:
   - Возвращает `true` для `subagent` и `invoke_subagent` (в нижнем регистре).
   - В `Engine.Handle`:
     - На `PreToolUse`: если `isOrchestrationTool(req.ToolName)`, `PendingActionMarker` не создается, но `PolicyEngine.Evaluate` и `spool.EnqueueEvent(auditEv)` выполняются как обычно.
     - На `PostToolUse`: если `isOrchestrationTool(req.ToolName)`, выполняется `spool.EnqueueEvent(auditEv)` без попытки закрыть маркер.
2. **Восстановление маркера с диска в `AuditSpool` (`internal/harness/audit_spool.go`)**:
   - В `PendingActionMarker` добавляется `ToolCallID string` (`json:"tool_call_id,omitempty"`).
   - В `AuditSpool` добавляется `startupMarkerBlocked map[string]bool`:
     - `ScanUnresolvedMarkers` помечает `s.startupMarkerBlocked[m.SessionID] = true` при постановке стартовой блокировки по маркеру.
     - `MarkSessionBlocked` и сбой `ResolvePendingMarker` сбрасывают `delete(s.startupMarkerBlocked, sessionID)` (так как это реальный сбой записи пост-аудита, требующий операторской сверки).
   - Метод `MatchPendingMarker(sessionID, toolCallID, toolName string) string` читает `s.markersDir`, фильтрует маркеры по `sessionID`, сортирует по `CreatedAt` (FIFO) и возвращает `ActionID` первого совпадения (точный `toolCallID`, затем совпадение `toolName`).
   - В `ResolvePendingMarker(actionID, finalEvent)`: после надежной записи `finalEvent` и удаления `actionID+".json"`, если `actionID != ""`, `s.startupMarkerBlocked[finalEvent.SessionID]` истинно и `!s.hasUnresolvedMarkersLocked(finalEvent.SessionID)`, снимаются `blockedSessions`, `blockedSince` и `startupMarkerBlocked` для этой сессии.
3. **Резервный вызов `MatchPendingMarker` в `Engine.Handle` (`internal/harness/engine.go`)**:
   - На `PostToolUse`, если `e.consumePendingAction` вернул пустой `actionID`, выполняется `spool.MatchPendingMarker` для `sess.SessionID` и (если не найдено) для вложенных сессий под `sess.WorktreeRoot`.

## Стратегия верификации

- Модульные тесты в `internal/harness/reliability_daemon_test.go`:
  - `subagent` / `invoke_subagent` не создают `PendingActionMarker`, но записывают `AuditEvent` в spool.
  - Ин-флайт маркер `run_command` переживает перезапуск `AuditSpool`/`Engine`, блокирует `PreToolUse` до прихода `PostToolUse`, а затем корректно закрывается при поступлении `PostToolUse` и автоматически разблокирует сессию.
  - Сбой записи `PostToolUse` (`MarkSessionBlocked`) не снимается последующим `PostToolUse` и требует `ReconcileAuditGap`.
- Полный прогон `make check` и `go test -race -count=1 ./cmd/harness-hook/...`.
