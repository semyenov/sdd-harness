# Delta: tui-cli

## ADDED Requirements

### Requirement: Автоматическая передача заголовков ExecutorIdentity в ctxclient и защита от taint SDD_AGENT_KIND
`ctxclient.Client` SHALL attach sanitized `X-Executor-Kind`, `X-Agent-Kind`, and `X-Agent-Session` headers on HTTP and SSE requests when configured. `cmd/ctx` SHALL automatically configure `ExecutorKind=agent` (with `AgentKind` from `SDD_AGENT_KIND` or `"agent"` and `SessionID` from `SDD_SESSION_ID` or `.ctx/session.json`) whenever invoked under `ctx agent ...` OR whenever `SDD_AGENT_KIND` is non-empty in the process environment. `prepareAgentEnvironment` and `WriteWorktreeMCP` SHALL propagate `SDD_AGENT_KIND` and MCP agent headers for `agy`, `codex`, and `pigo`.

#### Scenario: Команды ctx agent и окружение с SDD_AGENT_KIND всегда маркируют запросы как agent
- **GIVEN** запущена команда `ctx agent page create` либо процесс с `SDD_AGENT_KIND=codex` и `.ctx/session.json` (`agent_conversation_id=conv-42`) вызывает `ctx`
- **WHEN** `ctxclient.Client` отправляет HTTP-запрос к `control-plane`
- **THEN** запрос содержит заголовки `X-Executor-Kind: agent`, `X-Agent-Kind: codex` (или `agent`) и `X-Agent-Session: conv-42`, тогда как обычный вызов `ctx approve` без `SDD_AGENT_KIND` не отправляет агентские заголовки.
