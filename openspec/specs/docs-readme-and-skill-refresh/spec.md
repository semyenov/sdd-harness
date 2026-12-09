# Capability: docs-readme-and-skill-refresh

## Requirements

### Requirement: docs-readme-and-skill-refresh
The system SHALL implement docs-readme-and-skill-refresh as specified in this change.

#### Scenario: Primary workflow succeeds
- **GIVEN** the required inputs are configured
- **WHEN** the docs-readme-and-skill-refresh workflow is executed
- **THEN** the system produces the expected verified result

### Requirement: Актуализация проектных навыков под бренд CTX, C4/C3 fitness и межсессионный peer consult
Project skills under `.agents/skills/` (`sdd-harness`, `sdd-verify`, `openspec-workflow`) SHALL use the user-facing `CTX` / `CTX Hub` / `CTX Daemon` terminology (while preserving frontmatter `name:` and `step-01..05` filenames), SHALL document `ctx agent arch check`, `ctx repo sync`, `ctx notify test`, `ctx apply`, and session-targeted peer consult (`ctx agent mail send --to-worktree/--to-session`, `reply`, `list`, anti-ping-pong limit), SHALL remove obsolete `./cmd/harness-hook` instructions from `sdd-verify`, and SHALL codify parallel-agent operational invariants (preserving scaffold `spec.md` after `phase implement`, limiting concurrent `page wait` tasks, passing `--body` inline, and returning subagent worktrees to `phase=review`).

#### Scenario: Проектные навыки согласованы с актуальным CLI и проходят встроенные проверки
- **GIVEN** обновлены файлы в `.agents/skills/sdd-harness/`, `.agents/skills/sdd-verify/` и `.agents/skills/openspec-workflow/`
- **WHEN** выполняются `go test -race ./internal/ctxclient/... ./internal/harness/...` и `ctx agent spec validate`
- **THEN** все тесты и валидация проходят без ошибок, в `.agents/skills/` отсутствуют устаревшие инструкции `./cmd/harness-hook`, а `SKILL.md` документирует `CTX Hub`, `ctx agent arch check`, `--to-worktree` и `--to-session`.
