# Delta Specification: web-ui-and-design-system

## ADDED Requirements

### Requirement: Unified Pure-Go Canonical URL Builder and Resource Ownership Matrix
The stdlib-only leaf package `internal/contracts` MUST provide a single canonical URL builder implementing the unified CTX Hub resource ownership matrix so Web UI, REST API, CLI/TUI, MCP, and notification dispatchers can import one authoritative path generator without violating `openspec/architecture.yaml` C3 boundaries:
- **Global routes:** `/inbox`, `/team`, `/projects`.
- **Project-scoped routes:** `/<project>`, `/<project>/tasks`, `/<project>/tasks/<ticket_key_or_uuid>`, `/<project>/proposals/<id>`, `/<project>/pages/<id>`, `/<project>/reviews/<task_key_or_id>`, `/<project>/adrs/<id>` (platform ADR), `/<project>/architecture`, `/<project>/specs`, `/<project>/agents`, `/<project>/events`, `/<project>/timeline`.
- **Repository-scoped routes:** `/<project>/<repo>`, `/<project>/<repo>/architecture`, `/<project>/<repo>/specs`, `/<project>/<repo>/specs/<slug>`, `/<project>/<repo>/specs/<slug>/revisions/<n>`, `/<project>/<repo>/adrs/<id>` (service ADR), `/<project>/<repo>/tasks`, `/<project>/<repo>/proposals`, `/<project>/<repo>/agents`, `/<project>/<repo>/events`.
- **Global specifications without `repo_name`:** `/specs/<slug>` and `/specs/<slug>/revisions/<n>`.
- Polymorphic dispatchers `URLSpec`, `URLSpecRevision`, and `URLADR` MUST route repository-owned specs and service ADRs to repository-scoped URLs, global repo-less specs to `/specs/<slug>` (and `/specs/<slug>/revisions/<n>`), and platform ADRs to `/<project>/adrs/<id>`.

#### Scenario: Canonical URL builder formats global, project-scoped, repository-scoped, and global spec routes
- **GIVEN** valid project segment `payments`, valid repository slug `ledger`, task key `SDD-101`, entity identifier `id-42`, spec slug `checkout-api`, and revision `3`
- **WHEN** callers invoke the global, project-scoped, repository-scoped, and global-spec builder functions in `internal/contracts`
- **THEN** each builder returns the exact canonical relative path (`/inbox`, `/team`, `/projects`, `/payments`, `/payments/tasks`, `/payments/tasks/SDD-101`, `/payments/proposals/id-42`, `/payments/pages/id-42`, `/payments/reviews/SDD-101`, `/payments/adrs/id-42`, `/payments/architecture`, `/payments/specs`, `/payments/agents`, `/payments/events`, `/payments/timeline`, `/payments/ledger`, `/payments/ledger/architecture`, `/payments/ledger/specs`, `/payments/ledger/specs/checkout-api`, `/payments/ledger/specs/checkout-api/revisions/3`, `/payments/ledger/adrs/id-42`, `/payments/ledger/tasks`, `/payments/ledger/proposals`, `/payments/ledger/agents`, `/payments/ledger/events`, `/specs/checkout-api`, `/specs/checkout-api/revisions/3`).

#### Scenario: Polymorphic URLSpec and URLADR dispatchers route by repository ownership and ADR scope
- **GIVEN** a repo-scoped spec (`project="payments"`, `repo="ledger"`, `slug="billing"`), a global spec (`project=""`, `repo=""`, `slug="platform-rules"`), a platform ADR (`project="payments"`, `scope=ADRScopePlatform`, `id="adr-1"`), and a service ADR (`project="payments"`, `repo="ledger"`, `scope=ADRScopeService`, `id="adr-2"`)
- **WHEN** callers invoke `URLSpec`, `URLSpecRevision`, and `URLADR`
- **THEN** `URLSpec` returns `/payments/ledger/specs/billing` for the repo-scoped spec and `/specs/platform-rules` for the global spec, `URLSpecRevision` returns `/payments/ledger/specs/billing/revisions/2` and `/specs/platform-rules/revisions/2`, and `URLADR` returns `/payments/adrs/adr-1` for the platform ADR and `/payments/ledger/adrs/adr-2` for the service ADR.

### Requirement: Fail-Closed URL Construction Against Reserved Segments, Traversal, and Invalid Identifiers
Every parameterized URL builder function in `internal/contracts` MUST validate all path segments before formatting and MUST fail closed by returning an empty string and a non-nil error whenever any input violates segment rules:
- Reserved Level-1 project segments (such as `api`, `inbox`, `projects`, `install.sh`) MUST be rejected with `ErrReservedProjectSegment`.
- Reserved Level-2 repository segments (such as `tasks`, `specs`, `adrs`, `overview`) MUST be rejected with `ErrReservedRepoSegment`.
- Empty segments, path traversal sequences (`..`), embedded slashes (`/` or `\`), percent encodings (`%`), query/fragment delimiters (`?`, `#`), whitespace, or non-positive revision numbers (`revision <= 0`) MUST be rejected so builders can never emit broken paths (`//...`) or open-redirect payloads.

#### Scenario: URL builder fails closed on reserved segments, traversal sequences, and non-positive revisions
- **GIVEN** invalid inputs including `project = "api"`, `repo = "tasks"`, `slug = "../secret"`, `id = "a/b"`, `id = "x?y=1"`, `revision = 0`, `revision = -2`, and a service ADR with empty `repo`
- **WHEN** callers invoke `URLProject`, `URLRepo`, `URLRepoSpec`, `URLProjectTask`, `URLRepoSpecRevision`, `URLGlobalSpecRevision`, and `URLADR`
- **THEN** every call returns an empty string and a non-nil typed error (`ErrReservedProjectSegment`, `ErrReservedRepoSegment`, or `ErrInvalidURLIdentifier`) and never constructs a malformed or ambiguous URL.
