# Предложение: Исключение оркестрационных вызовов subagent из маркеров и восстановление закрытия маркеров после рестарта harnessd

## Why

В реальной работе `sdd-harness` проявились два источника ложных fail-closed блокировок сессии, заставляющих разработчика вручную вызывать `ctx audit reconcile`:
1. Долгие оркестрационные вызовы `subagent` / `invoke_subagent` (например, в `pi-go`) не изменяют файлы сами (реальные инструменты внутри субагента проходят через собственные хуки `PreToolUse`/`PostToolUse`), но при отмене или ошибке ADK не вызывает `after_tool`, оставляя маркер `tool=subagent` на диске.
2. При перезапуске `harnessd` (например, при `make install-local`) в момент выполнения `bash`/`run_command` демон теряет in-memory карту `pendingByCall`/`pendingByTool`, и приходящий следом `PostToolUse` записывает аудит, но не удаляет файл маркера на диске.

## What Changes

- **Оркестрационные инструменты (`subagent`, `invoke_subagent`)**: `Engine` по-прежнему применяет политики `PolicyEngine` и надежно записывает события `AuditEvent` в `AuditSpool`, но не создает для них crash-маркер `PendingActionMarker`.
- **Дисковое восстановление корреляции маркера на `PostToolUse`**:
  - В `PendingActionMarker` добавляется поле `tool_call_id` (опционально).
  - В `AuditSpool` добавляется `MatchPendingMarker(sessionID, toolCallID, toolName)` для поиска самого старого совпадающего маркера на диске (сначала по точному `tool_call_id`, затем по `tool_name`), когда in-memory очередь `Engine` пуста после рестарта.
  - Если `ResolvePendingMarker` надежно записал `PostToolUse` и закрыл последний оставшийся стартовый маркер сессии (`startupMarkerBlocked`), стартовая блокировка сессии снимается автоматически. Блокировки из-за реального сбоя пост-аудита (`MarkSessionBlocked`) по-прежнему снимаются только через `ReconcileAuditGap`.

## Non-Goals

- Ослабление fail-closed блокировки при реальной потере пост-аудита (когда `PostToolUse` не пришел или не смог записаться в spool).
- Автоматическое снятие уже существующих на диске старых маркеров без события `PostToolUse` или `ctx audit reconcile`.
