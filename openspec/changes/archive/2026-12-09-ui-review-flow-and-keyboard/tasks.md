# Tasks: ui-review-flow-and-keyboard

## Phase 1: Implementation

- [x] **1.1 Add AttentionReason and item focus keys to `/inbox`**
  - Update `internal/api/inbox_page.go` with `resolveInboxAttentionReason` and local render wrapper structs.
  - Update `internal/api/templates/inbox.html` to render `AttentionReason` and `data-inbox-id` while keeping L1 quick-respond intact.
- [x] **1.2 Enhance `/p/{id}` stale-to-latest link, receipt focus hooks, and tab ARIA**
  - Add `resolveLatestOpenActionPage` in `internal/api/decision_queue.go` with ACL and `return_to` propagation.
  - Update `internal/api/action_pages.go` and `internal/api/templates/action_page.html` for latest open page link, receipt focus attributes, and `id`/`aria-labelledby` on document tabs and panels.
- [x] **1.3 Implement keyboard navigation and focus preservation in `ui_enhance.js`**
  - Handle `[data-dock-jump]` scroll and focus to first decision control in `#decision-section`.
  - Focus receipt / next-queue link when `/p/{id}` opens in `answered` status.
  - Handle `ArrowLeft`, `ArrowRight`, `Home`, `End` on `[data-doc-tabs] [role="tab"]`.
  - Capture and restore focus on interactive controls (`a`, `button`, `input`, `summary`) during SSE soft-refresh swaps.
- [x] **1.4 Add automated tests and verify**
  - Create `internal/api/ui_review_flow_test.go` covering every OpenSpec scenario.
  - Run `go vet ./...`, `go test -race -count=1 ./internal/api/...`, and `ctx agent spec validate`.
