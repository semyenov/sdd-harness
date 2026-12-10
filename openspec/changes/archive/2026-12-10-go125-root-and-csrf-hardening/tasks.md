# Tasks: Go 1.25+ Security Hardening

- [x] Create OpenSpec change `openspec/changes/go125-root-and-csrf-hardening/` with `proposal.md`, `design.md`, `tasks.md`, and `specs/go125-security/spec.md`.
- [x] Refactor `internal/harness/audit_spool.go` to use `os.OpenRoot` (`defer root.Close()`) for reading, writing, and removing files inside `markersDir` and `eventsDir`.
- [x] Add `http.NewCrossOriginProtection()` middleware to `NewRouter` in `internal/api/server.go`.
- [x] Add unit tests for `os.Root` symlink/traversal rejection in `internal/harness/` and `http.CrossOriginProtection` (`403` on cross-site POST, allow on `same-origin` and headerless requests) in `internal/api/`.
- [x] Run `go test -race ./internal/harness/... ./internal/api/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`.
