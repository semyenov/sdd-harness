# Предложение: Исправить имена событий hookEventName в ответах адаптера Codex CLI

## Why

При запуске OpenAI Codex CLI (v0.174.0) хуки `SessionStart` и `UserPromptSubmit` завершались предупреждением:
- `hook returned invalid session start JSON output`
- `hook returned invalid user prompt submit JSON output`

Причина: `internal/adapters/codex/adapter.go` в `FormatResponse` записывал в `hookSpecificOutput.hookEventName` внутреннее имя `hookwire` в snake_case (`"session_start"`, `"before_turn"`), тогда как строгая JSON-схема Codex CLI требует нативные PascalCase-имена (`"SessionStart"`, `"UserPromptSubmit"`, `"PreToolUse"`, `"PostToolUse"`, `"Stop"`).

## What Changes

- Добавить функцию `codexEventName(ev hookwire.EventKind) string` в `internal/adapters/codex/adapter.go` и использовать ее в `hookSpecificOutput.hookEventName`.
- Добавить юнит-тест в `internal/adapters/adapters_test.go`, проверяющий точные PascalCase-значения `hookEventName` для `SessionStart` и `UserPromptSubmit` (`before_turn`).

## Boundaries & Constraints

- **Always:** `cmd/harness-hook` и `internal/adapters/codex` остаются 100% stdlib-only.
- **Never:** Не менять wire-форматы `pigo` и `agy` и коды выхода `2` при блокировке.

## Impact

- `internal/adapters/codex/adapter.go`
- `internal/adapters/adapters_test.go`
