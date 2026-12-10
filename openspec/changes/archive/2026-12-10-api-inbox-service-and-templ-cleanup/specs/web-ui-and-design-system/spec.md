## MODIFIED Requirements

### Requirement: Inbox Preview SSR via templ

The Web UI inbox preview pane SHALL be rendered exclusively with `templ` (`internal/api/views/inbox.templ`) and MUST NOT use `html/template` template parsing (`template.New` / `template.Must`) in `internal/api/`.

#### Scenario: Inbox preview renders action page with triage controls via templ
- **GIVEN** an open action page with options, CSRF token, and `page_sha256`
- **WHEN** the inbox preview pane is rendered via `views.InboxPreview`
- **THEN** the rendered HTML contains `data-preview-content`, `data-preview-type`, `data-preview-id`, hidden `_csrf` and `page_sha256` inputs, and `data-triage-action` attributes matching the option styles.

#### Scenario: No legacy html/template parsing remains in internal/api
- **GIVEN** the `internal/api/` package source files
- **WHEN** inspected for `html/template` template compilation (`template.New` or `template.Must`)
- **THEN** zero occurrences exist in production Go files under `internal/api/`.
