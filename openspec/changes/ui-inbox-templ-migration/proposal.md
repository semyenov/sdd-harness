# Proposal: UI Inbox Templ Migration

## Why

`/inbox` is currently rendered via the legacy `html/template` file `internal/api/templates/inbox.html`, whereas other primary SSR pages (`/tasks`, `/proposals`, `/specs`, `/timeline`, `/events`, `/agents`, `/team`, `/adrs`, `/architecture`) have already been migrated to typed `templ` views built on `BaseLayout` and `views/ui` primitives. Migrating `/inbox` to `internal/api/views/inbox.templ` brings compile-time type safety, consistent shell/layout rendering (`BaseLayout`), and reuse of `views/ui/card`, `views/ui/badge`, and `views/ui/button` components while preserving all existing triage, HTMX, SSE, keyboard shortcut, and repository isolation contracts.

## What Changes

- Add `internal/api/views/inbox.templ` (and generated `internal/api/views/inbox_templ.go`) implementing `InboxPage(data InboxPageData, assets AssetPaths)` on top of `BaseLayout` and `views/ui/card`, `views/ui/badge`, and `views/ui/button`.
- Preserve all DOM IDs (`#inbox-region`, `#inbox-selection-kicker`, `#inbox-scope-tabs`, `#inbox-gate-chips`, `#inbox-clear-search`, `#inbox-task-filter`, `#inbox-triage-layout`, `#inbox-list-wrap`, `#inbox-action-zone`, `#inbox-background-zone`, `#inbox-split-preview`, `#inbox-preview-title`, `#inbox-preview-full-link`, `#inbox-preview-close`, `#inbox-preview-body`, `#inbox-kbd-help`, `#inbox-kbd-help-title`), `data-*` attributes, forms, HTMX attributes, SSE stream attributes, and links.
- Switch `handleGetInboxHTML` in `internal/api/inbox_page.go` from `inboxPageTmpl.Execute` to `renderTempl(w, req.Context(), http.StatusOK, views.InboxPage(pageData, uiAssets.viewPaths()))`.
- Keep all existing inbox tests passing without weakening assertions.

## Impact

- Affected specs: `web-ui-and-design-system`
- Affected files:
  - `internal/api/views/inbox.templ`
  - `internal/api/views/inbox_templ.go`
  - `internal/api/inbox_page.go`
