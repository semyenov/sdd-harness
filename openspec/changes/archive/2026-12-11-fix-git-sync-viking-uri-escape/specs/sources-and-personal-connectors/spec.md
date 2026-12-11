## MODIFIED Requirements

### Requirement: RFC-3986 Safe viking:// URI Construction in Git Sync

`gitsource.Sync` and `gitsource.DryRun` SHALL percent-encode each `/`-separated path segment (`url.PathEscape`) when constructing `viking://` resource URIs so filenames with spaces or Cyrillic characters do not trigger `HTTP 400 INVALID_ARGUMENT` in OpenViking.

#### Scenario: Filename with spaces and Cyrillic produces valid escaped VikingURI
- **GIVEN** a committed file `adr/001 ADR Тестовое решение.md`
- **WHEN** `gitsource.DryRun` builds its `VikingURI`
- **THEN** the resulting `VikingURI` contains no raw spaces and preserves `/` segment separators.
