# Proposal: ui-notification-center

## Problem
Team members using CTX Hub currently have to navigate to `/inbox` to see new approvals, agent escalations, or review requests. When working on another page (e.g., `/specs`, `/tasks`, or `/p/{id}`) or when the browser tab is in the background, urgent L1/L2/L3 notifications can go unnoticed.

## Proposed Change
Add a Notification Center to the top navigation bar and optional browser Desktop Push notifications:
- Add a header notification bell icon with an unread badge count for L1/L2/L3 items.
- Clicking the bell opens a lightweight Notification Center dropdown listing recent unread items with direct action links, mark-as-read controls, and a link to `/inbox`.
- Subscribe to existing SSE updates so the badge and dropdown stay live without full page reloads.
- Add an opt-in browser Desktop Push toggle using the standard Web `Notification API` that fires native OS notifications for L1/L2 items when `document.hidden` is true.

## Non-Goals
- Service Worker background push when the browser is completely closed (Web Push / VAPID).
- Replacing `/inbox` as the full triage view.
