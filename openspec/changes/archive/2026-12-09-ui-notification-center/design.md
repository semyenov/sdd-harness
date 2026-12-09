# Design: ui-notification-center

## Architecture
1. **Header Bell & Dropdown (Pure Go SSR + Vanilla JS)**:
   - Render the notification bell button and unread counter badge in the shared topnav layout (`internal/web/`).
   - Fetch/hydrate unread L1/L2/L3 items via a dedicated Huma v2 endpoint (e.g., `GET /api/v1/ui/notifications?unread=true&limit=20`) and support `POST /api/v1/ui/notifications/{id}/read` and `POST /api/v1/ui/notifications/read-all`.
   - Group or visually tag items by priority tier (`L1` critical/blocking, `L2` review/approval, `L3` informational).

2. **Live Updates via SSE**:
   - Reuse the existing `huma/v2/sse` event stream to push new notification events to connected browser tabs, incrementing the badge and prepending items to the dropdown.

3. **Opt-In Browser Desktop Push (`Notification API`)**:
   - Store the user's preference (`ctx_desktop_push_enabled`) in `localStorage` (off by default).
   - Provide a toggle inside the Notification Center dropdown header; enabling it calls `Notification.requestPermission()` on explicit user gesture.
   - When a new L1 or L2 SSE notification arrives while `document.hidden === true` and `Notification.permission === "granted"`, display a browser `new Notification(title, { body, tag })` that focuses the tab and navigates to the target URL on click.
   - Never include raw PII or secret content in notification titles or bodies.
