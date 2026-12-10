# Tasks: cli-canonical-taxonomy-and-brownfield-drafts

- [x] Create OpenSpec proposal, design, tasks, and delta spec under `openspec/changes/cli-canonical-taxonomy-and-brownfield-drafts/`.
- [x] Add `canonical_capabilities` to `openspec/config.yaml` and `openspec.Config` in `internal/openspec/config.go`.
- [x] Enforce `canonical_capabilities` taxonomy with `new_capability: true` opt-in and legacy `openspec/specs/<cap>` compatibility in `internal/openspec/openspec.go`.
- [x] Implement deterministic `openspec/architecture.yaml` and `AGENTS.md` draft generation in `internal/openspec/discover_drafts.go`.
- [x] Wire `--generate-drafts` and `--force` flags into `ctx agent discover` in `cmd/ctx/discover_cmd.go`.
- [x] Add unit tests for canonical capability validation, draft generation (`arch check` pass + no-overwrite without `--force`), and CLI flags.
- [x] Run `go vet ./internal/openspec/... ./cmd/ctx/...` and `go test -race ./internal/openspec/... ./cmd/ctx/...`.
