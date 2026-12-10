# UI Thread Page Templ Migration

## ADDED Requirements

### Requirement: Typed Templ Rendering for /tasks/{id}
`GET /tasks/{id}` (and validation error re-renders on `POST /tasks/{id}/reply`) SHALL be rendered via `views.ThreadPage` in `internal/api/views/thread.templ` on top of `BaseLayout` and `views/ui` primitives (`card`, `badge`, `button`), preserving all task thread DOM IDs (`#task-live-region`, `#task-view-tabs`, `#task-status-header`, `#task-next-action`, `#task-handoffs`, `#task-messages`, `#reply-box`, `#task-active-agent`, `#task-subscriptions`), `data-*` attributes, tab switching with HTMX partial swap attributes, reply/handoff/subscription forms, and SSE stream attributes (`data-stream-epoch`, `data-stream-cursor`, `data-active-scope`).

#### Scenario: Authenticated user loads /tasks/{id} rendered by templ
- **GIVEN** an authenticated user viewing an accessible task with timeline items, handoffs, active agents, and subscriptions
- **WHEN** the user requests `GET /tasks/{id}`
- **THEN** the response returns `200 OK` rendered by `views.ThreadPage` within `BaseLayout`, containing `#task-live-region`, `#task-view-tabs`, `#task-status-header`, `#task-messages`, `#reply-box`, `#task-subscriptions`, and all `data-*`, HTMX, and SSE attributes expected by existing thread and workspace tests.
