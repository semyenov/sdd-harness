# Proposal: UI Activity Hub and templUI Cleanup

## Why

1. The left sidebar currently exposes two separate navigation items for activity feeds: "Таймлайн" (`/timeline`) under "Работа" and "События" (`/events`) under "Система". Consolidating them into a single sidebar item "Активность" (`/timeline`) reduces navigation clutter while keeping both URLs (`/timeline` and `/events`) working via an in-page tab switcher ("Вехи и решения" / "Аудит-лог").
2. `internal/api/views/ui/` contains 17 unused `templUI` component packages that are never imported outside `views/ui/`, and `internal/api/templates/ui/` contains their corresponding unused JavaScript assets. Removing dead packages and scripts reduces build surface, embedded binary size, and maintenance noise.

## What Changes

- Consolidate `/timeline` and `/events` in `internal/api/views/nav.templ` into a single sidebar link "Активность" (`/timeline`) that stays highlighted for both `active == "timeline"` and `active == "events"`.
- Add a shared Activity Hub tab switcher ("Вехи и решения" -> `/timeline`, "Аудит-лог" -> `/events`) to `internal/api/views/timeline.templ` and `internal/api/views/events.templ`, and regenerate `*_templ.go`.
- Remove unused packages in `internal/api/views/ui/*` (keeping `badge`, `button`, `card`, `icon`, `input`) and their corresponding unused JS files in `internal/api/templates/ui/*` (keeping `00_core.js`..`99_boot.js`, `input.js`, `input.min.js`).
- Add automated tests verifying the consolidated sidebar link, the Activity Hub tab switcher on both `/timeline` and `/events`, and the cleaned-up `views/ui` and `templates/ui` directories.

## Impact

- Affected specs: `web-ui-and-design-system`
- Affected files:
  - `internal/api/views/nav.templ`, `internal/api/views/nav_templ.go`
  - `internal/api/views/timeline.templ`, `internal/api/views/timeline_templ.go`
  - `internal/api/views/events.templ`, `internal/api/views/events_templ.go`
  - `internal/api/views/ui/*` (deletion of unused packages)
  - `internal/api/templates/ui/*` (deletion of unused component JS)
  - `internal/api/ui_activity_hub_test.go` (and updates to any existing nav tests if needed)
