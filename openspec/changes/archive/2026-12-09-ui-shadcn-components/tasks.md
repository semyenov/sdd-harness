# Tasks: ui-shadcn-components

- [x] 1. Fix sticky right aside and `TOCDesktop` internal scroll container across all 4 detail pages (`layout.templ`, `action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html`), and soften the `AnsweredSummary` row in `inbox.html` (remove bright green box)
- [x] 2. Add `shadcn-templ` style Toast and polished Select/Dropdown primitives in `internal/api/views/` + CSP-safe Alpine controllers in `ui_enhance.js`
- [x] 3. Enable `htmx-ext-idiomorph` (`hx-ext="morph"`) on list/live regions and verify smooth filter/SSE updates
- [x] 4. Add theme-matched zoom/fit controls for the `svg-pan-zoom` C4 canvas on `/architecture`
- [x] 5. Add/update automated tests in `internal/api/` and pass `make check` + `ctx agent arch check --dir .`
