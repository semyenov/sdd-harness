# templ-migration Specification

## ADDED Requirements

### Requirement: Templ SSR for proposal detail, spec detail, and architecture pages
The web UI MUST render `/proposals/{id}`, `/specs/{slug}`, and `/architecture` using type-safe `templ` components in `internal/api/views/` wrapped in `BaseLayout`, without legacy `html/template` files.

#### Scenario: Proposal detail page renders via templ
- **WHEN** an authenticated user requests `GET /proposals/{id}`
- **THEN** the response is rendered by `views.ProposalDetailPage` with the unified right inspector card (`rounded-lg border border-border bg-card p-4`), `h-8` action buttons, CSRF hidden inputs on mutation forms, and desktop/mobile TOC.

#### Scenario: Spec detail page renders via templ
- **WHEN** an authenticated user requests `GET /specs/{slug}`
- **THEN** the response is rendered by `views.SpecDetailPage` with the unified right inspector card (`rounded-lg border border-border bg-card p-4`), `h-8` action buttons, CSRF hidden input on the open-decision form, and Alpine CSP collapsible summary (`x-data="sidebarNav"`).

#### Scenario: Architecture page renders via templ
- **WHEN** an authenticated user requests `GET /architecture`
- **THEN** the response is rendered by `views.ArchitecturePage` with `#architecture-region` targeted HTMX swaps, C1/C2/C3/Landscape diagram switcher, SVG zoom controls, and Alpine CSP collapsible sections (`x-data="sidebarNav"`).
