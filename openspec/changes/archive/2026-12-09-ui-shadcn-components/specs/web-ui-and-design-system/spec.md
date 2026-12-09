# Delta: web-ui-and-design-system

## ADDED Requirements

### Requirement: Bounded TOC scroll inside sticky detail aside
The desktop Table of Contents (`TOCDesktop`) inside the sticky right aside of detail pages (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`) MUST scroll its heading list internally within a bounded max-height so the bottom border and last heading of the TOC card are never clipped by the viewport edge.

#### Scenario: Long document TOC renders with internal scroll container
- GIVEN an authenticated user opens a detail page with a multi-heading Table of Contents
- WHEN the page renders `TOCDesktop`
- THEN the TOC list `<ul>` MUST include internal vertical scrolling classes (`overflow-y-auto`) and a bounded `max-h-*` class, and the sticky `<aside>` MUST include bottom padding (`pb-4`)

### Requirement: HTMX Idiomorph DOM morphing for live regions
List and live-refresh regions served by CTX Hub MUST load the vendored `idiomorph-ext.min.js` asset and declare `hx-ext="morph"` on the app shell so HTMX updates preserve focus and scroll state without full DOM replacement flicker.

#### Scenario: Authenticated shell enables Idiomorph extension
- GIVEN an authenticated user loads `/inbox`, `/tasks`, `/specs`, or `/agents`
- WHEN the SSR HTML is returned
- THEN the document MUST include the versioned `idiomorph` script asset and `hx-ext="morph"` on `main.tg-shell`
