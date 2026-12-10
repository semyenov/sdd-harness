# Proposal: ui-action-and-review-templ-migration

## Problem

CTX Hub has migrated its list pages, task thread, proposal detail, spec detail, architecture, login, and error pages to type-safe `a-h/templ` components in `internal/api/views/`. However, two detail pages -- `/pages/{id}` (`internal/api/templates/action_page.html`) and `/reviews/{id}` (`internal/api/templates/review_page.html`) -- still render through Go's legacy `html/template` engine via `internal/api/page_templates.go`, which also still embeds two unused legacy HTML templates (`inbox.html`, `thread.html`) and maintains bridge helpers (`baseTemplateFuncs`, `hubTopNavHTML`, `hubUIFooterHTML`, `renderTOCMobileHTML`, `renderTOCDesktopHTML`).

Maintaining both `templ` and `html/template` creates duplicated markup, untyped template runtime failures, and extra maintenance overhead for design-system updates.

## Goal

1. Migrate `GET /pages/{id}` (including `POST /pages/{id}/respond` validation re-renders) from `internal/api/templates/action_page.html` to a type-safe `templ` component (`internal/api/views/action_page.templ`) wrapped in `views.BaseLayout` and reusing `views/ui/*` primitives.
2. Migrate `GET /reviews/{id}` from `internal/api/templates/review_page.html` to a type-safe `templ` component (`internal/api/views/review_page.templ`) wrapped in `views.BaseLayout` and reusing `views/ui/*` primitives, preserving WebCrypto Ed25519 signing and structured annotations.
3. Completely remove the legacy `html/template` rendering layer: delete all `*.html` files from `internal/api/templates/` (`action_page.html`, `review_page.html`, `inbox.html`, `thread.html`) and remove `html/template` parsing/execution and bridge helpers from `internal/api/page_templates.go`, while preserving `templateFS` for embedded CSS/JS static assets (`styles.css`, `ui/*.js`, vendored libraries).

## Scope

- **Owned paths**: `openspec/changes/ui-action-and-review-templ-migration/`, `internal/api/views/`, `internal/api/templates/`, `internal/api/page_templates.go`, `internal/api/*page*.go`, `internal/api/*review*.go`.
- **Out of scope**: `internal/store/`, `internal/sources/`, `cmd/`, API JSON contracts, database schema, and visual redesign (100% functional and visual parity).
