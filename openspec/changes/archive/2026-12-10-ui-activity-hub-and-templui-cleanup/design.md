# Design: UI Activity Hub and templUI Cleanup

## Navigation Consolidation

- In `internal/api/views/nav.templ`:
  - Remove the separate `/events` ("События") link from the "Система" section of `TopNav`.
  - Rename the `/timeline` link in the "Работа" section from "Таймлайн" to "Активность" (`href="/timeline"`, `id="ctx-nav-timeline"`, shortcut `g l`).
  - Treat `active == "events"` as active for the `"timeline"` sidebar item (`sidebarLinkClass` / `sidebarIconClass`) so that visiting `/events` keeps "Активность" highlighted in the sidebar.
  - Update `navSectionTitle` for `"timeline"` and `"events"` (or keep clear section titles: `"Активность"` for `"timeline"` and `"Активность"` for `"events"` with `/timeline` href, or keep `"Активность"` for both).
- In `internal/api/views/timeline.templ` and `internal/api/views/events.templ`:
  - Render a shared `ActivityHubTabs(active string)` component at the top of both pages with two tabs:
    - "Вехи и решения" (`href="/timeline"`, `aria-current="page"` when `active == "timeline"`)
    - "Аудит-лог" (`href="/events"`, `aria-current="page"` when `active == "events"`)
  - Keep both routes `/timeline` and `/events` and all their existing query parameters, HTMX targets, and sub-filters intact.

## Unused templUI Cleanup

- Audit all imports of `github.com/sdd-harness/sdd-harness/internal/api/views/ui/...` across the repository.
- Keep only packages imported by non-`views/ui` code (and their transitive dependencies): `badge`, `button`, `card`, `icon`, `input`.
- Delete unused packages: `accordion`, `alert`, `aspectratio`, `collapsible`, `copybutton`, `dialog`, `dropdown`, `hovercard`, `popover`, `progress`, `selectbox`, `sheet`, `skeleton`, `table`, `tabs`, `toast`, `tooltip`.
- Delete unused JS assets in `internal/api/templates/ui/` belonging solely to the removed packages: `collapsible.*`, `copybutton.*`, `dialog.*`, `dropdown.*`, `floating_ui_core.js`, `floating_ui_dom.js`, `popover.*`, `progress.*`, `selectbox.*`, `tabs.*`, `toast.*`.
- Preserve `00_core.js`..`99_boot.js`, `input.js`, and `input.min.js`.
