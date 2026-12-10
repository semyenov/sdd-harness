# Design: UI Token Bridge and Navigation Consolidation

## Token Bridge in `@theme`

`internal/api/ui/input.css` maps shadcn/`templUI` semantic tokens directly to existing CTX CSS custom properties so both light and dark themes (including `[data-theme="dark"]` and `prefers-color-scheme: dark`) work automatically:

- `--color-background: var(--bg)`
- `--color-foreground: var(--text-strong)`
- `--color-primary: var(--accent)`
- `--color-primary-foreground: var(--accent-text)`
- `--color-secondary: var(--surface)`
- `--color-secondary-foreground: var(--text-strong)`
- `--color-muted: var(--surface)` (note: `--color-muted` already existed as `var(--muted)`; we keep `--color-muted: var(--muted)` for existing CTX `text-muted` utilities or verify how `--color-muted-foreground` maps: `--color-muted-foreground: var(--muted)` while preserving `--color-muted: var(--muted)` so existing `text-muted` classes across views do not break)
- `--color-destructive: var(--danger)`
- `--color-destructive-foreground: #ffffff`
- `--color-popover: var(--card)`
- `--color-popover-foreground: var(--text)`
- `--color-input: var(--border-strong)`
- `--color-ring: var(--accent)`

## Navigation Header Consolidation

`ContentHeader` retains:
- Mobile menu toggle and mobile brand link
- Desktop breadcrumb / section title
- Command palette trigger (`Ctrl+K`)
- Theme switcher (`data-theme-cycle`)
- Notification center (`#ctx-notif-center`)

Removed from `ContentHeader`:
- Duplicate `Входящие: N` pill link
- Duplicate `Агенты: N` pill link
- Manual `<a href="">` page refresh button

## Idiomorph SSE Soft Refresh and Sidebar Badge Sync

1. `softRefreshList` uses `swap: "morph:outerHTML"` so Idiomorph (already loaded in `layout.templ`) diffs and patches the target list region in place instead of tearing down and recreating unchanged DOM nodes.
2. `syncNavCountersFromHTML` synchronizes the sidebar links (`ctx-nav-inbox`, `ctx-nav-proposals`, `ctx-nav-agents`, `ctx-nav-more-btn`):
   - Updates `data-count` (and `data-agents-state` for `ctx-nav-agents`).
   - Replaces or updates the visible counter badge element (or shortcut hint when count drops to 0) inside the sidebar link by importing the non-label trailing nodes from `nextEl` into `curEl`, ensuring the displayed count text always matches the server-rendered sidebar markup.
