# Design: Декомпозиция `cmd/ctx/main.go`

## Architecture

Перенос существующих типов и методов `Run(cli *CLI)` внутри пакета `main` (`cmd/ctx`) по 4 тематическим файлам:
- `cmd/ctx/main.go` — корневой `CLI`, хелперы клиента/конфига, `runCLI`, `main`.
- `cmd/ctx/core_cmd.go` — `BriefCmd`, `CheckCmd`, `StartCmd`, `NextCmd`, `StatusCmd`, `SyncCmd`, `SearchCmd`, `PackCmd`.
- `cmd/ctx/spec_proposal_cmd.go` — `SpecCmd`, `ProposalCmd` и их подкоманды.
- `cmd/ctx/worktree_audit_cmd.go` — `WorktreeCmd`, `AuditCmd` и сопутствующие команды.

## Code Map

- `cmd/ctx/main.go`
- `cmd/ctx/core_cmd.go`
- `cmd/ctx/spec_proposal_cmd.go`
- `cmd/ctx/worktree_audit_cmd.go`

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`, `go test -count=1 ./cmd/ctx/...`
- `ctx agent spec validate --dir <wt> --change refactor-ctx-cli-entry`
