# Tasks: openspec-canonical-consolidation

- [x] 1. Сверить актуальный код `cmd/ctx`, `internal/ctxpaths`, `internal/ctxclient`, `internal/harness`, `internal/adapters`, `internal/gitops`, `internal/security` и написать канонические спецификации `ctx-cli-and-home`, `harness-daemon-and-hooks`, `security-and-audit`.
- [x] 2. Сверить актуальный код `cmd/ctx-serve`, `internal/api`, `internal/store`, `internal/jobs` и написать канонические спецификации `team-hub-and-auth`, `tasks-and-agent-mail`, `action-pages`.
- [x] 3. Сверить актуальный код Web UI (`views/`, `templates/`, `internal/web`) и C4/multirepo (`internal/openspec/arch*`, `internal/api/architecture_*`) и написать `web-ui-and-design-system` и `c4-architecture-and-multirepo`.
- [x] 4. Сверить `internal/openviking`, `internal/contextpack`, `internal/mcp`, `internal/sources`, `internal/openspec`, написать `openviking-and-context-pack`, `sources-and-personal-connectors`, `openspec-governance` и актуализировать `openspec/config.yaml` и `openspec/architecture.yaml`.
- [x] 5. Удалить 106 устаревших micro-spec папок из `openspec/specs/` (оставив ровно 11 канонических спецификаций), прогнать `ctx agent spec validate`, `ctx agent arch check` и регрессионные тесты Go.
