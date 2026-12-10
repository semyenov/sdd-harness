# Proposal: Go 1.25+ Security Hardening (`os.OpenRoot` & `http.CrossOriginProtection`)

## Problem Statement

1. `internal/harness/audit_spool.go` reads, writes, and removes files inside `markersDir` and `eventsDir` using `filepath.Join` + `os.ReadFile`/`os.Remove`/`writeFileDurable`. While paths are constructed from internal identifiers, path traversal (`../`) or symlinks planted inside the spool directories could escape the intended directory boundary.
2. `internal/api/server.go` enforces `X-CSRF-Token` for cookie-authenticated mutating `/api/` requests, but does not apply Go 1.25's standard-library `http.CrossOriginProtection` as a defense-in-depth layer across the router using `Sec-Fetch-Site` and `Origin` checks.

## Proposed Solution

1. Use `os.OpenRoot` in `internal/harness/audit_spool.go` for reading, writing, and removing files inside `markersDir` and `eventsDir` (with `defer root.Close()`), guaranteeing OS-level protection against path traversal and symlink escapes.
2. Attach `http.NewCrossOriginProtection().Handler` as a defense-in-depth middleware on the `chi.Router` in `internal/api/server.go`, preserving the existing `X-CSRF-Token` validation and keeping all existing HTTP tests passing.
3. Add unit tests verifying:
   - `os.Root` containment in `audit_spool` rejects symlink escapes and path traversal.
   - `http.CrossOriginProtection` rejects `Sec-Fetch-Site: cross-site` POST requests with HTTP `403`, while allowing `Sec-Fetch-Site: same-origin` and non-browser requests without `Sec-Fetch-Site`/`Origin`.

## Scope

- `openspec/changes/go125-root-and-csrf-hardening/`
- `internal/harness/audit_spool.go`
- `internal/harness/audit_spool_test.go` (or a dedicated `internal/harness/audit_spool_root_test.go`)
- `internal/api/server.go`
- `internal/api/cross_origin_test.go`

## Non-Goals

- Replacing the existing `X-CSRF-Token` validation for cookie-authenticated sessions.
- Changing the on-disk layout of `audit_spool` or the wire format of `audit.v1`.
