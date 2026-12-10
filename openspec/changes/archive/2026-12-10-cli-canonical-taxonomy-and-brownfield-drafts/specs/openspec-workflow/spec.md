## ADDED Requirements

### Requirement: Canonical Capability Taxonomy Validation
When `openspec/config.yaml` defines a non-empty `canonical_capabilities` list, `openspec.ValidateChange` (`ctx agent spec validate`) SHALL reject any delta specification `openspec/changes/<slug>/specs/<cap>/spec.md` whose `<cap>` is not in `canonical_capabilities` and does not already exist in `openspec/specs/<cap>`, unless `openspec/changes/<slug>/proposal.md` explicitly declares `new_capability: true`.

#### Scenario: Non-canonical new capability without opt-in fails validation
- **GIVEN** `openspec/config.yaml` declares `canonical_capabilities: [ctx-cli-and-home, openspec-governance]`
- **AND** `openspec/specs/ad-hoc-fix` does not exist
- **AND** `openspec/changes/my-fix/proposal.md` does not declare `new_capability: true`
- **WHEN** `ValidateChange` validates `openspec/changes/my-fix` containing `specs/ad-hoc-fix/spec.md`
- **THEN** validation returns an issue reporting that `ad-hoc-fix` is not in `canonical_capabilities`

#### Scenario: Non-canonical new capability with explicit opt-in passes validation
- **GIVEN** `openspec/config.yaml` declares `canonical_capabilities: [ctx-cli-and-home, openspec-governance]`
- **AND** `openspec/changes/new-domain/proposal.md` declares `new_capability: true`
- **WHEN** `ValidateChange` validates `openspec/changes/new-domain` containing `specs/new-domain/spec.md`
- **THEN** validation succeeds without a canonical capability error

#### Scenario: Existing capability directory in openspec/specs remains backward compatible
- **GIVEN** `openspec/config.yaml` declares `canonical_capabilities: [ctx-cli-and-home]`
- **AND** `openspec/specs/legacy-cap` already exists
- **WHEN** `ValidateChange` validates `openspec/changes/update-legacy` containing `specs/legacy-cap/spec.md`
- **THEN** validation succeeds without requiring `new_capability: true`

### Requirement: Deterministic Brownfield Draft Generation
`ctx agent discover --generate-drafts` MUST deterministically generate draft `openspec/architecture.yaml` and `AGENTS.md` files from the `DiscoverRepository` report (languages, modules, AST symbol/import graph, and verification commands). Without `--force`, existing files MUST NOT be overwritten. The generated `openspec/architecture.yaml` MUST pass `ValidateArchitecture` and `CheckArchitecture` (`ctx agent arch check`).

#### Scenario: Generate drafts on a brownfield repository without existing files
- **GIVEN** a repository with Go source packages and no `openspec/architecture.yaml` or `AGENTS.md`
- **WHEN** `ctx agent discover --dir <repo> --generate-drafts` is executed
- **THEN** `openspec/architecture.yaml` and `AGENTS.md` are created deterministically
- **AND** `CheckArchitecture` succeeds on the generated `openspec/architecture.yaml`

#### Scenario: Existing files are preserved unless --force is specified
- **GIVEN** a repository that already contains `openspec/architecture.yaml` and `AGENTS.md`
- **WHEN** `ctx agent discover --dir <repo> --generate-drafts` is executed without `--force`
- **THEN** neither file is modified and both are reported as skipped
- **WHEN** `ctx agent discover --dir <repo> --generate-drafts --force` is executed
- **THEN** both files are overwritten with freshly generated drafts
