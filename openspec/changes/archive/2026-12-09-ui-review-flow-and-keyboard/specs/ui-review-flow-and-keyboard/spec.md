# Capability: ui-review-flow-and-keyboard

## ADDED Requirements

### Requirement: Inbox cards display explicit attention reason
The `/inbox` page SHALL display an explicit `AttentionReason` subtitle on actionable items indicating who is waiting or why attention is required, without breaking existing L1 quick-respond controls or inbox filters.

#### Scenario: Actionable inbox items show explicit attention reasons
- **GIVEN** an authenticated user with open items in `/inbox`: an open `checkpoint` action page, an open `proposal_approve` action page, an open `handoff`, and a team `question` thread message
- **WHEN** the user requests `GET /inbox`
- **THEN** the rendered HTML includes `"Агент ждет вашего решения"` for the checkpoint page, `"Ожидает утверждения предложения"` for the proposal approval page, `"Вам передали задачу"` for the handoff, and `"Нужен ответ команды"` for the team question
- **AND** existing L1 quick-respond forms remain present and functional.

### Requirement: Action page decision flow supports dock jump focus and post-answer receipt focus
On `/p/{id}`, clicking `[data-dock-jump]` SHALL scroll to `#decision-section` and move focus to the first available decision control, and opening `/p/{id}` in `answered` status SHALL move focus to the receipt / next-queue action while preserving `return_to`.

#### Scenario: Answered action page renders receipt focus hooks and preserves return_to
- **GIVEN** two open action pages in the user's queue and a `return_to` inbox filter query
- **WHEN** the user submits a valid `POST /p/{id}/respond` with `inbox_return_to` and follows the redirect to the answered `/p/{id}`
- **THEN** the answered page renders `data-decision-receipt` and a `data-next-queue-link` pointing to the next open request with `return_to` preserved
- **AND** `ui_enhance.js` provides `[data-dock-jump]` scroll-and-focus logic and answered receipt focus initialization.

### Requirement: Stale action page links directly to newer open page of the same kind
When an `/p/{id}` page has a stale snapshot, stale version, or is closed, and a newer open `ActionPage` of the same kind exists for the same task and is accessible under ACL, `/p/{id}` SHALL render a direct link `/p/{latest_id}` preserving `return_to`, while keeping SHA-256 and L3 checks intact.

#### Scenario: Stale action page displays direct link to latest open request
- **GIVEN** a task with an older stale/closed `checkpoint` action page and a newer open `checkpoint` action page
- **WHEN** an authorized user views the older page with `return_to=/inbox?scope=mine` or submits a stale SHA response
- **THEN** the rendered HTML contains a direct link to `/p/{latest_id}?return_to=%2Finbox%3Fscope%3Dmine`
- **AND** submitting with a stale SHA still returns HTTP 409 Conflict and L3 confirmation enforcement remains active.

### Requirement: Document tabs support keyboard navigation and ARIA linkage
Document tabs (`role="tab"`) on `/p/{id}` SHALL be linked to their tab panels via `id` and `aria-labelledby`, and `ui_enhance.js` SHALL handle `ArrowLeft`, `ArrowRight`, `Home`, and `End` keys to switch tabs and move focus.

#### Scenario: Multi-section action page binds tabs and panels with ARIA and keyboard support
- **GIVEN** an action page whose markdown body splits into multiple document sections
- **WHEN** the user loads `GET /p/{id}`
- **THEN** each tab button has an `id` matching the corresponding panel's `aria-labelledby` attribute
- **AND** `ui_enhance.js` handles `ArrowLeft`, `ArrowRight`, `Home`, and `End` keydown events on `[role="tab"]`.

### Requirement: SSE soft-refresh preserves focus on interactive list controls
During SSE soft-refresh swaps of list containers such as `/inbox`, `ui_enhance.js` SHALL capture the currently focused interactive element (`a`, `button`, `input`, `summary`) by stable key (`id`, `data-inbox-id`, or `href`) before swapping and restore focus after the swap completes.

#### Scenario: Inbox list items expose stable focus keys and SSE refresh restores focus
- **GIVEN** `/inbox` rendered with list items
- **WHEN** inspecting the rendered HTML and `ui_enhance.js`
- **THEN** each inbox list item includes a stable `data-inbox-id` attribute
- **AND** `ui_enhance.js` captures and restores focus across SSE soft-refresh swaps.
