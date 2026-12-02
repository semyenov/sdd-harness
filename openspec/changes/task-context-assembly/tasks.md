# Tasks: Task Context Assembly

- [x] **1.1 Add OpenViking semantic `Find` method and hybrid `POST /api/v1/context/pack` + MCP `sdd_get_context_pack`**
  - Update `internal/openviking/client.go`, `internal/api/server.go`, and `internal/mcp/server.go`.
  - Verification: `go test -race ./internal/openviking/... ./internal/api/...`
- [x] **1.2 Auto-wire MCP configs for local `agy`, `codex`, and `pigo` in `internal/ctxclient/chat.go`**
  - Write git-excluded MCP configurations with `0600` permissions alongside hooks.
  - Verification: `go test -race ./internal/ctxclient/...`
- [x] **1.3 Populate `.context/materials/` from hybrid context pack in `PrepareWorktree`, `SyncWorktreeContext`, and `UpdateWorktreePhase`**
  - Add `BuildContextPack` client method and automatic query extraction from spec/branch/`proposal.md`.
  - Verification: `go test -race ./internal/ctxclient/...`
- [x] **1.4 Enrich `SessionStart` orientation and `BeforeTurn` ticket-ID Just-in-Time lookup in `internal/harness/`**
  - Surface open `tasks.md` items, `.context/materials/` index, MCP hints, and bounded <= 150 ms ticket lookup.
  - Verification: `go test -race ./internal/harness/... ./cmd/harness-hook/...`
- [x] **1.5 Full verification, fast reload of `control-plane`, and live smoke checks**
  - Verification: `make spec-validate && make test && make build && make reload-cp`
