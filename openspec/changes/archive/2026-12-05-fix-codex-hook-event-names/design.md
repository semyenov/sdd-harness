# Проектирование: Исправить имена событий hookEventName в адаптере Codex CLI

## Context

Codex CLI валидирует JSON-ответ хуков строгой схемой `hookSpecificOutput.hookEventName` с PascalCase-значениями (`SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Stop`).

## Code Map

- `internal/adapters/codex/adapter.go` — `codexEventName` и `FormatResponse`.
- `internal/adapters/adapters_test.go` — `TestCodexHookSpecificOutputUsesNativeEventNames`.

## Decisions

1. Преобразовывать `hookwire.EventKind` в нативное имя Codex CLI через `codexEventName(ev)` и возвращать `hookSpecificOutput.additionalContext` только для событий, поддерживающих контекстную инъекцию (`SessionStart`, `UserPromptSubmit`, `PostToolUse`).

## Spec Change Log

- Исходная версия `fix-codex-hook-event-names`.

## Review Triage Log

- Без замечаний.
