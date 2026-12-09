# Tasks: brownfield-init-discovery

## Phase 1: Deterministic Scanner (`internal/openspec`)

- [x] **1.1 Implement brownfield state inspector and repository scanner**
  - Create `internal/openspec/discover.go` with `DiscoveryStatus`, `DiscoveryState`, `DiscoverReport`, `InspectDiscoveryState`, `DiscoverRepository`, and `FormatDiscoverMarkdown`.
  - Ensure read-only traversal ignores `.git`, `.worktrees`, `node_modules`, `vendor`, `.ctx`, `.context`, `.harness`, and never reads `.env*`, `credentials.json`, `session.json`, `*.pem`, `*.key`.
- [x] **1.2 Add unit tests for scanner and state classification**
  - Create `internal/openspec/discover_test.go` covering `needs_discovery`, `partial`, `complete`, `greenfield`, deterministic JSON/Markdown output, stack/entrypoint/module/migration/test/CI/integration detection, and secret-file exclusion.

## Phase 2: CLI & Briefing Integration (`internal/ctxclient`, `cmd/ctx`)

- [x] **2.1 Add `ctx agent discover` subcommand**
  - Create `cmd/ctx/discover_cmd.go` and register `Discover AgentDiscoverCmd` in `cmd/ctx/agent_cmd.go` supporting `--dir` and `--json`.
- [x] **2.2 Integrate brownfield detection into `ctx init`**
  - Update `InitRepoResult` and `InitRepoHooks` in `internal/ctxclient/setup.go` to populate `DiscoveryState`.
  - Update `cmd/ctx/init_cmd.go` to print an actionable brownfield discovery hint when `status` is `needs_discovery` or `partial`.
- [x] **2.3 Integrate brownfield detection into `ctx agent brief`**
  - Update `BriefSummary` and `BuildBrief` in `internal/ctxclient/brief.go` to populate `DiscoveryState` and route `SkillStep` to `step-00-brownfield-discover.md` when `status == "needs_discovery"` and there are no active OpenSpec changes.
  - Update `cmd/ctx/core_cmd.go` to display `Discovery` status in human-readable brief output when `needs_discovery` or `partial`.

## Phase 3: CTX Skill Workflow (`.agents/skills/ctx/`)

- [x] **3.1 Author `step-00-brownfield-discover.md` and update `SKILL.md` / `step-01-brief-and-route.md`**
  - Create `.agents/skills/ctx/step-00-brownfield-discover.md` defining the BMAD-inspired flow: `ctx agent discover` -> targeted reads -> draft `openspec/architecture.yaml`, compact micro-block `AGENTS.md`, and sharded baseline specs in `openspec/specs/` -> `CHECKPOINT` approval -> sync to `CTX Hub` and `OpenViking`.
  - Update `.agents/skills/ctx/SKILL.md` (step map and `ctx agent discover` command) and `.agents/skills/ctx/step-01-brief-and-route.md` (auto-routing for `needs_discovery`).

## Phase 4: Verification

- [x] **4.1 Add CLI/integration tests and run full verification**
  - Add hermetic tests for `ctx init`, `ctx agent discover`, and `ctx agent brief` in `internal/ctxclient/` and `cmd/ctx/`.
  - Verify with `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.
