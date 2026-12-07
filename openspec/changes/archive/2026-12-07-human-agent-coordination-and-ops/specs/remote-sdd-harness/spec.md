# Capability Delta: remote-sdd-harness

## ADDED Requirements

### Requirement: Policy Blocking of `ctx apply` for AI Agents
`harnessd` `PolicyEngine` SHALL deny shell tool calls invoking `ctx apply` so AI agents cannot autonomously rebuild host binaries, restart `harnessd`, or reload local Docker services.

#### Scenario: Агент пытается выполнить `ctx apply`
- **WHEN** агент вызывает shell-инструмент с `ctx apply` или `./bin/ctx apply --force`
- **THEN** `PolicyEngine` отклоняет вызов (`DecisionDeny`) как ручную операторскую операцию хоста
