# Design: rebrand-ctx-infra

## Architecture & Migration Plan
1. **Docker Compose & Container Naming**:
   - Rename service `sdd-control-plane` -> `ctx-serve` and `container_name` -> `ctx-serve` (or project-scoped default) in `docker-compose*.yml` and `deploy/` manifests.
   - Add a temporary Docker network alias `sdd-control-plane` on the `ctx-serve` service so any internal container-to-container URLs (`http://sdd-control-plane:...`) continue resolving during rollout, with a clear deprecation note.
   - Preserve PostgreSQL volume names and data paths so existing databases are not orphaned on upgrade.

2. **MCP Server Alias**:
   - Update `ctx` CLI setup/install/doctor commands and agent config templates (`codex`, `agy`, `pi-go`) to register the MCP server under the `ctx` key instead of `sdd-control-plane`.
   - Have `ctx doctor` (or setup) detect duplicate `sdd-control-plane` MCP entries and warn or offer cleanup.

3. **Scripts, Makefile & Docs**:
   - Audit and update references to `sdd-control-plane` in `Makefile`, `scripts/`, `docs/`, and `AGENTS.md` / skills where appropriate.
   - Ensure `make check` and `ctx agent arch check --dir .` pass with no stale references in tests.
