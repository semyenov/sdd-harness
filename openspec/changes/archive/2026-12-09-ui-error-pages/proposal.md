# Proposal: ui-error-pages

## Why

Browser routes in CTX Web UI currently fall back to plain-text `http.NotFound` / `http.Error` responses (`404 page not found`, `internal error`, `admin role required`, etc.) on missing resources, unknown routes, forbidden actions, and server errors. Users navigating the Web UI should see styled, theme-aware, CSP-compliant HTML error pages with clear Russian explanations and navigation back to `/inbox` and `/tasks`, while API routes (`/api/...`, `/mcp...`, `/schemas/...`) and JSON clients continue receiving JSON error responses.

## What Changes

- Add a reusable `views.ErrorPage` templ component styled with Tailwind CSS v4 and `BaseLayout` (supporting light/dark theme via `themeBootScript`, `topNavShell` when authenticated on 4xx, and standalone centered card when unauthenticated or on 5xx).
- Add a shared `renderErrorPage` helper in `internal/api/error_pages.go` that performs content negotiation: returning JSON (`application/problem+json`) for API/MCP/schema routes and `Accept: application/json` requests, and styled HTML error pages with strict CSP headers for browser routes.
- Wire `chi.Router` `NotFound` and `MethodNotAllowed` handlers in `NewRouter` to `renderErrorPage`.
- Update HTML SSR handlers (`/tasks/{id}`, `/proposals/{id}`, `/specs/{slug}`, `/pages/{id}`, `/reviews/{id}`, `/inbox`, `/tasks`, `/team`, `/events`, `/architecture`, `/agents`) to render styled HTML error pages on 4xx/5xx errors.

## Boundaries & Constraints

- **Always:** Preserve exact HTTP status codes (`400`, `403`, `404`, `405`, `500`, etc.), strict CSP (no inline `style="..."`, no `http://` URLs), and JSON responses on `/api/...`, `/mcp...`, `/schemas/...`, and `Accept: application/json` requests.
- **Always:** Never query the database to build `topNavShell` when rendering 5xx errors.
- **Never:** Leak internal error strings, stack traces, query parameters, or secrets in rendered HTML error pages.

## Non-Goals

- Changing Huma v2 JSON error formats on `/api/...` endpoints.
- Introducing client-side JavaScript error boundaries or non-Go tooling.
