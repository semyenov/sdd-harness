# Capability: web-ui-and-design-system (delta)

## MODIFIED Requirements

### Requirement: Scope-isolated BroadcastChannel and SSE refresh in 30_sse_refresh.js

`internal/api/templates/ui/30_sse_refresh.js` MUST bind its SSE subscription URL, Web Lock name, and `BroadcastChannel` channel/payload to the active scope (`org/repo`, `project:<namespace>`, or `all`) so that events from another repository or project never trigger soft-refreshes, counter updates, or toast notifications in a tab scoped to a different repository or project.

`internal/api/templates/ui/30_sse_refresh.js` MUST NOT cache a top-level reference to `main[data-stream-epoch]` or `#ctx-sse-toast` across HTMX body swaps. Instead, `resolveActiveScope` and SSE lifecycle reconciliation MUST query the live DOM (`document.querySelector("main[data-stream-epoch]")` and `document.getElementById("ctx-sse-toast")`) on initial load and on `document`-level `htmx:afterSwap` and `htmx:historyRestore` events:
- When `hx-boost` navigation or history restoration changes the active scope (`?repo=` or live `data-active-scope`) or `data-stream-epoch`, the controller MUST abort any in-flight SSE stream, increment a stream generation counter so superseded in-flight reads/locks/retries are ignored, close the previous `BroadcastChannel`, open a new `BroadcastChannel("sdd-sse-v1:" + scopeKey)`, and start leader election and `/api/v1/events` subscription for the new scope and epoch.
- When a swap preserves the same `scopeKey` and `epoch`, the controller MUST keep the active SSE stream and `BroadcastChannel` alive without reconnect churn, advancing `cursor` if the live `<main>` carries a higher `data-stream-cursor`.
- When a swapped page has no live `main[data-stream-epoch]` or `#ctx-sse-toast`, the controller MUST safely abort any active SSE stream and close any open `BroadcastChannel` without throwing exceptions or polling a stale scope.

#### Scenario: BroadcastChannel isolates tabs with different active scopes
- **GIVEN** Tab A is rendered with active scope `org-a/repo-a` and Tab B is rendered with active scope `org-b/repo-b`
- **WHEN** an SSE event arrives in Tab B for `org-b/repo-b` and is broadcast on its `BroadcastChannel`
- **THEN** Tab A does not receive or process the broadcast and does not trigger a soft-refresh or toast

#### Scenario: SSE client propagates active scope to /api/v1/events
- **GIVEN** a page rendered with active scope `project:alpha`
- **WHEN** `30_sse_refresh.js` opens the SSE connection
- **THEN** the request URL includes `repo=project%3Aalpha` (in addition to cursor parameters)

#### Scenario: Live mainEl resolution and SSE scope reconciliation after hx-boost navigation
- **GIVEN** an authenticated page initially loaded with `main[data-stream-epoch]` scoped to `org-a/repo-a` and sidebar navigation using `hx-boost="true"`
- **WHEN** an `hx-boost` transition replaces `<body>` with a new `main[data-stream-epoch]` scoped to `org-b/repo-b` (or `all`) and dispatches `htmx:afterSwap`
- **THEN** `30_sse_refresh.js` reads `data-active-scope`, `data-stream-epoch`, and `data-stream-cursor` from the live `<main>` element instead of a detached initial reference
- **AND** it aborts the previous stream, closes the old `BroadcastChannel`, opens `BroadcastChannel("sdd-sse-v1:" + scopeKey)` for the new scope, and subscribes `/api/v1/events` and `navigator.locks` to the new scope.

#### Scenario: Same-scope hx-boost navigation keeps existing SSE stream without reconnect churn
- **GIVEN** an active SSE stream and `BroadcastChannel` already initialized for scope `org-a/repo-a` and epoch `e1`
- **WHEN** `hx-boost` swaps `<body>` (or HTMX performs a partial swap) whose live `main[data-stream-epoch]` keeps the same `scopeKey` and `epoch` with a newer `data-stream-cursor`
- **THEN** `30_sse_refresh.js` advances `cursor` to the newer value and preserves the existing SSE connection and `BroadcastChannel` without aborting or re-creating them.

#### Scenario: History restore reconciles SSE stream from restored DOM
- **GIVEN** a user navigated across scopes via `hx-boost` and triggers browser Back/Forward navigation
- **WHEN** HTMX dispatches `htmx:historyRestore` on `document`
- **THEN** `30_sse_refresh.js` reconciles `activeScope`, `scopeKey`, `epoch`, `cursor`, `BroadcastChannel`, and the SSE stream from the restored live `main[data-stream-epoch]`.

#### Scenario: Missing stream main element after swap halts SSE cleanly without errors
- **GIVEN** an active SSE stream running on an authenticated page
- **WHEN** an HTMX swap replaces `<body>` with a page lacking `main[data-stream-epoch]` or `#ctx-sse-toast` (for example, a standalone error or login view)
- **THEN** `30_sse_refresh.js` aborts the active stream, closes any open `BroadcastChannel`, and completes reconciliation without throwing runtime errors or keeping stale polling active.

#### Scenario: Stale in-flight SSE response from superseded scope is ignored
- **GIVEN** an in-flight SSE `fetch` reader or pending `navigator.locks` callback started under stream generation `G1` for `org-a/repo-a`
- **WHEN** an `hx-boost` scope change advances the stream generation to `G2` for `org-b/repo-b` before the `G1` promise settles
- **THEN** the `G1` handler exits without mutating `cursor`, invoking `notifyUpdate`, altering `streamHalted`, or scheduling a retry timer for the superseded scope.

## ADDED Requirements

### Requirement: Document-level HTMX re-initialization and leak-free lifecycle for boot widgets

All modules in `internal/api/templates/ui/` (including `99_boot.js`) MUST NOT attach `htmx:afterSwap` or `htmx:historyRestore` listeners to `document.body`.

`internal/api/templates/ui/99_boot.js` MUST register re-initialization of `initArchPanZoom`, `initCodeCopyButtons`, and `initNotificationCenter` on `document` for both `htmx:afterSwap` and `htmx:historyRestore` so that pan/zoom controls on `/architecture`, code copy buttons in `.ctx-body pre`, and the header notification center `#ctx-notif-center` reliably initialize after sidebar `hx-boost="true"` navigation (`internal/api/views/nav.templ:500`) and browser history restoration.

`initNotificationCenter` in `internal/api/templates/ui/70_notifications.js` MUST clean up previously registered `document`-level `click` and `keydown` listeners before binding a newly swapped `#ctx-notif-center` element (and when `#ctx-notif-center` is absent after a swap), while remaining idempotent on partial swaps where the existing `#ctx-notif-center` retains `data-notif-bound="1"`.

#### Scenario: Pan/zoom and code copy buttons re-initialize after hx-boost navigation and history restore
- **GIVEN** the assembled `ui_enhance.js` bundle loaded on an initial page and sidebar `<nav aria-label="Разделы" hx-boost="true">`
- **WHEN** the user navigates via `hx-boost` to `/architecture` or a detail page with `.ctx-body pre` blocks (dispatching `htmx:afterSwap`), or returns via browser history (dispatching `htmx:historyRestore`)
- **THEN** the `document`-level listeners invoke `initArchPanZoom` and `initCodeCopyButtons`, initializing newly swapped `svg.ctx-arch-svg` and `.ctx-body pre` elements while skipping nodes already marked initialized.

#### Scenario: Notification center re-binds after hx-boost body swap without leaking document listeners
- **GIVEN** an initialized `#ctx-notif-center` with `document`-level outside-click and `Escape` keydown handlers
- **WHEN** `hx-boost` swaps `<body>` with a fresh `#ctx-notif-center` node and dispatches `htmx:afterSwap` or `htmx:historyRestore`
- **THEN** `initNotificationCenter` removes the previous `document` `click` and `keydown` handlers before attaching handlers for the new `#ctx-notif-center` and binds `window.__sddOnSSENotification` to the live connected node.

#### Scenario: Partial swap preserves existing notification center bindings without churn
- **GIVEN** an already initialized `#ctx-notif-center` with `data-notif-bound="1"`
- **WHEN** HTMX performs a partial list swap (such as `#tasks-list-wrap`) that does not replace `#ctx-notif-center`
- **THEN** `initNotificationCenter` observes `data-notif-bound="1"` and returns without removing or duplicating existing listeners.

#### Scenario: No document.body listeners remain in ui_enhance modules and missing widgets fail safely
- **GIVEN** all frontend modules under `internal/api/templates/ui/` and the assembled `ui_enhance.js` bundle
- **WHEN** the bundle is inspected and when a swapped page omits `svg.ctx-arch-svg`, `.ctx-body pre`, or `#ctx-notif-center`
- **THEN** zero occurrences of `document.body.addEventListener` exist across `internal/api/templates/ui/*.js` and `ui_enhance.js`, and running the boot initializers on a page without those elements cleans up stale notification listeners and completes cleanly without exceptions.
