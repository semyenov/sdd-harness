---
new_capability: true
---
# Proposal: Canonical Capability Taxonomy Validation and Brownfield Draft Generation

## Why

1. `openspec/config.yaml` currently documents the 11 canonical domain capabilities only as free-text rules in `rules.specs`. Because there is no machine-readable `canonical_capabilities` list enforced by `ctx agent spec validate`, agents and developers can accidentally create ad-hoc capability folders (`fix-*`, `refactor-*`, per-ticket slugs) under `openspec/changes/<slug>/specs/` and pollute `openspec/specs/` upon archive.
2. `ctx agent discover` already performs deterministic read-only brownfield scanning (languages, build manifests, entrypoints, modules, test commands, and AST symbol/import graphs via Go AST and `gotreesitter`), but it only prints a report. Teams onboarding a brownfield repository still have to hand-author initial `openspec/architecture.yaml` and `AGENTS.md` files from scratch.

## What Changes

1. Add a structured `canonical_capabilities` list to `openspec/config.yaml` and parse it in `internal/openspec/config.go`.
2. Enforce canonical capability taxonomy in `openspec.ValidateChange` (`ctx agent spec validate`): when `canonical_capabilities` is non-empty, any delta spec `openspec/changes/<slug>/specs/<cap>/spec.md` whose `<cap>` is neither in `canonical_capabilities` nor already present in `openspec/specs/<cap>` fails validation unless `proposal.md` explicitly declares `new_capability: true`.
3. Add deterministic draft generation in `internal/openspec/discover_drafts.go` to synthesize `openspec/architecture.yaml` (passing `ValidateArchitecture` and `CheckArchitecture`) and a starter `AGENTS.md` from `openspec.DiscoverReport`.
4. Add `--generate-drafts` and `--force` flags to `ctx agent discover` (`cmd/ctx/discover_cmd.go`), preserving existing files by default when `--force` is not set.

## Boundaries & Constraints

- Pure Go (`go 1.26+`), no external runtime dependencies.
- Backward compatible with existing `openspec/specs/<cap>` directories: existing capabilities remain valid even if not listed in `canonical_capabilities`.
- Draft generation is strictly deterministic and never overwrites existing `openspec/architecture.yaml` or `AGENTS.md` without `--force`.

## Non-Goals

- Migrating or renaming existing directories under `openspec/specs/`.
- LLM-based summarization during `ctx agent discover --generate-drafts`.
