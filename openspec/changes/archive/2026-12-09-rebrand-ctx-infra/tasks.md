# Tasks: rebrand-ctx-infra

- [x] Audit all occurrences of `sdd-control-plane` across Docker Compose files, `deploy/`, `Makefile`, `cmd/`, `internal/`, and docs.
- [x] Rename Docker Compose service and container from `sdd-control-plane` to `ctx-serve` while preserving volumes and adding a temporary network alias.
- [x] Update MCP server config generation and templates to use the unified `ctx` alias instead of `sdd-control-plane`.
- [x] Update `ctx doctor` / setup checks to flag legacy `sdd-control-plane` MCP aliases.
- [x] Update tests, scripts, and documentation to reflect `ctx` / `ctx-serve` naming.
- [x] Run `make check` and `ctx agent arch check --dir .`.
