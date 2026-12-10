# UI Inbox Templ Migration

## ADDED Requirements

### Requirement: Typed Templ Rendering for /inbox
`GET /inbox` SHALL be rendered via `views.InboxPage` in `internal/api/views/inbox.templ` on top of `BaseLayout` and `views/ui` primitives (`card`, `badge`, `button`), preserving all triage DOM IDs, `data-*` attributes, two-zone layout (`#inbox-action-zone` and `#inbox-background-zone`), quick-respond forms, split preview aside (`#inbox-split-preview`), keyboard help dialog (`#inbox-kbd-help`), HTMX partial swap attributes, and SSE stream attributes (`data-stream-epoch`, `data-stream-cursor`, `data-active-scope`).

#### Scenario: Authenticated user loads /inbox rendered by templ
- **GIVEN** an authenticated user with inbox items across action and background zones
- **WHEN** the user requests `GET /inbox`
- **THEN** the response returns `200 OK` rendered by `views.InboxPage` within `BaseLayout`, containing `#inbox-region`, `#inbox-scope-tabs`, `#inbox-gate-chips`, `#inbox-triage-layout`, `#inbox-split-preview`, `#inbox-kbd-help`, and all `data-inbox-*`, HTMX, and SSE attributes expected by existing triage and repo-isolation tests.
