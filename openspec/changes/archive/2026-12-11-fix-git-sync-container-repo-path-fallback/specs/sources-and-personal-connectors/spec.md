## MODIFIED Requirements

### Requirement: Container Mount Fallback for Git Source LocalPath

When `git.Sync` receives a `Config.LocalPath` that does not exist on the local filesystem (such as a host path registered from outside Docker), it SHALL fall back to `<SDD_REPOS_DIR>/<basename>` (defaulting `SDD_REPOS_DIR` to `/var/lib/sdd/repos`) if that directory exists.

#### Scenario: Missing host path resolves to SDD_REPOS_DIR/<basename>
- **GIVEN** `SDD_REPOS_DIR` pointing to a temp directory containing `sdd-harness/`
- **WHEN** `resolveGitSourceLocalPath("/nonexistent/host/path/sdd-harness")` is called
- **THEN** it returns `<SDD_REPOS_DIR>/sdd-harness`.

#### Scenario: Existing local path is returned unchanged
- **GIVEN** an existing directory `/tmp/.../my-repo`
- **WHEN** `resolveGitSourceLocalPath` is called with that path
- **THEN** it returns the exact original path without consulting `SDD_REPOS_DIR`.
