# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Codex CLI Native PascalCase hookEventName in Hook Responses
The Codex CLI hook adapter (`internal/adapters/codex`) SHALL emit native Codex PascalCase `hookEventName` values (`SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Stop`) inside `hookSpecificOutput` JSON responses rather than internal snake_case `hookwire` event identifiers.

#### Scenario: Codex SessionStart and UserPromptSubmit context injection
- **WHEN** `codex.FormatResponse` formats an `allow` verdict with `InjectContext` for `EventSessionStart` or `EventBeforeTurn`
- **THEN** stdout SHALL be valid JSON with `hookSpecificOutput.hookEventName` equal to `"SessionStart"` or `"UserPromptSubmit"` respectively and `hookSpecificOutput.additionalContext` set to `InjectContext`
