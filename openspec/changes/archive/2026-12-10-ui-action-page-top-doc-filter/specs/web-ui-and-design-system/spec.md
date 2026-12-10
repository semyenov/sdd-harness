## ADDED Requirements

### Requirement: Top Document Filter Bar on Multi-Document Action Pages

When an action page (`/pages/{id}`) contains multiple OpenSpec documents (`len(DocSections) > 0`), the Web UI SHALL render a horizontal document filter bar directly above the document body allowing users to switch between each individual spec document (`proposal.md`, `design.md`, `tasks.md`, `specs/*/spec.md`) or view all documents together (`all`).

#### Scenario: Multi-document checkpoint page renders top filter bar with all documents
- **GIVEN** an action page with `proposal.md`, `design.md`, `tasks.md`, and `spec.md` sections
- **WHEN** `/pages/{id}` is rendered
- **THEN** the HTML contains a top `[data-doc-tabs]` bar above `.ctx-body` with a `[data-doc-tab]` button for every section and a `data-doc-tab="all"` button.
