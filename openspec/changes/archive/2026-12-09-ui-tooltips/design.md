# Design: ui-tooltips

## Visual & Interaction Design

- **Surface & Contrast:**
  - Light mode: inverted warm charcoal (`#262422`) with `#faf8f5` text, `1px solid rgba(255,255,255,0.08)`, subtle drop shadow `0 6px 20px rgba(24,20,16,0.18)`.
  - Dark mode: elevated warm stone (`#2a2825`) with `#f5f2ed` text, `1px solid var(--border-strong)`, shadow `0 8px 24px rgba(0,0,0,0.45)`.
- **Geometry & Arrow:**
  - `rounded-md` (`7px`), `px-2.5 py-1.5`, `text-[11.5px] font-medium`, max-width `260px` (wrapping cleanly for longer explanations like L0-L3 gate descriptions).
  - Small CSS rotated-square arrow (`#tg-tooltip-arrow`) anchored to the trigger center and flipped automatically between `data-placement="top"` and `data-placement="bottom"`.
- **Keyboard Shortcut Pill (`data-tooltip-kbd`):**
  - When an element declares `data-tooltip-kbd="g i"`, `#tg-tooltip` renders the label plus crisp `<kbd>` chips inside the tooltip.
- **Hover Delay & Focus:**
  - 120ms show delay on mouseover (instant if another tooltip was just visible within 250ms, matching Linear/Radix tooltip group behavior); instant show on keyboard `focusin`; instant hide on `mouseout`, `focusout`, `pointerdown`, `scroll`, or `Escape`.
- **Native `title` Upgrade:**
  - On `mouseover`/`focusin`, if an element has a non-empty `title` attribute and no `data-tooltip`, `ui_enhance.js` promotes `title` to `data-tooltip` and removes `title` so the browser never shows a duplicate native OS tooltip.

## Coverage Across Pages

- `internal/api/views/nav.templ`: header search (`Поиск и переход`, `Ctrl+K`), theme toggle, refresh, live agents badge, sidebar logout, and sidebar nav links with shortcut hints.
- `internal/api/views/card.templ` & `agents.templ` & `tasks.templ`: gate badges (`L0`–`L3`), status pills, and agent progress bars.
- `internal/api/templates/*.html`: C4 zoom/fit controls (`architecture.html`), filter tabs, copy buttons, timestamps, and action buttons across `inbox.html`, `proposals.html`, `specs.html`, `events.html`, `team.html`, `action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html`.


## Review Triage Log

- Verified `#tg-tooltip` contrast, directional arrow, `data-tooltip-kbd` rendering, hover delay, and `title` promotion across all pages.
- Removed duplicate tooltips on sidebar text links while keeping tooltips on icon-only controls, gate levels, status indicators, C4 zoom buttons, and copyable IDs.
- Replaced `/inbox` gate dropdown with a 1-click Segmented Control (`Все | L1+ | L2+ | L3`), reordered `/inbox` tabs (`Все` first), replaced 2-option `reply-kind` select in `thread.html` with `Уведомить` checkbox, softened `#decision-receipt`, and redesigned `/events` as a compact single-row audit log.
- Verification: `make check` (`go vet ./...`, `go test -race ./...`, `openspec validation OK`) and `ctx agent arch check --dir .` (`checked_packages=54, violations=0`) passed.
