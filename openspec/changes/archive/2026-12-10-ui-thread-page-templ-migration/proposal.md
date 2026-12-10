# Proposal: UI Thread Page Templ Migration

## Why

`/tasks/{id}` is currently rendered via the legacy `html/template` file `internal/api/templates/thread.html`, whereas other primary SSR pages (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/timeline`, `/events`, `/agents`, `/team`, `/adrs`, `/architecture`) have been migrated to typed `templ` views built on `BaseLayout` and `views/ui` primitives. Migrating `/tasks/{id}` to `internal/api/views/thread.templ` brings compile-time type safety, consistent shell/layout rendering (`BaseLayout`), and reuse of `views/ui/card`, `views/ui/badge`, and `views/ui/button` components while preserving all existing thread timeline, reply composer, handoff, subscription, HTMX, and SSE contracts.

## What Changes

- Add `internal/api/views/thread.templ` (and generated `internal/api/views/thread_templ.go`) implementing `ThreadPage(data ThreadPageData, assets AssetPaths)` on top of `BaseLayout` and `views/ui/card`, `views/ui/badge`, and `views/ui/button`.
- Preserve all DOM IDs (`#task-live-region`, `#task-view-tabs`, `#task-status-header`, `#task-next-action`, `#task-handoffs`, `#handoff-{id}`, `#task-messages`, `#page-{id}`, `#msg-{id}`, `#reply-box`, `#reply-parent-id`, `#reply-parent-banner`, `#reply-parent-text`, `#reply-parent-clear`, `#reply-body`, `#reply-recipient`, `#reply-kind`, `#reply-delivery-hint`, `#task-active-agent`, `#task-subscriptions`), `data-*` attributes, forms, HTMX partial swap attributes, SSE stream attributes, and links.
- Add `buildTaskThreadTemplData` in `internal/api/thread_page_view.go` and switch `/tasks/{id}` GET and POST error rendering in `internal/api/thread_page.go` from `threadPageTmpl.Execute` to `renderTempl(..., views.ThreadPage(...))`.
- Keep all existing thread and task workspace tests passing without weakening assertions.

## Impact

- Affected specs: `web-ui-and-design-system`
- Affected files:
  - `internal/api/views/thread.templ`
  - `internal/api/views/thread_templ.go`
  - `internal/api/thread_page_view.go`
  - `internal/api/thread_page.go`
