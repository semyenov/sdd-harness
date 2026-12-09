# Tasks: ui-notification-center

- [x] Add Huma v2 endpoints for listing unread L1/L2/L3 notifications and marking individual or all notifications as read.
- [x] Add the notification bell, unread badge, and dropdown panel to the shared topnav SSR template.
- [x] Wire SSE events to update the unread badge and dropdown list in real time.
- [x] Implement the opt-in `Notification API` Desktop Push toggle and background-tab (`document.hidden`) notification dispatch.
- [x] Add Go handler tests and UI template/behavior tests for unread counts, mark-as-read, and L1/L2/L3 filtering.
- [x] Run `make check` and `ctx agent arch check --dir .`.
