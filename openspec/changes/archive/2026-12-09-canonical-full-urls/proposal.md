# Proposal: canonical-full-urls

## Why

The Web UI and CLI currently mix full collection URLs (`/tasks`, `/specs`, `/proposals`, `/proposals/{id}`) with single-letter shorthand prefixes for detail pages (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`). Standardizing all detail routes to canonical full prefixes improves readability, consistency, and predictability across SSR pages, API responses, CLI output, and documentation.

## What Changes

- Replace short detail routes with canonical full routes across the HTTP router, SSR templates, API responses, CLI output, tests, and documentation:
  - `/tasks/{id}` (replaces `/t/{id}`)
  - `/specs/{slug}` (replaces `/s/{slug}`)
  - `/pages/{id}` (replaces `/p/{id}`)
  - `/reviews/{id}` (replaces `/r/{id}`)
  - Keep `/proposals/{id}` unchanged.
- Remove the old short routes (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`) from the router without backward compatibility.

## Boundaries & Constraints

- **Always:** Preserve existing ACL checks, CSP headers, HTMX/SSE behavior, and unrelated paths (such as `/static/`, `/api/...`, CLI flags `-p`/`-t`/`-s`/`-r`).
- **Ask First:** Any change to `/api/v1/...` REST API contracts beyond URL path fields or any unrelated route refactoring.
- **Never:** Keep legacy short routes active or break existing security/ACL invariants.

## Non-Goals

- Changing `/api/v1/...` REST endpoints.
- Adding HTTP redirects from old short URLs to new canonical URLs.
