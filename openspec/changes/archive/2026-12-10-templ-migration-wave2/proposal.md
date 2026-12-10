# Proposal: Templ Migration Wave 2 (proposal_detail, spec_detail, architecture)

## Why

Three SSR web pages (`proposal_detail.html`, `spec_detail.html`, and `architecture.html`) still rely on legacy `html/template` files embedded in `internal/api/templates/`. Migrating them to type-safe `templ` components in `internal/api/views/` eliminates runtime template parsing/binding fragility, aligns them with `views.BaseLayout`, and moves the codebase closer to removing legacy `html/template` pages.

## What Changes

- Migrate `internal/api/templates/proposal_detail.html` to `internal/api/views/proposal_detail.templ` (`ProposalDetailPage` + `ProposalDetailPageData`).
- Migrate `internal/api/templates/spec_detail.html` to `internal/api/views/spec_detail.templ` (`SpecDetailPage` + `SpecDetailPageData`).
- Migrate `internal/api/templates/architecture.html` to `internal/api/views/architecture.templ` (`ArchitecturePage` + `ArchitecturePageData`).
- Update HTTP handlers in `internal/api/decision_actions.go`, `internal/api/specs_page.go`, and `internal/api/architecture_page.go` to render via `renderTempl`.
- Remove the 3 legacy `.html` files, remove `proposalDetailPageTmpl`, `specDetailPageTmpl`, and `architecturePageTmpl`, and update `internal/api/unify_web_ui_test.go`.

## Impact

- Pure Go SSR stack (`a-h/templ`), zero new runtime dependencies.
- 100% functional parity: unified card right inspector (`rounded-lg border border-border bg-card p-4`), `h-8` action buttons, CSRF hidden inputs, HTMX `#architecture-region` swap, and Alpine CSP (`x-data="sidebarNav"`).
