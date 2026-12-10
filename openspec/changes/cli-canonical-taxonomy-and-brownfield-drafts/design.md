# Design: Canonical Capability Taxonomy Validation and Brownfield Draft Generation

## 1. Canonical Capability Taxonomy (`openspec/config.yaml` + `internal/openspec/`)

### Config Schema
`openspec.Config` in `internal/openspec/config.go` adds:

```go
CanonicalCapabilities []string `yaml:"canonical_capabilities" json:"canonical_capabilities,omitempty"`
```

`LoadConfig` trims whitespace, drops empty entries, and deduplicates `CanonicalCapabilities` while preserving order.

### Validation Rules in `ValidateChange`
When `ValidateChange(repoRoot, changeName)` validates `openspec/changes/<changeName>/specs/<cap>/spec.md`:
1. Load `openspec/config.yaml` via `LoadConfig(repoRoot)`.
2. If `len(cfg.CanonicalCapabilities) == 0`, skip taxonomy enforcement (backward compatible for repos that do not configure it).
3. Parse `proposal.md` for `new_capability: true` (supported in YAML frontmatter or as a standalone `new_capability: true` directive line).
4. For each `<cap>` directory under `specs/`:
   - Allow if `<cap>` is in `cfg.CanonicalCapabilities`.
   - Allow if `openspec/specs/<cap>` exists as a directory (backward compatibility with legacy capabilities).
   - Allow if `proposal.md` declares `new_capability: true`.
   - Otherwise, emit an `Issue` referencing `openspec/changes/<changeName>/specs/<cap>/spec.md` explaining that `<cap>` is not in `canonical_capabilities` and `proposal.md` does not declare `new_capability: true`.

## 2. Deterministic Brownfield Draft Generation (`internal/openspec/discover_drafts.go`)

### Architecture Draft (`openspec/architecture.yaml`)
`BuildArchitectureDraft(rep *DiscoverReport) *ArchitectureManifest` builds a valid C4 v1 manifest:
- `schema_version: v1`
- `repo_id`: sanitized lowercase basename of `rep.RootDir` (fallback `"repo"`).
- `display_name`: basename of `rep.RootDir`.
- `kind`: inferred from `rep.Entrypoints` (`"cli"` if `cmd/` entrypoint present and no server/web indicators, `"service"` if entrypoints present, `"library"` otherwise).
- `stack`: mapped from primary detected language (`go`, `ts`, `python`, `rust`, `jvm`, fallback `"docs"`).
- `c1`: `system` set to `display_name`, `external_systems` populated from `rep.Integrations`.
- `components`: built deterministically from `rep.SymbolGraph` (sorted by `Dir`), falling back to `rep.Modules` when `SymbolGraph` is empty.
  - Each component has a unique sanitized `id`, `packages: [dir]`, and `allowed_imports` derived by resolving internal imports in `PackageSymbolIndex.Imports` to the target component IDs.
- `fitness.orphan_mode: warning` so unmapped auxiliary directories do not block initial `ctx agent arch check`.
- The generated manifest is validated via `ValidateArchitecture` and marshaled with `gopkg.in/yaml.v3`.

### `AGENTS.md` Skeleton
`BuildAgentsMDDraft(rep *DiscoverReport) string` renders a deterministic Markdown starter file containing:
- Repository overview (detected languages, build manifests, entrypoints).
- Module / package map from `rep.Modules` and `rep.SymbolGraph`.
- Verification commands from `rep.Tests.Commands`.
- Detected integrations and database migrations (when present).
- Standard SDD / OpenSpec workflow reminders.

### File Writing Semantics (`GenerateDiscoverDrafts`)
- Target paths: `openspec/architecture.yaml` and `AGENTS.md` under `repoRoot`.
- If a target file already exists and `opts.Force == false`, it is not overwritten and is recorded in `Result.Skipped`.
- Otherwise, parent directories are created as needed and the file is written atomically/cleanly and recorded in `Result.Written`.

## 3. CLI Integration (`cmd/ctx/discover_cmd.go`)
`AgentDiscoverCmd` adds:
- `--generate-drafts` (`GenerateDrafts bool`): generate `openspec/architecture.yaml` and `AGENTS.md` drafts from the discovery report.
- `--force` (`Force bool`): overwrite existing draft files when `--generate-drafts` is set.

In `--json` mode, when `--generate-drafts` is set, the JSON output includes `drafts` (`written`, `skipped`). In Markdown mode, written and skipped draft paths are printed after the discovery summary.
