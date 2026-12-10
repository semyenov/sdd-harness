# Design: C4 Export and C4 Drift Gate

## Architecture & File Ownership

All new functionality lives in three dedicated files (plus their `_test.go` counterparts) to keep the change isolated from other C4 workstreams:

1. `internal/openspec/arch_export.go`
   - Pure Go, stdlib-only deterministic renderers for `ArchitectureManifest`.
2. `internal/openspec/arch_drift.go`
   - Pure Go C1/C2 drift checker comparing repository filesystem state against `ArchitectureManifest`.
3. `cmd/ctx/arch_export_cmd.go`
   - Kong CLI command `ctx arch export --format structurizr|mermaid [--dir .] [--out <file>]` and C1/C2 drift reporting helper for `arch check`.

## 1. Deterministic Export (`internal/openspec/arch_export.go`)

### Public API

```go
const (
    ArchExportFormatStructurizr = "structurizr"
    ArchExportFormatMermaid     = "mermaid"
)

func ExportArchitecture(m *ArchitectureManifest, format string) (string, error)
func ExportArchitectureStructurizr(m *ArchitectureManifest) (string, error)
func ExportArchitectureMermaid(m *ArchitectureManifest) (string, error)
```

### Determinism Rules

- Every collection (`ExternalActors`, `ExternalSystems`, `Containers`, `Components`, `Exposes`, `DependsOn`, `AllowedImports`) is copied and sorted lexicographically before rendering.
- All identifiers are deterministically sanitized to lowercase ASCII `[a-z0-9_]` with a prefix (`actor_`, `ext_`, `c2_`, `c3_`, `dep_`) to prevent collisions between C1/C2/C3 elements.
- All display labels and descriptions are escaped (backslashes, double quotes, newlines replaced with spaces) so generated DSL and Mermaid syntax is always valid.
- Output always ends with a single trailing newline `\n`.

### Structurizr DSL Format

Generates a complete, valid `workspace` block:
- `workspace "<system>" "<repo_id>"`
- `model`:
  - `person` for each `c1.external_actors`
  - `softwareSystem` (tagged `"External"`) for each `c1.external_systems`
  - primary `softwareSystem` for `c1.system` (fallback: `display_name`, then `repo_id`):
    - `container` for each `containers` entry (`id`, `description`, `kind/stack`)
    - `component` for each `components` entry (`id`, `description`, packages summary)
  - relationships:
    - actors -> primary system (`"Uses"`)
    - primary system -> external systems (`"Integrates with"`)
    - component -> component edges from `components[].allowed_imports` (`"Imports"`)
    - container/system -> external provider edges from `depends_on` (`"Depends on <contract_slug>"`)
- `views`:
  - `systemContext` with `include *` and `autoLayout`
  - `container` with `include *` and `autoLayout`
  - `component` (when components exist) with `include *` and `autoLayout`

### Mermaid C4 Format

Generates a valid `C4Container` diagram:
- Header: `C4Container` and `title <system> (<repo_id>)`
- `Person(actor_<id>, "<actor>")` for each `c1.external_actors`
- `System_Ext(ext_<id>, "<ext>")` for each `c1.external_systems`
- `System_Boundary(sys_<id>, "<system>") { ... }` containing `Container(c2_<id>, "<id>", "<kind/stack>", "<description>")` for each container
- `Rel(...)` edges for actors -> primary system (or first container), primary system -> external systems, and `depends_on` contract pins.

## 2. C1/C2 Drift Detection (`internal/openspec/arch_drift.go`)

### Public API

```go
const (
    C4DriftStatusPassed   = "passed"
    C4DriftStatusWarning  = "warning"
    C4DriftStatusDetected = "drift_detected"

    DriftSeverityError   = "error"
    DriftSeverityWarning = "warning"
)

type C4DriftFinding struct {
    Rule     string `json:"rule"`     // undeclared_entrypoint | missing_exposed_spec | missing_c1_system
    Severity string `json:"severity"` // error | warning
    Subject  string `json:"subject"`
    Message  string `json:"message"`
}

type C4DriftReport struct {
    Status             string           `json:"status"`
    CheckedEntrypoints int              `json:"checked_entrypoints"`
    CheckedExposes     int              `json:"checked_exposes"`
    Findings           []C4DriftFinding `json:"findings,omitempty"`
}

func CheckC4Drift(repoRoot string, m *ArchitectureManifest) (*C4DriftReport, error)
```

### Drift Rules

1. **`undeclared_entrypoint` (severity: `error`)**:
   - Scans immediate subdirectories of `<repoRoot>/cmd/` that contain at least one non-test `.go` file declaring `package main`.
   - For each discovered entrypoint `cmd/<name>`, checks whether `openspec/architecture.yaml` declares either:
     - a C2 container whose `id` matches `<name>` (or `cmd-<name>`), OR
     - a C3 component whose `packages` list includes `cmd/<name>`.
   - If neither matches, emits `undeclared_entrypoint` with `Subject: "cmd/<name>"`.
2. **`missing_exposed_spec` (severity: `error`)**:
   - Collects all unique `exposes[].slug` from `m.Exposes` and `m.Containers[].Exposes`.
   - Verifies that `<repoRoot>/openspec/specs/<slug>/spec.md` exists as a regular file.
   - If missing, emits `missing_exposed_spec` with `Subject: "<slug>"`.
3. **`missing_c1_system` (severity: `warning`)**:
   - If `len(m.Containers) > 0` and `strings.TrimSpace(m.C1.System) == ""`, emits `missing_c1_system` with `Severity: "warning"`.

### Status Resolution

- Any finding with `Severity == "error"` -> `C4DriftStatusDetected`
- Otherwise, any finding with `Severity == "warning"` -> `C4DriftStatusWarning`
- Otherwise -> `C4DriftStatusPassed`
- Findings are sorted deterministically by `(Severity, Rule, Subject)`.

## 3. CLI & CHECKPOINT 2 Integration (`cmd/ctx/arch_export_cmd.go`)

- `ArchExportCmd` provides:
  - `--format` (required, enum: `structurizr`, `mermaid`)
  - `--dir` (default: `.`)
  - `--out` (optional file path; writes to stdout when empty)
- Validates manifest via `openspec.LoadArchitecture(dir)`, renders via `openspec.ExportArchitecture(m, format)`, and writes output cleanly (creating parent directories for `--out`).
- `FormatC4DriftReport` / `RunC4DriftCheck` helper formats C1/C2 drift status and findings for `arch check` (both text and JSON) and returns a non-nil error when `Status == C4DriftStatusDetected` so CHECKPOINT 2 gates block unaddressed C1/C2 drift.
