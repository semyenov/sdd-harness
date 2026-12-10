# Web UI Token Bridge, Navigation Consolidation, and SSE Morph Refresh

## ADDED Requirements

### Requirement: Semantic templUI Token Bridge
`internal/api/ui/input.css` SHALL define shadcn/`templUI` semantic color tokens in `@theme` mapped to the CTX palette variables (`--color-primary`, `--color-primary-foreground`, `--color-secondary`, `--color-secondary-foreground`, `--color-muted`, `--color-muted-foreground`, `--color-destructive`, `--color-destructive-foreground`, `--color-popover`, `--color-popover-foreground`, `--color-background`, `--color-foreground`, `--color-input`, `--color-ring`), and `internal/api/templates/styles.css` SHALL be rebuilt from `input.css`.

#### Scenario: Stylesheet exposes templUI semantic tokens
- **WHEN** `internal/api/ui/input.css` is compiled with Tailwind v4 CLI into `internal/api/templates/styles.css`
- **THEN** `@theme` contains all required semantic token bridge mappings and the compiled CSS builds cleanly without errors.

### Requirement: Consolidated ContentHeader Navigation
`ContentHeader` in `internal/api/views/nav.templ` SHALL NOT render duplicate "Входящие: N" or "Агенты: N" pills or a manual page-reload `<a href="">` button, relying on the persistent left sidebar for counters and SSE for live updates.

#### Scenario: ContentHeader omits duplicate pills and manual refresh
- **WHEN** a Web UI page is rendered with non-zero `InboxCount` and `AgentsCount`
- **THEN** `ContentHeader` renders the breadcrumb, command palette trigger, theme switcher, and notification center, and does NOT render "Входящие: N", "Агенты: N", or `<a href="" ... aria-label="Обновить страницу">`.

### Requirement: Idiomorph Soft Refresh and Visible Sidebar Counter Sync
`internal/api/templates/ui/30_sse_refresh.js` SHALL perform SSE soft list refreshes using `swap: "morph:outerHTML"`, and `syncNavCountersFromHTML` SHALL synchronize both `data-count` attributes and the visible counter badge content inside sidebar navigation links.

#### Scenario: SSE soft refresh uses Idiomorph morph swap
- **WHEN** `softRefreshList` issues an `htmx.ajax` GET request
- **THEN** it specifies `swap: "morph:outerHTML"`.

#### Scenario: Sidebar counter badge text updates on SSE refresh
- **WHEN** `syncNavCountersFromHTML` receives refreshed HTML with an updated count for `ctx-nav-inbox`, `ctx-nav-proposals`, or `ctx-nav-agents`
- **THEN** both the `data-count` attribute and the visible badge element inside the sidebar link are updated to reflect the new count.
