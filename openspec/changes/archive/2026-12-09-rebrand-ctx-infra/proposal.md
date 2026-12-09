# Proposal: rebrand-ctx-infra

## Problem
Although the CLI and server binaries have been unified under `ctx` (`cmd/ctx` and `cmd/ctx-serve`), several infrastructure and integration touchpoints still use the legacy `sdd-control-plane` name:
- Docker Compose service name and container name (`sdd-control-plane`).
- MCP server registration/alias in client configurations (`sdd-control-plane` alongside `ctx`).
- Deployment scripts, Makefiles, and documentation referencing `sdd-control-plane`.

This split naming creates confusion during onboarding, troubleshooting (`docker ps`, `docker compose logs`), and MCP tool configuration.

## Proposed Change
Rename the legacy `sdd-control-plane` Docker container, Docker Compose service, and default MCP server alias to unified `ctx` naming (e.g., `ctx-serve` for the server container/service and `ctx` for the MCP server alias), with a clean migration/compatibility path:
- Rename the Compose service and container name from `sdd-control-plane` to `ctx-serve` (keeping optional network alias `sdd-control-plane` during a deprecation window if needed for internal callers).
- Standardize MCP server configuration templates and `ctx` setup commands to emit only the `ctx` MCP server alias, while documenting how to remove legacy `sdd-control-plane` entries.
- Update Makefile targets, deploy scripts, CI workflows, and docs to reference the unified `ctx` / `ctx-serve` names.

## Non-Goals
- Renaming the git repository directory or Go module path in this change.
- Dropping backward-compatible `argv[0]` shims (`harness-hook`, `harnessd`) in `cmd/ctx`.
