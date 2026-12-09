# Design: ui-review-flow-and-keyboard

## Architecture

All changes remain within pure-Go SSR handlers/templates and progressive enhancement in `ui_enhance.js`, strictly respecting Wave 1 file boundaries (no edits to `page_templates.go`, `styles.css`, `layout.templ`, or `internal/store/*`).

1. **Inbox Attention Reason (`internal/api/inbox_page.go`, `internal/api/templates/inbox.html`):**
   - Introduce local render wrapper structs (`inboxItemRenderView` embedding `inboxItemView`, `inboxPageRenderView` embedding `inboxPageView`) so `AttentionReason` is exposed to `inbox.html` without altering `page_templates.go`.
   - Compute `AttentionReason` via `resolveInboxAttentionReason(it, currentActorID, actorNames)`:
     - Open `action_page` (`proposal_approve`): `"Ожидает утверждения предложения"`.
     - Open `action_page` (`checkpoint`, `question`, `spec_approve`): `"Агент ждет вашего решения"` (or `"Ждет ответа от <name>"` when addressed to another actor).
     - Open `handoff`: `"Вам передали задачу"` (or `"Задача передана: <name>"` when addressed to another actor).
     - Open `thread` (`question` / `consult`): `"Нужен ответ команды"` for team-wide questions, `"Ждет вашего ответа"` when addressed to current actor, `"Ждет ответа от <name>"` when addressed to another actor.
     - Open `review`: `"Ожидает вашего согласования"`.
   - Render `AttentionReason` directly beneath the item title in `inbox.html` with `data-attention-reason`, and tag each `<li class="tg-mail-item">` with `data-inbox-id="{{.ItemType}}:{{.ID}}"` to support SSE focus restoration.

2. **Decision Flow, Focus, and Stale-to-Latest Link (`internal/api/action_pages.go`, `internal/api/decision_queue.go`, `internal/api/templates/action_page.html`, `internal/api/templates/ui_enhance.js`):**
   - Introduce `actionPageRenderView` embedding `actionPageView` in `action_pages.go` to carry `LatestOpenPagePath` and `LatestOpenPageTitle` without modifying `page_templates.go`.
   - Add `resolveLatestOpenActionPage` in `decision_queue.go` using `repo.ListActionPages` with `EnforceACL: true` to find the newest open `ActionPage` of the same `Kind` for the same `TaskID` (or same `TargetID` for `spec_approve`), preserving `return_to` via `appendDecisionReturnTo`.
   - Render a direct link (`data-latest-action-page`) in stale-version, stale-SHA, error, and closed banners on `/p/{id}` whenever `LatestOpenPagePath` is non-empty, while keeping all existing SHA-256 and L3 checks unchanged.
   - Mark the answered receipt banner with `id="decision-receipt" tabindex="-1" data-decision-receipt` and its next-queue button with `data-next-queue-link`.
   - In `ui_enhance.js`:
     - Handle click on `[data-dock-jump]` to smoothly scroll to `#decision-section` and focus the first enabled decision control (`input[name="option_id"]`, `input[name="selected_ids"]`, `input[name="confirm_l3"]`, `button[type="submit"]`, `textarea`).
     - Run `initDecisionReceiptFocus()` on load and `reinitEnhancedUI` so an answered `/p/{id}` page focuses `[data-next-queue-link]` or `[data-decision-receipt]`.

3. **Document Tabs Keyboard Navigation and SSE Focus Preservation (`internal/api/templates/action_page.html`, `internal/api/templates/ui_enhance.js`):**
   - Add `id="tab-{{$sec.ID}}"` and roving `tabindex` on tab buttons and `aria-labelledby="tab-{{.ID}}"` on each `role="tabpanel"` in `action_page.html`.
   - Add `keydown` handler in `ui_enhance.js` for `[data-doc-tabs] [role="tab"]` supporting `ArrowLeft`, `ArrowRight`, `Home`, and `End` with focus movement and tab activation.
   - In `ui_enhance.js` SSE soft-refresh (`softRefreshList` and `htmx:afterSwap`), capture the focused interactive element (`a`, `button`, `input`, `summary`) inside the target container by `id`, `data-inbox-id`, `href`, or control attributes before swap and restore focus without scrolling after swap.

## Code Map

- `internal/api/inbox_page.go` -- compute `AttentionReason` and pass render view wrapper to `inbox.html`.
- `internal/api/templates/inbox.html` -- render `AttentionReason` subtitle and `data-inbox-id` on queue items.
- `internal/api/decision_queue.go` -- add `resolveLatestOpenActionPage` helper respecting ACL and `return_to`.
- `internal/api/action_pages.go` -- populate `LatestOpenPagePath`/`LatestOpenPageTitle` on stale/closed views and preserve `StaleVersion` for `spec_approve`.
- `internal/api/templates/action_page.html` -- add `id`/`aria-labelledby` on doc tabs/panels, receipt focus hooks, and latest open page link.
- `internal/api/templates/ui_enhance.js` -- add dock-jump focus, receipt auto-focus, tab arrow/Home/End keyboard navigation, and SSE soft-refresh focus restoration.
- `internal/api/ui_review_flow_test.go` -- automated tests covering all OpenSpec scenarios.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go vet ./...`
- `go test -race -count=1 ./internal/api/...`
- `ctx agent spec validate --change ui-review-flow-and-keyboard`
