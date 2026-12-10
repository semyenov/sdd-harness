# Change: UI Token Bridge and Navigation Consolidation

## Why

1. `templUI` components rely on standard shadcn/Tailwind v4 semantic color tokens (`--color-primary`, `--color-secondary`, `--color-muted-foreground`, `--color-destructive`, `--color-popover`, `--color-background`, `--color-foreground`, `--color-input`, `--color-ring`, etc.), whereas `internal/api/ui/input.css` only exposed CTX-specific palette tokens (`--color-bg`, `--color-card`, `--color-accent`, etc.). Without a token bridge in `@theme`, `templUI` utilities fail to resolve to the CTX light/dark palette.
2. `ContentHeader` in `internal/api/views/nav.templ` duplicated the "Входящие: N" and "Агенты: N" pills that are already permanently visible in the left sidebar, and included a manual page-reload `<a href="">` button even though live updates arrive over SSE.
3. `softRefreshList` in `internal/api/templates/ui/30_sse_refresh.js` used `swap: "outerHTML"`, which replaced the entire DOM subtree instead of morphing it with Idiomorph (`morph:outerHTML`), and `syncNavCountersFromHTML` only updated `data-count` attributes on sidebar links without updating the visible counter badge text inside the sidebar.

## What Changes

- Add semantic `templUI` token bridge mappings in `@theme` inside `internal/api/ui/input.css` and rebuild `internal/api/templates/styles.css` with Tailwind v4 CLI.
- Remove duplicate Inbox/Agents pills and the manual refresh `<a href="">` button from `ContentHeader` in `internal/api/views/nav.templ` and regenerate `nav_templ.go`.
- Switch `softRefreshList` in `internal/api/templates/ui/30_sse_refresh.js` to `swap: "morph:outerHTML"`.
- Update `syncNavCountersFromHTML` in `internal/api/templates/ui/30_sse_refresh.js` so that both `data-count` and the visible sidebar counter badge DOM/text are synchronized from refreshed HTML.
- Update and add automated tests in `internal/api/`.

## Impact

- Affected specs: `web-ui`
- Affected files:
  - `internal/api/ui/input.css`
  - `internal/api/templates/styles.css`
  - `internal/api/views/nav.templ` and `internal/api/views/nav_templ.go`
  - `internal/api/templates/ui/30_sse_refresh.js`
  - `internal/api/*_test.go`
