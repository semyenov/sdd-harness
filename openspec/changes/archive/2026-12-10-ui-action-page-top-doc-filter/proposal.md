# Proposal: Top Document Filter Bar on Action Pages (/pages/{id})

## Why

On `/pages/{id}` (CHECKPOINT 1 / CHECKPOINT 2 pages with multiple OpenSpec documents: `proposal.md`, `design.md`, `tasks.md`, `specs/*/spec.md`), the `[data-doc-tabs]` switcher currently renders only inside the right sidebar (`<aside>`). On narrower viewports or when reading the main column, users only see the first document (`ДОКУМЕНТ: PROPOSAL.MD`) with no visible switcher above the document card to jump between all spec files or view all of them together.

## What Changes

1. **Top document filter bar in `internal/api/views/action_page.templ`**:
   - Render a compact horizontal filter/tab bar directly above the `.ctx-body` card whenever `len(data.DocSections) > 1` (showing every document tab: `proposal.md`, `design.md`, `tasks.md`, `specs/.../spec.md`, plus `Все`).
2. **Synchronized multi-tablist switching in `internal/api/templates/ui/60_doc_ui.js`**:
   - Update `activateDocTab` and initialization in `60_doc_ui.js` so all `[data-doc-tabs]` bars on the page (top bar + right sidebar) stay synchronized on `aria-selected` and `tabindex`.

## Boundaries & Constraints

- **Always:**
  - Pure Go 1.26+ `templ` + existing vanilla JS bundle (`60_doc_ui.js` -> `input.min.js`).
  - Preserve existing `[data-doc-panel]` and `[data-doc-tab]` attributes, keyboard navigation, and `sessionStorage` persistence.
- **Ask First:**
  - Changing the right sidebar layout or removing existing right-rail tabs.
- **Never:**
  - Add Node.js/Bun/TypeScript toolchains or weaken existing UI tests.

## Non-Goals

- Changing how `splitActionPageDocumentSections` parses Markdown headings.
