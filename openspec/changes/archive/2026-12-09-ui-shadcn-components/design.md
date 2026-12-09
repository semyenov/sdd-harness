# Design: ui-shadcn-components

## Architecture & Component Strategy
1. **Pure-Go `templ` UI Primitives (`internal/api/views/`)**:
   - Follow the `shadcn-templ` (copy-owned) pattern: small, composable `.templ` files with Tailwind CSS v4 utility classes and strict CSP-safe Alpine.js controllers registered via `Alpine.data(...)` in `internal/api/templates/ui_enhance.js`.
   - Add `internal/api/views/toast.templ` (event-driven OOB toast stack) and refine `TOCDesktop` in `internal/api/views/layout.templ` so the TOC `<ul>` scrolls internally (`max-h-[42vh] overflow-y-auto pr-1`) while keeping the card header and bottom border always visible.
2. **Idiomorph DOM Morphing (`htmx-ext-idiomorph`)**:
   - Enable `hx-ext="morph"` on `main.tg-shell` and switch filter/live-region swaps (`#inbox-region`, `#tasks-region`, `#specs-region`, `#proposals-region`, `#events-region`, `#architecture-region`, `#agents-list-wrap`) to `morph:outerHTML` where safe, preserving focus and scroll state.
3. **Sticky Aside Overflow Fix**:
   - On all 4 detail pages (`action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html`), add `pb-4` to `<aside>` and constrain `TOCDesktop`'s `<ul>` to `max-h-[42vh] overflow-y-auto` so the bottom line of the TOC is never clipped against the viewport edge.
4. **Architecture C4 Canvas Controls**:
   - Style `svg-pan-zoom` control buttons or add clean Tailwind overlay controls (`+`, `-`, `Fit`) in `architecture.html` wired via `ui_enhance.js` without inline handlers.

## Security & CSP
- Zero `unsafe-eval`, zero inline `onclick`/`onchange` attributes, zero external CDNs.
- All Alpine.js interactions use `alpine.csp.min.js` with named `Alpine.data(...)` controllers.

## Verification Strategy
- Unit & HTTP SSR tests in `internal/api/*_test.go` covering `TOCDesktop` internal scroll classes, `hx-ext="morph"` attribute presence, CSP headers, and `/architecture` canvas rendering.
- Full verification: `make templ && make css && make check && ctx agent arch check --dir .`.


## Review Triage Log

- Independent UI component consistency audit (`UI Component Consistency Auditor`) checked all templates and `views/` for native `<select>`, `<details>`, `<progress>`, `overflow-hidden` clipping, tooltips, toolbar height alignment, and `hx-ext="morph"`.
- Fixed all findings: replaced all 4 remaining native `<select>` with `shadcnSelect`, replaced all 11 `<details>` with CSP-safe Alpine accordions (`chevronClass`/`closed`), replaced native `<progress>` on `/agents` with pure-Tailwind width classes (zero inline `style=`), removed `xmlns="http://www.w3.org/2000/svg"` from inline SVG icons for strict CSP compliance, added circular tab counters on all list pages (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/events`, `/team`), added header theme toggle persisting to `sdd_theme`, and fixed Russian keyboard layout shortcuts via `ev.code`.
- Verification: `make check` (`go vet ./...`, `go test -race ./...`, `openspec validation OK`) and `ctx agent arch check --dir .` (`checked_packages=54, violations=0`) passed.
