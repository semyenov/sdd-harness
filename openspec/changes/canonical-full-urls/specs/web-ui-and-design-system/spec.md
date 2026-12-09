# Delta Spec: web-ui-and-design-system

## ADDED Requirements

### Requirement: Canonical Full URLs for All Web UI Detail Pages

All browser-facing detail pages MUST use full canonical resource prefixes (`/tasks/{id}`, `/specs/{slug}`, `/pages/{id}`, `/reviews/{id}`, `/proposals/{id}`), and legacy single-letter short routes (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`) MUST NOT be registered on the router.

#### Scenario: Canonical detail routes serve SSR pages and legacy short routes return 404

- **WHEN** an authenticated user requests `/tasks/{id}`, `/specs/{slug}`, `/pages/{id}`, `/reviews/{id}`, or `/proposals/{id}`
- **THEN** the server responds with `200 OK` and renders the corresponding SSR detail page with canonical links
- **AND** requests to removed legacy short routes (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`) return `404 Not Found`.

#### Scenario: Generated links across Web UI, API responses, and CLI use canonical full URLs

- **WHEN** the server renders HTML lists, SVG diagrams, search results, notifications, or API path fields (`thread_path`, `message_path`, `page_path`), or the CLI prints links to tasks, specs, pages, or reviews
- **THEN** all generated links use `/tasks/{id}`, `/specs/{slug}`, `/pages/{id}`, and `/reviews/{id}` without single-letter prefixes.
