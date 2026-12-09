# Proposal: ui-shadcn-components

## Why
After the `ui-v2-rewrite` migration to Go `templ`, Tailwind CSS v4 standalone, HTMX, and Alpine.js CSP, several interactive primitives still rely on native browser controls (unstyled `<select>` dropdowns, native `<details>` disclosures, basic toast/dialog styling), HTMX still uses full `outerHTML` swaps instead of Idiomorph DOM morphing, and the sticky right aside on long detail pages (`/p/{id}`, `/r/{id}`, `/s/{slug}`, `/t/{id}`) clips the bottom border/items of the Table of Contents card.

## What Changes
- Introduce copy-owned `shadcn-templ` style Go `templ` components in `internal/api/views/` (custom accessible Dropdown/Select, Toast notification stack, Dialog, and scrollable TOC card) built on pure Go `templ` + Tailwind CSS v4 + Alpine.js CSP (zero Node.js).
- Activate `htmx-ext-idiomorph` (`hx-ext="morph"`, `hx-swap="morph:outerHTML"`) on live-refresh and filter regions so SSE updates and tab switches preserve focus, scroll position, and transitions without flicker.
- Fix right sticky aside vertical overflow on all 4 detail pages (`action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html`) by giving the TOC list its own bounded scroll container (`max-h-[40vh] overflow-y-auto`) and bottom padding so the card frame is never clipped.
- Polish `svg-pan-zoom` C4 diagram controls on `/architecture` with theme-matched zoom/fit buttons.

## Non-Goals
- No Node.js, npm, Bun, TypeScript, or Python build tooling.
- No changes to database schema, REST API contracts, or authentication/ACL semantics.
