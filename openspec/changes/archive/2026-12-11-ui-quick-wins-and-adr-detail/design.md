# Design: Web UI Quick Wins and ADR Detail Editorial Layout

## Architecture

- Keep each search input in its existing GET form and outside the HTMX swap target. Use a visible flex wrapper and the `h-8` toolbar height. Preserve query state, current filters, the debounce, partial and out-of-band swaps, and URL updates. The form carries explicit repository scope, including the all-repositories override of a scoped cookie. The events view uses `input.Input`.
- Use existing Tailwind utilities and position each dock at the top of its reading column, before long content, with a sticky offset for the page chrome. Keep plain anchor links, transfer focus to their destination, and apply server-side checks to submission actions. After browser signing, use the receipt's state and navigation in the dock.
- Strip valid YAML frontmatter and duplicate ADR titles, including the numbered title used by Git-synced ADRs, before passing the prose to `renderEditorialMarkdown`. Populate `BodyHTML`, `TOC`, and the breadcrumb fields. Keep an empty body renderable. Use `renderErrorPage` for malformed or missing IDs and for unexpected storage failures. The ADR template uses editorial prose styles and a bounded sticky Passport and TOC on desktop, with one column on narrow screens. Retain metadata, warnings, evidence, and relationship links.

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/api/views/{components,inbox,tasks,proposals,specs,events}.templ` | Search presentation, explicit repository scope, and existing HTMX bindings |
| `internal/api/views/{action_page,review_page}.templ` | Sticky dock placement and presentation |
| `internal/api/templates/ui/60_doc_ui.js` | Dock controller, click delegation, and keyboard focus |
| `internal/api/ui_adrs.go`, `internal/api/views/adrs.templ` | ADR view data, responsive detail layout, and errors |
| `internal/web/markdown.go` | Compare the visible heading text while preserving Markdown references |
| `internal/api/{editorial_ui_test,adrs_test}.go` | Route and visible HTML regressions |
| `internal/api/views/*_templ.go`, `internal/api/templates/styles.css` | Generated assets via `make templ css` |

## Verification Strategy

| Scenario | Task | Verification |
| --- | --- | --- |
| Accessible search in all five lists | 1 | SSR assertions for visible input, accessible name, bound query, and preserved HTMX attributes, with existing filter tests |
| Dock available while reading | 2 | Extend `TestWebDesignVerticalRhythmAndGridCalibration` for visibility, sticky styling, and links to the correct decision/signing sections. Check both long pages in a browser at desktop and narrow widths. |
| Four existing action and review scenarios | 2 | Existing decision-flow and review SSR tests for response forms, ACL, signing, and stale snapshots |
| ADR Markdown, anchors, and Passport | 3 | Extend `TestADRs_APIAndSSRRoutes` with rendered lists, formatted code, matching heading anchors, and a single title |
| ADR without headings | 3 | ADR SSR test with paragraphs and no TOC links |
| ADR storage failure and missing record | 3 | Route tests for 404 and 500, styled HTML, and omission of the underlying storage error |

## Spec Change Log

- 2026-12-11. Clarified implementation details for explicit scope, browser signing, and Git-synced ADRs. KEEP the existing GET and HTMX targets, route authorization, the signing flow, and the original stored Markdown.
- 2026-12-11. Search reset carries the explicit repository scope too. ADR display accepts spacing on closing MADR delimiters and compares rendered titles after link-reference definitions. KEEP links and metadata present in source documents.

## Review Triage Log

- 2026-12-11. Blind Hunter and Edge Case Hunter. `intent_gap=0`, `bad_spec=0`, `patch=7` (4 medium, 3 low), `defer=0`, `reject=0`. Addressed explicit repo scope (`views/components.templ`), YAML and numbered titles and malformed IDs (`ui_adrs.go`), signed dock state and read-only decision links (`views/{review_page,action_page}.templ`), dock keyboard focus (`templates/ui/60_doc_ui.js`), and long reference wrapping (`views/adrs.templ`).
- 2026-12-11. Follow-up review. `intent_gap=0`, `bad_spec=0`, `patch=3` (1 medium, 2 low), `defer=0`, `reject=0`. Addressed repository scope during reset, closing delimiter whitespace, and duplicate titles containing Markdown entities or preceded by a reference definition.
- 2026-12-11. Verification. `defer=1` (medium). The unchanged harness race test `internal/harness/leases_test.go:474` failed in one full run and twice in 15 isolated runs. The subsequent full run passed. Tracking note `87fd735f-d917-462d-9bd3-78daed9c7c4d`.

## Suggested Review Order

1. `internal/api/ui_adrs.go` and `internal/web/markdown.go` for ADR rendering, error handling, and title matching.
2. `internal/api/views/adrs.templ` for the responsive document, Passport, and TOC.
3. `internal/api/views/components.templ` and the list templates for scoped search and reset.
4. `internal/api/views/action_page.templ`, `internal/api/views/review_page.templ`, and `internal/api/templates/ui/60_doc_ui.js` for dock navigation, focus, and post-signing state.
5. `internal/api/adrs_test.go` and `internal/api/editorial_ui_test.go` for SSR and route coverage.
