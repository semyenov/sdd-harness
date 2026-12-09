# web-ui-and-design-system Specification Delta

## ADDED Requirements

### Requirement: Unified Proposal Detail Page
CTX Hub MUST serve an authenticated 2-column detail page at `GET /proposals/{id}` matching `/t/{id}` and `/s/{slug}` with full rendered Markdown content, table of contents, and a right-hand Passport card displaying status, kind, author, SHA-256, and approval controls.

#### Scenario: Authenticated user opens a proposal detail page
- GIVEN an existing proposal in CTX Hub
- WHEN an authenticated user requests `GET /proposals/{id}`
- THEN CTX Hub MUST return HTTP 200 HTML containing the proposal title, rendered Markdown body, Passport sidebar metadata, and breadcrumb navigation back to `/proposals`.
