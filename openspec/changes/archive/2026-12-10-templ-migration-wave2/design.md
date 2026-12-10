# Design: Templ Migration Wave 2

## Architecture

Each migrated page is represented by a dedicated `.templ` file in `internal/api/views/` using `BaseLayout(LayoutConfig{...})`:

1. `internal/api/views/proposal_detail.templ`:
   - `ProposalDetailPageData` struct with typed fields for proposal metadata, rendered HTML body (`BodyHTML string` rendered via `@templ.Raw`), TOC (`[]web.TOCHeading`), CSRF token, and action paths.
   - Preserves two-column layout (`data-proposal-layout="true"`), right-side passport card (`rounded-lg border border-border bg-card p-4`), `h-8` approve/reject/open-decision/copy buttons, and desktop/mobile TOC.

2. `internal/api/views/spec_detail.templ`:
   - `SpecDetailPageData` and `RelatedDecisionItem` structs.
   - Preserves two-column layout (`data-spec-layout="true"`), Alpine CSP collapsible summary (`x-data="sidebarNav"`), rendered body (`@templ.Raw`), related decisions list, right-side passport card (`rounded-lg border border-border bg-card p-4`), `h-8` buttons, and `@TOCMobile` / `@TOCDesktop`.

3. `internal/api/views/architecture.templ`:
   - `ArchitecturePageData`, `ArchStackTab`, `ArchRepoCard`, `ArchRepoDep`, `ArchC3Component` structs.
   - Preserves `#architecture-region` HTMX targeted swap (`hx-boost="true" hx-target="#architecture-region" hx-select="#architecture-region" hx-swap="outerHTML"`), C1/C2/C3/Landscape diagram switcher, SVG zoom toolbar, Alpine CSP collapsible C3 components and Mermaid export sections, and repository dependency cards.

## Handler Integration

- `internal/api/decision_actions.go`: replace `proposalDetailPageTmpl.Execute` with `renderTempl(w, req.Context(), http.StatusOK, views.ProposalDetailPage(...))`.
- `internal/api/specs_page.go`: replace `specDetailPageTmpl.Execute` with `renderTempl(w, req.Context(), http.StatusOK, views.SpecDetailPage(...))`.
- `internal/api/architecture_page.go`: replace `architecturePageTmpl.Execute` with `renderTempl(w, ctx, http.StatusOK, views.ArchitecturePage(...))`.
- Remove unused `proposalDetailPageTmpl`, `specDetailPageTmpl`, `architecturePageTmpl`, and legacy view structs.
