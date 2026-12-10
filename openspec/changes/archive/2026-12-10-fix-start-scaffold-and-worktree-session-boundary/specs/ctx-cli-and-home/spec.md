## MODIFIED Requirements

### Requirement: Canonical Capability Fallback in OpenSpec Scaffolding

When `ScaffoldOpenSpecChange` is called without an explicit capability in a repository whose `openspec/config.yaml` defines `canonical_capabilities`, it SHALL fall back to a configured canonical capability so the scaffolded change passes `openspec.ValidateChange`.

#### Scenario: Scaffolding unknown slug with canonical_capabilities succeeds
- **GIVEN** a repository with `canonical_capabilities: [ctx-cli-and-home]` in `openspec/config.yaml`
- **WHEN** `ScaffoldOpenSpecChange(root, "my-custom-fix", "", "", "fix bug")` is called
- **THEN** it scaffolds `openspec/changes/my-custom-fix/specs/ctx-cli-and-home/spec.md` and passes validation without error.
