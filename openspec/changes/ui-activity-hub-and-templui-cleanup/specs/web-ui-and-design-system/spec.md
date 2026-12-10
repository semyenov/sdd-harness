# UI Activity Hub and templUI Cleanup

## ADDED Requirements

### Requirement: Unified Activity Hub Navigation and In-Page Tabs
`TopNav` in `internal/api/views/nav.templ` SHALL consolidate `/timeline` and `/events` into a single sidebar navigation link labeled "Активность" pointing to `/timeline` (highlighted for both `active == "timeline"` and `active == "events"`), and SHALL NOT render a separate `/events` sidebar link. Both `/timeline` (`TimelinePage`) and `/events` (`EventsPage`) SHALL remain accessible and SHALL render a unified in-page tab switcher with "Вехи и решения" (`/timeline`) and "Аудит-лог" (`/events`).

#### Scenario: Sidebar renders single Activity link and both pages render Activity Hub tabs
- **GIVEN** an authenticated user
- **WHEN** the user requests `GET /timeline` and `GET /events`
- **THEN** both responses return `200 OK`, the sidebar contains a single "Активность" link to `/timeline` (active on both pages) without a separate `/events` sidebar item, and both pages render the Activity Hub tab switcher containing "Вехи и решения" (`/timeline`) and "Аудит-лог" (`/events`).

### Requirement: Unused templUI Component and Script Removal
`internal/api/views/ui/` SHALL retain only `templUI` component packages that are imported by the application (`badge`, `button`, `card`, `icon`, `input`) and SHALL NOT keep dead, unimported `templUI` packages or their unused JS assets in `internal/api/templates/ui/`.

#### Scenario: Only used templUI packages and active JS assets remain
- **GIVEN** the cleaned-up repository
- **WHEN** `go build ./...` and `go test -race ./internal/api/...` are executed
- **THEN** the build and tests succeed cleanly, `internal/api/views/ui/` contains only the used component packages (`badge`, `button`, `card`, `icon`, `input`), and `internal/api/templates/ui/` preserves `00_core.js`..`99_boot.js` and `input*.js` without dead component scripts.
