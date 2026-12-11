# Proposal: Web UI Quick Wins and ADR Detail Editorial Layout

## Why

1. Five primary Web UI list pages (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/events`) already have server-side `?q=` filtering and HTMX debounced live-search inputs wired up, but wrap the `<input type="search">` in `<div class="hidden">`, making inline search invisible and unreachable.
2. The action dock on `/pages/{id}` and `/reviews/{id}` has a client controller for live annotation counts and jump links. Its markup is hidden, and the dock needs sticky styling to stay accessible while the reader scrolls.
3. `/adrs/{id}` displays raw Markdown and returns plain-text HTTP errors. ADR readers need formatted content, heading navigation, and access to ADR metadata while reading.

## What Changes

1. Unhide and style the inline HTMX search inputs (`h-8`) on `/inbox`, `/tasks`, `/proposals`, `/specs`, and `/events`.
2. Make `[data-action-dock]` visible and sticky on `/pages/{id}` and `/reviews/{id}`, using the existing jump, annotation count, and queue behavior.
3. Render `rec.BodyMD` with `renderEditorialMarkdown(stripDuplicateLeadingH1(rec.BodyMD, rec.Title))` in `internal/api/ui_adrs.go`, populate `BodyHTML` and `TOC` in `ADRDetailPageData`, adopt the 2-column sticky Passport + TOC layout in `internal/api/views/adrs.templ`, and use `renderErrorPage` on 404/500.

## Boundaries & Constraints

- **Always:** Reuse the Go templ SSR stack, Editorial Markdown renderer, error page, and current route authorization. Preserve GET form filters, HTMX behavior, signing and decision controls, and ADR metadata.
- **Ask First:** Changes to router contracts, authorization, stored data, or the decision and signing workflows.
- **Never:** Render unescaped source Markdown as HTML or expose storage error details in browser responses.

## Non-Goals

- Search ranking changes, new filters, and redesigning the `/adrs` list.
- Changes to REST APIs, the database schema, or governance workflows.
