# Spec: rebrand-ctx-infra

## ADDED Requirements

### Requirement: Unified ctx Naming for Docker Infrastructure and MCP Alias
Docker Compose manifests MUST define the control-plane server service and container using unified `ctx-serve` naming (preserving existing data volumes), and client MCP configuration generation MUST register the server under the unified `ctx` alias instead of `sdd-control-plane`.

#### Scenario: Starting the stack with unified service name
- **GIVEN** the updated Docker Compose configuration
- **WHEN** an operator starts the server service with `docker compose up -d ctx-serve`
- **THEN** the control-plane container runs under the `ctx-serve` service name without creating a duplicate `sdd-control-plane` service
- **AND** existing PostgreSQL volumes remain attached.

#### Scenario: Generating MCP configuration with unified ctx alias
- **GIVEN** a developer runs `ctx` client setup on a clean environment
- **WHEN** MCP server entries are written to the agent configuration
- **THEN** the server is registered under the `ctx` alias and no legacy `sdd-control-plane` entry is added.
