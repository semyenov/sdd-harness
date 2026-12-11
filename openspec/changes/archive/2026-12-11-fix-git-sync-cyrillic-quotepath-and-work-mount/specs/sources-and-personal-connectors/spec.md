## MODIFIED Requirements

### Requirement: UTF-8 Unquoted Path Listing in Git Source Sync and Dry-Run

`gitsource.Sync` and `gitsource.DryRun` SHALL invoke `git -c core.quotepath=false ls-tree -r --name-only` so non-ASCII (including Cyrillic) Markdown and ADR file paths are listed and indexed without octal escaping.

#### Scenario: Cyrillic ADR filename is discovered by DryRun
- **GIVEN** a git repository containing `adr/001 ADR Тестовое решение.md` committed on `main`
- **WHEN** `gitsource.DryRun` is called with allowlist `["adr/"]`
- **THEN** `adr/001 ADR Тестовое решение.md` is included in `ToIndex` with zero errors.
