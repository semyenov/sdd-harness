# Diff Check Specification

## ADDED Requirements

### Requirement: Resolve changed Go files to sorted unique Go packages

`ResolveChangedGoPackages` SHALL map repository-relative changed `.go` file paths to a sorted, deduplicated slice of Go package patterns (`./<dir>` or `.` for root Go files).

#### Scenario: Multiple Go files across packages resolve to sorted unique package list
- GIVEN changed files `internal/api/server.go`, `cmd/ctx/main.go`, and `internal/api/routes.go`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./cmd/ctx", "./internal/api"}`

#### Scenario: Leading dot-slash and duplicate paths are normalized
- GIVEN changed files `./internal/openspec/diff_packages.go` and `internal/openspec/diff_packages_test.go`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./internal/openspec"}`

### Requirement: Escalate to full test run on dependency or contract changes

`ResolveChangedGoPackages` SHALL return `[]string{"./..."}` whenever `go.mod`, `go.sum`, or any file under `internal/contracts/` is present in `changedFiles`.

#### Scenario: Modifying go.mod triggers full package run
- GIVEN changed files `internal/api/server.go` and `go.mod`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./..."}`

#### Scenario: Modifying go.sum triggers full package run
- GIVEN changed files `go.sum`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./..."}`

#### Scenario: Modifying internal/contracts triggers full package run
- GIVEN changed files `internal/contracts/types.go` and `docs/guide.md`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns `[]string{"./..."}`

### Requirement: Ignore documentation-only changes

`ResolveChangedGoPackages` SHALL ignore changes under `docs/`, `openspec/`, and `README.md`, returning an empty slice when no testable Go packages are affected.

#### Scenario: Documentation-only edits return empty package list
- GIVEN changed files `docs/architecture.md`, `README.md`, and `openspec/changes/diff-fast-verification/proposal.md`
- WHEN `ResolveChangedGoPackages` is called
- THEN it returns an empty slice `[]string{}`
