# Proposal: ui-review-flow-and-keyboard

## Why

Users triaging agent requests in `/inbox` and making decisions on `/p/{id}` need immediate clarity on who is waiting and why an item needs attention, smooth keyboard and focus transitions through the decision flow, direct navigation when a snapshot or spec becomes stale, and uninterrupted keyboard focus during live SSE updates.

## What Changes

- Add explicit `AttentionReason` subtitles to actionable items in `/inbox` (`inbox_page.go`, `inbox.html`) while keeping existing L1 quick-respond buttons and inbox filters intact.
- Enhance `/p/{id}` decision flow (`action_pages.go`, `action_page.html`, `decision_queue.go`, `ui_enhance.js`):
  - Clicking `[data-dock-jump]` scrolls to `#decision-section` and focuses the first available decision control.
  - Opening `/p/{id}` in `answered` status (after POST respond) moves focus to the receipt / "Следующий запрос" action while preserving `return_to`.
  - When a snapshot or spec is stale and a newer open `ActionPage` of the same kind exists for the same task, render a direct link `/p/{latest_id}` (preserving `return_to`) without relaxing SHA-256 or L3 checks.
- Improve keyboard accessibility and focus preservation (`action_page.html`, `ui_enhance.js`):
  - Support `ArrowLeft`, `ArrowRight`, `Home`, `End` on document tabs (`role="tab"`) on `/p/{id}` and bind panels to tabs via `id` and `aria-labelledby`.
  - Preserve and restore focus on interactive elements (`a`, `button`, `input`, `summary`) inside list containers during SSE soft-refresh swaps.

## Boundaries & Constraints

- **Always:** Preserve existing invariants, pure-Go SSR + progressive enhancement JS, SHA-256 and L3 confirmation checks, audience ACLs, and `return_to` safety validation.
- **Ask First:** Any public API contract change, database schema change, or modification outside the allowed Wave 1 file boundaries.
- **Never:** Modify `styles.css`, `layout.templ`, `page_templates.go`, `internal/store/*`, or other files owned by parallel waves; never relax CSRF, SHA-256, or L3 enforcement.

## Non-Goals

- Visual CSS restyling or layout changes in `styles.css` or `layout.templ`.
- Changes to `/agents`, `/t/{id}`, `/tasks`, or store layer persistence.
