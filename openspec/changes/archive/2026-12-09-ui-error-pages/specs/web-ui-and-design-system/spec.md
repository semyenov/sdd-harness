## ADDED Requirements

### Requirement: Styled HTML Error Pages for Browser Routes
The Web UI SHALL render styled, theme-aware, CSP-compliant HTML error pages for HTTP 4xx and 5xx errors on browser routes (including unknown routes, missing resources, forbidden actions, method not allowed, and server errors), while preserving the exact HTTP status code.

#### Scenario: Unknown browser route returns styled 404 HTML page
- **WHEN** a browser requests an unknown route such as `/nonexistent` or `/t/some-task-id`
- **THEN** the server responds with HTTP status `404` and `Content-Type: text/html; charset=utf-8`
- **AND** the HTML contains the `404` status code, a Russian heading and explanation, and navigation links to `/inbox` and `/tasks`
- **AND** the response sets a strict `Content-Security-Policy` header and contains no inline `style=` attributes and no `http://` URLs

#### Scenario: Missing browser resource returns styled 404 HTML page
- **WHEN** an authenticated browser requests a missing resource such as `/tasks/<missing-id>`, `/proposals/<missing-id>`, `/specs/<missing-slug>`, `/pages/<missing-id>`, or `/reviews/<missing-id>`
- **THEN** the server responds with HTTP status `404` and `Content-Type: text/html; charset=utf-8`
- **AND** the HTML renders inside the authenticated top navigation shell with links to `/inbox` and `/tasks`

#### Scenario: Forbidden browser action returns styled 403 HTML page
- **WHEN** a browser request is rejected with HTTP `403` (for example, viewer role attempting a restricted action or non-admin submitting a team management form)
- **THEN** the server responds with HTTP status `403` and `Content-Type: text/html; charset=utf-8`
- **AND** the HTML displays the `403` status code and a clear Russian explanation

#### Scenario: Server error on browser route returns styled 500 HTML page
- **WHEN** a browser route encounters an internal server error (`500`)
- **THEN** the server responds with HTTP status `500` and `Content-Type: text/html; charset=utf-8`
- **AND** the HTML renders a standalone centered error card without requiring database queries for the navigation shell

#### Scenario: API routes and JSON clients continue receiving JSON errors
- **WHEN** a client requests an unknown `/api/...` route or sends `Accept: application/json` to a missing route
- **THEN** the server responds with HTTP status `404` and a JSON `Content-Type` (`application/problem+json` or `application/json`)
- **AND** the response body is valid JSON rather than HTML
